package evaluation

import "chakshu/internal/event"

// RunFilter filters EvaluationRun queries.
type RunFilter struct {
	SkillID        string
	SkillVersionID string
	SuiteID        string
	ScenarioID     string
	ExecutionID    string
	SessionID      string
	Status         string
	ExecutionType  string
	Limit          int
	Offset         int
}

// ExecutionFilter filters ExecutionAssociation queries.
type ExecutionFilter struct {
	SkillID        string
	SkillVersionID string
	SuiteID        string
	ScenarioID     string
	SessionID      string
	ExecutionType  string
	Limit          int
	Offset         int
}

// Repository defines persistence operations required by the evaluation domain.
type Repository interface {
	// Skill Versions
	SaveSkillVersion(v SkillVersion) (SkillVersion, error)
	ListSkillVersions(skillID string) ([]SkillVersion, error)
	GetSkillVersion(versionID string) (*SkillVersion, error)
	GetSkillVersionByFingerprint(skillID, fingerprint string) (*SkillVersion, error)

	// Profiles, Dimensions & Rules
	SaveEvaluationProfile(p EvaluationProfile) error
	GetEvaluationProfile(profileID string) (*EvaluationProfile, error)
	ListEvaluationProfiles() ([]EvaluationProfile, error)
	SaveEvaluationRule(r EvaluationRule) error
	GetEvaluationRule(ruleID string) (*EvaluationRule, error)
	ListEvaluationRules(profileID string) ([]EvaluationRule, error)
	DeleteEvaluationRule(ruleID string) error

	// Benchmark Suites & Scenarios
	SaveBenchmarkSuite(suite BenchmarkSuite) error
	GetBenchmarkSuite(suiteID string) (*BenchmarkSuite, error)
	ListBenchmarkSuites() ([]BenchmarkSuite, error)
	DeleteBenchmarkSuite(suiteID string) error
	SaveBenchmarkScenario(sc BenchmarkScenario) error
	GetBenchmarkScenario(scenarioID string) (*BenchmarkScenario, error)
	ListBenchmarkScenarios(suiteID string) ([]BenchmarkScenario, error)
	DeleteBenchmarkScenario(scenarioID string) error

	// Executions
	SaveExecutionAssociation(exec ExecutionAssociation) error
	GetExecutionAssociation(execID string) (*ExecutionAssociation, error)
	ListExecutionAssociations(filter ExecutionFilter) ([]ExecutionAssociation, int, error)
	DeleteExecutionAssociation(execID string) error

	// Evaluation Runs, Judgments, Evidence & Human Feedback
	SaveEvaluationRun(run EvaluationRun) error
	GetEvaluationRun(runID string) (*EvaluationRun, error)
	GetEvaluationRunByIdempotencyKey(key string) (*EvaluationRun, error)
	ListEvaluationRuns(filter RunFilter) ([]EvaluationRun, int, error)
	AddHumanFeedback(fb HumanFeedback, updatedBreakdown ScoreBreakdown, updatedStatus EvalStatus, updatedScore *float64) error
	SaveEvaluationSuiteRun(sr EvaluationSuiteRun) error
	ListEvaluationSuiteRuns(suiteID string) ([]EvaluationSuiteRun, error)

	// Underlying Chakshu Session & Call Telemetry (Read-Only)
	CallsBySession(sessionID string) ([]event.ToolCall, error)
	RecentCalls(limit int) ([]event.ToolCall, error)
}
