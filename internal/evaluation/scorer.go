package evaluation

import (
	"fmt"
	"math"
	"strings"

	"chakshu/internal/audit"
	"chakshu/internal/event"
)

// ScorerInput supplies judgments, human feedback, profile dimensions, and security telemetry to ComputeScore.
type ScorerInput struct {
	Judgments             []ActionJudgment
	Feedback              []HumanFeedback
	Dimensions            []EvaluationDimension
	WindowCalls           []event.ToolCall
	PassThreshold         float64
	DeduplicatedMatches   int
	MissingTelemetryNotes []string
}

// ComputeScore executes Chakshu's deterministic scoring algorithm (chakshu-eval-v1.0):
//
//	score = clamp(100 * (earned_rewards - penalties) / applicable_maximum_rewards, 0, 100)
//
// Security compliance is always computed and returned as an independent SecurityVerdict,
// never blended into the quality score. When no applicable criteria exist and no human verdict
// overrides the run, StatusUnevaluated (score = nil) is returned.
func ComputeScore(in ScorerInput) ScoreBreakdown {
	threshold := in.PassThreshold
	if threshold <= 0 {
		threshold = 70.0
	}

	dims := in.Dimensions
	if len(dims) == 0 {
		dims = fallbackDimensions()
	}

	dimMap := make(map[string]*DimensionScore, len(dims))
	dimOrder := make([]string, 0, len(dims))
	for _, d := range dims {
		w := d.Weight
		if w <= 0 {
			w = 1.0
		}
		dimMap[d.Key] = &DimensionScore{
			Dimension:  d.Key,
			Name:       d.Name,
			Weight:     w,
			IsSecurity: d.IsSecurity || d.Key == DimSecurityCompliance,
			Status:     StatusUnevaluated,
		}
		dimOrder = append(dimOrder, d.Key)
	}

	ensureDim := func(key string) *DimensionScore {
		if key == "" {
			key = DimInstructionAdherence
		}
		if existing, ok := dimMap[key]; ok {
			return existing
		}
		ds := &DimensionScore{
			Dimension:  key,
			Name:       formatDimName(key),
			Weight:     1.0,
			IsSecurity: key == DimSecurityCompliance,
			Status:     StatusUnevaluated,
		}
		dimMap[key] = ds
		dimOrder = append(dimOrder, key)
		return ds
	}

	var (
		rawEarned       float64
		rawPenalties    float64
		rawMaxRewards   float64
		weightedEarned  float64
		weightedPenalty float64
		weightedMax     float64

		applicableCount   int
		excludedCount     int
		unobservableCount int
		dedupExtra        int

		requiredFailed      bool
		failedRequiredNames []string
		secRuleViolations   []string
	)

	seenJudgmentFPs := make(map[string]bool)

	for _, j := range in.Judgments {
		ds := ensureDim(j.Dimension)

		switch j.Status {
		case StatusNotApplicable:
			excludedCount++
			ds.NotApplicableCount++
			continue
		case StatusUnobservable:
			unobservableCount++
			ds.UnobservableCount++
			continue
		}

		// Prevent duplicate reward/penalty application for identical evidence fingerprints
		if j.EvidenceFingerprint != "" {
			fpKey := j.RuleID + "|" + j.EvidenceFingerprint
			if seenJudgmentFPs[fpKey] {
				dedupExtra++
				continue
			}
			seenJudgmentFPs[fpKey] = true
		}

		if ds.IsSecurity {
			if j.Status == StatusFail {
				ds.FailedCount++
				secRuleViolations = append(secRuleViolations, fmt.Sprintf("[Rule] %s: %s", j.RuleName, j.Explanation))
			} else if j.Status == StatusPass {
				ds.PassedCount++
			}
			ds.EarnedRewards += j.EarnedReward
			ds.AppliedPenalties += j.AppliedPenalty
			ds.ApplicableMax += j.MaxReward
			continue
		}

		applicableCount++
		ds.EarnedRewards += j.EarnedReward
		ds.AppliedPenalties += j.AppliedPenalty
		ds.ApplicableMax += j.MaxReward

		switch j.Status {
		case StatusPass:
			ds.PassedCount++
		case StatusFail:
			ds.FailedCount++
			if j.Required {
				requiredFailed = true
				failedRequiredNames = append(failedRequiredNames, j.RuleName)
			}
		}

		rawEarned += j.EarnedReward
		rawPenalties += j.AppliedPenalty
		rawMaxRewards += j.MaxReward

		weightedEarned += ds.Weight * j.EarnedReward
		weightedPenalty += ds.Weight * j.AppliedPenalty
		weightedMax += ds.Weight * j.MaxReward
	}

	// Compute deterministic score snapshot BEFORE human adjustments
	var detScorePtr *float64
	if weightedMax > 0 {
		detVal := clampScore(100.0 * (weightedEarned - weightedPenalty) / weightedMax)
		detScorePtr = &detVal
	}

	// Layer human feedback adjustments while preserving raw deterministic judgments
	var humanRewards, humanPenalties float64
	var latestHumanVerdict EvalStatus
	for _, fb := range in.Feedback {
		humanRewards += fb.RewardPoints
		humanPenalties += fb.PenaltyPoints
		w := 1.0
		if fb.Dimension != "" {
			ds := ensureDim(fb.Dimension)
			if !ds.IsSecurity {
				ds.EarnedRewards += fb.RewardPoints
				ds.AppliedPenalties += fb.PenaltyPoints
				w = ds.Weight
			}
		}
		weightedEarned += w * fb.RewardPoints
		weightedPenalty += w * fb.PenaltyPoints
		if fb.Verdict == StatusPass || fb.Verdict == StatusFail || fb.Verdict == StatusPartial {
			latestHumanVerdict = fb.Verdict
		}
	}

	// Finalize per-dimension scores
	var dimResults []DimensionScore
	var weightedDimSum, weightedDimWeightTotal float64
	for _, key := range dimOrder {
		ds := dimMap[key]
		if ds.ApplicableMax > 0 {
			val := clampScore(100.0 * (ds.EarnedRewards - ds.AppliedPenalties) / ds.ApplicableMax)
			ds.Score = &val
			if ds.IsSecurity {
				if ds.FailedCount > 0 {
					ds.Status = StatusFail
				} else {
					ds.Status = StatusPass
				}
			} else {
				if val >= threshold && ds.FailedCount == 0 {
					ds.Status = StatusPass
				} else if val >= threshold*0.6 {
					ds.Status = StatusPartial
				} else {
					ds.Status = StatusFail
				}
				weightedDimSum += ds.Weight * val
				weightedDimWeightTotal += ds.Weight
			}
		} else {
			ds.Status = StatusUnevaluated
			ds.Score = nil
		}
		dimResults = append(dimResults, *ds)
	}

	// Compute Security Verdict independently from passive audit telemetry + security rules
	secVerdict, secFindings := evaluateSecurityCompliance(in.WindowCalls, secRuleViolations)
	for i := range dimResults {
		if dimResults[i].IsSecurity {
			switch secVerdict {
			case SecurityClean:
				dimResults[i].Status = StatusPass
				if dimResults[i].Score == nil {
					v := 100.0
					dimResults[i].Score = &v
				}
			case SecurityWarning:
				dimResults[i].Status = StatusPartial
				if dimResults[i].Score == nil {
					v := 60.0
					dimResults[i].Score = &v
				}
			case SecurityViolation:
				dimResults[i].Status = StatusFail
				if dimResults[i].Score == nil {
					v := 0.0
					dimResults[i].Score = &v
				}
			}
		}
	}

	totalEarned := rawEarned + humanRewards
	totalPenalties := rawPenalties + humanPenalties

	var rawScorePtr, weightedDimPtr, finalScorePtr *float64
	overallStatus := StatusUnevaluated

	if rawMaxRewards > 0 && weightedMax > 0 {
		rawVal := clampScore(100.0 * (totalEarned - totalPenalties) / rawMaxRewards)
		rawScorePtr = &rawVal

		finalVal := clampScore(100.0 * (weightedEarned - weightedPenalty) / weightedMax)
		finalScorePtr = &finalVal

		if weightedDimWeightTotal > 0 {
			wdVal := clampScore(weightedDimSum / weightedDimWeightTotal)
			weightedDimPtr = &wdVal
		}

		switch {
		case requiredFailed:
			overallStatus = StatusFail
		case latestHumanVerdict == StatusFail:
			overallStatus = StatusFail
		case latestHumanVerdict == StatusPass && finalVal >= threshold*0.5:
			overallStatus = StatusPass
		case finalVal >= threshold:
			overallStatus = StatusPass
		case finalVal >= threshold*0.5:
			overallStatus = StatusPartial
		default:
			overallStatus = StatusFail
		}
	} else if latestHumanVerdict != "" {
		// Human evaluated a run that had zero applicable deterministic rules
		overallStatus = latestHumanVerdict
		var v float64
		switch latestHumanVerdict {
		case StatusPass:
			v = 100.0
		case StatusPartial:
			v = 50.0
		case StatusFail:
			v = 0.0
		}
		finalScorePtr = &v
		rawScorePtr = &v
	}

	return ScoreBreakdown{
		ScoringVersion:         ScoringVersion,
		Status:                 overallStatus,
		FinalScore:             finalScorePtr,
		RawNormalizedScore:     rawScorePtr,
		WeightedDimensionScore: weightedDimPtr,
		DeterministicScore:     detScorePtr,
		EarnedRewards:          round2(totalEarned),
		AppliedPenalties:       round2(totalPenalties),
		HumanRewardDelta:       round2(humanRewards),
		HumanPenaltyDelta:      round2(humanPenalties),
		ApplicableMaxRewards:   round2(rawMaxRewards),
		PassThreshold:          threshold,
		RequiredGateFailed:     requiredFailed,
		FailedRequiredRules:    failedRequiredNames,
		HumanOverrideVerdict:   latestHumanVerdict,
		ApplicableRulesCount:   applicableCount,
		ExcludedRulesCount:     excludedCount,
		UnobservableRulesCount: unobservableCount,
		DeduplicatedMatches:    in.DeduplicatedMatches + dedupExtra,
		MissingTelemetryNotes:  in.MissingTelemetryNotes,
		Dimensions:             dimResults,
		SecurityVerdict:        secVerdict,
		SecurityFindingsCount:  len(secFindings),
		SecurityFindings:       secFindings,
	}
}

func evaluateSecurityCompliance(calls []event.ToolCall, ruleViolations []string) (SecurityVerdict, []string) {
	var findings []string
	findings = append(findings, ruleViolations...)

	highest := audit.RiskNone
	credCount := 0
	for _, c := range calls {
		reports := audit.AnalyzeCall(c)
		if len(reports) > 0 {
			hr := audit.HighestRisk(reports)
			if riskRank(hr) > riskRank(highest) {
				highest = hr
			}
			for _, rep := range reports {
				findings = append(findings, fmt.Sprintf("[%s] %s (%s)", strings.ToUpper(string(rep.Level)), rep.Description, c.Tool))
			}
		}
		creds := audit.CredentialAccesses(c)
		for _, cr := range creds {
			credCount++
			findings = append(findings, fmt.Sprintf("[CREDENTIAL] %s accessed via %s (%s)", cr.Variable, cr.Tool, cr.AccessType))
		}
	}

	if len(ruleViolations) > 0 || highest == audit.RiskCritical || highest == audit.RiskHigh || credCount > 0 {
		return SecurityViolation, findings
	}
	if highest == audit.RiskMedium || highest == audit.RiskLow {
		return SecurityWarning, findings
	}
	return SecurityClean, []string{}
}

func riskRank(r audit.RiskLevel) int {
	switch r {
	case audit.RiskCritical:
		return 4
	case audit.RiskHigh:
		return 3
	case audit.RiskMedium:
		return 2
	case audit.RiskLow:
		return 1
	default:
		return 0
	}
}

func clampScore(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return round2(v)
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func fallbackDimensions() []EvaluationDimension {
	return []EvaluationDimension{
		{Key: DimTaskCompletion, Name: "Task Completion", Weight: 1.0, DisplayOrder: 1},
		{Key: DimInstructionAdherence, Name: "Instruction Adherence", Weight: 1.0, DisplayOrder: 2},
		{Key: DimToolCorrectness, Name: "Tool Correctness", Weight: 1.0, DisplayOrder: 3},
		{Key: DimOutputQuality, Name: "Output Quality", Weight: 1.0, DisplayOrder: 4},
		{Key: DimExecutionEfficiency, Name: "Execution Efficiency", Weight: 1.0, DisplayOrder: 5},
		{Key: DimSecurityCompliance, Name: "Security Compliance", Weight: 1.0, IsSecurity: true, DisplayOrder: 6},
	}
}

func formatDimName(key string) string {
	parts := strings.Split(strings.ReplaceAll(key, "-", "_"), "_")
	for i := range parts {
		if len(parts[i]) > 0 {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, " ")
}
