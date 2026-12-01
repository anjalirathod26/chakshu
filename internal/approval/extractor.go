// Package approval implements passive Human Approval & Intervention Tracking
// across AI coding agents (Codex, Claude Code, Gemini CLI, and extensible adapters).
package approval

import (
	"strings"
	"sync"
	"time"

	"chakshu/internal/event"
)

// SignalKind distinguishes the lifecycle phase of an extracted transcript signal.
type SignalKind string

const (
	// SignalRequest represents an explicit or evidenced approval request.
	SignalRequest SignalKind = "REQUEST"
	// SignalDecision represents a human or policy decision on an approval request.
	SignalDecision SignalKind = "DECISION"
	// SignalExecution represents an observed tool execution start or completion
	// used solely to correlate execution outcomes with existing approval requests.
	SignalExecution SignalKind = "EXECUTION"
	// SignalToolContext caches tool call metadata (tool name, args, cwd, model)
	// without creating an approval event on its own.
	SignalToolContext SignalKind = "TOOL_CONTEXT"
	// SignalModeChange tracks session-level permission/approval policy changes.
	SignalModeChange SignalKind = "MODE_CHANGE"
	// SignalSessionEnd indicates a turn abort or session termination event.
	SignalSessionEnd SignalKind = "SESSION_END"
)

// ApprovalSignal is the normalized intermediate representation returned by
// agent-specific ApprovalExtractor implementations for each transcript line.
type ApprovalSignal struct {
	Kind            SignalKind
	AgentName       string
	SessionID       string
	ModelName       string
	RequestID       string
	ToolCallID      string
	RelatedEventID  string
	ToolName        string
	RequestedAction string
	RawArguments    string
	TargetResource  string
	PermissionMode  string
	ApprovalType    event.ApprovalType
	ActionCategory  event.ActionCategory
	RiskLevel       event.ApprovalRiskLevel
	ApprovalReason  string
	PolicyReference string
	LifecycleStatus event.ApprovalLifecycleStatus
	Decision        event.HumanDecision
	DecisionSource  event.DecisionSource
	ExecutionStatus event.ApprovalExecutionStatus
	Timestamp       time.Time
	EvidenceSource  string
	EvidenceType    event.EvidenceProvenance
	RawEvidence     string
	CWD             string
	SourcePath      string
	Metadata        map[string]any
	Note            string
}

// ExtractContext provides transcript-level fallback metadata (e.g. filename-derived
// session ID or source file path) to extractors.
type ExtractContext struct {
	SessionID  string
	SourcePath string
}

// ApprovalExtractor is the extensible agent adapter interface for passive
// approval extraction. Adding a new agent requires only implementing this
// interface and registering it with RegisterExtractor.
type ApprovalExtractor interface {
	AgentName() string
	ExtractLine(line []byte, ctx ExtractContext) []ApprovalSignal
}

var (
	registryMu sync.RWMutex
	registry   = map[string]ApprovalExtractor{}
)

func init() {
	RegisterExtractor(CodexExtractor{})
	RegisterExtractor(ClaudeCodeExtractor{})
	RegisterExtractor(GeminiExtractor{})
}

// RegisterExtractor registers an agent-specific approval extractor by agent name.
func RegisterExtractor(ext ApprovalExtractor) {
	if ext == nil || ext.AgentName() == "" {
		return
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[strings.ToLower(ext.AgentName())] = ext
}

// ForAgent returns the registered ApprovalExtractor for an agent name, if any.
func ForAgent(agentName string) ApprovalExtractor {
	registryMu.RLock()
	defer registryMu.RUnlock()
	norm := strings.ToLower(strings.TrimSpace(agentName))
	if ext, ok := registry[norm]; ok {
		return ext
	}
	if norm == "claudecode" {
		return registry["claude-code"]
	}
	return nil
}

// AllExtractors returns all registered agent approval extractors.
func AllExtractors() []ApprovalExtractor {
	registryMu.RLock()
	defer registryMu.RUnlock()
	out := make([]ApprovalExtractor, 0, len(registry))
	for _, ext := range registry {
		out = append(out, ext)
	}
	return out
}

// ExtractLine dispatches a single transcript line to the registered extractor
// for the given agent name.
func ExtractLine(agentName string, line []byte, ctx ExtractContext) []ApprovalSignal {
	ext := ForAgent(agentName)
	if ext == nil || len(line) == 0 {
		return nil
	}
	signals := ext.ExtractLine(line, ctx)
	for i := range signals {
		if signals[i].AgentName == "" {
			signals[i].AgentName = ext.AgentName()
		}
		if signals[i].SessionID == "" {
			signals[i].SessionID = ctx.SessionID
		}
		if signals[i].SourcePath == "" {
			signals[i].SourcePath = ctx.SourcePath
		}
	}
	return signals
}

// parseTimestamp parses common ISO-8601 / RFC3339 timestamps gracefully.
func parseTimestamp(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02 15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// normalizeDecisionText maps heterogeneous agent decision strings to normalized
// LifecycleStatus, HumanDecision, and DecisionSource.
func normalizeDecisionText(raw string) (event.ApprovalLifecycleStatus, event.HumanDecision, event.DecisionSource) {
	v := strings.ToLower(strings.TrimSpace(raw))
	switch v {
	case "approved", "allow", "allowed", "accept", "accepted", "proceed", "proceed_once", "yes", "grant", "granted", "approve":
		return event.ApprovalStatusApproved, event.HumanDecisionApproved, event.DecisionSourceUserExplicit
	case "approved_for_session", "approved_always", "allow_always", "always_allow", "proceed_always", "proceed_always_server", "proceed_always_tool", "always":
		return event.ApprovalStatusApproved, event.HumanDecisionApprovedAlways, event.DecisionSourceUserSessionPolicy
	case "denied", "deny", "reject", "rejected", "no", "decline", "declined", "disallowed":
		return event.ApprovalStatusRejected, event.HumanDecisionRejected, event.DecisionSourceUserExplicit
	case "cancel", "cancelled", "canceled", "abort", "aborted", "interrupted":
		return event.ApprovalStatusCancelled, event.HumanDecisionCancelled, event.DecisionSourceUserExplicit
	case "timeout", "timed_out", "timedout":
		return event.ApprovalStatusTimedOut, event.HumanDecisionTimedOut, event.DecisionSourceTimeout
	case "expired", "expire":
		return event.ApprovalStatusExpired, event.HumanDecisionExpired, event.DecisionSourceSessionAbort
	default:
		if strings.Contains(v, "always") && (strings.Contains(v, "allow") || strings.Contains(v, "approv") || strings.Contains(v, "proceed")) {
			return event.ApprovalStatusApproved, event.HumanDecisionApprovedAlways, event.DecisionSourceUserSessionPolicy
		}
		if strings.Contains(v, "approv") || strings.Contains(v, "allow") || strings.Contains(v, "proceed") {
			return event.ApprovalStatusApproved, event.HumanDecisionApproved, event.DecisionSourceUserExplicit
		}
		if strings.Contains(v, "reject") || strings.Contains(v, "deni") || strings.Contains(v, "deny") || strings.Contains(v, "refus") {
			return event.ApprovalStatusRejected, event.HumanDecisionRejected, event.DecisionSourceUserExplicit
		}
		if strings.Contains(v, "cancel") || strings.Contains(v, "abort") || strings.Contains(v, "interrupt") {
			return event.ApprovalStatusCancelled, event.HumanDecisionCancelled, event.DecisionSourceUserExplicit
		}
		if strings.Contains(v, "time") && strings.Contains(v, "out") {
			return event.ApprovalStatusTimedOut, event.HumanDecisionTimedOut, event.DecisionSourceTimeout
		}
		return event.ApprovalStatusUnknown, event.HumanDecisionUnknown, event.DecisionSourceUnavailable
	}
}
