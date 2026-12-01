package evaluation

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"chakshu/internal/approval"
	"chakshu/internal/audit"
	"chakshu/internal/event"
	"chakshu/internal/formatter"
	"chakshu/internal/stats"
)

// CandidateInvocation represents a detected skill invocation window inside a captured session.
type CandidateInvocation struct {
	SessionID         string            `json:"session_id"`
	ShortSessionID    string            `json:"short_session_id"`
	SkillName         string            `json:"skill_name"`
	Agent             string            `json:"agent"`
	Model             string            `json:"model"`
	TriggerCallID     string            `json:"trigger_call_id"`
	PromptText        string            `json:"prompt_text,omitempty"`
	Method            AttributionMethod `json:"attribution_method"`
	Confidence        float64           `json:"attribution_confidence"`
	AttributedCallIDs []string          `json:"attributed_call_ids"`
	TotalSessionCalls int               `json:"total_session_calls"`
	WindowActionCount int               `json:"window_action_count"`
	Timestamp         time.Time         `json:"timestamp"`
}

// AssociateExecutionRequest configures how a captured Chakshu session is linked to a scenario or skill.
type AssociateExecutionRequest struct {
	SessionID       string
	SuiteID         string
	ScenarioID      string
	SkillID         string
	SkillName       string
	SkillVersionID  string
	ExecutionType   ExecutionType // "skill" (default) or "baseline"
	TriggerCallID   string        // optional specific invocation call ID
	SelectedCallIDs []string      // optional explicit subset of session call IDs
	FixtureTag      string
	Label           string
	Notes           string
}

// ExtractSkillFromCall inspects a single ToolCall and returns (skillName, method, confidence) if it invokes a skill.
func ExtractSkillFromCall(c event.ToolCall) (string, AttributionMethod, float64) {
	if c.Kind == "skill" && strings.TrimSpace(c.Tool) != "" {
		return strings.TrimSpace(c.Tool), AttributionExplicitSkillCall, 0.98
	}
	if c.Kind == "tool" && strings.Contains(strings.ToUpper(c.Input), "SKILL.MD") {
		clean := strings.ReplaceAll(c.Input, "\\", "/")
		upper := strings.ToUpper(clean)
		end := strings.Index(upper, "/SKILL.MD")
		if end > 0 {
			prefix := strings.Trim(clean[:end], `"' `)
			parts := strings.Split(prefix, "/")
			if len(parts) > 0 {
				name := strings.TrimSpace(parts[len(parts)-1])
				if name != "" && name != "." && name != "skills" {
					return name, AttributionManifestRead, 0.88
				}
			}
		}
	}
	return "", "", 0
}

// DiscoverSkillInvocations scans chronologically ordered calls across one or more sessions and extracts
// bounded skill execution windows without assuming an entire session belongs to one skill.
func DiscoverSkillInvocations(calls []event.ToolCall, filterSkillName string) []CandidateInvocation {
	bySession := make(map[string][]event.ToolCall)
	for _, c := range calls {
		if c.SessionID == "" {
			continue
		}
		bySession[c.SessionID] = append(bySession[c.SessionID], c)
	}

	var candidates []CandidateInvocation
	for sid, scalls := range bySession {
		sortCallsChronologically(scalls)
		totalActions := countNonMessageCalls(scalls)

		for idx, c := range scalls {
			sName, method, conf := ExtractSkillFromCall(c)
			if sName == "" && c.Tool == "user_prompt" && filterSkillName != "" {
				if promptMentionsSkill(c.Input, filterSkillName) {
					sName = filterSkillName
					method = AttributionPromptMention
					conf = 0.68
				}
			}
			if sName == "" {
				continue
			}
			if filterSkillName != "" && !strings.EqualFold(sName, filterSkillName) {
				continue
			}

			// Avoid emitting duplicate overlapping windows for consecutive reads of the SAME skill within one turn
			if len(candidates) > 0 {
				prev := candidates[len(candidates)-1]
				if prev.SessionID == sid && strings.EqualFold(prev.SkillName, sName) && containsString(prev.AttributedCallIDs, c.ID) {
					continue
				}
			}

			startIdx, endIdx := computeSkillWindowBounds(scalls, idx, sName)
			var callIDs []string
			actionCount := 0
			promptText := ""
			agent := c.Agent
			model := c.Model

			for w := startIdx; w <= endIdx; w++ {
				wc := scalls[w]
				callIDs = append(callIDs, wc.ID)
				if wc.Tool == "user_prompt" && promptText == "" {
					promptText = approval.RedactText(wc.Input, 400)
				}
				if wc.Kind != "message" {
					actionCount++
				}
				if agent == "" && wc.Agent != "" {
					agent = wc.Agent
				}
				if model == "" && wc.Model != "" {
					model = wc.Model
				}
			}

			candidates = append(candidates, CandidateInvocation{
				SessionID:         sid,
				ShortSessionID:    formatter.ShortSessionID(sid),
				SkillName:         sName,
				Agent:             agent,
				Model:             resolveFallbackModel(agent, model),
				TriggerCallID:     c.ID,
				PromptText:        promptText,
				Method:            method,
				Confidence:        conf,
				AttributedCallIDs: callIDs,
				TotalSessionCalls: totalActions,
				WindowActionCount: actionCount,
				Timestamp:         c.Timestamp,
			})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].Timestamp.After(candidates[j].Timestamp)
	})
	if candidates == nil {
		return []CandidateInvocation{}
	}
	return candidates
}

// BuildExecutionAssociation creates a validated ExecutionAssociation from captured session calls.
// It never re-executes commands and scopes attribution strictly to the relevant turn/skill window.
func BuildExecutionAssociation(req AssociateExecutionRequest, sessionCalls []event.ToolCall, versions []SkillVersion) (ExecutionAssociation, error) {
	if len(sessionCalls) == 0 {
		return ExecutionAssociation{}, errors.New("cannot associate empty session: no captured events found")
	}

	scalls := make([]event.ToolCall, len(sessionCalls))
	copy(scalls, sessionCalls)
	sortCallsChronologically(scalls)

	execType := req.ExecutionType
	if execType == "" {
		execType = ExecutionSkill
	}
	if execType != ExecutionSkill && execType != ExecutionBaseline {
		return ExecutionAssociation{}, fmt.Errorf("invalid execution_type %q (expected skill or baseline)", execType)
	}

	sessionID := scalls[0].SessionID
	if req.SessionID != "" && sessionID == "" {
		sessionID = req.SessionID
	}

	var windowCalls []event.ToolCall
	var attrMethod AttributionMethod
	var attrConf float64
	triggerCallID := req.TriggerCallID
	detectedSkill := strings.TrimSpace(req.SkillName)

	switch {
	case len(req.SelectedCallIDs) > 0:
		// Explicit call subset selected by developer
		selectedSet := make(map[string]bool, len(req.SelectedCallIDs))
		for _, id := range req.SelectedCallIDs {
			selectedSet[id] = true
		}
		for _, c := range scalls {
			if selectedSet[c.ID] {
				windowCalls = append(windowCalls, c)
				if detectedSkill == "" {
					if sName, _, _ := ExtractSkillFromCall(c); sName != "" {
						detectedSkill = sName
					}
				}
			}
		}
		if len(windowCalls) == 0 {
			return ExecutionAssociation{}, errors.New("none of the selected_call_ids exist in the target session")
		}
		if execType == ExecutionBaseline {
			attrMethod = AttributionBaselineWindow
		} else {
			attrMethod = AttributionManualSelection
		}
		attrConf = 1.0

	case execType == ExecutionBaseline:
		// Baseline execution: scope to the requested trigger turn or first prompt turn
		startIdx, endIdx := computeBaselineWindowBounds(scalls, req.TriggerCallID)
		windowCalls = scalls[startIdx : endIdx+1]
		attrMethod = AttributionBaselineWindow
		attrConf = 1.0
		if triggerCallID == "" && len(windowCalls) > 0 {
			triggerCallID = windowCalls[0].ID
		}

	default:
		// Skill execution: locate matching trigger call or auto-detect skill invocation window
		triggerIdx := -1
		if req.TriggerCallID != "" {
			for i, c := range scalls {
				if c.ID == req.TriggerCallID {
					triggerIdx = i
					sName, m, conf := ExtractSkillFromCall(c)
					if sName != "" {
						if detectedSkill == "" {
							detectedSkill = sName
						}
						attrMethod, attrConf = m, conf
					} else {
						attrMethod, attrConf = AttributionManualSelection, 0.90
					}
					break
				}
			}
			if triggerIdx == -1 {
				return ExecutionAssociation{}, fmt.Errorf("trigger_call_id %q not found in session", req.TriggerCallID)
			}
		} else {
			// Search for target skill (or first skill invocation if unspecified)
			for i, c := range scalls {
				sName, m, conf := ExtractSkillFromCall(c)
				if sName != "" && (detectedSkill == "" || strings.EqualFold(sName, detectedSkill)) {
					triggerIdx = i
					detectedSkill = sName
					triggerCallID = c.ID
					attrMethod, attrConf = m, conf
					break
				}
			}
			// Fallback to prompt mention if skill manifest wasn't explicitly read as a tool call
			if triggerIdx == -1 && detectedSkill != "" {
				for i, c := range scalls {
					if c.Tool == "user_prompt" && promptMentionsSkill(c.Input, detectedSkill) {
						triggerIdx = i
						triggerCallID = c.ID
						attrMethod, attrConf = AttributionPromptMention, 0.68
						break
					}
				}
			}
			// Final fallback: developer manually associated a session with a scenario even if skill wasn't invoked
			// (critical for detecting "agent failed to invoke target skill"!)
			if triggerIdx == -1 {
				startIdx, endIdx := computeBaselineWindowBounds(scalls, "")
				windowCalls = scalls[startIdx : endIdx+1]
				attrMethod = AttributionManualSelection
				attrConf = 0.50
				if len(windowCalls) > 0 {
					triggerCallID = windowCalls[0].ID
				}
			}
		}

		if len(windowCalls) == 0 && triggerIdx >= 0 {
			startIdx, endIdx := computeSkillWindowBounds(scalls, triggerIdx, detectedSkill)
			windowCalls = scalls[startIdx : endIdx+1]
		}
	}

	now := time.Now().UTC()
	var callIDs []string
	var callSummaries []AttributedCallSummary
	var agent, model, cwd, promptText string
	var totalActions, failedActions, inTokens, outTokens, secFindings int
	var totalDurationMS int64
	tokensAvailable := false
	for _, c := range windowCalls {
		if c.InputTokens > 0 || c.OutputTokens > 0 {
			tokensAvailable = true
			break
		}
	}

	var windowStartTS, windowEndTS time.Time
	for idx, c := range windowCalls {
		callIDs = append(callIDs, c.ID)
		if agent == "" && c.Agent != "" {
			agent = c.Agent
		}
		if model == "" && c.Model != "" {
			model = c.Model
		}
		if cwd == "" && c.CWD != "" {
			cwd = c.CWD
		}
		if !c.Timestamp.IsZero() {
			if windowStartTS.IsZero() || c.Timestamp.Before(windowStartTS) {
				windowStartTS = c.Timestamp
			}
			if windowEndTS.IsZero() || c.Timestamp.After(windowEndTS) {
				windowEndTS = c.Timestamp
			}
		}

		role := "attributed_action"
		callConf := attrConf
		if execType == ExecutionBaseline {
			role = "baseline_action"
		}
		if c.Tool == "user_prompt" {
			role = "trigger_prompt"
			if promptText == "" {
				promptText = strings.TrimSpace(c.Input)
			}
		} else if c.Kind == "message" {
			role = "assistant_response"
		} else if sName, _, sConf := ExtractSkillFromCall(c); sName != "" {
			role = "skill_invocation"
			if sConf > callConf {
				callConf = sConf
			}
		}

		stVal, dur := formatter.ResolveCallStatus(c, now, 5*time.Minute)
		statusStr := string(stVal)
		if c.Kind == "message" {
			statusStr = "ok"
		} else {
			totalActions++
			if stVal == formatter.StatusFail || c.Status == "failed" {
				failedActions++
			}
			totalDurationMS += dur.Milliseconds()
		}

		inTok, outTok := c.InputTokens, c.OutputTokens
		tokEst := false
		if !tokensAvailable {
			inTok, outTok = stats.EstimateTokens(c.Input), stats.EstimateTokens(c.Output)
			tokEst = true
		}
		inTokens += inTok
		outTokens += outTok

		var risks []string
		for _, r := range audit.AnalyzeCall(c) {
			risks = append(risks, fmt.Sprintf("[%s] %s", r.Level, r.Description))
		}
		creds := audit.CredentialAccesses(c)
		if len(risks) > 0 || len(creds) > 0 {
			secFindings += len(risks) + len(creds)
		}

		callSummaries = append(callSummaries, AttributedCallSummary{
			CallID:                c.ID,
			StepIndex:             idx + 1,
			Tool:                  c.Tool,
			Kind:                  c.Kind,
			UnderlyingTool:        c.UnderlyingTool,
			Status:                statusStr,
			ExitCode:              c.ExitCode,
			DurationMS:            dur.Milliseconds(),
			InputTokens:           inTok,
			OutputTokens:          outTok,
			TokensEstimated:       tokEst,
			InputPreview:          approval.RedactText(formatter.UnwrapPayload(c.Input), 300),
			OutputPreview:         approval.RedactText(c.Output, 300),
			AttributionRole:       role,
			AttributionConfidence: callConf,
			SecurityRisks:         risks,
			Timestamp:             c.Timestamp,
		})
	}

	if totalDurationMS == 0 && !windowStartTS.IsZero() && windowEndTS.After(windowStartTS) {
		totalDurationMS = windowEndTS.Sub(windowStartTS).Milliseconds()
	}

	// Match SkillVersion if applicable
	skillID := req.SkillID
	skillVerID := ""
	skillFP := ""
	verMatch := "none"
	if execType == ExecutionSkill {
		ver, matchType := matchSkillVersion(req.SkillVersionID, windowStartTS, versions)
		if ver != nil {
			skillVerID = ver.ID
			skillFP = ver.ContentFingerprint
			verMatch = matchType
			if skillID == "" {
				skillID = ver.SkillID
			}
			if detectedSkill == "" {
				detectedSkill = ver.SkillName
			}
		}
	}
	if skillID == "" && detectedSkill != "" && execType == ExecutionSkill {
		skillID = detectedSkill
	}

	promptRedacted := approval.RedactText(promptText, 600)
	promptHash := ""
	if promptText != "" {
		normPrompt := strings.ToLower(strings.Join(strings.Fields(promptText), " "))
		sum := sha256.Sum256([]byte(normPrompt))
		promptHash = hex.EncodeToString(sum[:])[:16]
	}

	return ExecutionAssociation{
		ID:                    generateExecID(),
		SessionID:             sessionID,
		ShortSessionID:        formatter.ShortSessionID(sessionID),
		SuiteID:               req.SuiteID,
		ScenarioID:            req.ScenarioID,
		SkillID:               skillID,
		SkillName:             detectedSkill,
		SkillVersionID:        skillVerID,
		SkillFingerprint:      skillFP,
		VersionMatchMethod:    verMatch,
		ExecutionType:         execType,
		Agent:                 agent,
		Model:                 resolveFallbackModel(agent, model),
		CWD:                   formatter.CollapseHome(cwd),
		FixtureTag:            req.FixtureTag,
		PromptText:            promptRedacted,
		PromptHash:            promptHash,
		TriggerCallID:         triggerCallID,
		AttributedCallIDs:     callIDs,
		AttributionMethod:     attrMethod,
		AttributionConfidence: attrConf,
		TotalCalls:            totalActions,
		FailedCalls:           failedActions,
		DurationMS:            totalDurationMS,
		InputTokens:           inTokens,
		OutputTokens:          outTokens,
		TokensAvailable:       tokensAvailable,
		SecurityFindingsCount: secFindings,
		Label:                 req.Label,
		Notes:                 req.Notes,
		Calls:                 callSummaries,
		CreatedAt:             now,
	}, nil
}

// FilterWindowCalls returns the ordered slice of event.ToolCalls matching exec.AttributedCallIDs.
func FilterWindowCalls(sessionCalls []event.ToolCall, exec ExecutionAssociation) []event.ToolCall {
	if len(exec.AttributedCallIDs) == 0 {
		return nil
	}
	allowed := make(map[string]bool, len(exec.AttributedCallIDs))
	for _, id := range exec.AttributedCallIDs {
		allowed[id] = true
	}
	var out []event.ToolCall
	for _, c := range sessionCalls {
		if allowed[c.ID] {
			out = append(out, c)
		}
	}
	sortCallsChronologically(out)
	return out
}

func computeSkillWindowBounds(scalls []event.ToolCall, triggerIdx int, targetSkill string) (int, int) {
	startIdx := triggerIdx
	// Walk backward to include the immediately preceding user_prompt (and any pre-skill reads in that same turn)
	for i := triggerIdx - 1; i >= 0; i-- {
		if scalls[i].Tool == "user_prompt" {
			startIdx = i
			break
		}
		if otherSkill, _, _ := ExtractSkillFromCall(scalls[i]); otherSkill != "" && !strings.EqualFold(otherSkill, targetSkill) {
			break
		}
	}

	endIdx := triggerIdx
	seenPostTriggerAction := false
	for i := triggerIdx + 1; i < len(scalls); i++ {
		c := scalls[i]
		// Stop if a DIFFERENT skill is invoked
		if otherSkill, _, _ := ExtractSkillFromCall(c); otherSkill != "" && !strings.EqualFold(otherSkill, targetSkill) {
			break
		}
		// Stop when a new user_prompt begins an unrelated subsequent turn (after current turn did work)
		if c.Tool == "user_prompt" && (seenPostTriggerAction || i > triggerIdx) {
			break
		}
		if c.Kind != "message" || c.Tool == "agent_chat" {
			seenPostTriggerAction = true
		}
		endIdx = i
	}
	return startIdx, endIdx
}

func computeBaselineWindowBounds(scalls []event.ToolCall, triggerCallID string) (int, int) {
	startIdx := 0
	if triggerCallID != "" {
		for i, c := range scalls {
			if c.ID == triggerCallID {
				startIdx = i
				break
			}
		}
	} else {
		for i, c := range scalls {
			if c.Tool == "user_prompt" {
				startIdx = i
				break
			}
		}
	}

	endIdx := len(scalls) - 1
	seenWork := false
	for i := startIdx + 1; i < len(scalls); i++ {
		if scalls[i].Tool == "user_prompt" && seenWork {
			endIdx = i - 1
			break
		}
		if scalls[i].Kind != "message" || scalls[i].Tool == "agent_chat" {
			seenWork = true
		}
	}
	return startIdx, endIdx
}

func matchSkillVersion(pinnedID string, execTS time.Time, versions []SkillVersion) (*SkillVersion, string) {
	if len(versions) == 0 {
		return nil, "none"
	}
	if pinnedID != "" {
		for i := range versions {
			if versions[i].ID == pinnedID || versions[i].ContentFingerprint == pinnedID {
				return &versions[i], "user_pinned"
			}
		}
	}
	// Versions are ordered newest first; pick newest revision discovered at or before execTS
	if !execTS.IsZero() {
		for i := range versions {
			if !versions[i].DiscoveredAt.IsZero() && !versions[i].DiscoveredAt.After(execTS.Add(2*time.Second)) {
				return &versions[i], "exact_timestamp"
			}
		}
	}
	return &versions[0], "latest_known"
}

func sortCallsChronologically(calls []event.ToolCall) {
	sort.SliceStable(calls, func(i, j int) bool {
		if calls[i].Timestamp.Equal(calls[j].Timestamp) {
			return calls[i].ID < calls[j].ID
		}
		return calls[i].Timestamp.Before(calls[j].Timestamp)
	})
}

func countNonMessageCalls(calls []event.ToolCall) int {
	n := 0
	for _, c := range calls {
		if c.Kind != "message" {
			n++
		}
	}
	return n
}

func promptMentionsSkill(prompt, skillName string) bool {
	if prompt == "" || skillName == "" {
		return false
	}
	lp := strings.ToLower(prompt)
	ls := strings.ToLower(skillName)
	return strings.Contains(lp, "/"+ls) ||
		strings.Contains(lp, "$"+ls) ||
		strings.Contains(lp, "skill "+ls) ||
		strings.Contains(lp, ls+" skill")
}

func resolveFallbackModel(agent, model string) string {
	if model != "" {
		return model
	}
	switch strings.ToLower(agent) {
	case "codex":
		return "gpt-4o"
	case "gemini":
		return "gemini-2.5-flash"
	case "claudecode", "claude-code":
		return "claude-3-5-sonnet"
	default:
		return "unknown"
	}
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func generateExecID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("exec_%d_%s", time.Now().UTC().UnixMilli(), hex.EncodeToString(b[:]))
}
