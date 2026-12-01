// Package judge defines an optional, extensible LLM-as-a-Judge interface.
// It is disabled by default; no transcript data leaves the machine unless a Provider is
// explicitly configured AND the caller has granted consent.
package judge

import (
	"errors"

	"chakshu/internal/evaluation"
	"chakshu/internal/event"
)

// Request is the redacted payload a Provider may receive.
type Request struct {
	Scenario *evaluation.BenchmarkScenario
	Calls    []evaluation.AttributedCallSummary // already redacted previews
}

// Verdict is a Provider's structured judgment.
type Verdict struct {
	Status      evaluation.EvalStatus
	Score       float64 // 0..max
	Max         float64
	Dimension   string
	Explanation string
}

// Provider is implemented by external judge backends (user-supplied).
type Provider interface {
	Name() string
	Judge(req Request) ([]Verdict, error)
}

// ErrDisabled is returned when no provider/consent is configured.
var ErrDisabled = errors.New("llm judge is disabled")

// Judge adapts a Provider to the engine's JudgeRunner interface.
type Judge struct {
	provider Provider
	consent  bool
}

// New returns a disabled Judge. Use Configure to enable it.
func New() *Judge { return &Judge{} }

// Configure enables the judge with a provider; consent must be true or the judge stays disabled.
func (j *Judge) Configure(p Provider, consent bool) {
	j.provider, j.consent = p, consent
}

func (j *Judge) Enabled() bool { return j != nil && j.provider != nil && j.consent }

// Evaluate returns judgments from the provider, only sending redacted call summaries.
func (j *Judge) Evaluate(runID string, exec evaluation.ExecutionAssociation, sc *evaluation.BenchmarkScenario, _ []event.ToolCall) ([]evaluation.ActionJudgment, []evaluation.EvaluationEvidence, error) {
	if !j.Enabled() {
		return nil, nil, ErrDisabled
	}
	verdicts, err := j.provider.Judge(Request{Scenario: sc, Calls: exec.Calls})
	if err != nil {
		return nil, nil, err
	}
	var out []evaluation.ActionJudgment
	for i, v := range verdicts {
		dim := v.Dimension
		if dim == "" {
			dim = evaluation.DimOutputQuality
		}
		earned, pen := 0.0, 0.0
		if v.Status == evaluation.StatusPass {
			earned = v.Max
		} else if v.Status == evaluation.StatusPartial {
			earned = v.Score
		} else if v.Status == evaluation.StatusFail {
			pen = v.Max / 2
		}
		out = append(out, evaluation.ActionJudgment{
			ID:    runID + "_judge_" + string(rune('a'+i)),
			RunID: runID, RuleID: "judge_" + j.provider.Name() + "_" + string(rune('a'+i)),
			RuleName: "LLM judge (" + j.provider.Name() + ")", Dimension: dim,
			Method: evaluation.MethodLLMJudge, Scope: evaluation.ScopeExecution, Severity: evaluation.SeverityMedium,
			Status: v.Status, EarnedReward: earned, AppliedPenalty: pen, MaxReward: v.Max, Explanation: v.Explanation,
		})
	}
	return out, nil, nil
}
