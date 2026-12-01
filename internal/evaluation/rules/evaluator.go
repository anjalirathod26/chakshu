package rules

import "chakshu/internal/evaluation"

// BatchEvalResult aggregates all deterministic rule judgments, deduplicated evidence, and telemetry warnings.
type BatchEvalResult struct {
	Judgments             []evaluation.ActionJudgment
	Evidence              []evaluation.EvaluationEvidence
	DeduplicatedMatches   int
	MissingTelemetryNotes []string
}

// EvaluateAll runs every enabled deterministic rule in rulesList against ctx, preventing duplicate evidence counting.
func EvaluateAll(rulesList []evaluation.EvaluationRule, ctx EvalContext) BatchEvalResult {
	var res BatchEvalResult
	seenFingerprints := make(map[string]bool)
	seenNotes := make(map[string]bool)

	for _, rule := range rulesList {
		if !rule.Enabled {
			continue
		}
		if rule.Method != "" && rule.Method != evaluation.MethodDeterministic {
			continue
		}
		out := EvaluateDeterministicRule(rule, ctx, seenFingerprints)
		res.Judgments = append(res.Judgments, out.Judgment)
		res.Evidence = append(res.Evidence, out.Evidence...)
		res.DeduplicatedMatches += out.DeduplicatedMatches
		if out.MissingTelemetry != "" && !seenNotes[out.MissingTelemetry] {
			seenNotes[out.MissingTelemetry] = true
			res.MissingTelemetryNotes = append(res.MissingTelemetryNotes, out.MissingTelemetry)
		}
	}

	if res.Judgments == nil {
		res.Judgments = []evaluation.ActionJudgment{}
	}
	if res.Evidence == nil {
		res.Evidence = []evaluation.EvaluationEvidence{}
	}
	return res
}
