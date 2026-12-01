package approval

import (
	"encoding/json"
	"strings"

	"chakshu/internal/event"
	"chakshu/internal/formatter"
)

// ClaudeCodeExtractor parses human approval and permission events from Claude Code
// session JSONL transcripts (~/.claude/projects/<project>/<session>.jsonl).
type ClaudeCodeExtractor struct{}

func (ClaudeCodeExtractor) AgentName() string { return "claude-code" }

type ccApprovalLine struct {
	Type           string          `json:"type"`
	Subtype        string          `json:"subtype"`
	UUID           string          `json:"uuid"`
	SessionID      string          `json:"sessionId"`
	CWD            string          `json:"cwd"`
	Timestamp      string          `json:"timestamp"`
	PermissionMode string          `json:"permissionMode"`
	RequestID      string          `json:"request_id"`
	ToolUseID      string          `json:"tool_use_id"`
	ToolName       string          `json:"tool_name"`
	Decision       string          `json:"decision"`
	Behavior       string          `json:"behavior"`
	Reason         string          `json:"reason"`
	ToolUseResult  json.RawMessage `json:"toolUseResult"`
	Request        *ccControlReq   `json:"request"`
	Response       *ccControlResp  `json:"response"`
	Data           json.RawMessage `json:"data"`
	Message        struct {
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

type ccControlReq struct {
	Subtype        string          `json:"subtype"`
	RequestID      string          `json:"request_id"`
	ToolUseID      string          `json:"tool_use_id"`
	ToolName       string          `json:"tool_name"`
	Input          json.RawMessage `json:"input"`
	Reason         string          `json:"reason"`
	DecisionReason string          `json:"decision_reason"`
	BlockedPath    string          `json:"blocked_path"`
	PermissionMode string          `json:"permission_mode"`
}

type ccControlResp struct {
	Subtype   string `json:"subtype"`
	RequestID string `json:"request_id"`
	ToolUseID string `json:"tool_use_id"`
	Behavior  string `json:"behavior"`
	Decision  string `json:"decision"`
	Message   string `json:"message"`
	Reason    string `json:"reason"`
}

type ccContentBlock struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func (ClaudeCodeExtractor) ExtractLine(line []byte, ctx ExtractContext) []ApprovalSignal {
	var l ccApprovalLine
	if err := json.Unmarshal(line, &l); err != nil {
		return nil
	}
	ts := parseTimestamp(l.Timestamp)
	sid := firstNonEmpty(l.SessionID, ctx.SessionID)
	rawEvidence := RedactText(string(line), 600)

	var signals []ApprovalSignal

	// Track session permissionMode updates whenever present.
	if l.PermissionMode != "" {
		signals = append(signals, ApprovalSignal{
			Kind:           SignalModeChange,
			AgentName:      "claude-code",
			SessionID:      sid,
			ModelName:      l.Message.Model,
			PermissionMode: l.PermissionMode,
			CWD:            l.CWD,
			Timestamp:      ts,
			EvidenceSource: "claude-code.permissionMode",
			EvidenceType:   event.EvidenceConfirmed,
		})
	}

	switch l.Type {
	case "control_request", "permission_request":
		req := l.Request
		reqID := l.RequestID
		toolUseID := l.ToolUseID
		toolName := l.ToolName
		reason := l.Reason
		permMode := l.PermissionMode
		var rawInput string
		var target string
		if req != nil {
			if req.Subtype != "" && req.Subtype != "can_use_tool" && req.Subtype != "permission_request" {
				return signals
			}
			reqID = firstNonEmpty(req.RequestID, reqID)
			toolUseID = firstNonEmpty(req.ToolUseID, toolUseID)
			toolName = firstNonEmpty(req.ToolName, toolName)
			reason = firstNonEmpty(req.Reason, req.DecisionReason, reason)
			permMode = firstNonEmpty(req.PermissionMode, permMode)
			rawInput = string(req.Input)
			target = req.BlockedPath
		}
		if reqID == "" {
			reqID = firstNonEmpty(toolUseID, l.UUID)
		}
		action := formatter.UnwrapPayload(rawInput)
		if action == "" {
			action = toolName
		}
		signals = append(signals, ApprovalSignal{
			Kind:            SignalRequest,
			AgentName:       "claude-code",
			SessionID:       sid,
			ModelName:       l.Message.Model,
			RequestID:       reqID,
			ToolCallID:      toolUseID,
			ToolName:        toolName,
			RequestedAction: action,
			RawArguments:    rawInput,
			TargetResource:  target,
			PermissionMode:  permMode,
			ApprovalReason:  firstNonEmpty(reason, "Claude Code requested tool permission"),
			LifecycleStatus: event.ApprovalStatusRequested,
			Decision:        event.HumanDecisionPending,
			DecisionSource:  event.DecisionSourceUnavailable,
			ExecutionStatus: event.ExecutionStatusPending,
			Timestamp:       ts,
			EvidenceSource:  "claude-code." + l.Type,
			EvidenceType:    event.EvidenceConfirmed,
			RawEvidence:     rawEvidence,
			CWD:             l.CWD,
		})
		return signals

	case "control_response", "permission_response":
		resp := l.Response
		reqID := l.RequestID
		toolUseID := l.ToolUseID
		decText := firstNonEmpty(l.Decision, l.Behavior)
		note := l.Reason
		if resp != nil {
			reqID = firstNonEmpty(resp.RequestID, reqID)
			toolUseID = firstNonEmpty(resp.ToolUseID, toolUseID)
			decText = firstNonEmpty(resp.Decision, resp.Behavior, decText)
			note = firstNonEmpty(resp.Message, resp.Reason, note)
		}
		status, decision, src := normalizeDecisionText(decText)
		signals = append(signals, ApprovalSignal{
			Kind:            SignalDecision,
			AgentName:       "claude-code",
			SessionID:       sid,
			RequestID:       reqID,
			ToolCallID:      toolUseID,
			ToolName:        l.ToolName,
			LifecycleStatus: status,
			Decision:        decision,
			DecisionSource:  src,
			Timestamp:       ts,
			EvidenceSource:  "claude-code." + l.Type,
			EvidenceType:    event.EvidenceConfirmed,
			RawEvidence:     rawEvidence,
			Note:            note,
		})
		return signals

	case "system":
		if strings.Contains(strings.ToLower(l.Subtype), "permission") {
			if l.Decision != "" || l.Behavior != "" {
				status, decision, src := normalizeDecisionText(firstNonEmpty(l.Decision, l.Behavior))
				signals = append(signals, ApprovalSignal{
					Kind:            SignalDecision,
					AgentName:       "claude-code",
					SessionID:       sid,
					RequestID:       firstNonEmpty(l.RequestID, l.ToolUseID, l.UUID),
					ToolCallID:      l.ToolUseID,
					ToolName:        l.ToolName,
					PermissionMode:  l.PermissionMode,
					LifecycleStatus: status,
					Decision:        decision,
					DecisionSource:  src,
					Timestamp:       ts,
					EvidenceSource:  "claude-code.system." + l.Subtype,
					EvidenceType:    event.EvidenceConfirmed,
					RawEvidence:     rawEvidence,
					Note:            l.Reason,
				})
			} else if l.ToolName != "" || l.ToolUseID != "" {
				signals = append(signals, ApprovalSignal{
					Kind:            SignalRequest,
					AgentName:       "claude-code",
					SessionID:       sid,
					RequestID:       firstNonEmpty(l.RequestID, l.ToolUseID, l.UUID),
					ToolCallID:      l.ToolUseID,
					ToolName:        l.ToolName,
					RequestedAction: firstNonEmpty(l.Reason, l.ToolName),
					PermissionMode:  l.PermissionMode,
					ApprovalReason:  firstNonEmpty(l.Reason, "System permission prompt"),
					LifecycleStatus: event.ApprovalStatusRequested,
					Decision:        event.HumanDecisionPending,
					DecisionSource:  event.DecisionSourceUnavailable,
					ExecutionStatus: event.ExecutionStatusPending,
					Timestamp:       ts,
					EvidenceSource:  "claude-code.system." + l.Subtype,
					EvidenceType:    event.EvidenceConfirmed,
					RawEvidence:     rawEvidence,
					CWD:             l.CWD,
				})
			}
		}
		return signals

	case "assistant":
		var blocks []ccContentBlock
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			return signals
		}
		for _, b := range blocks {
			if b.Type != "tool_use" || b.ID == "" {
				continue
			}
			rawArgs := string(b.Input)
			action := extractClaudeAction(b.Name, b.Input)
			target := extractTargetPathFromJSON(b.Input)

			// Cache tool context for correlation with subsequent permission responses/rejections.
			signals = append(signals, ApprovalSignal{
				Kind:            SignalToolContext,
				AgentName:       "claude-code",
				SessionID:       sid,
				ModelName:       l.Message.Model,
				ToolCallID:      b.ID,
				ToolName:        b.Name,
				RequestedAction: action,
				RawArguments:    rawArgs,
				TargetResource:  target,
				PermissionMode:  l.PermissionMode,
				Timestamp:       ts,
				CWD:             l.CWD,
			})

			// ExitPlanMode and AskUserQuestion are explicit human-approval/intervention tools in Claude Code.
			if b.Name == "ExitPlanMode" || b.Name == "exit_plan_mode" {
				signals = append(signals, ApprovalSignal{
					Kind:            SignalRequest,
					AgentName:       "claude-code",
					SessionID:       sid,
					ModelName:       l.Message.Model,
					RequestID:       b.ID,
					ToolCallID:      b.ID,
					ToolName:        b.Name,
					RequestedAction: firstNonEmpty(action, "Approve execution plan"),
					RawArguments:    rawArgs,
					PermissionMode:  firstNonEmpty(l.PermissionMode, "plan"),
					ApprovalType:    event.ApprovalTypePlanApproval,
					ActionCategory:  event.ActionCategoryAgentPermissions,
					ApprovalReason:  "Agent requested human approval to exit plan mode and execute",
					LifecycleStatus: event.ApprovalStatusRequested,
					Decision:        event.HumanDecisionPending,
					DecisionSource:  event.DecisionSourceUnavailable,
					ExecutionStatus: event.ExecutionStatusPending,
					Timestamp:       ts,
					EvidenceSource:  "claude-code.tool_use." + b.Name,
					EvidenceType:    event.EvidenceConfirmed,
					RawEvidence:     rawEvidence,
					CWD:             l.CWD,
				})
			}
		}
		return signals

	case "user":
		var blocks []ccContentBlock
		if json.Unmarshal(l.Message.Content, &blocks) != nil {
			return signals
		}
		toolUseResultText := extractRawText(l.ToolUseResult)
		for _, b := range blocks {
			if b.Type != "tool_result" || b.ToolUseID == "" {
				continue
			}
			contentText := extractRawText(b.Content)
			combinedLower := strings.ToLower(contentText + " " + toolUseResultText)

			// Explicit rejection, cancellation, or approval timeout in Claude Code tool_result.
			if status, decision, src, matched := detectRejectionInOutput(combinedLower); matched {
				signals = append(signals, ApprovalSignal{
					Kind:            SignalDecision,
					AgentName:       "claude-code",
					SessionID:       sid,
					ToolCallID:      b.ToolUseID,
					PermissionMode:  l.PermissionMode,
					LifecycleStatus: status,
					Decision:        decision,
					DecisionSource:  src,
					ExecutionStatus: event.ExecutionStatusSkipped,
					Timestamp:       ts,
					EvidenceSource:  "claude-code.user.tool_result",
					EvidenceType:    event.EvidenceConfirmed,
					RawEvidence:     rawEvidence,
					CWD:             l.CWD,
					Note:            RedactText(strings.TrimSpace(contentText), 240),
				})
				continue
			}

			// Normal tool_result correlates execution outcome with any open/decided approval request.
			execStatus := event.ExecutionStatusExecutedSuccess
			if b.IsError {
				execStatus = event.ExecutionStatusExecutedFailed
			}
			signals = append(signals, ApprovalSignal{
				Kind:            SignalExecution,
				AgentName:       "claude-code",
				SessionID:       sid,
				ToolCallID:      b.ToolUseID,
				PermissionMode:  l.PermissionMode,
				ExecutionStatus: execStatus,
				Timestamp:       ts,
				EvidenceSource:  "claude-code.user.tool_result",
				EvidenceType:    event.EvidenceConfirmed,
				RawEvidence:     rawEvidence,
				CWD:             l.CWD,
			})
		}
		return signals
	}
	return signals
}

func extractClaudeAction(toolName string, raw json.RawMessage) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for _, k := range []string{"command", "cmd", "file_path", "path", "url", "plan", "description", "prompt"} {
			if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	unwrapped := formatter.UnwrapPayload(string(raw))
	if unwrapped != "" {
		return unwrapped
	}
	return toolName
}

func extractTargetPathFromJSON(raw json.RawMessage) string {
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return ""
	}
	for _, k := range []string{"file_path", "filePath", "path", "Path", "target_file", "TargetFile", "url", "Url"} {
		if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func extractRawText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var arr []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		parts := make([]string, 0, len(arr))
		for _, item := range arr {
			if item.Text != "" {
				parts = append(parts, item.Text)
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n")
		}
	}
	return string(raw)
}
