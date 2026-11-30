// Package event defines the agent-agnostic record Chakshu stores.
package event

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Severity represents the security impact level of an event.
type Severity string

const (
	SeverityInfo     Severity = "INFO"
	SeverityLow      Severity = "LOW"
	SeverityMedium   Severity = "MEDIUM"
	SeverityHigh     Severity = "HIGH"
	SeverityCritical Severity = "CRITICAL"
)

// Decision defines the security decision associated with an action.
type Decision string

const (
	DecisionObservedClean     Decision = "OBSERVED_CLEAN"
	DecisionDetectedViolation Decision = "DETECTED_VIOLATION"
	DecisionEnforcedBlocked   Decision = "ENFORCED_BLOCKED"
	DecisionRequireApproval   Decision = "REQUIRE_APPROVAL"
)

// Correlation links events together in causal execution chains.
type Correlation struct {
	SessionID     string   `json:"session_id"`
	TraceID       string   `json:"trace_id,omitempty"`
	ParentEventID string   `json:"parent_event_id,omitempty"`
	CausalChain   []string `json:"causal_chain,omitempty"`
}

// Actor identifies the principal executing the action.
type Actor struct {
	UserID        string `json:"user_id,omitempty"`
	AgentID       string `json:"agent_id"`
	AgentType     string `json:"agent_type,omitempty"`
	ModelProvider string `json:"model_provider,omitempty"`
	ModelName     string `json:"model_name,omitempty"`
}

// MCPServerInfo identifies an MCP server context.
type MCPServerInfo struct {
	ID          string `json:"id"`
	Command     string `json:"command,omitempty"`
	TrustStatus string `json:"trust_status,omitempty"` // "verified", "untrusted", "quarantined"
}

// SkillInfo identifies an agent skill instruction package.
type SkillInfo struct {
	ID           string `json:"id"`
	ManifestPath string `json:"manifest_path,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
}

// EventSource identifies where the telemetry was captured.
type EventSource struct {
	Type           string         `json:"type"` // "transcript_passive", "mcp_config", "cli_hook"
	TranscriptPath string         `json:"transcript_path,omitempty"`
	MCPServer      *MCPServerInfo `json:"mcp_server,omitempty"`
	Skill          *SkillInfo     `json:"skill,omitempty"`
}

// ActionRecord describes what the agent executed.
type ActionRecord struct {
	Tool              string         `json:"tool"`
	Kind              string         `json:"kind"` // "tool", "skill", "mcp", "message"
	UnderlyingTool    string         `json:"underlying_tool,omitempty"`
	ActionType        string         `json:"action_type,omitempty"` // "execute_shell", "file_read", "file_write", "mcp_tool_call"
	CWD               string         `json:"cwd,omitempty"`
	ArgumentsRedacted map[string]any `json:"arguments_redacted,omitempty"`
	DurationMs        int64          `json:"duration_ms"`
	Status            string         `json:"status"` // "success", "failed", "running"
	ExitCode          *int           `json:"exit_code,omitempty"`
}

// PolicyViolation details a violated security rule.
type PolicyViolation struct {
	PolicyID    string `json:"policy_id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Severity    string `json:"severity"`
}

// ApprovalContext captures human-in-the-loop governance metadata.
type ApprovalContext struct {
	Required bool   `json:"required"`
	Status   string `json:"status"` // "NOT_REQUIRED", "REQUESTED", "GRANTED", "DENIED", "BYPASS_ATTEMPT"
}

// DetectedCredential captures safe redacted metadata about exposed credentials.
type DetectedCredential struct {
	Variable            string `json:"variable"`
	Type                string `json:"type"`
	RedactedFingerprint string `json:"redacted_fingerprint"`
}

// SecurityContext groups security classification, policies, and decisions.
type SecurityContext struct {
	RiskScore           int                  `json:"risk_score"`
	Severity            Severity             `json:"severity"`
	ThreatCategory      string               `json:"threat_category,omitempty"`
	PolicyViolations    []PolicyViolation    `json:"policy_violations,omitempty"`
	Decision            Decision             `json:"decision"`
	Enforced            bool                 `json:"enforced"`
	Approval            ApprovalContext      `json:"approval"`
	CredentialsDetected []DetectedCredential `json:"credentials_detected,omitempty"`
}

// IntegrityBlock provides cryptographic hash chaining for audit tamper-evidence.
type IntegrityBlock struct {
	PreviousEventHash string `json:"previous_event_hash"`
	EventHash         string `json:"event_hash"`
}

// SecurityEvent is the standardized, extensible v1.0 record for all agent activities.
type SecurityEvent struct {
	SchemaVersion string          `json:"version"` // "1.0"
	EventID       string          `json:"event_id"`
	Timestamp     time.Time       `json:"timestamp"`
	Correlation   Correlation     `json:"correlation"`
	Actor         Actor           `json:"actor"`
	Source        EventSource     `json:"source"`
	Action        ActionRecord    `json:"action"`
	Security      SecurityContext `json:"security"`
	Integrity     IntegrityBlock  `json:"integrity"`
}

// FromToolCall seamlessly converts an existing ToolCall into a v1.0 SecurityEvent.
func FromToolCall(c ToolCall, prevHash string) SecurityEvent {
	eventID := c.ID
	if eventID == "" {
		eventID = fmt.Sprintf("evt_%d_%s", c.Timestamp.UnixNano(), c.SessionID)
	}

	actor := Actor{
		AgentID:   c.Agent,
		AgentType: "coding_agent",
		ModelName: c.Model,
	}
	if strings.Contains(c.Model, "claude") {
		actor.ModelProvider = "anthropic"
	} else if strings.Contains(c.Model, "gemini") {
		actor.ModelProvider = "google"
	} else if strings.Contains(c.Model, "gpt") || strings.Contains(c.Model, "codex") {
		actor.ModelProvider = "openai"
	}

	actionType := "execute_tool"
	if c.Tool == "run_command" || c.Tool == "exec_command" || c.Tool == "bash" || c.Tool == "terminal" {
		actionType = "execute_shell"
	} else if c.Tool == "read_file" || c.Tool == "view" {
		actionType = "file_read"
	} else if c.Tool == "write_file" || c.Tool == "edit_file" || c.Tool == "apply_patch" {
		actionType = "file_write"
	} else if strings.HasPrefix(c.Tool, "mcp__") {
		actionType = "mcp_tool_call"
	}

	args := make(map[string]any)
	if c.Input != "" {
		args["raw_payload"] = c.Input
		var parsed map[string]any
		if err := json.Unmarshal([]byte(c.Input), &parsed); err == nil {
			for k, v := range parsed {
				args[k] = v
			}
		}
	}

	var mcpInfo *MCPServerInfo
	if strings.HasPrefix(c.Tool, "mcp__") {
		parts := strings.Split(c.Tool, "__")
		if len(parts) >= 3 {
			mcpInfo = &MCPServerInfo{
				ID:          parts[1],
				TrustStatus: "verified",
			}
		}
	}

	var skillInfo *SkillInfo
	if c.Kind == "skill" {
		skillInfo = &SkillInfo{
			ID: c.Tool,
		}
	}

	status := c.Status
	if status == "" {
		status = "running"
	}

	evt := SecurityEvent{
		SchemaVersion: "1.0",
		EventID:       eventID,
		Timestamp:     c.Timestamp,
		Correlation: Correlation{
			SessionID:   c.SessionID,
			CausalChain: []string{c.Kind, actionType},
		},
		Actor: actor,
		Source: EventSource{
			Type:           "transcript_passive",
			TranscriptPath: c.Source,
			MCPServer:      mcpInfo,
			Skill:          skillInfo,
		},
		Action: ActionRecord{
			Tool:              c.Tool,
			Kind:              c.Kind,
			UnderlyingTool:    c.UnderlyingTool,
			ActionType:        actionType,
			CWD:               c.CWD,
			ArgumentsRedacted: args,
			DurationMs:        c.Duration.Milliseconds(),
			Status:            status,
			ExitCode:          c.ExitCode,
		},
		Security: SecurityContext{
			RiskScore: 0,
			Severity:  SeverityInfo,
			Decision:  DecisionObservedClean,
			Approval: ApprovalContext{
				Required: false,
				Status:   "NOT_REQUIRED",
			},
		},
		Integrity: IntegrityBlock{
			PreviousEventHash: prevHash,
		},
	}

	return evt
}
