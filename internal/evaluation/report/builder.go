// Package report assembles explainable, exportable evaluation reports.
package report

import (
	"time"

	"chakshu/internal/evaluation"
)

// SchemaVersion identifies the exported report format.
const SchemaVersion = "chakshu-report-v1"

// Report is a self-contained JSON report for one EvaluationRun.
type Report struct {
	SchemaVersion   string                          `json:"schema_version"`
	GeneratedAt     time.Time                       `json:"generated_at"`
	RunID           string                          `json:"run_id"`
	Skill           map[string]string               `json:"skill"`
	Scenario        map[string]string               `json:"scenario"`
	Execution       map[string]any                  `json:"execution"`
	ScoringVersion  string                          `json:"scoring_version"`
	OverallStatus   evaluation.EvalStatus           `json:"overall_status"`
	OverallScore    *float64                        `json:"overall_score"`
	SecurityVerdict evaluation.SecurityVerdict      `json:"security_verdict"`
	Breakdown       evaluation.ScoreBreakdown       `json:"breakdown"`
	Positive        []evaluation.ActionJudgment     `json:"positive_findings"`
	Negative        []evaluation.ActionJudgment     `json:"negative_findings"`
	Unobservable    []evaluation.ActionJudgment     `json:"unobservable"`
	Judgments       []evaluation.ActionJudgment     `json:"action_judgments"`
	Evidence        []evaluation.EvaluationEvidence `json:"evidence"`
	HumanFeedback   []evaluation.HumanFeedback      `json:"human_feedback"`
	Recommendations []evaluation.ImprovementInsight `json:"recommendations"`
	Notes           []string                        `json:"notes"`
}

// Build creates a Report from a stored run. Evidence snippets were redacted before persistence.
func Build(run evaluation.EvaluationRun) Report {
	r := Report{
		SchemaVersion: SchemaVersion, GeneratedAt: time.Now().UTC(), RunID: run.ID,
		Skill: map[string]string{
			"id": run.SkillID, "name": run.SkillName, "version_id": run.SkillVersionID, "fingerprint": run.SkillFingerprint,
		},
		Scenario: map[string]string{"id": run.ScenarioID, "name": run.ScenarioName, "suite_id": run.SuiteID},
		Execution: map[string]any{
			"execution_id": run.ExecutionID, "session_id": run.SessionID, "type": run.ExecutionType,
			"agent": run.Agent, "model": run.Model, "duration_ms": run.DurationMS,
			"tool_calls": run.ToolCallCount, "tokens_available": run.TokensAvailable, "total_tokens": run.TotalTokens,
		},
		ScoringVersion: run.ScoringVersion, OverallStatus: run.Status, OverallScore: run.Score,
		SecurityVerdict: run.SecurityVerdict, Breakdown: run.Breakdown,
		Positive: []evaluation.ActionJudgment{}, Negative: []evaluation.ActionJudgment{},
		Unobservable: []evaluation.ActionJudgment{}, Judgments: nonNilJ(run.Judgments),
		Evidence: run.Evidence, HumanFeedback: run.Feedback, Recommendations: run.Recommendations,
		Notes: []string{"Security verdict is reported separately and is not part of the quality score."},
	}
	if r.Evidence == nil {
		r.Evidence = []evaluation.EvaluationEvidence{}
	}
	if r.HumanFeedback == nil {
		r.HumanFeedback = []evaluation.HumanFeedback{}
	}
	if r.Recommendations == nil {
		r.Recommendations = []evaluation.ImprovementInsight{}
	}
	for _, j := range run.Judgments {
		switch j.Status {
		case evaluation.StatusPass:
			r.Positive = append(r.Positive, j)
		case evaluation.StatusFail:
			r.Negative = append(r.Negative, j)
		case evaluation.StatusUnobservable:
			r.Unobservable = append(r.Unobservable, j)
		}
	}
	if run.Score == nil {
		r.Notes = append(r.Notes, "No applicable criteria: run is UNEVALUATED rather than scored.")
	}
	return r
}

func nonNilJ(j []evaluation.ActionJudgment) []evaluation.ActionJudgment {
	if j == nil {
		return []evaluation.ActionJudgment{}
	}
	return j
}
