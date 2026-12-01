// Package evaluation implements Chakshu's local-first Skill Intelligence & Benchmarking domain.
package evaluation

import "time"

// ScoringVersion identifies the deterministic scoring algorithm used for an EvaluationRun.
const ScoringVersion = "chakshu-eval-v1.0"

// DefaultProfileID is the canonical ID for Chakshu's built-in evaluation profile.
const DefaultProfileID = "profile_default_v1"

// EvalStatus represents the outcome of evaluating a rule or run.
type EvalStatus string

const (
	StatusPass          EvalStatus = "PASS"
	StatusFail          EvalStatus = "FAIL"
	StatusPartial       EvalStatus = "PARTIAL"
	StatusNotApplicable EvalStatus = "NOT_APPLICABLE"
	StatusUnobservable  EvalStatus = "UNOBSERVABLE"
	StatusUnevaluated   EvalStatus = "UNEVALUATED"
)

// SecurityVerdict classifies security findings independently of quality scores.
type SecurityVerdict string

const (
	SecurityClean     SecurityVerdict = "CLEAN"
	SecurityWarning   SecurityVerdict = "WARNING"
	SecurityViolation SecurityVerdict = "VIOLATION"
)

// EvalMethod identifies how a rule or judgment is produced.
type EvalMethod string

const (
	MethodDeterministic EvalMethod = "deterministic"
	MethodHuman         EvalMethod = "human"
	MethodLLMJudge      EvalMethod = "llm_judge"
)

// RuleScope specifies whether a rule evaluates individual actions or the overall execution.
type RuleScope string

const (
	ScopeAction    RuleScope = "action"
	ScopeExecution RuleScope = "execution"
)

// RuleSeverity classifies the impact of a rule violation.
type RuleSeverity string

const (
	SeverityLow      RuleSeverity = "low"
	SeverityMedium   RuleSeverity = "medium"
	SeverityHigh     RuleSeverity = "high"
	SeverityCritical RuleSeverity = "critical"
)

// ExecutionType distinguishes skill-enabled runs from no-skill baseline runs.
type ExecutionType string

const (
	ExecutionSkill    ExecutionType = "skill"
	ExecutionBaseline ExecutionType = "baseline"
)

// AttributionMethod describes how an execution window was associated with a skill.
type AttributionMethod string

const (
	AttributionExplicitSkillCall AttributionMethod = "explicit_skill_call"
	AttributionManifestRead      AttributionMethod = "manifest_read"
	AttributionPromptMention     AttributionMethod = "prompt_mention"
	AttributionManualSelection   AttributionMethod = "manual_selection"
	AttributionBaselineWindow    AttributionMethod = "baseline_window"
)

// DefaultDimensionKey constants for standard evaluation dimensions.
const (
	DimTaskCompletion       = "task_completion"
	DimInstructionAdherence = "instruction_adherence"
	DimToolCorrectness      = "tool_correctness"
	DimOutputQuality        = "output_quality"
	DimExecutionEfficiency  = "execution_efficiency"
	DimSecurityCompliance   = "security_compliance"
)

// SkillVersion represents an immutable revision of a discovered SKILL.md package.
type SkillVersion struct {
	ID                 string            `json:"id"`
	SkillID            string            `json:"skill_id"`
	SkillName          string            `json:"skill_name"`
	RevisionNumber     int               `json:"revision_number"`
	VersionLabel       string            `json:"version_label"`
	DeclaredVersion    string            `json:"declared_version,omitempty"`
	ManifestPath       string            `json:"manifest_path"`
	ManifestHash       string            `json:"manifest_hash"`
	ContentFingerprint string            `json:"content_fingerprint"`
	Description        string            `json:"description,omitempty"`
	Author             string            `json:"author,omitempty"`
	Scope              string            `json:"scope,omitempty"`      // "workspace", "user", "builtin", "plugin"
	AgentHint          string            `json:"agent_hint,omitempty"` // "claude-code", "gemini", "codex", "universal"
	Tags               []string          `json:"tags,omitempty"`
	CompanionFiles     []string          `json:"companion_files,omitempty"`
	Instructions       string            `json:"instructions,omitempty"`
	LineCount          int               `json:"line_count"`
	ParentVersionID    string            `json:"parent_version_id,omitempty"`
	ChangeSummary      string            `json:"change_summary,omitempty"`
	TrustStatus        string            `json:"trust_status"`
	Findings           []string          `json:"findings,omitempty"`
	Metadata           map[string]string `json:"metadata,omitempty"`
	DiscoveredAt       time.Time         `json:"discovered_at"`
	LastSeenAt         time.Time         `json:"last_seen_at"`
}

// EvaluationDimension defines a scored quality or compliance axis within a profile.
type EvaluationDimension struct {
	ID           string  `json:"id"`
	ProfileID    string  `json:"profile_id"`
	Key          string  `json:"key"`
	Name         string  `json:"name"`
	Description  string  `json:"description,omitempty"`
	Weight       float64 `json:"weight"`
	IsSecurity   bool    `json:"is_security"`
	DisplayOrder int     `json:"display_order"`
}

// RuleApplicability restricts when a rule applies to an execution.
type RuleApplicability struct {
	ExecutionTypes []ExecutionType `json:"execution_types,omitempty" yaml:"execution_types,omitempty"` // empty = all; e.g. ["skill"]
	Agents         []string        `json:"agents,omitempty" yaml:"agents,omitempty"`
	ScenarioIDs    []string        `json:"scenario_ids,omitempty" yaml:"scenario_ids,omitempty"`
	TagsAny        []string        `json:"tags_any,omitempty" yaml:"tags_any,omitempty"`
	RequireSkill   string          `json:"require_skill,omitempty" yaml:"require_skill,omitempty"`
}

// RuleCondition defines safe, declarative criteria evaluated against captured telemetry.
type RuleCondition struct {
	Type            string   `json:"type" yaml:"type"` // required_tool, forbidden_tool, tool_status, arg_validation, output_condition, retry_threshold, action_count, expected_outcome
	ToolNames       []string `json:"tool_names,omitempty" yaml:"tool_names,omitempty"`
	ArgKey          string   `json:"arg_key,omitempty" yaml:"arg_key,omitempty"`
	ArgContains     string   `json:"arg_contains,omitempty" yaml:"arg_contains,omitempty"`
	ArgRegex        string   `json:"arg_regex,omitempty" yaml:"arg_regex,omitempty"`
	ForbiddenArg    string   `json:"forbidden_arg,omitempty" yaml:"forbidden_arg,omitempty"`
	OutputContains  string   `json:"output_contains,omitempty" yaml:"output_contains,omitempty"`
	OutputRegex     string   `json:"output_regex,omitempty" yaml:"output_regex,omitempty"`
	ExpectedStatus  string   `json:"expected_status,omitempty" yaml:"expected_status,omitempty"` // "success" | "failed"
	RequireExitZero bool     `json:"require_exit_zero,omitempty" yaml:"require_exit_zero,omitempty"`
	MinCount        int      `json:"min_count,omitempty" yaml:"min_count,omitempty"`
	MaxCount        int      `json:"max_count,omitempty" yaml:"max_count,omitempty"`
	MaxRetries      int      `json:"max_retries,omitempty" yaml:"max_retries,omitempty"`
	MaxDurationMS   int64    `json:"max_duration_ms,omitempty" yaml:"max_duration_ms,omitempty"`
}

// EvaluationRule defines a versioned reward/penalty evaluation criterion.
type EvaluationRule struct {
	ID                   string            `json:"id" yaml:"id"`
	ProfileID            string            `json:"profile_id" yaml:"profile_id"`
	Version              int               `json:"version" yaml:"version"`
	Name                 string            `json:"name" yaml:"name"`
	Description          string            `json:"description,omitempty" yaml:"description,omitempty"`
	Dimension            string            `json:"dimension" yaml:"dimension"`
	Method               EvalMethod        `json:"method" yaml:"method"`
	Scope                RuleScope         `json:"scope" yaml:"scope"`
	Condition            RuleCondition     `json:"condition" yaml:"condition"`
	RewardPoints         float64           `json:"reward_points" yaml:"reward_points"`
	PenaltyPoints        float64           `json:"penalty_points" yaml:"penalty_points"`
	Severity             RuleSeverity      `json:"severity" yaml:"severity"`
	Applicability        RuleApplicability `json:"applicability,omitempty" yaml:"applicability,omitempty"`
	Required             bool              `json:"required" yaml:"required"`
	EvidenceRequirements string            `json:"evidence_requirements,omitempty" yaml:"evidence_requirements,omitempty"`
	Enabled              bool              `json:"enabled" yaml:"enabled"`
	CreatedAt            time.Time         `json:"created_at" yaml:"-"`
	UpdatedAt            time.Time         `json:"updated_at" yaml:"-"`
}

// EvaluationProfile groups dimensions and rules into a versioned rubric.
type EvaluationProfile struct {
	ID            string                `json:"id"`
	Name          string                `json:"name"`
	Description   string                `json:"description,omitempty"`
	Version       int                   `json:"version"`
	PassThreshold float64               `json:"pass_threshold"` // default 70.0
	IsBuiltin     bool                  `json:"is_builtin"`
	Dimensions    []EvaluationDimension `json:"dimensions"`
	Rules         []EvaluationRule      `json:"rules,omitempty"`
	CreatedAt     time.Time             `json:"created_at"`
	UpdatedAt     time.Time             `json:"updated_at"`
}

// ActionExpectation specifies a required or forbidden action in a benchmark scenario.
type ActionExpectation struct {
	Tool           string `json:"tool" yaml:"tool"`
	ArgContains    string `json:"arg_contains,omitempty" yaml:"arg_contains,omitempty"`
	ArgRegex       string `json:"arg_regex,omitempty" yaml:"arg_regex,omitempty"`
	OutputContains string `json:"output_contains,omitempty" yaml:"output_contains,omitempty"`
	MinCalls       int    `json:"min_calls,omitempty" yaml:"min_calls,omitempty"`
	Reason         string `json:"reason,omitempty" yaml:"reason,omitempty"`
}

// OutcomeExpectation specifies an expected task outcome for a scenario.
type OutcomeExpectation struct {
	Description         string `json:"description" yaml:"description"`
	OutputContains      string `json:"output_contains,omitempty" yaml:"output_contains,omitempty"`
	OutputRegex         string `json:"output_regex,omitempty" yaml:"output_regex,omitempty"`
	RequireZeroFailures bool   `json:"require_zero_failures,omitempty" yaml:"require_zero_failures,omitempty"`
	MaxToolCalls        int    `json:"max_tool_calls,omitempty" yaml:"max_tool_calls,omitempty"`
	MaxDurationMS       int64  `json:"max_duration_ms,omitempty" yaml:"max_duration_ms,omitempty"`
}

// BaselineConfig describes optional baseline expectations for skill-vs-no-skill experiments.
type BaselineConfig struct {
	AllowNoSkillComparison bool   `json:"allow_no_skill_comparison" yaml:"allow_no_skill_comparison"`
	BaselineNotes          string `json:"baseline_notes,omitempty" yaml:"baseline_notes,omitempty"`
	FixtureTag             string `json:"fixture_tag,omitempty" yaml:"fixture_tag,omitempty"`
}

// BenchmarkScenario defines one repeatable evaluation task within a BenchmarkSuite.
type BenchmarkScenario struct {
	ID                 string               `json:"id" yaml:"id"`
	SuiteID            string               `json:"suite_id" yaml:"suite_id"`
	Name               string               `json:"name" yaml:"name"`
	Description        string               `json:"description,omitempty" yaml:"description,omitempty"`
	Category           string               `json:"category,omitempty" yaml:"category,omitempty"`
	Tags               []string             `json:"tags,omitempty" yaml:"tags,omitempty"`
	InputPrompt        string               `json:"input_prompt" yaml:"input_prompt"`
	TargetSkill        string               `json:"target_skill,omitempty" yaml:"target_skill,omitempty"`
	TargetSkillVersion string               `json:"target_skill_version,omitempty" yaml:"target_skill_version,omitempty"`
	ExpectedOutcomes   []OutcomeExpectation `json:"expected_outcomes,omitempty" yaml:"expected_outcomes,omitempty"`
	RequiredActions    []ActionExpectation  `json:"required_actions,omitempty" yaml:"required_actions,omitempty"`
	ForbiddenActions   []ActionExpectation  `json:"forbidden_actions,omitempty" yaml:"forbidden_actions,omitempty"`
	ProfileID          string               `json:"profile_id,omitempty" yaml:"profile_id,omitempty"`
	CustomRules        []EvaluationRule     `json:"custom_rules,omitempty" yaml:"custom_rules,omitempty"`
	Baseline           BaselineConfig       `json:"baseline,omitempty" yaml:"baseline,omitempty"`
	CreatedAt          time.Time            `json:"created_at" yaml:"-"`
	UpdatedAt          time.Time            `json:"updated_at" yaml:"-"`
}

// BenchmarkSuite groups related BenchmarkScenarios for a skill or capability domain.
type BenchmarkSuite struct {
	ID            string              `json:"id" yaml:"id"`
	Name          string              `json:"name" yaml:"name"`
	Description   string              `json:"description,omitempty" yaml:"description,omitempty"`
	Category      string              `json:"category,omitempty" yaml:"category,omitempty"`
	Tags          []string            `json:"tags,omitempty" yaml:"tags,omitempty"`
	TargetSkill   string              `json:"target_skill,omitempty" yaml:"target_skill,omitempty"`
	ProfileID     string              `json:"profile_id,omitempty" yaml:"profile_id,omitempty"`
	TemplateID    string              `json:"template_id,omitempty" yaml:"template_id,omitempty"`
	Version       int                 `json:"version" yaml:"version"`
	SchemaVersion string              `json:"schema_version" yaml:"schema_version"` // "chakshu-benchmark-v1"
	Scenarios     []BenchmarkScenario `json:"scenarios,omitempty" yaml:"scenarios,omitempty"`
	ScenarioCount int                 `json:"scenario_count" yaml:"-"`
	CreatedAt     time.Time           `json:"created_at" yaml:"-"`
	UpdatedAt     time.Time           `json:"updated_at" yaml:"-"`
}

// AttributedCallSummary stores lightweight redacted call metadata in an execution snapshot
// without duplicating entire raw transcript files.
type AttributedCallSummary struct {
	CallID                string    `json:"call_id"`
	StepIndex             int       `json:"step_index"`
	Tool                  string    `json:"tool"`
	Kind                  string    `json:"kind"`
	UnderlyingTool        string    `json:"underlying_tool,omitempty"`
	Status                string    `json:"status"`
	ExitCode              *int      `json:"exit_code,omitempty"`
	DurationMS            int64     `json:"duration_ms"`
	InputTokens           int       `json:"input_tokens"`
	OutputTokens          int       `json:"output_tokens"`
	TokensEstimated       bool      `json:"tokens_estimated"`
	InputPreview          string    `json:"input_preview,omitempty"`
	OutputPreview         string    `json:"output_preview,omitempty"`
	AttributionRole       string    `json:"attribution_role"` // "trigger_prompt", "skill_invocation", "attributed_action", "assistant_response", "baseline_action"
	AttributionConfidence float64   `json:"attribution_confidence"`
	SecurityRisks         []string  `json:"security_risks,omitempty"`
	Timestamp             time.Time `json:"timestamp"`
}

// ExecutionAssociation links a captured Chakshu session slice to a skill and/or benchmark scenario.
type ExecutionAssociation struct {
	ID                    string                  `json:"id"`
	SessionID             string                  `json:"session_id"`
	ShortSessionID        string                  `json:"short_session_id"`
	SuiteID               string                  `json:"suite_id,omitempty"`
	ScenarioID            string                  `json:"scenario_id,omitempty"`
	SkillID               string                  `json:"skill_id,omitempty"`
	SkillName             string                  `json:"skill_name,omitempty"`
	SkillVersionID        string                  `json:"skill_version_id,omitempty"`
	SkillFingerprint      string                  `json:"skill_fingerprint,omitempty"`
	VersionMatchMethod    string                  `json:"version_match_method,omitempty"` // "exact_timestamp", "latest_known", "user_pinned", "none"
	ExecutionType         ExecutionType           `json:"execution_type"`                 // "skill" | "baseline"
	Agent                 string                  `json:"agent"`
	Model                 string                  `json:"model"`
	CWD                   string                  `json:"cwd,omitempty"`
	FixtureTag            string                  `json:"fixture_tag,omitempty"`
	PromptText            string                  `json:"prompt_text,omitempty"`
	PromptHash            string                  `json:"prompt_hash,omitempty"`
	TriggerCallID         string                  `json:"trigger_call_id,omitempty"`
	AttributedCallIDs     []string                `json:"attributed_call_ids"`
	AttributionMethod     AttributionMethod       `json:"attribution_method"`
	AttributionConfidence float64                 `json:"attribution_confidence"`
	TotalCalls            int                     `json:"total_calls"`
	FailedCalls           int                     `json:"failed_calls"`
	DurationMS            int64                   `json:"duration_ms"`
	InputTokens           int                     `json:"input_tokens"`
	OutputTokens          int                     `json:"output_tokens"`
	TokensAvailable       bool                    `json:"tokens_available"`
	SecurityFindingsCount int                     `json:"security_findings_count"`
	Label                 string                  `json:"label,omitempty"`
	Notes                 string                  `json:"notes,omitempty"`
	Calls                 []AttributedCallSummary `json:"calls,omitempty"`
	CreatedAt             time.Time               `json:"created_at"`
}

// EvaluationEvidence links an evaluation judgment to concrete captured telemetry.
type EvaluationEvidence struct {
	ID                  string    `json:"id"`
	RunID               string    `json:"run_id"`
	RuleID              string    `json:"rule_id,omitempty"`
	CallID              string    `json:"call_id,omitempty"`
	EvidenceType        string    `json:"evidence_type"` // "tool_call", "assistant_output", "security_finding", "human_note"
	EvidenceFingerprint string    `json:"evidence_fingerprint"`
	Summary             string    `json:"summary"`
	RedactedSnippet     string    `json:"redacted_snippet,omitempty"`
	CreatedAt           time.Time `json:"created_at"`
}

// ActionJudgment records the raw deterministic or judge result for one rule/action evaluation.
type ActionJudgment struct {
	ID                  string       `json:"id"`
	RunID               string       `json:"run_id"`
	RuleID              string       `json:"rule_id"`
	RuleName            string       `json:"rule_name"`
	Dimension           string       `json:"dimension"`
	Method              EvalMethod   `json:"method"`
	Scope               RuleScope    `json:"scope"`
	Severity            RuleSeverity `json:"severity"`
	Required            bool         `json:"required"`
	TargetCallID        string       `json:"target_call_id,omitempty"`
	Status              EvalStatus   `json:"status"`
	EarnedReward        float64      `json:"earned_reward"`
	AppliedPenalty      float64      `json:"applied_penalty"`
	MaxReward           float64      `json:"max_reward"`
	Explanation         string       `json:"explanation"`
	EvidenceIDs         []string     `json:"evidence_ids,omitempty"`
	EvidenceFingerprint string       `json:"evidence_fingerprint,omitempty"`
	CreatedAt           time.Time    `json:"created_at"`
}

// HumanFeedback represents manual developer evaluation or override on an EvaluationRun.
type HumanFeedback struct {
	ID            string     `json:"id"`
	RunID         string     `json:"run_id"`
	TargetCallID  string     `json:"target_call_id,omitempty"`
	Dimension     string     `json:"dimension,omitempty"`
	Verdict       EvalStatus `json:"verdict"` // PASS, FAIL, PARTIAL
	RewardPoints  float64    `json:"reward_points"`
	PenaltyPoints float64    `json:"penalty_points"`
	Comment       string     `json:"comment"`
	EvidenceRefs  []string   `json:"evidence_refs,omitempty"`
	Reviewer      string     `json:"reviewer,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

// DimensionScore holds the normalized score and accounting for one dimension.
type DimensionScore struct {
	Dimension          string     `json:"dimension"`
	Name               string     `json:"name"`
	Weight             float64    `json:"weight"`
	IsSecurity         bool       `json:"is_security"`
	Status             EvalStatus `json:"status"`
	Score              *float64   `json:"score"` // nil when Status == UNEVALUATED
	EarnedRewards      float64    `json:"earned_rewards"`
	AppliedPenalties   float64    `json:"applied_penalties"`
	ApplicableMax      float64    `json:"applicable_max_rewards"`
	PassedCount        int        `json:"passed_count"`
	FailedCount        int        `json:"failed_count"`
	UnobservableCount  int        `json:"unobservable_count"`
	NotApplicableCount int        `json:"not_applicable_count"`
}

// ScoreBreakdown captures complete deterministic + human scoring provenance.
type ScoreBreakdown struct {
	ScoringVersion         string           `json:"scoring_version"`
	Status                 EvalStatus       `json:"status"` // PASS, FAIL, PARTIAL, UNEVALUATED
	FinalScore             *float64         `json:"final_score"`
	RawNormalizedScore     *float64         `json:"raw_normalized_score"`
	WeightedDimensionScore *float64         `json:"weighted_dimension_score"`
	DeterministicScore     *float64         `json:"deterministic_score"`
	EarnedRewards          float64          `json:"earned_rewards"`
	AppliedPenalties       float64          `json:"applied_penalties"`
	HumanRewardDelta       float64          `json:"human_reward_delta"`
	HumanPenaltyDelta      float64          `json:"human_penalty_delta"`
	ApplicableMaxRewards   float64          `json:"applicable_max_rewards"`
	PassThreshold          float64          `json:"pass_threshold"`
	RequiredGateFailed     bool             `json:"required_gate_failed"`
	FailedRequiredRules    []string         `json:"failed_required_rules,omitempty"`
	HumanOverrideVerdict   EvalStatus       `json:"human_override_verdict,omitempty"`
	ApplicableRulesCount   int              `json:"applicable_rules_count"`
	ExcludedRulesCount     int              `json:"excluded_rules_count"`
	UnobservableRulesCount int              `json:"unobservable_rules_count"`
	DeduplicatedMatches    int              `json:"deduplicated_matches"`
	MissingTelemetryNotes  []string         `json:"missing_telemetry_notes,omitempty"`
	Dimensions             []DimensionScore `json:"dimensions"`
	SecurityVerdict        SecurityVerdict  `json:"security_verdict"`
	SecurityFindingsCount  int              `json:"security_findings_count"`
	SecurityFindings       []string         `json:"security_findings,omitempty"`
}

// ImprovementInsight provides an actionable, evidence-linked recommendation to improve a skill.
type ImprovementInsight struct {
	ID                 string   `json:"id"`
	SkillID            string   `json:"skill_id,omitempty"`
	SkillName          string   `json:"skill_name,omitempty"`
	SkillVersionID     string   `json:"skill_version_id,omitempty"`
	Category           string   `json:"category"` // "missing_required_action", "security_instructions", "tool_efficiency", "instruction_ambiguity", "incomplete_output_spec", "version_regression"
	Severity           string   `json:"severity"` // "high", "medium", "low"
	Title              string   `json:"title"`
	Description        string   `json:"description"`
	RecommendedChange  string   `json:"recommended_change"`
	TargetSectionHint  string   `json:"target_section_hint,omitempty"`
	EvidenceRunIDs     []string `json:"evidence_run_ids,omitempty"`
	EvidenceCallIDs    []string `json:"evidence_call_ids,omitempty"`
	EvidenceScenarioID string   `json:"evidence_scenario_id,omitempty"`
}

// EvaluationSuiteRun groups multiple scenario EvaluationRuns executed together for a suite.
type EvaluationSuiteRun struct {
	ID               string    `json:"id"`
	SuiteID          string    `json:"suite_id"`
	SuiteName        string    `json:"suite_name"`
	ProfileID        string    `json:"profile_id"`
	SkillID          string    `json:"skill_id,omitempty"`
	SkillVersionID   string    `json:"skill_version_id,omitempty"`
	SkillFingerprint string    `json:"skill_fingerprint,omitempty"`
	ExecutionType    string    `json:"execution_type"`
	Agent            string    `json:"agent,omitempty"`
	Model            string    `json:"model,omitempty"`
	RunIDs           []string  `json:"run_ids"`
	TotalScenarios   int       `json:"total_scenarios"`
	EvaluatedCount   int       `json:"evaluated_count"`
	PassedCount      int       `json:"passed_count"`
	FailedCount      int       `json:"failed_count"`
	AverageScore     *float64  `json:"average_score"`
	SecurityVerdict  string    `json:"security_verdict"`
	CreatedAt        time.Time `json:"created_at"`
}

// EvaluationRun is an immutable historical record of evaluating an ExecutionAssociation.
type EvaluationRun struct {
	ID                   string                  `json:"id"`
	IdempotencyKey       string                  `json:"idempotency_key,omitempty"`
	SuiteRunID           string                  `json:"suite_run_id,omitempty"`
	ExecutionID          string                  `json:"execution_id"`
	SessionID            string                  `json:"session_id"`
	SuiteID              string                  `json:"suite_id,omitempty"`
	ScenarioID           string                  `json:"scenario_id,omitempty"`
	ScenarioName         string                  `json:"scenario_name,omitempty"`
	ProfileID            string                  `json:"profile_id"`
	ProfileVersion       int                     `json:"profile_version"`
	SkillID              string                  `json:"skill_id,omitempty"`
	SkillName            string                  `json:"skill_name,omitempty"`
	SkillVersionID       string                  `json:"skill_version_id,omitempty"`
	SkillFingerprint     string                  `json:"skill_fingerprint,omitempty"`
	ExecutionType        ExecutionType           `json:"execution_type"`
	Agent                string                  `json:"agent"`
	Model                string                  `json:"model"`
	ScoringVersion       string                  `json:"scoring_version"`
	Status               EvalStatus              `json:"status"`
	Score                *float64                `json:"score"`
	SecurityVerdict      SecurityVerdict         `json:"security_verdict"`
	Breakdown            ScoreBreakdown          `json:"breakdown"`
	DurationMS           int64                   `json:"duration_ms"`
	TotalTokens          int                     `json:"total_tokens"`
	TokensAvailable      bool                    `json:"tokens_available"`
	ToolCallCount        int                     `json:"tool_call_count"`
	EstimatedCostUSD     float64                 `json:"estimated_cost_usd"`
	Judgments            []ActionJudgment        `json:"judgments,omitempty"`
	Evidence             []EvaluationEvidence    `json:"evidence,omitempty"`
	Feedback             []HumanFeedback         `json:"feedback,omitempty"`
	Recommendations      []ImprovementInsight    `json:"recommendations,omitempty"`
	ProfileSnapshotJSON  string                  `json:"-"`
	ScenarioSnapshotJSON string                  `json:"-"`
	CallsSnapshot        []AttributedCallSummary `json:"calls_snapshot,omitempty"`
	CreatedAt            time.Time               `json:"created_at"`
	UpdatedAt            time.Time               `json:"updated_at"`
}
