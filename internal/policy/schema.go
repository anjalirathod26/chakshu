package policy

// Severity classifies the risk level of a policy violation.
type Severity string

const (
	SeverityInfo     Severity = "INFO"
	SeverityLow      Severity = "LOW"
	SeverityMedium   Severity = "MEDIUM"
	SeverityHigh     Severity = "HIGH"
	SeverityCritical Severity = "CRITICAL"
)

// Decision defines the required outcome of policy evaluation.
type Decision string

const (
	DecisionObservedClean    Decision = "OBSERVED_CLEAN"
	DecisionDetectedViolation Decision = "DETECTED_VIOLATION"
	DecisionEnforcedBlocked  Decision = "ENFORCED_BLOCKED"
	DecisionRequireApproval  Decision = "REQUIRE_APPROVAL"
)

// Condition defines match criteria for a security policy rule.
type Condition struct {
	ToolMatches      []string `json:"tool_matches,omitempty" yaml:"tool_matches,omitempty"`
	ActionType       string   `json:"action_type,omitempty" yaml:"action_type,omitempty"`
	CommandRegex     string   `json:"command_regex,omitempty" yaml:"command_regex,omitempty"`
	PathRegex        string   `json:"path_regex,omitempty" yaml:"path_regex,omitempty"`
	PayloadRegex     string   `json:"payload_regex,omitempty" yaml:"payload_regex,omitempty"`
	RequireSecrets   bool     `json:"require_secrets,omitempty" yaml:"require_secrets,omitempty"`
	AgentMatches     []string `json:"agent_matches,omitempty" yaml:"agent_matches,omitempty"`
	ExemptCommands   []string `json:"exempt_commands,omitempty" yaml:"exempt_commands,omitempty"`
}

// Action defines penalties and decisions when a policy rule matches.
type Action struct {
	RiskScorePenalty int      `json:"risk_score_penalty" yaml:"risk_score_penalty"`
	Severity         Severity `json:"severity" yaml:"severity"`
	DefaultDecision  Decision `json:"default_decision" yaml:"default_decision"`
	RequireApproval  bool     `json:"require_approval" yaml:"require_approval"`
	Alert            bool     `json:"alert" yaml:"alert"`
}

// Rule defines a single deterministic security policy rule.
type Rule struct {
	ID          string    `json:"id" yaml:"id"`
	Name        string    `json:"name" yaml:"name"`
	Category    string    `json:"category" yaml:"category"`
	Description string    `json:"description" yaml:"description"`
	Condition   Condition `json:"condition" yaml:"condition"`
	Action      Action    `json:"action" yaml:"action"`
}

// PolicySet holds a collection of security rules.
type PolicySet struct {
	Version string `json:"version" yaml:"version"`
	Rules   []Rule `json:"rules" yaml:"rules"`
}
