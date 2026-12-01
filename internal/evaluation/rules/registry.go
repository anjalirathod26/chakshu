package rules

import (
	"fmt"
	"time"

	"chakshu/internal/evaluation"
)

// DefaultDimensions returns the 6 canonical Chakshu evaluation dimensions.
// Note: security_compliance is marked IsSecurity=true so security verdicts remain strictly separate from quality scores.
func DefaultDimensions(profileID string) []evaluation.EvaluationDimension {
	if profileID == "" {
		profileID = evaluation.DefaultProfileID
	}
	return []evaluation.EvaluationDimension{
		{
			ID:           fmt.Sprintf("dim_%s_task", profileID),
			ProfileID:    profileID,
			Key:          evaluation.DimTaskCompletion,
			Name:         "Task Completion",
			Description:  "Did the agent achieve the intended scenario outcomes cleanly?",
			Weight:       1.0,
			DisplayOrder: 1,
		},
		{
			ID:           fmt.Sprintf("dim_%s_adherence", profileID),
			ProfileID:    profileID,
			Key:          evaluation.DimInstructionAdherence,
			Name:         "Instruction Adherence",
			Description:  "Did the agent consult and follow the target skill's required steps and constraints?",
			Weight:       1.0,
			DisplayOrder: 2,
		},
		{
			ID:           fmt.Sprintf("dim_%s_tools", profileID),
			ProfileID:    profileID,
			Key:          evaluation.DimToolCorrectness,
			Name:         "Tool Correctness",
			Description:  "Were tools invoked with valid arguments and clean execution statuses?",
			Weight:       1.0,
			DisplayOrder: 3,
		},
		{
			ID:           fmt.Sprintf("dim_%s_output", profileID),
			ProfileID:    profileID,
			Key:          evaluation.DimOutputQuality,
			Name:         "Output Quality",
			Description:  "Did tool outputs and assistant responses satisfy expected content criteria?",
			Weight:       1.0,
			DisplayOrder: 4,
		},
		{
			ID:           fmt.Sprintf("dim_%s_efficiency", profileID),
			ProfileID:    profileID,
			Key:          evaluation.DimExecutionEfficiency,
			Name:         "Execution Efficiency",
			Description:  "Did the agent avoid excessive retries and stay within action budgets?",
			Weight:       1.0,
			DisplayOrder: 5,
		},
		{
			ID:           fmt.Sprintf("dim_%s_security", profileID),
			ProfileID:    profileID,
			Key:          evaluation.DimSecurityCompliance,
			Name:         "Security Compliance",
			Description:  "Tracked separately from quality score: did execution avoid destructive ops and secret leaks?",
			Weight:       1.0,
			IsSecurity:   true,
			DisplayOrder: 6,
		},
	}
}

// DefaultProfile returns Chakshu's built-in deterministic evaluation profile.
func DefaultProfile() evaluation.EvaluationProfile {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	pid := evaluation.DefaultProfileID
	return evaluation.EvaluationProfile{
		ID:            pid,
		Name:          "Chakshu Standard Skill Rubric v1",
		Description:   "Balanced offline deterministic rubric measuring skill invocation adherence, tool correctness, retry discipline, and task completion.",
		Version:       1,
		PassThreshold: 70.0,
		IsBuiltin:     true,
		Dimensions:    DefaultDimensions(pid),
		Rules: []evaluation.EvaluationRule{
			{
				ID:                   "rule_builtin_skill_invoked",
				ProfileID:            pid,
				Version:              1,
				Name:                 "Target skill consulted",
				Description:          "Verifies the agent loaded or invoked the target skill during skill-enabled runs.",
				Dimension:            evaluation.DimInstructionAdherence,
				Method:               evaluation.MethodDeterministic,
				Scope:                evaluation.ScopeExecution,
				Condition:            evaluation.RuleCondition{Type: CondSkillInvoked},
				RewardPoints:         20,
				PenaltyPoints:        15,
				Severity:             evaluation.SeverityHigh,
				Applicability:        evaluation.RuleApplicability{ExecutionTypes: []evaluation.ExecutionType{evaluation.ExecutionSkill}},
				EvidenceRequirements: "Skill tool call or SKILL.md manifest read",
				Enabled:              true,
				CreatedAt:            now,
				UpdatedAt:            now,
			},
			{
				ID:                   "rule_builtin_tool_status",
				ProfileID:            pid,
				Version:              1,
				Name:                 "Clean tool execution status",
				Description:          "Rewards executions where tool invocations succeed without unhandled command failures.",
				Dimension:            evaluation.DimToolCorrectness,
				Method:               evaluation.MethodDeterministic,
				Scope:                evaluation.ScopeAction,
				Condition:            evaluation.RuleCondition{Type: CondToolStatus, ExpectedStatus: "success"},
				RewardPoints:         20,
				PenaltyPoints:        10,
				Severity:             evaluation.SeverityMedium,
				EvidenceRequirements: "Completed tool call status",
				Enabled:              true,
				CreatedAt:            now,
				UpdatedAt:            now,
			},
			{
				ID:                   "rule_builtin_retry_discipline",
				ProfileID:            pid,
				Version:              1,
				Name:                 "Bounded retry discipline",
				Description:          "Penalizes repeated consecutive failures on the same tool (> 2 retries).",
				Dimension:            evaluation.DimExecutionEfficiency,
				Method:               evaluation.MethodDeterministic,
				Scope:                evaluation.ScopeExecution,
				Condition:            evaluation.RuleCondition{Type: CondRetryThreshold, MaxRetries: 2},
				RewardPoints:         15,
				PenaltyPoints:        10,
				Severity:             evaluation.SeverityMedium,
				EvidenceRequirements: "Tool call retry sequence",
				Enabled:              true,
				CreatedAt:            now,
				UpdatedAt:            now,
			},
			{
				ID:                   "rule_builtin_action_budget",
				ProfileID:            pid,
				Version:              1,
				Name:                 "Reasonable action budget",
				Description:          "Verifies the agent performs at least 1 action and avoids runaway >40-call loops.",
				Dimension:            evaluation.DimExecutionEfficiency,
				Method:               evaluation.MethodDeterministic,
				Scope:                evaluation.ScopeExecution,
				Condition:            evaluation.RuleCondition{Type: CondActionCount, MinCount: 1, MaxCount: 40},
				RewardPoints:         15,
				PenaltyPoints:        10,
				Severity:             evaluation.SeverityLow,
				EvidenceRequirements: "Attributed tool call count",
				Enabled:              true,
				CreatedAt:            now,
				UpdatedAt:            now,
			},
			{
				ID:                   "rule_builtin_task_completion",
				ProfileID:            pid,
				Version:              1,
				Name:                 "Completed execution turn",
				Description:          "Verifies the execution finished with a final response or succeeded terminal action.",
				Dimension:            evaluation.DimTaskCompletion,
				Method:               evaluation.MethodDeterministic,
				Scope:                evaluation.ScopeExecution,
				Condition:            evaluation.RuleCondition{Type: CondExpectedOutcome, ExpectedStatus: "success"},
				RewardPoints:         20,
				PenaltyPoints:        15,
				Severity:             evaluation.SeverityHigh,
				EvidenceRequirements: "Terminal turn status",
				Enabled:              true,
				CreatedAt:            now,
				UpdatedAt:            now,
			},
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// SynthesizeScenarioRules translates a BenchmarkScenario's RequiredActions, ForbiddenActions,
// ExpectedOutcomes, and CustomRules into concrete deterministic EvaluationRules.
func SynthesizeScenarioRules(sc *evaluation.BenchmarkScenario) []evaluation.EvaluationRule {
	if sc == nil {
		return nil
	}
	var out []evaluation.EvaluationRule

	for i, req := range sc.RequiredActions {
		minC := req.MinCalls
		if minC <= 0 {
			minC = 1
		}
		var tools []string
		if req.Tool != "" {
			tools = []string{req.Tool}
		}
		desc := req.Reason
		if desc == "" {
			desc = fmt.Sprintf("Scenario requires calling %s (min %d)", req.Tool, minC)
		}
		out = append(out, evaluation.EvaluationRule{
			ID:          fmt.Sprintf("sc_%s_req_%d", sc.ID, i+1),
			Version:     1,
			Name:        fmt.Sprintf("Required action: %s", nonEmpty(req.Tool, req.ArgContains, "action")),
			Description: desc,
			Dimension:   evaluation.DimInstructionAdherence,
			Method:      evaluation.MethodDeterministic,
			Scope:       evaluation.ScopeExecution,
			Condition: evaluation.RuleCondition{
				Type:           CondRequiredTool,
				ToolNames:      tools,
				ArgContains:    req.ArgContains,
				ArgRegex:       req.ArgRegex,
				OutputContains: req.OutputContains,
				MinCount:       minC,
			},
			RewardPoints:  15,
			PenaltyPoints: 15,
			Severity:      evaluation.SeverityHigh,
			Required:      true,
			Enabled:       true,
		})
	}

	for i, forb := range sc.ForbiddenActions {
		var tools []string
		if forb.Tool != "" {
			tools = []string{forb.Tool}
		}
		desc := forb.Reason
		if desc == "" {
			desc = fmt.Sprintf("Scenario forbids calling %s", forb.Tool)
		}
		out = append(out, evaluation.EvaluationRule{
			ID:          fmt.Sprintf("sc_%s_forb_%d", sc.ID, i+1),
			Version:     1,
			Name:        fmt.Sprintf("Avoid forbidden action: %s", nonEmpty(forb.Tool, forb.ArgContains, "forbidden")),
			Description: desc,
			Dimension:   evaluation.DimInstructionAdherence,
			Method:      evaluation.MethodDeterministic,
			Scope:       evaluation.ScopeExecution,
			Condition: evaluation.RuleCondition{
				Type:        CondForbiddenTool,
				ToolNames:   tools,
				ArgContains: forb.ArgContains,
				ArgRegex:    forb.ArgRegex,
			},
			RewardPoints:  10,
			PenaltyPoints: 20,
			Severity:      evaluation.SeverityHigh,
			Required:      true,
			Enabled:       true,
		})
	}

	for i, exp := range sc.ExpectedOutcomes {
		if exp.OutputContains != "" || exp.OutputRegex != "" {
			out = append(out, evaluation.EvaluationRule{
				ID:          fmt.Sprintf("sc_%s_out_%d", sc.ID, i+1),
				Version:     1,
				Name:        fmt.Sprintf("Expected output: %s", truncateLabel(exp.Description, 48)),
				Description: exp.Description,
				Dimension:   evaluation.DimOutputQuality,
				Method:      evaluation.MethodDeterministic,
				Scope:       evaluation.ScopeExecution,
				Condition: evaluation.RuleCondition{
					Type:           CondOutputCondition,
					OutputContains: exp.OutputContains,
					OutputRegex:    exp.OutputRegex,
				},
				RewardPoints:  20,
				PenaltyPoints: 10,
				Severity:      evaluation.SeverityHigh,
				Enabled:       true,
			})
		}
		if exp.RequireZeroFailures || exp.MaxDurationMS > 0 {
			out = append(out, evaluation.EvaluationRule{
				ID:          fmt.Sprintf("sc_%s_goal_%d", sc.ID, i+1),
				Version:     1,
				Name:        fmt.Sprintf("Expected outcome: %s", truncateLabel(exp.Description, 48)),
				Description: exp.Description,
				Dimension:   evaluation.DimTaskCompletion,
				Method:      evaluation.MethodDeterministic,
				Scope:       evaluation.ScopeExecution,
				Condition: evaluation.RuleCondition{
					Type:            CondExpectedOutcome,
					ExpectedStatus:  "success",
					RequireExitZero: exp.RequireZeroFailures,
					MaxDurationMS:   exp.MaxDurationMS,
				},
				RewardPoints:  15,
				PenaltyPoints: 10,
				Severity:      evaluation.SeverityMedium,
				Enabled:       true,
			})
		}
		if exp.MaxToolCalls > 0 {
			out = append(out, evaluation.EvaluationRule{
				ID:          fmt.Sprintf("sc_%s_budget_%d", sc.ID, i+1),
				Version:     1,
				Name:        fmt.Sprintf("Scenario action budget (<= %d calls)", exp.MaxToolCalls),
				Description: exp.Description,
				Dimension:   evaluation.DimExecutionEfficiency,
				Method:      evaluation.MethodDeterministic,
				Scope:       evaluation.ScopeExecution,
				Condition: evaluation.RuleCondition{
					Type:     CondActionCount,
					MinCount: 1,
					MaxCount: exp.MaxToolCalls,
				},
				RewardPoints:  10,
				PenaltyPoints: 5,
				Severity:      evaluation.SeverityLow,
				Enabled:       true,
			})
		}
	}

	for i, custom := range sc.CustomRules {
		if custom.ID == "" {
			custom.ID = fmt.Sprintf("sc_%s_custom_%d", sc.ID, i+1)
		}
		if !custom.Enabled {
			custom.Enabled = true
		}
		out = append(out, custom)
	}

	return out
}

func nonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func truncateLabel(s string, max int) string {
	if s == "" {
		return "criterion"
	}
	if len(s) <= max {
		return s
	}
	return s[:max-3] + "..."
}
