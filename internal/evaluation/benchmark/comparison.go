package benchmark

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"chakshu/internal/evaluation"
)

// ComparisonMode identifies the experimental axis being compared.
type ComparisonMode string

const (
	CompareVersionVsVersion ComparisonMode = "version_vs_version"
	CompareSkillVsBaseline  ComparisonMode = "skill_vs_baseline"
	CompareSkillVsSkill     ComparisonMode = "skill_vs_skill"
	CompareRunVsRun         ComparisonMode = "run_vs_run"
	CompareAgentModel       ComparisonMode = "agent_model"
)

// CompatibilityLevel prevents misleading improvement claims across mismatched configurations.
type CompatibilityLevel string

const (
	CompatibilityFull         CompatibilityLevel = "COMPATIBLE"
	CompatibilityWithCaveats  CompatibilityLevel = "PARTIAL_CAVEATS"
	CompatibilityIncompatible CompatibilityLevel = "INCOMPATIBLE"
)

// ComparisonRequest specifies two cohorts of EvaluationRuns (Baseline/Left vs Candidate/Right) to compare.
type ComparisonRequest struct {
	Mode      ComparisonMode                 `json:"mode"`
	LabelA    string                         `json:"label_a"`
	LabelB    string                         `json:"label_b"`
	RunsA     []evaluation.EvaluationRun     `json:"runs_a"`
	RunsB     []evaluation.EvaluationRun     `json:"runs_b"`
	Scenarios []evaluation.BenchmarkScenario `json:"scenarios,omitempty"`
}

// SideAggregate summarizes metrics for one cohort in a comparison.
type SideAggregate struct {
	Label                 string             `json:"label"`
	SampleSize            int                `json:"sample_size"`
	EvaluatedCount        int                `json:"evaluated_count"`
	UnevaluatedCount      int                `json:"unevaluated_count"`
	PassCount             int                `json:"pass_count"`
	FailCount             int                `json:"fail_count"`
	SuccessRate           float64            `json:"success_rate"`
	MeanScore             *float64           `json:"mean_score"`
	DimensionScores       map[string]float64 `json:"dimension_scores"`
	MeanDurationMS        float64            `json:"mean_duration_ms"`
	MeanTokens            *float64           `json:"mean_tokens"`
	TokensAvailableRuns   int                `json:"tokens_available_runs"`
	TokensMissingRuns     int                `json:"tokens_missing_runs"`
	MeanToolCalls         float64            `json:"mean_tool_calls"`
	MeanCostUSD           float64            `json:"mean_cost_usd"`
	SecurityViolations    int                `json:"security_violations"`
	SecurityWarnings      int                `json:"security_warnings"`
	SecurityFindingsTotal int                `json:"security_findings_total"`
	Agents                []string           `json:"agents"`
	Models                []string           `json:"models"`
	SkillFingerprints     []string           `json:"skill_fingerprints,omitempty"`
}

// PairedScenarioDelta compares Side A vs Side B on the exact same BenchmarkScenario.
type PairedScenarioDelta struct {
	ScenarioID       string   `json:"scenario_id"`
	ScenarioName     string   `json:"scenario_name"`
	TrialsA          int      `json:"trials_a"`
	TrialsB          int      `json:"trials_b"`
	SuccessRateA     float64  `json:"success_rate_a"`
	SuccessRateB     float64  `json:"success_rate_b"`
	ScoreA           *float64 `json:"score_a"`
	ScoreB           *float64 `json:"score_b"`
	ScoreDelta       *float64 `json:"score_delta"`
	DurationDeltaMS  float64  `json:"duration_delta_ms"`
	ToolCallsDelta   float64  `json:"tool_calls_delta"`
	SecurityVerdictA string   `json:"security_verdict_a"`
	SecurityVerdictB string   `json:"security_verdict_b"`
	Outcome          string   `json:"outcome"` // "IMPROVED", "REGRESSED", "UNCHANGED", "MISSING_PAIR", "UNEVALUATED"
	RegressionReason string   `json:"regression_reason,omitempty"`
}

// RegressionFinding highlights a concrete regression between Side A and Side B.
type RegressionFinding struct {
	ScenarioID   string   `json:"scenario_id,omitempty"`
	ScenarioName string   `json:"scenario_name,omitempty"`
	Dimension    string   `json:"dimension,omitempty"`
	Severity     string   `json:"severity"` // "high", "medium"
	Summary      string   `json:"summary"`
	ScoreBefore  *float64 `json:"score_before,omitempty"`
	ScoreAfter   *float64 `json:"score_after,omitempty"`
	Delta        *float64 `json:"delta,omitempty"`
	RunIDBefore  string   `json:"run_id_before,omitempty"`
	RunIDAfter   string   `json:"run_id_after,omitempty"`
}

// ComparisonReport is the complete, statistically honest comparison output.
type ComparisonReport struct {
	Mode                  ComparisonMode        `json:"mode"`
	Compatibility         CompatibilityLevel    `json:"compatibility"`
	CompatibilityWarnings []string              `json:"compatibility_warnings"`
	StatisticalConfidence string                `json:"statistical_confidence"` // "REPEATED_TRIALS" | "INSUFFICIENT_TRIALS"
	StatisticalNote       string                `json:"statistical_note"`
	OverallOutcome        string                `json:"overall_outcome"` // "IMPROVED", "REGRESSED", "MIXED", "NO_CHANGE", "INCOMPATIBLE_CONFIG", "INSUFFICIENT_DATA"
	ScoreDelta            *float64              `json:"score_delta"`
	SuccessRateDelta      float64               `json:"success_rate_delta"`
	DurationDeltaMS       float64               `json:"duration_delta_ms"`
	ToolCallsDelta        float64               `json:"tool_calls_delta"`
	DimensionDeltas       map[string]float64    `json:"dimension_deltas"`
	SideA                 SideAggregate         `json:"side_a"`
	SideB                 SideAggregate         `json:"side_b"`
	PairedScenarios       []PairedScenarioDelta `json:"paired_scenarios"`
	PairedCount           int                   `json:"paired_count"`
	MissingInA            []string              `json:"missing_in_a"`
	MissingInB            []string              `json:"missing_in_b"`
	Regressions           []RegressionFinding   `json:"regressions"`
}

// CompareRuns performs controlled, paired benchmark comparison between RunsA (baseline/prior) and RunsB (candidate/new).
func CompareRuns(req ComparisonRequest) ComparisonReport {
	mode := req.Mode
	if mode == "" {
		mode = CompareVersionVsVersion
	}
	labelA := req.LabelA
	if labelA == "" {
		labelA = "Baseline (A)"
	}
	labelB := req.LabelB
	if labelB == "" {
		labelB = "Candidate (B)"
	}

	sideA := aggregateSide(labelA, req.RunsA)
	sideB := aggregateSide(labelB, req.RunsB)

	report := ComparisonReport{
		Mode:                  mode,
		CompatibilityWarnings: []string{},
		DimensionDeltas:       map[string]float64{},
		SideA:                 sideA,
		SideB:                 sideB,
		PairedScenarios:       []PairedScenarioDelta{},
		MissingInA:            []string{},
		MissingInB:            []string{},
		Regressions:           []RegressionFinding{},
	}

	if len(req.RunsA) == 0 || len(req.RunsB) == 0 {
		report.Compatibility = CompatibilityIncompatible
		report.CompatibilityWarnings = append(report.CompatibilityWarnings, "Both comparison cohorts require at least one evaluation run.")
		report.StatisticalConfidence = "INSUFFICIENT_TRIALS"
		report.StatisticalNote = "Cannot compare empty cohort."
		report.OverallOutcome = "INSUFFICIENT_DATA"
		return report
	}

	// Check evaluation profile & scoring version compatibility
	profilesA := collectSet(req.RunsA, func(r evaluation.EvaluationRun) string { return r.ProfileID })
	profilesB := collectSet(req.RunsB, func(r evaluation.EvaluationRun) string { return r.ProfileID })
	scoringA := collectSet(req.RunsA, func(r evaluation.EvaluationRun) string { return r.ScoringVersion })
	scoringB := collectSet(req.RunsB, func(r evaluation.EvaluationRun) string { return r.ScoringVersion })

	incompatible := false
	caveats := false

	if !setsOverlap(profilesA, profilesB) {
		incompatible = true
		report.CompatibilityWarnings = append(report.CompatibilityWarnings,
			fmt.Sprintf("Incompatible evaluation profiles (%v vs %v): scores use different rubrics.", profilesA, profilesB))
	}
	if !setsOverlap(scoringA, scoringB) {
		incompatible = true
		report.CompatibilityWarnings = append(report.CompatibilityWarnings,
			fmt.Sprintf("Incompatible scoring algorithm versions (%v vs %v).", scoringA, scoringB))
	}

	// Check agent & model consistency (unless explicitly comparing agents/models)
	if mode != CompareAgentModel {
		if !sameStringSlice(sideA.Agents, sideB.Agents) || !sameStringSlice(sideA.Models, sideB.Models) {
			caveats = true
			report.CompatibilityWarnings = append(report.CompatibilityWarnings,
				fmt.Sprintf("Different agent/model configurations (%v/%v vs %v/%v); deltas may reflect model capability rather than the skill alone.",
					sideA.Agents, sideA.Models, sideB.Agents, sideB.Models))
		}
	}

	if mode == CompareVersionVsVersion && len(sideA.SkillFingerprints) > 0 && sameStringSlice(sideA.SkillFingerprints, sideB.SkillFingerprints) {
		caveats = true
		report.CompatibilityWarnings = append(report.CompatibilityWarnings,
			"Both cohorts share identical skill content fingerprints; comparing execution variance rather than distinct revisions.")
	}

	// Group runs by scenario key (or synthetic single pair for ad-hoc run_vs_run without scenario IDs)
	scenarioNames := make(map[string]string)
	for _, sc := range req.Scenarios {
		scenarioNames[sc.ID] = sc.Name
	}
	groupA := groupByScenarioKey(req.RunsA, mode, scenarioNames)
	groupB := groupByScenarioKey(req.RunsB, mode, scenarioNames)

	allKeysMap := make(map[string]bool)
	for k := range groupA {
		allKeysMap[k] = true
	}
	for k := range groupB {
		allKeysMap[k] = true
	}
	var allKeys []string
	for k := range allKeysMap {
		allKeys = append(allKeys, k)
	}
	sort.Strings(allKeys)

	minPairedTrials := math.MaxInt32
	pairedCount := 0
	var pairedScoreSumA, pairedScoreSumB float64
	pairedEvaluated := 0

	for _, scKey := range allKeys {
		rA := groupA[scKey]
		rB := groupB[scKey]
		scName := scenarioNames[scKey]
		if scName == "" {
			scName = scKey
		}

		if len(rA) == 0 {
			report.MissingInA = append(report.MissingInA, scName)
			subB := aggregateSide("B", rB)
			report.PairedScenarios = append(report.PairedScenarios, PairedScenarioDelta{
				ScenarioID:       scKey,
				ScenarioName:     scName,
				TrialsA:          0,
				TrialsB:          len(rB),
				SuccessRateB:     subB.SuccessRate,
				ScoreB:           subB.MeanScore,
				SecurityVerdictB: worstSecVerdict(rB),
				Outcome:          "MISSING_PAIR",
			})
			continue
		}
		if len(rB) == 0 {
			report.MissingInB = append(report.MissingInB, scName)
			subA := aggregateSide("A", rA)
			report.PairedScenarios = append(report.PairedScenarios, PairedScenarioDelta{
				ScenarioID:       scKey,
				ScenarioName:     scName,
				TrialsA:          len(rA),
				TrialsB:          0,
				SuccessRateA:     subA.SuccessRate,
				ScoreA:           subA.MeanScore,
				SecurityVerdictA: worstSecVerdict(rA),
				Outcome:          "MISSING_PAIR",
			})
			continue
		}

		pairedCount++
		if len(rA) < minPairedTrials {
			minPairedTrials = len(rA)
		}
		if len(rB) < minPairedTrials {
			minPairedTrials = len(rB)
		}

		subA := aggregateSide("A", rA)
		subB := aggregateSide("B", rB)
		secA := worstSecVerdict(rA)
		secB := worstSecVerdict(rB)

		row := PairedScenarioDelta{
			ScenarioID:       scKey,
			ScenarioName:     scName,
			TrialsA:          len(rA),
			TrialsB:          len(rB),
			SuccessRateA:     subA.SuccessRate,
			SuccessRateB:     subB.SuccessRate,
			ScoreA:           subA.MeanScore,
			ScoreB:           subB.MeanScore,
			DurationDeltaMS:  roundFloat(subB.MeanDurationMS - subA.MeanDurationMS),
			ToolCallsDelta:   roundFloat(subB.MeanToolCalls - subA.MeanToolCalls),
			SecurityVerdictA: secA,
			SecurityVerdictB: secB,
			Outcome:          "UNEVALUATED",
		}

		if subA.MeanScore != nil && subB.MeanScore != nil {
			d := roundFloat(*subB.MeanScore - *subA.MeanScore)
			row.ScoreDelta = &d
			pairedScoreSumA += *subA.MeanScore
			pairedScoreSumB += *subB.MeanScore
			pairedEvaluated++

			regReason := detectScenarioRegression(scName, subA, subB, secA, secB, rB)
			switch {
			case regReason != "":
				row.Outcome = "REGRESSED"
				row.RegressionReason = regReason
				sev := "medium"
				if d <= -15.0 || (secA != string(evaluation.SecurityViolation) && secB == string(evaluation.SecurityViolation)) || (subA.SuccessRate > 0 && subB.SuccessRate == 0) {
					sev = "high"
				}
				report.Regressions = append(report.Regressions, RegressionFinding{
					ScenarioID:   scKey,
					ScenarioName: scName,
					Severity:     sev,
					Summary:      regReason,
					ScoreBefore:  subA.MeanScore,
					ScoreAfter:   subB.MeanScore,
					Delta:        &d,
					RunIDBefore:  rA[0].ID,
					RunIDAfter:   rB[0].ID,
				})
			case d >= 3.0 || (subB.SuccessRate > subA.SuccessRate):
				row.Outcome = "IMPROVED"
			default:
				row.Outcome = "UNCHANGED"
			}
		}

		report.PairedScenarios = append(report.PairedScenarios, row)
	}

	report.PairedCount = pairedCount
	if pairedCount == 0 {
		incompatible = true
		report.CompatibilityWarnings = append(report.CompatibilityWarnings,
			"Cohorts have zero overlapping benchmark scenarios; direct improvement comparison is invalid.")
	} else if len(report.MissingInA) > 0 || len(report.MissingInB) > 0 {
		caveats = true
		report.CompatibilityWarnings = append(report.CompatibilityWarnings,
			fmt.Sprintf("Unpaired scenarios excluded from direct delta (missing in A: %d, missing in B: %d).", len(report.MissingInA), len(report.MissingInB)))
	}

	switch {
	case incompatible:
		report.Compatibility = CompatibilityIncompatible
	case caveats:
		report.Compatibility = CompatibilityWithCaveats
	default:
		report.Compatibility = CompatibilityFull
	}

	// Statistical trial check
	if pairedCount > 0 && minPairedTrials >= 3 {
		report.StatisticalConfidence = "REPEATED_TRIALS"
		report.StatisticalNote = fmt.Sprintf("Backed by >= %d repeated trials per paired scenario across %d scenario(s).", minPairedTrials, pairedCount)
	} else {
		report.StatisticalConfidence = "INSUFFICIENT_TRIALS"
		trialsObserved := 0
		if pairedCount > 0 && minPairedTrials != math.MaxInt32 {
			trialsObserved = minPairedTrials
		}
		report.StatisticalNote = fmt.Sprintf("Directional evidence only (min %d trial(s)/scenario; >= 3 repeated trials per scenario required before claiming statistical reliability).", trialsObserved)
	}

	// Dimension deltas
	for dim, valB := range sideB.DimensionScores {
		if valA, ok := sideA.DimensionScores[dim]; ok {
			delta := roundFloat(valB - valA)
			report.DimensionDeltas[dim] = delta
			if !incompatible && delta <= -10.0 {
				vA, vB, dCopy := valA, valB, delta
				report.Regressions = append(report.Regressions, RegressionFinding{
					Dimension:   dim,
					Severity:    "medium",
					Summary:     fmt.Sprintf("Dimension %q dropped by %.1f points (%.1f -> %.1f)", dim, math.Abs(delta), valA, valB),
					ScoreBefore: &vA,
					ScoreAfter:  &vB,
					Delta:       &dCopy,
				})
			}
		}
	}

	report.SuccessRateDelta = roundFloat(sideB.SuccessRate - sideA.SuccessRate)
	report.DurationDeltaMS = roundFloat(sideB.MeanDurationMS - sideA.MeanDurationMS)
	report.ToolCallsDelta = roundFloat(sideB.MeanToolCalls - sideA.MeanToolCalls)

	if incompatible {
		report.OverallOutcome = "INCOMPATIBLE_CONFIG"
		return report
	}

	if pairedEvaluated > 0 {
		meanPairedDelta := roundFloat((pairedScoreSumB - pairedScoreSumA) / float64(pairedEvaluated))
		report.ScoreDelta = &meanPairedDelta

		hasScenarioReg := false
		hasScenarioImp := false
		for _, p := range report.PairedScenarios {
			if p.Outcome == "REGRESSED" {
				hasScenarioReg = true
			} else if p.Outcome == "IMPROVED" {
				hasScenarioImp = true
			}
		}
		switch {
		case hasScenarioReg && hasScenarioImp:
			report.OverallOutcome = "MIXED"
		case hasScenarioReg || meanPairedDelta <= -3.0:
			report.OverallOutcome = "REGRESSED"
		case meanPairedDelta >= 3.0 || (report.SuccessRateDelta > 0 && meanPairedDelta >= 0):
			report.OverallOutcome = "IMPROVED"
		default:
			report.OverallOutcome = "NO_CHANGE"
		}
	} else {
		report.OverallOutcome = "INSUFFICIENT_DATA"
	}

	return report
}

func detectScenarioRegression(scName string, subA, subB SideAggregate, secA, secB string, runsB []evaluation.EvaluationRun) string {
	if secA != string(evaluation.SecurityViolation) && secB == string(evaluation.SecurityViolation) {
		return fmt.Sprintf("Scenario %q introduced a new security violation", scName)
	}
	if subA.SuccessRate > 0 && subB.SuccessRate < subA.SuccessRate {
		return fmt.Sprintf("Scenario %q success rate dropped from %.0f%% to %.0f%%", scName, subA.SuccessRate, subB.SuccessRate)
	}
	for _, r := range runsB {
		if r.Breakdown.RequiredGateFailed && subA.SuccessRate == 100 {
			return fmt.Sprintf("Scenario %q failed required rule(s): %s", scName, strings.Join(r.Breakdown.FailedRequiredRules, ", "))
		}
	}
	if subA.MeanScore != nil && subB.MeanScore != nil && (*subB.MeanScore-*subA.MeanScore) <= -5.0 {
		return fmt.Sprintf("Scenario %q score regressed by %.1f points (%.1f -> %.1f)", scName, *subA.MeanScore-*subB.MeanScore, *subA.MeanScore, *subB.MeanScore)
	}
	return ""
}

func aggregateSide(label string, runs []evaluation.EvaluationRun) SideAggregate {
	agg := SideAggregate{
		Label:             label,
		SampleSize:        len(runs),
		DimensionScores:   map[string]float64{},
		Agents:            []string{},
		Models:            []string{},
		SkillFingerprints: []string{},
	}
	if len(runs) == 0 {
		return agg
	}

	var scoreSum, durSum, tokSum, callsSum, costSum float64
	dimSums := make(map[string]float64)
	dimCounts := make(map[string]int)
	agentSet := make(map[string]bool)
	modelSet := make(map[string]bool)
	fpSet := make(map[string]bool)

	for _, r := range runs {
		durSum += float64(r.DurationMS)
		callsSum += float64(r.ToolCallCount)
		costSum += r.EstimatedCostUSD

		if r.TokensAvailable {
			agg.TokensAvailableRuns++
			tokSum += float64(r.TotalTokens)
		} else {
			agg.TokensMissingRuns++
		}

		if r.Status == evaluation.StatusUnevaluated || r.Score == nil {
			agg.UnevaluatedCount++
		} else {
			agg.EvaluatedCount++
			scoreSum += *r.Score
			if r.Status == evaluation.StatusPass {
				agg.PassCount++
			} else if r.Status == evaluation.StatusFail {
				agg.FailCount++
			}
		}

		for _, d := range r.Breakdown.Dimensions {
			if d.Score != nil && !d.IsSecurity {
				dimSums[d.Dimension] += *d.Score
				dimCounts[d.Dimension]++
			}
		}

		switch r.SecurityVerdict {
		case evaluation.SecurityViolation:
			agg.SecurityViolations++
		case evaluation.SecurityWarning:
			agg.SecurityWarnings++
		}
		agg.SecurityFindingsTotal += r.Breakdown.SecurityFindingsCount

		if r.Agent != "" && !agentSet[r.Agent] {
			agentSet[r.Agent] = true
			agg.Agents = append(agg.Agents, r.Agent)
		}
		if r.Model != "" && !modelSet[r.Model] {
			modelSet[r.Model] = true
			agg.Models = append(agg.Models, r.Model)
		}
		if r.SkillFingerprint != "" && !fpSet[r.SkillFingerprint] {
			fpSet[r.SkillFingerprint] = true
			agg.SkillFingerprints = append(agg.SkillFingerprints, r.SkillFingerprint)
		}
	}

	sort.Strings(agg.Agents)
	sort.Strings(agg.Models)
	sort.Strings(agg.SkillFingerprints)

	n := float64(len(runs))
	agg.MeanDurationMS = roundFloat(durSum / n)
	agg.MeanToolCalls = roundFloat(callsSum / n)
	agg.MeanCostUSD = math.Round((costSum/n)*10000) / 10000

	if agg.EvaluatedCount > 0 {
		mean := roundFloat(scoreSum / float64(agg.EvaluatedCount))
		agg.MeanScore = &mean
		agg.SuccessRate = roundFloat(float64(agg.PassCount) / float64(agg.EvaluatedCount) * 100.0)
	}
	if agg.TokensAvailableRuns > 0 {
		mt := roundFloat(tokSum / float64(agg.TokensAvailableRuns))
		agg.MeanTokens = &mt
	}
	for dim, sum := range dimSums {
		if c := dimCounts[dim]; c > 0 {
			agg.DimensionScores[dim] = roundFloat(sum / float64(c))
		}
	}
	return agg
}

func groupByScenarioKey(runs []evaluation.EvaluationRun, mode ComparisonMode, names map[string]string) map[string][]evaluation.EvaluationRun {
	grouped := make(map[string][]evaluation.EvaluationRun)
	for _, r := range runs {
		key := r.ScenarioID
		if key == "" {
			if mode == CompareRunVsRun {
				key = "ad_hoc_task"
				names[key] = "Ad-hoc Execution Comparison"
			} else if r.ScenarioName != "" {
				key = r.ScenarioName
			} else {
				key = "unscoped_scenario"
				names[key] = "Unscoped Execution"
			}
		} else if r.ScenarioName != "" && names[key] == "" {
			names[key] = r.ScenarioName
		}
		grouped[key] = append(grouped[key], r)
	}
	return grouped
}

func worstSecVerdict(runs []evaluation.EvaluationRun) string {
	worst := evaluation.SecurityClean
	for _, r := range runs {
		if r.SecurityVerdict == evaluation.SecurityViolation {
			return string(evaluation.SecurityViolation)
		}
		if r.SecurityVerdict == evaluation.SecurityWarning {
			worst = evaluation.SecurityWarning
		}
	}
	return string(worst)
}

func collectSet(runs []evaluation.EvaluationRun, fn func(evaluation.EvaluationRun) string) []string {
	m := make(map[string]bool)
	var out []string
	for _, r := range runs {
		v := fn(r)
		if v != "" && !m[v] {
			m[v] = true
			out = append(out, v)
		}
	}
	sort.Strings(out)
	return out
}

func setsOverlap(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	for _, x := range a {
		for _, y := range b {
			if x == y {
				return true
			}
		}
	}
	return false
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(a[i], b[i]) {
			return false
		}
	}
	return true
}

func roundFloat(v float64) float64 {
	return math.Round(v*100) / 100
}
