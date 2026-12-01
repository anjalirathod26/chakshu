package rules

import (
	"testing"
	"time"

	"chakshu/internal/evaluation"
	"chakshu/internal/event"
)

func TestDeterministicRulesDeduplicationApplicabilityAndUnobservable(t *testing.T) {
	now := time.Now().UTC()
	exit0 := 0

	// 1. Cross-agent tool matching + duplicate call capping + unobservable output handling
	windowCalls := []event.ToolCall{
		{ID: "c1", Agent: "codex", Tool: "exec_command", Kind: "tool", Input: `go test -race ./...`, Status: "success", ExitCode: &exit0, Timestamp: now},
		{ID: "c2", Agent: "codex", Tool: "exec_command", Kind: "tool", Input: `go test -race ./...`, Status: "success", ExitCode: &exit0, Timestamp: now.Add(time.Second)},
		{ID: "c3", Agent: "codex", Tool: "exec_command", Kind: "tool", Input: `go test -race ./...`, Status: "success", ExitCode: &exit0, Timestamp: now.Add(2 * time.Second)},
		{ID: "c4", Agent: "codex", Tool: "exec_command", Kind: "tool", Input: `go test -race ./...`, Status: "success", ExitCode: &exit0, Timestamp: now.Add(3 * time.Second)},
	}

	rulesList := []evaluation.EvaluationRule{
		{
			ID:           "r_req_test",
			Name:         "Required test execution",
			Dimension:    evaluation.DimInstructionAdherence,
			Method:       evaluation.MethodDeterministic,
			Scope:        evaluation.ScopeExecution,
			Condition:    evaluation.RuleCondition{Type: CondRequiredTool, ToolNames: []string{"run_command"}, ArgContains: "go test", MinCount: 1},
			RewardPoints: 15, PenaltyPoints: 15, Severity: evaluation.SeverityHigh, Required: true, Enabled: true,
		},
		{
			ID:            "r_skill_only",
			Name:          "Skill consulted",
			Dimension:     evaluation.DimInstructionAdherence,
			Method:        evaluation.MethodDeterministic,
			Scope:         evaluation.ScopeExecution,
			Condition:     evaluation.RuleCondition{Type: CondSkillInvoked},
			Applicability: evaluation.RuleApplicability{ExecutionTypes: []evaluation.ExecutionType{evaluation.ExecutionSkill}},
			RewardPoints:  20, PenaltyPoints: 15, Enabled: true,
		},
		{
			ID:           "r_unobservable_out",
			Name:         "Output contains summary",
			Dimension:    evaluation.DimOutputQuality,
			Method:       evaluation.MethodDeterministic,
			Scope:        evaluation.ScopeExecution,
			Condition:    evaluation.RuleCondition{Type: CondOutputCondition, OutputContains: "PASS"},
			RewardPoints: 10, PenaltyPoints: 10, Enabled: true,
		},
	}

	ctx := EvalContext{
		RunID: "run_test_1",
		Execution: evaluation.ExecutionAssociation{
			ID:            "exec_base_1",
			ExecutionType: evaluation.ExecutionBaseline, // baseline run!
			Agent:         "codex",
		},
		WindowCalls: windowCalls,
		TargetSkill: "run-tests",
		Now:         now,
	}

	res := EvaluateAll(rulesList, ctx)
	if len(res.Judgments) != 3 {
		t.Fatalf("expected 3 judgments, got %d", len(res.Judgments))
	}

	// Required tool matched Codex's exec_command via cross-agent tool family, and capped reward at 15 (not 4*15=60!)
	if res.Judgments[0].Status != evaluation.StatusPass || res.Judgments[0].EarnedReward != 15 {
		t.Fatalf("expected PASS with capped reward 15, got %+v", res.Judgments[0])
	}
	if res.DeduplicatedMatches == 0 {
		t.Fatalf("expected repeated identical calls to increment DeduplicatedMatches")
	}

	// Skill-only rule must be NOT_APPLICABLE on baseline run
	if res.Judgments[1].Status != evaluation.StatusNotApplicable || res.Judgments[1].MaxReward != 0 {
		t.Fatalf("expected NOT_APPLICABLE with 0 MaxReward on baseline, got %+v", res.Judgments[1])
	}

	// Empty outputs across all calls must produce UNOBSERVABLE, NOT a false failure penalty!
	if res.Judgments[2].Status != evaluation.StatusUnobservable || res.Judgments[2].AppliedPenalty != 0 {
		t.Fatalf("expected UNOBSERVABLE with 0 penalty when output telemetry absent, got %+v", res.Judgments[2])
	}
}
