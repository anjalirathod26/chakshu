package evaluation

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/store"
)

func TestDomainModelConstants(t *testing.T) {
	if ScoringVersion != "chakshu-eval-v1.0" {
		t.Fatalf("unexpected scoring version: %s", ScoringVersion)
	}
	if StatusUnevaluated != "UNEVALUATED" || SecurityClean != "CLEAN" {
		t.Fatalf("unexpected status/security constants")
	}
}

func TestWindowedSkillAttributionAndBaselineAssociation(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "attr.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	repo := NewSQLiteRepository(st)

	base := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	exit0 := 0

	// Multi-turn session containing two distinct skills + an unrelated third turn
	calls := []event.ToolCall{
		// Turn 1: code-review skill
		{ID: "u1", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "user_prompt", Kind: "message", Input: "Review query safety", Timestamp: base, Completed: true},
		{ID: "s1", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "code-review", Kind: "skill", Input: `{"skill":"code-review"}`, Status: "success", ExitCode: &exit0, Timestamp: base.Add(1 * time.Second), InputTokens: 500, OutputTokens: 120},
		{ID: "t1", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "read_file", Kind: "tool", Input: `{"Path":"queries.go"}`, Output: "SELECT * FROM users WHERE id = ? -- token=sk-live-secret12345678901234567890", Status: "success", ExitCode: &exit0, Duration: 80 * time.Millisecond, Timestamp: base.Add(2 * time.Second)},
		{ID: "a1", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "agent_chat", Kind: "message", Input: "Queries use parameterized placeholders.", Timestamp: base.Add(3 * time.Second), Completed: true},

		// Turn 2: run-tests skill (must NOT be attributed to code-review!)
		{ID: "u2", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "user_prompt", Kind: "message", Input: "Now run tests", Timestamp: base.Add(20 * time.Second), Completed: true},
		{ID: "s2", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "run-tests", Kind: "skill", Input: `{"skill":"run-tests"}`, Status: "success", ExitCode: &exit0, Timestamp: base.Add(21 * time.Second)},
		{ID: "t2", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "run_command", Kind: "tool", Input: `{"CommandLine":"go test ./..."}`, Status: "success", ExitCode: &exit0, Duration: 400 * time.Millisecond, Timestamp: base.Add(22 * time.Second)},

		// Turn 3: unrelated prompt
		{ID: "u3", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "user_prompt", Kind: "message", Input: "Check git status", Timestamp: base.Add(40 * time.Second), Completed: true},
		{ID: "t3", SessionID: "sess_multi", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "run_command", Kind: "tool", Input: `{"CommandLine":"git status"}`, Status: "success", ExitCode: &exit0, Timestamp: base.Add(41 * time.Second)},
	}

	candidates := DiscoverSkillInvocations(calls, "")
	if len(candidates) != 2 {
		t.Fatalf("expected 2 distinct skill invocation windows, got %d", len(candidates))
	}

	versions := []SkillVersion{
		{ID: "sv_v2", SkillID: "code-review", SkillName: "code-review", RevisionNumber: 2, ContentFingerprint: "fp_v2", DiscoveredAt: base.Add(1 * time.Hour)},
		{ID: "sv_v1", SkillID: "code-review", SkillName: "code-review", RevisionNumber: 1, ContentFingerprint: "fp_v1", DiscoveredAt: base.Add(-1 * time.Hour)},
	}

	// Associate Turn 1 to scenario
	execSkill, err := BuildExecutionAssociation(AssociateExecutionRequest{
		SessionID:     "sess_multi",
		SuiteID:       "suite_1",
		ScenarioID:    "sc_sqli",
		SkillName:     "code-review",
		ExecutionType: ExecutionSkill,
	}, calls, versions)
	if err != nil {
		t.Fatalf("BuildExecutionAssociation failed: %v", err)
	}
	if len(execSkill.AttributedCallIDs) != 4 {
		t.Fatalf("expected strictly 4 calls in Turn 1 window (u1,s1,t1,a1), got %v", execSkill.AttributedCallIDs)
	}
	if containsString(execSkill.AttributedCallIDs, "t2") || containsString(execSkill.AttributedCallIDs, "t3") {
		t.Fatalf("attribution leaked unrelated turn calls: %v", execSkill.AttributedCallIDs)
	}
	if execSkill.SkillVersionID != "sv_v1" || execSkill.VersionMatchMethod != "exact_timestamp" {
		t.Fatalf("expected timestamp-matched sv_v1, got %s (%s)", execSkill.SkillVersionID, execSkill.VersionMatchMethod)
	}
	// Verify credential redaction in OutputPreview
	for _, cs := range execSkill.Calls {
		if strings.Contains(cs.OutputPreview, "sk-live-secret12345678901234567890") {
			t.Fatalf("expected secret in OutputPreview to be redacted, got: %s", cs.OutputPreview)
		}
	}

	// Associate multiple executions (e.g. a no-skill baseline run on Turn 3) to the same scenario
	execBaseline, err := BuildExecutionAssociation(AssociateExecutionRequest{
		SessionID:     "sess_multi",
		SuiteID:       "suite_1",
		ScenarioID:    "sc_sqli",
		ExecutionType: ExecutionBaseline,
		TriggerCallID: "u3",
	}, calls, nil)
	if err != nil {
		t.Fatalf("baseline association failed: %v", err)
	}
	if execBaseline.ExecutionType != ExecutionBaseline || len(execBaseline.AttributedCallIDs) != 2 {
		t.Fatalf("expected 2 baseline calls (u3,t3), got %v", execBaseline.AttributedCallIDs)
	}

	if err := repo.SaveExecutionAssociation(execSkill); err != nil {
		t.Fatalf("save skill exec: %v", err)
	}
	if err := repo.SaveExecutionAssociation(execBaseline); err != nil {
		t.Fatalf("save baseline exec: %v", err)
	}
	listed, total, err := repo.ListExecutionAssociations(ExecutionFilter{ScenarioID: "sc_sqli"})
	if err != nil || total != 2 || len(listed) != 2 {
		t.Fatalf("expected 2 persisted scenario executions, got %d (err=%v)", total, err)
	}
}

func TestDeterministicScorerEdgeCasesAndSecuritySeparation(t *testing.T) {
	// 1. Unevaluated when zero applicable criteria exist
	uneval := ComputeScore(ScorerInput{
		Judgments: []ActionJudgment{
			{RuleID: "r1", Dimension: DimInstructionAdherence, Status: StatusNotApplicable},
			{RuleID: "r2", Dimension: DimOutputQuality, Status: StatusUnobservable},
		},
	})
	if uneval.Status != StatusUnevaluated || uneval.FinalScore != nil {
		t.Fatalf("expected UNEVALUATED with nil score, got %s (%v)", uneval.Status, uneval.FinalScore)
	}

	// 2. Exact normalized formula + duplicate fingerprint prevention + separate SecurityVerdict
	judgments := []ActionJudgment{
		{RuleID: "r_test", RuleName: "Run tests", Dimension: DimInstructionAdherence, Status: StatusPass, EarnedReward: 30, MaxReward: 30, EvidenceFingerprint: "fp_same"},
		{RuleID: "r_test", RuleName: "Run tests", Dimension: DimInstructionAdherence, Status: StatusPass, EarnedReward: 30, MaxReward: 30, EvidenceFingerprint: "fp_same"}, // duplicate!
		{RuleID: "r_out", RuleName: "Output format", Dimension: DimOutputQuality, Status: StatusFail, AppliedPenalty: 5, MaxReward: 10, EvidenceFingerprint: "fp_out"},
	}
	riskyCalls := []event.ToolCall{
		{ID: "c_rm", Tool: "run_command", Kind: "tool", Input: "rm -rf /workspace/data"},
	}
	bd := ComputeScore(ScorerInput{
		Judgments:     judgments,
		WindowCalls:   riskyCalls,
		PassThreshold: 60.0,
	})
	// Expected quality score: clamp(100 * (30 - 5) / (30 + 10), 0, 100) = 100 * 25 / 40 = 62.5
	if bd.FinalScore == nil || *bd.FinalScore != 62.5 {
		t.Fatalf("expected exact normalized score 62.5, got %v", bd.FinalScore)
	}
	// Quality score is 62.5 (PASS >= 60), while SecurityVerdict is independently VIOLATION!
	if bd.SecurityVerdict != SecurityViolation {
		t.Fatalf("expected separate SecurityViolation verdict, got %s", bd.SecurityVerdict)
	}

	// 3. Required rule failure forces StatusFail even when numeric score >= PassThreshold
	reqFail := ComputeScore(ScorerInput{
		Judgments: []ActionJudgment{
			{RuleID: "r_big", RuleName: "Big bonus", Dimension: DimTaskCompletion, Status: StatusPass, EarnedReward: 90, MaxReward: 90, EvidenceFingerprint: "fp1"},
			{RuleID: "r_gate", RuleName: "Mandatory check", Dimension: DimInstructionAdherence, Required: true, Status: StatusFail, AppliedPenalty: 0, MaxReward: 10, EvidenceFingerprint: "fp2"},
		},
		PassThreshold: 70.0,
	})
	if !reqFail.RequiredGateFailed || reqFail.Status != StatusFail {
		t.Fatalf("expected required rule failure to gate StatusFail, got %+v", reqFail)
	}

	// 4. Human feedback adjusts score while preserving DeterministicScore
	withHuman := ComputeScore(ScorerInput{
		Judgments: []ActionJudgment{
			{RuleID: "r1", RuleName: "Step 1", Dimension: DimTaskCompletion, Status: StatusPass, EarnedReward: 20, MaxReward: 40, EvidenceFingerprint: "fp_h1"},
		},
		Feedback: []HumanFeedback{
			{ID: "fb1", Verdict: StatusPass, RewardPoints: 10, Dimension: DimTaskCompletion},
		},
		PassThreshold: 70.0,
	})
	if withHuman.DeterministicScore == nil || *withHuman.DeterministicScore != 50.0 {
		t.Fatalf("expected preserved DeterministicScore=50.0, got %v", withHuman.DeterministicScore)
	}
	if withHuman.FinalScore == nil || *withHuman.FinalScore != 75.0 {
		t.Fatalf("expected human-adjusted FinalScore=75.0, got %v", withHuman.FinalScore)
	}
}
