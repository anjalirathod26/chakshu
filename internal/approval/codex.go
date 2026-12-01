package approval

import (
	"encoding/json"
	"strings"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/formatter"
)

// CodexExtractor parses human approval and permission events from OpenAI Codex
// rollout JSONL transcripts (~/.codex/sessions/rollout-*.jsonl).
type CodexExtractor struct{}

func (CodexExtractor) AgentName() string { return "codex" }

type codexEnvelope struct {
	Type      string          `json:"type"`
	Timestamp string          `json:"timestamp"`
	SessionID string          `json:"session_id"`
	Model     string          `json:"model"`
	Payload   json.RawMessage `json:"payload"`
}

type codexPayload struct {
	Type           string          `json:"type"`
	ID             string          `json:"id"`
	RequestID      string          `json:"request_id"`
	CallID         string          `json:"call_id"`
	Name           string          `json:"name"`
	Tool           string          `json:"tool"`
	ToolName       string          `json:"tool_name"`
	Model          string          `json:"model"`
	CWD            string          `json:"cwd"`
	GrantRoot      string          `json:"grant_root"`
	Reason         string          `json:"reason"`
	Justification  string          `json:"justification"`
	Decision       string          `json:"decision"`
	Outcome        string          `json:"outcome"`
	Approved       *bool           `json:"approved"`
	ApprovalPolicy string          `json:"approval_policy"`
	SandboxPolicy  json.RawMessage `json:"sandbox_policy"`
	Command        json.RawMessage `json:"command"`
	Input          json.RawMessage `json:"input"`
	Arguments      json.RawMessage `json:"arguments"`
	Changes        json.RawMessage `json:"changes"`
	Output         string          `json:"output"`
	ExitCode       *int            `json:"exit_code"`
	IsError        bool            `json:"is_error"`
	PolicyRef      string          `json:"policy_reference"`
	ServerName     string          `json:"server_name"`
	Risk           json.RawMessage `json:"risk"`
}

func (CodexExtractor) ExtractLine(line []byte, ctx ExtractContext) []ApprovalSignal {
	var env codexEnvelope
	if err := json.Unmarshal(line, &env); err != nil {
		return nil
	}
	ts := parseTimestamp(env.Timestamp)
	var p codexPayload
	if len(env.Payload) > 0 {
		if err := json.Unmarshal(env.Payload, &p); err != nil {
			return nil
		}
	}

	model := env.Model
	if model == "" {
		model = p.Model
	}
	sid := env.SessionID
	if sid == "" {
		sid = ctx.SessionID
	}
	rawEvidence := RedactText(string(line), 600)

	switch env.Type {
	case "session_meta", "turn_context":
		mode := strings.TrimSpace(p.ApprovalPolicy)
		sandbox := extractCodexSandboxMode(p.SandboxPolicy)
		if mode == "" && sandbox == "" {
			return nil
		}
		combinedMode := mode
		if sandbox != "" {
			if combinedMode != "" {
				combinedMode += " / " + sandbox
			} else {
				combinedMode = sandbox
			}
		}
		return []ApprovalSignal{{
			Kind:           SignalModeChange,
			AgentName:      "codex",
			SessionID:      sid,
			ModelName:      model,
			PermissionMode: combinedMode,
			CWD:            p.CWD,
			Timestamp:      ts,
			EvidenceSource: "codex." + env.Type,
			EvidenceType:   event.EvidenceConfirmed,
			RawEvidence:    rawEvidence,
		}}

	case "event_msg":
		return extractCodexEventMsg(p, sid, model, ts, rawEvidence)

	case "response_item":
		return extractCodexResponseItem(p, sid, model, ts, rawEvidence)
	}
	return nil
}

func extractCodexEventMsg(p codexPayload, sid, model string, ts time.Time, rawEvidence string) []ApprovalSignal {
	callID := firstNonEmpty(p.CallID, p.ID)
	reqID := firstNonEmpty(p.RequestID, p.CallID, p.ID)

	switch p.Type {
	case "exec_approval_request":
		cmdStr := extractCodexCommand(p.Command)
		if cmdStr == "" {
			cmdStr = formatter.UnwrapPayload(string(p.Input))
		}
		reason := firstNonEmpty(p.Reason, p.Justification, "Codex requested command execution approval")
		return []ApprovalSignal{{
			Kind:            SignalRequest,
			AgentName:       "codex",
			SessionID:       sid,
			ModelName:       model,
			RequestID:       reqID,
			ToolCallID:      callID,
			ToolName:        firstNonEmpty(p.ToolName, p.Tool, p.Name, "exec_command"),
			RequestedAction: cmdStr,
			RawArguments:    string(p.Command),
			ApprovalType:    event.ApprovalTypeCommandExecution,
			ActionCategory:  event.ActionCategoryTerminalShell,
			ApprovalReason:  reason,
			PolicyReference: p.PolicyRef,
			LifecycleStatus: event.ApprovalStatusRequested,
			Decision:        event.HumanDecisionPending,
			DecisionSource:  event.DecisionSourceUnavailable,
			ExecutionStatus: event.ExecutionStatusPending,
			Timestamp:       ts,
			EvidenceSource:  "codex.event_msg.exec_approval_request",
			EvidenceType:    event.EvidenceConfirmed,
			RawEvidence:     rawEvidence,
			CWD:             p.CWD,
		}}

	case "apply_patch_approval_request":
		target := extractCodexPatchTargets(p.Changes)
		if target == "" {
			target = p.GrantRoot
		}
		action := "apply_patch"
		if target != "" {
			action = "apply_patch: " + target
		}
		reason := firstNonEmpty(p.Reason, p.Justification, "Codex requested file patch approval")
		return []ApprovalSignal{{
			Kind:            SignalRequest,
			AgentName:       "codex",
			SessionID:       sid,
			ModelName:       model,
			RequestID:       reqID,
			ToolCallID:      callID,
			ToolName:        "apply_patch",
			RequestedAction: action,
			RawArguments:    string(p.Changes),
			TargetResource:  target,
			ApprovalType:    event.ApprovalTypeFileOperation,
			ActionCategory:  event.ActionCategoryFilesystem,
			ApprovalReason:  reason,
			PolicyReference: p.PolicyRef,
			LifecycleStatus: event.ApprovalStatusRequested,
			Decision:        event.HumanDecisionPending,
			DecisionSource:  event.DecisionSourceUnavailable,
			ExecutionStatus: event.ExecutionStatusPending,
			Timestamp:       ts,
			EvidenceSource:  "codex.event_msg.apply_patch_approval_request",
			EvidenceType:    event.EvidenceConfirmed,
			RawEvidence:     rawEvidence,
			CWD:             firstNonEmpty(p.CWD, p.GrantRoot),
		}}

	case "mcp_tool_call_approval_request", "tool_approval_request", "permission_request":
		toolName := firstNonEmpty(p.ToolName, p.Tool, p.Name)
		if p.ServerName != "" && toolName != "" && !strings.HasPrefix(toolName, "mcp__") {
			toolName = "mcp__" + p.ServerName + "__" + toolName
		}
		argsRaw := firstNonEmpty(string(p.Arguments), string(p.Input))
		action := toolName
		if argsRaw != "" && argsRaw != "null" {
			action = toolName + " " + RedactText(argsRaw, 180)
		}
		return []ApprovalSignal{{
			Kind:            SignalRequest,
			AgentName:       "codex",
			SessionID:       sid,
			ModelName:       model,
			RequestID:       reqID,
			ToolCallID:      callID,
			ToolName:        toolName,
			RequestedAction: strings.TrimSpace(action),
			RawArguments:    argsRaw,
			ApprovalType:    event.ApprovalTypeMCPTool,
			ActionCategory:  event.ActionCategoryMCPTool,
			ApprovalReason:  firstNonEmpty(p.Reason, p.Justification, "Codex requested tool approval"),
			PolicyReference: p.PolicyRef,
			LifecycleStatus: event.ApprovalStatusRequested,
			Decision:        event.HumanDecisionPending,
			DecisionSource:  event.DecisionSourceUnavailable,
			ExecutionStatus: event.ExecutionStatusPending,
			Timestamp:       ts,
			EvidenceSource:  "codex.event_msg." + p.Type,
			EvidenceType:    event.EvidenceConfirmed,
			RawEvidence:     rawEvidence,
			CWD:             p.CWD,
		}}

	case "exec_approval_decision", "apply_patch_approval_decision", "patch_approval_decision",
		"approval_decision", "review_decision", "permission_response":
		decText := firstNonEmpty(p.Decision, p.Outcome)
		if decText == "" && p.Approved != nil {
			if *p.Approved {
				decText = "approved"
			} else {
				decText = "denied"
			}
		}
		status, decision, src := normalizeDecisionText(decText)
		return []ApprovalSignal{{
			Kind:            SignalDecision,
			AgentName:       "codex",
			SessionID:       sid,
			ModelName:       model,
			RequestID:       reqID,
			ToolCallID:      callID,
			ToolName:        firstNonEmpty(p.ToolName, p.Tool, p.Name),
			LifecycleStatus: status,
			Decision:        decision,
			DecisionSource:  src,
			Timestamp:       ts,
			EvidenceSource:  "codex.event_msg." + p.Type,
			EvidenceType:    event.EvidenceConfirmed,
			RawEvidence:     rawEvidence,
			Note:            firstNonEmpty(p.Reason, decText),
		}}

	case "turn_aborted", "session_terminated", "task_aborted":
		return []ApprovalSignal{{
			Kind:           SignalSessionEnd,
			AgentName:      "codex",
			SessionID:      sid,
			Timestamp:      ts,
			EvidenceSource: "codex.event_msg." + p.Type,
			EvidenceType:   event.EvidenceConfirmed,
			RawEvidence:    rawEvidence,
			Note:           firstNonEmpty(p.Reason, p.Type),
		}}
	}
	return nil
}

func extractCodexResponseItem(p codexPayload, sid, model string, ts time.Time, rawEvidence string) []ApprovalSignal {
	callID := firstNonEmpty(p.CallID, p.ID)
	if callID == "" {
		return nil
	}

	switch p.Type {
	case "custom_tool_call", "function_call":
		rawArgs := firstNonEmpty(string(p.Arguments), string(p.Input))
		unwrapped := formatter.UnwrapPayload(rawArgs)
		var signals []ApprovalSignal

		// Always emit tool context so later decisions/rejections can hydrate full action details.
		signals = append(signals, ApprovalSignal{
			Kind:            SignalToolContext,
			AgentName:       "codex",
			SessionID:       sid,
			ModelName:       model,
			ToolCallID:      callID,
			ToolName:        p.Name,
			RequestedAction: unwrapped,
			RawArguments:    rawArgs,
			Timestamp:       ts,
			CWD:             p.CWD,
		})

		// Detect explicit escalated permission requests embedded in Codex function/tool call args.
		escalated, justification, permMode := detectCodexEscalation(rawArgs)
		if escalated {
			signals = append(signals, ApprovalSignal{
				Kind:            SignalRequest,
				AgentName:       "codex",
				SessionID:       sid,
				ModelName:       model,
				RequestID:       "esc-" + callID,
				ToolCallID:      callID,
				ToolName:        p.Name,
				RequestedAction: unwrapped,
				RawArguments:    rawArgs,
				PermissionMode:  permMode,
				ApprovalReason:  firstNonEmpty(justification, "Escalated sandbox permissions requested"),
				LifecycleStatus: event.ApprovalStatusRequested,
				Decision:        event.HumanDecisionPending,
				DecisionSource:  event.DecisionSourceUnavailable,
				ExecutionStatus: event.ExecutionStatusPending,
				Timestamp:       ts,
				EvidenceSource:  "codex.response_item." + p.Type + ".escalated",
				EvidenceType:    event.EvidenceConfirmed,
				RawEvidence:     rawEvidence,
				CWD:             p.CWD,
			})
		}
		return signals

	case "custom_tool_call_output", "function_call_output":
		outLower := strings.ToLower(p.Output)
		// Check for explicit user rejection/cancellation/timeout in Codex tool output.
		if status, decision, src, matched := detectRejectionInOutput(outLower); matched {
			return []ApprovalSignal{{
				Kind:            SignalDecision,
				AgentName:       "codex",
				SessionID:       sid,
				ModelName:       model,
				ToolCallID:      callID,
				LifecycleStatus: status,
				Decision:        decision,
				DecisionSource:  src,
				ExecutionStatus: event.ExecutionStatusSkipped,
				Timestamp:       ts,
				EvidenceSource:  "codex.response_item." + p.Type,
				EvidenceType:    event.EvidenceConfirmed,
				RawEvidence:     rawEvidence,
				Note:            RedactText(strings.TrimSpace(p.Output), 240),
			}}
		}

		// Otherwise emit an execution outcome signal solely to correlate with any prior approval request.
		execStatus := event.ExecutionStatusExecutedSuccess
		if p.IsError || (p.ExitCode != nil && *p.ExitCode != 0) {
			execStatus = event.ExecutionStatusExecutedFailed
		}
		return []ApprovalSignal{{
			Kind:            SignalExecution,
			AgentName:       "codex",
			SessionID:       sid,
			ModelName:       model,
			ToolCallID:      callID,
			ExecutionStatus: execStatus,
			Timestamp:       ts,
			EvidenceSource:  "codex.response_item." + p.Type,
			EvidenceType:    event.EvidenceConfirmed,
			RawEvidence:     rawEvidence,
		}}
	}
	return nil
}

func extractCodexSandboxMode(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return s
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		for _, k := range []string{"mode", "type", "policy"} {
			if v, ok := obj[k].(string); ok && v != "" {
				return v
			}
		}
	}
	return ""
}

func extractCodexCommand(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var arr []string
	if json.Unmarshal(raw, &arr) == nil && len(arr) > 0 {
		return strings.Join(arr, " ")
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

func extractCodexPatchTargets(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil && len(obj) > 0 {
		paths := make([]string, 0, len(obj))
		for k := range obj {
			paths = append(paths, k)
		}
		if len(paths) > 3 {
			return strings.Join(paths[:3], ", ") + " (+more)"
		}
		return strings.Join(paths, ", ")
	}
	return ""
}

func detectCodexEscalation(rawArgs string) (bool, string, string) {
	trimmed := strings.TrimSpace(rawArgs)
	if trimmed == "" {
		return false, "", ""
	}
	// Handle double-encoded JSON strings (OpenAI function_call arguments).
	var inner string
	if strings.HasPrefix(trimmed, `"`) && json.Unmarshal([]byte(trimmed), &inner) == nil {
		trimmed = strings.TrimSpace(inner)
	}
	var obj map[string]any
	if json.Unmarshal([]byte(trimmed), &obj) == nil {
		justification, _ := obj["justification"].(string)
		if esc, ok := obj["with_escalated_permissions"].(bool); ok && esc {
			return true, justification, "require_escalated"
		}
		if sp, ok := obj["sandbox_permissions"].(string); ok && strings.EqualFold(sp, "require_escalated") {
			return true, justification, sp
		}
		if bypass, ok := obj["bypass_sandbox"].(bool); ok && bypass {
			return true, justification, "bypass_sandbox"
		}
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "require_escalated") || strings.Contains(lower, "with_escalated_permissions:true") || strings.Contains(lower, "with_escalated_permissions: true") {
		return true, "", "require_escalated"
	}
	return false, "", ""
}

func detectRejectionInOutput(lower string) (event.ApprovalLifecycleStatus, event.HumanDecision, event.DecisionSource, bool) {
	switch {
	case strings.Contains(lower, "rejected by user"),
		strings.Contains(lower, "user rejected"),
		strings.Contains(lower, "the user doesn't want to proceed"),
		strings.Contains(lower, "user denied"),
		strings.Contains(lower, "denied by user"),
		strings.Contains(lower, "permission denied by user"),
		strings.Contains(lower, "user declined"),
		strings.Contains(lower, "tool use rejected"):
		return event.ApprovalStatusRejected, event.HumanDecisionRejected, event.DecisionSourceUserExplicit, true

	case strings.Contains(lower, "aborted by user"),
		strings.Contains(lower, "cancelled by user"),
		strings.Contains(lower, "canceled by user"),
		strings.Contains(lower, "interrupted by user"),
		strings.Contains(lower, "tool use was cancelled"),
		strings.Contains(lower, "tool call cancelled"):
		return event.ApprovalStatusCancelled, event.HumanDecisionCancelled, event.DecisionSourceUserExplicit, true

	case strings.Contains(lower, "timed out waiting for approval"),
		strings.Contains(lower, "approval timed out"),
		strings.Contains(lower, "confirmation timed out"):
		return event.ApprovalStatusTimedOut, event.HumanDecisionTimedOut, event.DecisionSourceTimeout, true
	}
	return "", "", "", false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
