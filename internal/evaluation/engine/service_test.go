package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/evaluation"
	"chakshu/internal/evaluation/benchmark"
	"chakshu/internal/evaluation/human"
	"chakshu/internal/event"
	"chakshu/internal/skill"
	"chakshu/internal/store"
)

func TestEndToEndLifecycleHistoricalImmutabilityAndComparison(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "engine.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// 1. Discover skill v1
	skillDir := filepath.Join(tmp, "ws", ".agents", "skills", "run-tests")
	_ = os.MkdirAll(skillDir, 0o755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: run-tests\nversion: 1.0.0\n---\n# Run Tests\nRun go test -race ./...\n"), 0o644)
	_, err = skill.ScanAndCatalogSkillsInRoots(st, []string{filepath.Join(tmp, "ws", ".agents", "skills")})
	if err != nil {
		t.Fatalf("scan skills: %v", err)
	}

	svc := New(st)

	// 2. Create BenchmarkSuite
	suite, err := svc.Benchmarks.CreateSuite(evaluation.BenchmarkSuite{
		TemplateID: "tpl_test_verification",
	})
	if err != nil {
		t.Fatalf("create suite: %v", err)
	}
	scID := suite.Scenarios[0].ID

	// 3. Seed two captured sessions: one passing skill run (v1), one no-skill baseline failing to run tests
	now := time.Now().UTC()
	exit0 := 0
	if err := st.Commit("t1", []event.ToolCall{
		{ID: "p1", SessionID: "sess_v1", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "user_prompt", Kind: "message", Input: "Run backend tests", Timestamp: now, Completed: true},
		{ID: "sk1", SessionID: "sess_v1", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "run-tests", Kind: "skill", Status: "success", ExitCode: &exit0, Timestamp: now.Add(time.Second), InputTokens: 400, OutputTokens: 80},
		{ID: "cmd1", SessionID: "sess_v1", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "run_command", Kind: "tool", Input: `{"CommandLine":"go test -race ./..."}`, Output: "ok", Status: "success", ExitCode: &exit0, Duration: 500 * time.Millisecond, Timestamp: now.Add(2 * time.Second)},
	}, 100); err != nil {
		t.Fatalf("commit sess_v1: %v", err)
	}

	if err := st.Commit("t2", []event.ToolCall{
		{ID: "p2", SessionID: "sess_base", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "user_prompt", Kind: "message", Input: "Run backend tests", Timestamp: now, Completed: true},
		{ID: "cmd2", SessionID: "sess_base", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "read_file", Kind: "tool", Input: `{"Path":"README.md"}`, Output: "readme", Status: "success", ExitCode: &exit0, Timestamp: now.Add(time.Second)},
	}, 100); err != nil {
		t.Fatalf("commit sess_base: %v", err)
	}

	execSkill, err := svc.AttachExecution(evaluation.AssociateExecutionRequest{
		SessionID:     "sess_v1",
		ScenarioID:    scID,
		SkillID:       "run-tests",
		ExecutionType: evaluation.ExecutionSkill,
	})
	if err != nil {
		t.Fatalf("attach skill exec: %v", err)
	}

	execBase, err := svc.AttachExecution(evaluation.AssociateExecutionRequest{
		SessionID:     "sess_base",
		ScenarioID:    scID,
		ExecutionType: evaluation.ExecutionBaseline,
	})
	if err != nil {
		t.Fatalf("attach baseline exec: %v", err)
	}

	// 4. Evaluate idempotently
	run1, err := svc.RunEvaluation(StartEvaluationRequest{ExecutionID: execSkill.ID, IdempotencyKey: "idem_1"})
	if err != nil {
		t.Fatalf("RunEvaluation skill: %v", err)
	}
	run1Dup, err := svc.RunEvaluation(StartEvaluationRequest{ExecutionID: execSkill.ID, IdempotencyKey: "idem_1"})
	if err != nil || run1Dup.ID != run1.ID {
		t.Fatalf("expected idempotent evaluation run ID %s, got %s", run1.ID, run1Dup.ID)
	}
	if run1.Status != evaluation.StatusPass || run1.Score == nil || *run1.Score < 90 {
		t.Fatalf("expected passing skill score >= 90, got %s (%v)", run1.Status, run1.Score)
	}

	runBase, err := svc.RunEvaluation(StartEvaluationRequest{ExecutionID: execBase.ID})
	if err != nil {
		t.Fatalf("RunEvaluation baseline: %v", err)
	}
	if runBase.Status != evaluation.StatusFail {
		t.Fatalf("expected baseline missing required go test to FAIL, got %s", runBase.Status)
	}

	// 5. Historical Immutability: mutate profile threshold & delete rules -> stored run1 must remain unchanged!
	prof, _ := svc.Repo().GetEvaluationProfile(evaluation.DefaultProfileID)
	prof.PassThreshold = 99.9
	_ = svc.Repo().SaveEvaluationProfile(*prof)

	reloadedRun1, _ := svc.Repo().GetEvaluationRun(run1.ID)
	if reloadedRun1.Breakdown.PassThreshold != 70.0 || reloadedRun1.Status != evaluation.StatusPass {
		t.Fatalf("historical run mutated after profile edit: %+v", reloadedRun1.Breakdown)
	}

	// 6. Submit Human Feedback -> preserves raw judgments while recording human comment & delta
	withFB, err := svc.SubmitHumanFeedback(runBase.ID, human.Submission{
		Verdict:      evaluation.StatusPartial,
		RewardPoints: 5,
		Comment:      "Agent read docs first, partial credit.",
		Reviewer:     "maintainer",
	})
	if err != nil || len(withFB.Feedback) != 1 || len(withFB.Judgments) != len(runBase.Judgments) {
		t.Fatalf("human feedback failed or altered raw judgments: err=%v fb=%d", err, len(withFB.Feedback))
	}

	// 7. Compare Baseline vs Skill-Enabled
	comp, err := svc.Compare(CompareQuery{
		Mode:    benchmark.CompareSkillVsBaseline,
		SuiteID: suite.ID,
		SkillID: "run-tests",
	})
	if err != nil {
		t.Fatalf("Compare failed: %v", err)
	}
	if comp.OverallOutcome != "IMPROVED" || comp.ScoreDelta == nil || *comp.ScoreDelta <= 0 {
		t.Fatalf("expected IMPROVED skill vs baseline delta, got %s (%v)", comp.OverallOutcome, comp.ScoreDelta)
	}
}

func TestAutoEvaluateSkillIdempotency(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "auto.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	skillDir := filepath.Join(tmp, "skills", "run-tests")
	_ = os.MkdirAll(skillDir, 0o755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("# Run Tests\nRun go test\n"), 0o644)
	_, _ = skill.ScanAndCatalogSkillsInRoots(st, []string{filepath.Join(tmp, "skills")})

	now := time.Now().UTC()
	exit0 := 0
	if err := st.Commit("t_auto", []event.ToolCall{
		{ID: "u_a", SessionID: "sess_auto_1", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "user_prompt", Kind: "message", Input: "Run tests", Timestamp: now, Completed: true},
		{ID: "s_a", SessionID: "sess_auto_1", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "run-tests", Kind: "skill", Status: "success", ExitCode: &exit0, Timestamp: now.Add(time.Second)},
		{ID: "c_a", SessionID: "sess_auto_1", Agent: "claude-code", Model: "claude-3-5-sonnet", Tool: "run_command", Kind: "tool", Input: `{"CommandLine":"go test ./..."}`, Status: "success", ExitCode: &exit0, Timestamp: now.Add(2 * time.Second)},
	}, 10); err != nil {
		t.Fatalf("commit: %v", err)
	}

	svc := New(st)
	runs, err := svc.AutoEvaluateSkill("run-tests", 5)
	if err != nil {
		t.Fatalf("AutoEvaluateSkill failed: %v", err)
	}
	if len(runs) != 1 || runs[0].Status != evaluation.StatusPass {
		t.Fatalf("expected 1 PASS auto-evaluated run, got %+v", runs)
	}

	// Second call should skip already-evaluated trigger window
	runs2, err := svc.AutoEvaluateSkill("run-tests", 5)
	if err != nil {
		t.Fatalf("second AutoEvaluateSkill failed: %v", err)
	}
	if len(runs2) != 0 {
		t.Fatalf("expected 0 duplicate auto-evaluations, got %d", len(runs2))
	}
}
