package event

import "time"

// ApprovalType categorizes the specific kind of operation requiring human approval.
type ApprovalType string

const (
	ApprovalTypeCommandExecution     ApprovalType = "COMMAND_EXECUTION"
	ApprovalTypeFileOperation        ApprovalType = "FILE_OPERATION"
	ApprovalTypeGitOperation         ApprovalType = "GIT_OPERATION"
	ApprovalTypeMCPTool              ApprovalType = "MCP_TOOL"
	ApprovalTypeNetworkAccess        ApprovalType = "NETWORK_ACCESS"
	ApprovalTypeInfrastructure       ApprovalType = "INFRASTRUCTURE"
	ApprovalTypeDatabase             ApprovalType = "DATABASE"
	ApprovalTypePermissionEscalation ApprovalType = "PERMISSION_ESCALATION"
	ApprovalTypePlanApproval         ApprovalType = "PLAN_APPROVAL"
	ApprovalTypeSubagentDelegation   ApprovalType = "SUBAGENT_DELEGATION"
	ApprovalTypeToolConfirmation     ApprovalType = "TOOL_CONFIRMATION"
	ApprovalTypeUnknown              ApprovalType = "UNKNOWN"
)

// ActionCategory groups approval requests into high-level operational domains.
type ActionCategory string

const (
	ActionCategoryTerminalShell    ActionCategory = "TERMINAL_SHELL"
	ActionCategoryFilesystem       ActionCategory = "FILESYSTEM"
	ActionCategoryGit              ActionCategory = "GIT"
	ActionCategoryMCPTool          ActionCategory = "MCP_TOOL"
	ActionCategoryNetwork          ActionCategory = "NETWORK"
	ActionCategoryInfrastructureDB ActionCategory = "INFRASTRUCTURE_DB"
	ActionCategoryAgentPermissions ActionCategory = "AGENT_PERMISSIONS"
	ActionCategoryUnknown          ActionCategory = "UNKNOWN"
)

// ApprovalRiskLevel classifies inherent risk independently of the human decision.
type ApprovalRiskLevel string

const (
	ApprovalRiskInfo     ApprovalRiskLevel = "INFO"
	ApprovalRiskLow      ApprovalRiskLevel = "LOW"
	ApprovalRiskMedium   ApprovalRiskLevel = "MEDIUM"
	ApprovalRiskHigh     ApprovalRiskLevel = "HIGH"
	ApprovalRiskCritical ApprovalRiskLevel = "CRITICAL"
)

// ApprovalLifecycleStatus represents the normalized state of an approval request.
type ApprovalLifecycleStatus string

const (
	ApprovalStatusRequested ApprovalLifecycleStatus = "REQUESTED"
	ApprovalStatusApproved  ApprovalLifecycleStatus = "APPROVED"
	ApprovalStatusRejected  ApprovalLifecycleStatus = "REJECTED"
	ApprovalStatusCancelled ApprovalLifecycleStatus = "CANCELLED"
	ApprovalStatusTimedOut  ApprovalLifecycleStatus = "TIMED_OUT"
	ApprovalStatusExpired   ApprovalLifecycleStatus = "EXPIRED"
	ApprovalStatusUnknown   ApprovalLifecycleStatus = "UNKNOWN"
)

// HumanDecision captures the explicit or observed decision outcome.
type HumanDecision string

const (
	HumanDecisionApproved       HumanDecision = "APPROVED"
	HumanDecisionApprovedAlways HumanDecision = "APPROVED_ALWAYS"
	HumanDecisionRejected       HumanDecision = "REJECTED"
	HumanDecisionCancelled      HumanDecision = "CANCELLED"
	HumanDecisionTimedOut       HumanDecision = "TIMED_OUT"
	HumanDecisionExpired        HumanDecision = "EXPIRED"
	HumanDecisionPending        HumanDecision = "PENDING"
	HumanDecisionUnknown        HumanDecision = "UNKNOWN"
)

// DecisionSource records where the approval decision originated.
type DecisionSource string

const (
	DecisionSourceUserExplicit      DecisionSource = "USER_EXPLICIT"
	DecisionSourceUserSessionPolicy DecisionSource = "USER_SESSION_POLICY"
	DecisionSourceAgentPolicy       DecisionSource = "AGENT_POLICY"
	DecisionSourceTimeout           DecisionSource = "TIMEOUT"
	DecisionSourceSessionAbort      DecisionSource = "SESSION_ABORT"
	DecisionSourceInferred          DecisionSource = "INFERRED"
	DecisionSourceUnavailable       DecisionSource = "UNAVAILABLE"
)

// ApprovalExecutionStatus tracks what happened after the approval decision.
// An approved request is never assumed to have executed successfully without evidence.
type ApprovalExecutionStatus string

const (
	ExecutionStatusPending         ApprovalExecutionStatus = "PENDING"
	ExecutionStatusExecutedSuccess ApprovalExecutionStatus = "EXECUTED_SUCCESS"
	ExecutionStatusExecutedFailed  ApprovalExecutionStatus = "EXECUTED_FAILED"
	ExecutionStatusSkipped         ApprovalExecutionStatus = "SKIPPED"
	ExecutionStatusNotExecuted     ApprovalExecutionStatus = "NOT_EXECUTED"
	ExecutionStatusUnknown         ApprovalExecutionStatus = "UNKNOWN"
)

// EvidenceProvenance distinguishes directly observed approval records from inferred ones.
type EvidenceProvenance string

const (
	EvidenceConfirmed EvidenceProvenance = "CONFIRMED"
	EvidenceInferred  EvidenceProvenance = "INFERRED"
)

// LifecycleTransition records one state change in an approval's history.
type LifecycleTransition struct {
	FromStatus ApprovalLifecycleStatus `json:"from_status,omitempty"`
	ToStatus   ApprovalLifecycleStatus `json:"to_status"`
	Timestamp  time.Time               `json:"timestamp"`
	Source     string                  `json:"source,omitempty"`
	Note       string                  `json:"note,omitempty"`
}

// ApprovalEvent is the unified, agent-agnostic domain model for human approval
// and intervention interactions passively observed from agent transcripts.
type ApprovalEvent struct {
	ID                string                  `json:"id"`
	SessionID         string                  `json:"session_id"`
	AgentName         string                  `json:"agent_name"`
	ModelName         string                  `json:"model_name,omitempty"`
	ApprovalType      ApprovalType            `json:"approval_type"`
	ActionCategory    ActionCategory          `json:"action_category"`
	ToolName          string                  `json:"tool_name"`
	RequestedAction   string                  `json:"requested_action"`
	RedactedArguments string                  `json:"redacted_arguments,omitempty"`
	TargetResource    string                  `json:"target_resource,omitempty"`
	PermissionMode    string                  `json:"permission_mode,omitempty"`
	RiskLevel         ApprovalRiskLevel       `json:"risk_level"`
	RiskReasons       []string                `json:"risk_reasons,omitempty"`
	ApprovalReason    string                  `json:"approval_reason,omitempty"`
	PolicyReference   string                  `json:"policy_reference,omitempty"`
	LifecycleStatus   ApprovalLifecycleStatus `json:"lifecycle_status"`
	Decision          HumanDecision           `json:"decision"`
	DecisionSource    DecisionSource          `json:"decision_source"`
	RequestedAt       time.Time               `json:"requested_at"`
	DecidedAt         *time.Time              `json:"decided_at,omitempty"`
	ExecutedAt        *time.Time              `json:"executed_at,omitempty"`
	LatencyMS         int64                   `json:"latency_ms,omitempty"`
	ExecutionStatus   ApprovalExecutionStatus `json:"execution_status"`
	RelatedEventID    string                  `json:"related_event_id,omitempty"`
	RelatedToolCallID string                  `json:"related_tool_call_id,omitempty"`
	RequestID         string                  `json:"request_id,omitempty"`
	EvidenceSource    string                  `json:"evidence_source"`
	EvidenceType      EvidenceProvenance      `json:"evidence_type"`
	RawEvidence       string                  `json:"raw_evidence,omitempty"`
	CWD               string                  `json:"cwd,omitempty"`
	SourcePath        string                  `json:"source_path,omitempty"`
	Transitions       []LifecycleTransition   `json:"transitions,omitempty"`
	Metadata          map[string]any          `json:"metadata,omitempty"`
}

// RiskRank returns a numeric ordering for ApprovalRiskLevel (higher is riskier).
func (r ApprovalRiskLevel) RiskRank() int {
	switch r {
	case ApprovalRiskCritical:
		return 5
	case ApprovalRiskHigh:
		return 4
	case ApprovalRiskMedium:
		return 3
	case ApprovalRiskLow:
		return 2
	case ApprovalRiskInfo:
		return 1
	default:
		return 0
	}
}
