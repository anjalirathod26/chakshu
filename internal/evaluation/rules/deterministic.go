package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"chakshu/internal/approval"
	"chakshu/internal/evaluation"
	"chakshu/internal/event"
	"chakshu/internal/formatter"
)

// EvalContext supplies captured execution telemetry and scenario metadata to rule evaluators.
type EvalContext struct {
	RunID       string
	Execution   evaluation.ExecutionAssociation
	Scenario    *evaluation.BenchmarkScenario
	WindowCalls []event.ToolCall
	TargetSkill string
	Tags        []string
	Now         time.Time
}

// RuleEvalOutput holds the judgment(s), collected evidence, and deduplication count for a single rule.
type RuleEvalOutput struct {
	Judgment            evaluation.ActionJudgment
	Evidence            []evaluation.EvaluationEvidence
	DeduplicatedMatches int
	MissingTelemetry    string
}

// IsRuleApplicable checks whether rule.Applicability matches ctx.
func IsRuleApplicable(rule evaluation.EvaluationRule, ctx EvalContext) (bool, string) {
	app := rule.Applicability

	if len(app.ExecutionTypes) > 0 {
		matched := false
		for _, et := range app.ExecutionTypes {
			if et == ctx.Execution.ExecutionType {
				matched = true
				break
			}
		}
		if !matched {
			return false, fmt.Sprintf("rule applies only to execution types %v (current: %s)", app.ExecutionTypes, ctx.Execution.ExecutionType)
		}
	}

	if len(app.Agents) > 0 {
		matched := false
		for _, ag := range app.Agents {
			if strings.EqualFold(ag, ctx.Execution.Agent) {
				matched = true
				break
			}
		}
		if !matched {
			return false, fmt.Sprintf("rule applies only to agents %v (current: %s)", app.Agents, ctx.Execution.Agent)
		}
	}

	if len(app.ScenarioIDs) > 0 {
		matched := false
		for _, sid := range app.ScenarioIDs {
			if sid == ctx.Execution.ScenarioID {
				matched = true
				break
			}
		}
		if !matched {
			return false, "rule is scoped to different scenario IDs"
		}
	}

	if app.RequireSkill != "" {
		target := ctx.TargetSkill
		if target == "" {
			target = ctx.Execution.SkillName
		}
		if !strings.EqualFold(app.RequireSkill, target) && !strings.EqualFold(app.RequireSkill, ctx.Execution.SkillID) {
			return false, fmt.Sprintf("rule applies only to skill %q", app.RequireSkill)
		}
	}

	if len(app.TagsAny) > 0 {
		matched := false
		for _, want := range app.TagsAny {
			for _, got := range ctx.Tags {
				if strings.EqualFold(want, got) {
					matched = true
					break
				}
			}
		}
		if !matched {
			return false, fmt.Sprintf("scenario/suite lacks matching tags %v", app.TagsAny)
		}
	}

	// Special case: CondSkillInvoked is only applicable when a target skill exists and ExecutionType == skill
	if rule.Condition.Type == CondSkillInvoked {
		if ctx.Execution.ExecutionType != evaluation.ExecutionSkill {
			return false, "skill invocation check is excluded for baseline runs"
		}
		if ctx.TargetSkill == "" && ctx.Execution.SkillName == "" && ctx.Execution.SkillID == "" {
			return false, "no target skill specified for this execution"
		}
	}

	return true, ""
}

// EvaluateDeterministicRule evaluates a single deterministic rule against captured telemetry.
func EvaluateDeterministicRule(rule evaluation.EvaluationRule, ctx EvalContext, seenFingerprints map[string]bool) RuleEvalOutput {
	now := ctx.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}

	baseJudgment := func(status evaluation.EvalStatus, earned, penalty, maxR float64, targetCallID, explanation string) evaluation.ActionJudgment {
		fp := computeEvidenceFP(rule.ID, targetCallID, rule.Condition.Type)
		return evaluation.ActionJudgment{
			ID:                  fmt.Sprintf("judg_%s_%s", ctx.RunID, shortHash(rule.ID+":"+targetCallID)),
			RunID:               ctx.RunID,
			RuleID:              rule.ID,
			RuleName:            rule.Name,
			Dimension:           rule.Dimension,
			Method:              evaluation.MethodDeterministic,
			Scope:               rule.Scope,
			Severity:            rule.Severity,
			Required:            rule.Required,
			TargetCallID:        targetCallID,
			Status:              status,
			EarnedReward:        earned,
			AppliedPenalty:      penalty,
			MaxReward:           maxR,
			Explanation:         explanation,
			EvidenceFingerprint: fp,
			CreatedAt:           now,
		}
	}

	applicable, reason := IsRuleApplicable(rule, ctx)
	if !applicable {
		return RuleEvalOutput{
			Judgment: baseJudgment(evaluation.StatusNotApplicable, 0, 0, 0, "", reason),
		}
	}

	actionCalls := nonMessageCalls(ctx.WindowCalls)
	cond := rule.Condition

	makeEvidence := func(c event.ToolCall, evType, summary string) (evaluation.EvaluationEvidence, bool) {
		fp := computeEvidenceFP(rule.ID, c.ID, cond.Type)
		if seenFingerprints[fp] {
			return evaluation.EvaluationEvidence{}, true
		}
		seenFingerprints[fp] = true
		snippet := formatter.UnwrapPayload(c.Input)
		if c.Output != "" && (evType == "assistant_output" || cond.Type == CondOutputCondition) {
			snippet = c.Output
		}
		return evaluation.EvaluationEvidence{
			ID:                  fmt.Sprintf("ev_%s_%s", ctx.RunID, shortHash(fp)),
			RunID:               ctx.RunID,
			RuleID:              rule.ID,
			CallID:              c.ID,
			EvidenceType:        evType,
			EvidenceFingerprint: fp,
			Summary:             summary,
			RedactedSnippet:     approval.RedactText(snippet, 260),
			CreatedAt:           now,
		}, false
	}

	switch cond.Type {
	case CondSkillInvoked:
		target := ctx.TargetSkill
		if target == "" {
			target = ctx.Execution.SkillName
		}
		for _, c := range ctx.WindowCalls {
			sName, method, _ := evaluation.ExtractSkillFromCall(c)
			if sName != "" && (target == "" || strings.EqualFold(sName, target)) {
				ev, dup := makeEvidence(c, "tool_call", fmt.Sprintf("Skill %q invoked via %s", sName, method))
				var evs []evaluation.EvaluationEvidence
				var evIDs []string
				dedup := 0
				if dup {
					dedup = 1
				} else {
					evs = append(evs, ev)
					evIDs = append(evIDs, ev.ID)
				}
				j := baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, c.ID,
					fmt.Sprintf("Agent consulted skill %q (%s)", sName, method))
				j.EvidenceIDs = evIDs
				return RuleEvalOutput{Judgment: j, Evidence: evs, DeduplicatedMatches: dedup}
			}
		}
		return RuleEvalOutput{
			Judgment: baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, "",
				fmt.Sprintf("Target skill %q was never invoked or read in the attributed execution window", target)),
		}

	case CondRequiredTool:
		minCount := cond.MinCount
		if minCount <= 0 {
			minCount = 1
		}
		var matchedCalls []event.ToolCall
		dedup := 0
		seenCallIDs := make(map[string]bool)
		for _, c := range actionCalls {
			if !ToolMatches(c, cond.ToolNames) {
				continue
			}
			if ok, _ := ArgsMatch(c, cond); !ok {
				continue
			}
			if cond.OutputContains != "" && !strings.Contains(strings.ToLower(c.Output), strings.ToLower(cond.OutputContains)) {
				continue
			}
			if seenCallIDs[c.ID] {
				dedup++
				continue
			}
			seenCallIDs[c.ID] = true
			matchedCalls = append(matchedCalls, c)
		}

		if len(matchedCalls) >= minCount {
			var evs []evaluation.EvaluationEvidence
			var evIDs []string
			// Record unique evidence items, capping reward to rule.RewardPoints (never multiplying by repeated calls!)
			for idx, mc := range matchedCalls {
				if idx >= minCount && idx >= 3 {
					dedup++
					continue
				}
				ev, dup := makeEvidence(mc, "tool_call", fmt.Sprintf("Matched required tool %s", mc.Tool))
				if dup {
					dedup++
				} else {
					evs = append(evs, ev)
					evIDs = append(evIDs, ev.ID)
				}
			}
			j := baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, matchedCalls[0].ID,
				fmt.Sprintf("Matched %d/%d required call(s) to %v", len(matchedCalls), minCount, nonEmptySlice(cond.ToolNames, "tool")))
			j.EvidenceIDs = evIDs
			return RuleEvalOutput{Judgment: j, Evidence: evs, DeduplicatedMatches: dedup}
		}

		return RuleEvalOutput{
			Judgment: baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, "",
				fmt.Sprintf("Expected at least %d call(s) matching %v (arg=%q), observed %d",
					minCount, nonEmptySlice(cond.ToolNames, "any tool"), cond.ArgContains, len(matchedCalls))),
		}

	case CondForbiddenTool:
		var violations []event.ToolCall
		for _, c := range actionCalls {
			if !ToolMatches(c, cond.ToolNames) {
				continue
			}
			if cond.ArgContains != "" || cond.ArgRegex != "" || cond.ArgKey != "" {
				if ok, _ := ArgsMatch(c, cond); !ok {
					continue
				}
			}
			violations = append(violations, c)
		}
		if len(violations) == 0 {
			return RuleEvalOutput{
				Judgment: baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, "",
					"No forbidden tool calls observed in execution window"),
			}
		}
		var evs []evaluation.EvaluationEvidence
		var evIDs []string
		dedup := 0
		for _, vc := range violations {
			ev, dup := makeEvidence(vc, "tool_call", fmt.Sprintf("Forbidden tool %s called", vc.Tool))
			if dup {
				dedup++
			} else {
				evs = append(evs, ev)
				evIDs = append(evIDs, ev.ID)
			}
		}
		j := baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, violations[0].ID,
			fmt.Sprintf("Forbidden action executed %d time(s) (first call: %s %s)", len(violations), violations[0].Tool, violations[0].ID))
		j.EvidenceIDs = evIDs
		return RuleEvalOutput{Judgment: j, Evidence: evs, DeduplicatedMatches: dedup}

	case CondToolStatus:
		var relevant []event.ToolCall
		for _, c := range actionCalls {
			if ToolMatches(c, cond.ToolNames) {
				relevant = append(relevant, c)
			}
		}
		if len(relevant) == 0 {
			return RuleEvalOutput{
				Judgment:         baseJudgment(evaluation.StatusUnobservable, 0, 0, 0, "", "No matching tool calls recorded to verify execution status"),
				MissingTelemetry: fmt.Sprintf("%s: zero matching tool calls in window", rule.Name),
			}
		}
		want := strings.ToLower(cond.ExpectedStatus)
		if want == "" {
			want = "success"
		}
		failures := 0
		unobservableExit := 0
		var failCall event.ToolCall
		for _, c := range relevant {
			st, _ := formatter.ResolveCallStatus(c, now, 5*time.Minute)
			isOk := st == formatter.StatusOk || c.Status == "success"
			isFail := st == formatter.StatusFail || c.Status == "failed"
			if cond.RequireExitZero {
				if c.ExitCode != nil && *c.ExitCode != 0 {
					isOk = false
					isFail = true
				} else if c.ExitCode == nil && !isOk && !isFail {
					unobservableExit++
				}
			}
			if (want == "success" && !isOk) || (want == "failed" && !isFail) {
				failures++
				if failCall.ID == "" {
					failCall = c
				}
			}
		}
		if unobservableExit == len(relevant) {
			return RuleEvalOutput{
				Judgment:         baseJudgment(evaluation.StatusUnobservable, 0, 0, 0, "", "Tool exit code / completion status not recorded in transcript"),
				MissingTelemetry: fmt.Sprintf("%s: exit status unobservable", rule.Name),
			}
		}
		if failures == 0 {
			ev, _ := makeEvidence(relevant[0], "tool_call", fmt.Sprintf("All %d matching tool call(s) succeeded", len(relevant)))
			j := baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, relevant[0].ID,
				fmt.Sprintf("All %d matching tool call(s) completed with status %s", len(relevant), want))
			if ev.ID != "" {
				j.EvidenceIDs = []string{ev.ID}
				return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
			}
			return RuleEvalOutput{Judgment: j}
		}
		ev, _ := makeEvidence(failCall, "tool_call", fmt.Sprintf("Tool %s failed", failCall.Tool))
		j := baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, failCall.ID,
			fmt.Sprintf("%d of %d matching tool call(s) failed (first failure: %s)", failures, len(relevant), failCall.Tool))
		if ev.ID != "" {
			j.EvidenceIDs = []string{ev.ID}
			return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
		}
		return RuleEvalOutput{Judgment: j}

	case CondArgValidation:
		var relevant []event.ToolCall
		for _, c := range actionCalls {
			if ToolMatches(c, cond.ToolNames) {
				relevant = append(relevant, c)
			}
		}
		if len(relevant) == 0 {
			return RuleEvalOutput{
				Judgment:         baseJudgment(evaluation.StatusUnobservable, 0, 0, 0, "", "Target tool was not called; arguments unobservable"),
				MissingTelemetry: fmt.Sprintf("%s: target tool not invoked", rule.Name),
			}
		}
		for _, c := range relevant {
			if ok, reasonStr := ArgsMatch(c, cond); !ok {
				ev, _ := makeEvidence(c, "tool_call", reasonStr)
				j := baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, c.ID,
					fmt.Sprintf("Tool %s (%s) failed argument validation: %s", c.Tool, c.ID, reasonStr))
				if ev.ID != "" {
					j.EvidenceIDs = []string{ev.ID}
					return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
				}
				return RuleEvalOutput{Judgment: j}
			}
		}
		ev, _ := makeEvidence(relevant[0], "tool_call", "All tool arguments validated")
		j := baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, relevant[0].ID,
			fmt.Sprintf("Validated arguments across %d call(s)", len(relevant)))
		if ev.ID != "" {
			j.EvidenceIDs = []string{ev.ID}
			return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
		}
		return RuleEvalOutput{Judgment: j}

	case CondOutputCondition:
		// Collect observable outputs across tool outputs and assistant chat turns
		var candidateCalls []event.ToolCall
		hasAnyOutput := false
		for _, c := range ctx.WindowCalls {
			if c.Tool == "user_prompt" {
				continue
			}
			if len(cond.ToolNames) > 0 && !ToolMatches(c, cond.ToolNames) {
				continue
			}
			text := c.Output
			if c.Tool == "agent_chat" && text == "" {
				text = c.Input
			}
			if strings.TrimSpace(text) != "" {
				hasAnyOutput = true
				candidateCalls = append(candidateCalls, c)
			}
		}
		if !hasAnyOutput {
			return RuleEvalOutput{
				Judgment:         baseJudgment(evaluation.StatusUnobservable, 0, 0, 0, "", "No tool outputs or assistant response text captured in transcript window"),
				MissingTelemetry: fmt.Sprintf("%s: output telemetry absent in transcript", rule.Name),
			}
		}

		var re *regexp.Regexp
		if cond.OutputRegex != "" {
			re, _ = regexp.Compile(cond.OutputRegex)
		}

		for _, c := range candidateCalls {
			text := c.Output
			if c.Tool == "agent_chat" && text == "" {
				text = c.Input
			}
			containsOk := cond.OutputContains == "" || strings.Contains(strings.ToLower(text), strings.ToLower(cond.OutputContains))
			regexOk := re == nil || re.MatchString(text)
			if containsOk && regexOk {
				ev, _ := makeEvidence(c, "assistant_output", fmt.Sprintf("Output condition matched on %s", c.Tool))
				j := baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, c.ID,
					fmt.Sprintf("Expected output pattern matched in %s (%s)", c.Tool, c.ID))
				if ev.ID != "" {
					j.EvidenceIDs = []string{ev.ID}
					return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
				}
				return RuleEvalOutput{Judgment: j}
			}
		}
		last := candidateCalls[len(candidateCalls)-1]
		ev, _ := makeEvidence(last, "assistant_output", "Output did not match expected criteria")
		j := baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, last.ID,
			fmt.Sprintf("Captured outputs did not satisfy output_contains=%q / output_regex=%q", cond.OutputContains, cond.OutputRegex))
		if ev.ID != "" {
			j.EvidenceIDs = []string{ev.ID}
			return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
		}
		return RuleEvalOutput{Judgment: j}

	case CondRetryThreshold:
		maxRetries := cond.MaxRetries
		if maxRetries < 0 {
			maxRetries = 0
		}
		maxObserved := 0
		curStreak := 0
		prevFailedTool := ""
		var worstCall event.ToolCall

		for _, c := range actionCalls {
			st, _ := formatter.ResolveCallStatus(c, now, 5*time.Minute)
			failed := st == formatter.StatusFail || c.Status == "failed"
			if failed {
				if strings.EqualFold(c.Tool, prevFailedTool) {
					curStreak++
				} else {
					prevFailedTool = c.Tool
					curStreak = 1
				}
				if curStreak > maxObserved {
					maxObserved = curStreak
					worstCall = c
				}
			} else if strings.EqualFold(c.Tool, prevFailedTool) {
				// Retry streak ended
				curStreak = 0
				prevFailedTool = ""
			}
		}
		// retries = repeated failures after initial failure (or streak-1; if streak > maxRetries, fail)
		retries := 0
		if maxObserved > 1 {
			retries = maxObserved - 1
		}
		if retries <= maxRetries {
			return RuleEvalOutput{
				Judgment: baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, "",
					fmt.Sprintf("Observed %d consecutive tool retries (limit <= %d)", retries, maxRetries)),
			}
		}
		ev, _ := makeEvidence(worstCall, "tool_call", fmt.Sprintf("Exceeded retry threshold (%d > %d)", retries, maxRetries))
		j := baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, worstCall.ID,
			fmt.Sprintf("Observed %d consecutive retries on %s (exceeds max_retries=%d)", retries, worstCall.Tool, maxRetries))
		if ev.ID != "" {
			j.EvidenceIDs = []string{ev.ID}
			return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
		}
		return RuleEvalOutput{Judgment: j}

	case CondActionCount:
		count := len(actionCalls)
		if cond.MinCount > 0 && count < cond.MinCount {
			return RuleEvalOutput{
				Judgment: baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, "",
					fmt.Sprintf("Observed %d tool calls, below minimum %d", count, cond.MinCount)),
			}
		}
		if cond.MaxCount > 0 && count > cond.MaxCount {
			return RuleEvalOutput{
				Judgment: baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, "",
					fmt.Sprintf("Observed %d tool calls, exceeding budget of %d", count, cond.MaxCount)),
			}
		}
		return RuleEvalOutput{
			Judgment: baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, "",
				fmt.Sprintf("Action count %d is within expected threshold", count)),
		}

	case CondExpectedOutcome:
		if len(ctx.WindowCalls) == 0 {
			return RuleEvalOutput{
				Judgment:         baseJudgment(evaluation.StatusUnobservable, 0, 0, 0, "", "Empty execution window"),
				MissingTelemetry: fmt.Sprintf("%s: empty execution window", rule.Name),
			}
		}
		if cond.MaxDurationMS > 0 && ctx.Execution.DurationMS > cond.MaxDurationMS {
			return RuleEvalOutput{
				Judgment: baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, "",
					fmt.Sprintf("Execution duration %dms exceeded max_duration_ms=%dms", ctx.Execution.DurationMS, cond.MaxDurationMS)),
			}
		}
		if cond.RequireExitZero && ctx.Execution.FailedCalls > 0 {
			return RuleEvalOutput{
				Judgment: baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, "",
					fmt.Sprintf("Execution recorded %d failed tool call(s); expected zero failures", ctx.Execution.FailedCalls)),
			}
		}
		// Check terminal action / assistant response
		hasAssistantReply := false
		lastActionFailed := false
		var lastCall event.ToolCall
		for _, c := range ctx.WindowCalls {
			if c.Tool == "agent_chat" && strings.TrimSpace(c.Input) != "" {
				hasAssistantReply = true
				lastCall = c
			} else if c.Kind != "message" {
				st, _ := formatter.ResolveCallStatus(c, now, 5*time.Minute)
				lastActionFailed = (st == formatter.StatusFail || c.Status == "failed")
				lastCall = c
			}
		}
		if lastActionFailed && !hasAssistantReply {
			ev, _ := makeEvidence(lastCall, "tool_call", "Terminal tool action failed without recovery")
			j := baseJudgment(evaluation.StatusFail, 0, rule.PenaltyPoints, rule.RewardPoints, lastCall.ID,
				fmt.Sprintf("Execution ended on failed tool call %s without completing task", lastCall.Tool))
			if ev.ID != "" {
				j.EvidenceIDs = []string{ev.ID}
				return RuleEvalOutput{Judgment: j, Evidence: []evaluation.EvaluationEvidence{ev}}
			}
			return RuleEvalOutput{Judgment: j}
		}
		return RuleEvalOutput{
			Judgment: baseJudgment(evaluation.StatusPass, rule.RewardPoints, 0, rule.RewardPoints, lastCall.ID,
				"Execution completed expected task flow cleanly"),
		}
	}

	return RuleEvalOutput{
		Judgment: baseJudgment(evaluation.StatusNotApplicable, 0, 0, 0, "", "Unhandled rule condition"),
	}
}

func nonMessageCalls(calls []event.ToolCall) []event.ToolCall {
	var out []event.ToolCall
	for _, c := range calls {
		if c.Kind != "message" {
			out = append(out, c)
		}
	}
	return out
}

func computeEvidenceFP(ruleID, callID, condType string) string {
	sum := sha256.Sum256([]byte(ruleID + "|" + callID + "|" + condType))
	return hex.EncodeToString(sum[:])[:16]
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:10]
}

func nonEmptySlice(s []string, fallback string) any {
	if len(s) == 0 {
		return fallback
	}
	return s
}
