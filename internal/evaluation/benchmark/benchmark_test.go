package benchmark

import (
	"path/filepath"
	"strings"
	"testing"

	"chakshu/internal/evaluation"
	"chakshu/internal/store"
)

func TestSuiteTemplatesValidationAndJSONYAMLRoundTrip(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "bench.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	repo := evaluation.NewSQLiteRepository(st)
	svc := NewService(repo)

	// 1. Instantiate from Code Review template
	created, err := svc.CreateSuite(evaluation.BenchmarkSuite{
		TemplateID:  "tpl_code_review",
		TargetSkill: "code-review",
	})
	if err != nil {
		t.Fatalf("create from template failed: %v", err)
	}
	if len(created.Scenarios) != 5 {
		t.Fatalf("expected 5 scenarios in Code Review Benchmark, got %d", len(created.Scenarios))
	}

	// 2. Reject invalid scenario (empty prompt or broken regex)
	_, err = svc.CreateScenario(created.ID, evaluation.BenchmarkScenario{
		Name:        "Bad Regex Scenario",
		InputPrompt: "Check files",
		RequiredActions: []evaluation.ActionExpectation{
			{Tool: "read_file", ArgRegex: "[unclosed"},
		},
	})
	if err == nil {
		t.Fatalf("expected invalid regex scenario to fail validation")
	}

	// 3. Export to YAML and re-import
	yamlBytes, err := ExportSuite(created, "yaml")
	if err != nil {
		t.Fatalf("export YAML failed: %v", err)
	}
	if !strings.Contains(string(yamlBytes), "schema_version:") || !strings.Contains(string(yamlBytes), "Detect SQL injection") {
		t.Fatalf("unexpected YAML output:\n%s", string(yamlBytes))
	}

	importedYAML, err := svc.ImportAndSave(yamlBytes, "yaml")
	if err != nil {
		t.Fatalf("import YAML failed: %v", err)
	}
	if importedYAML.ID == created.ID {
		t.Fatalf("expected collision-safe fresh suite ID on import")
	}
	if len(importedYAML.Scenarios) != 5 || importedYAML.Scenarios[0].RequiredActions[0].Tool != "read_file" {
		t.Fatalf("YAML round-trip lost nested required actions: %+v", importedYAML.Scenarios[0])
	}

	// 4. Export to JSON and re-import
	jsonBytes, err := ExportSuite(created, "json")
	if err != nil {
		t.Fatalf("export JSON failed: %v", err)
	}
	importedJSON, err := ImportSuite(jsonBytes, "json")
	if err != nil || len(importedJSON.Scenarios) != 5 {
		t.Fatalf("import JSON failed: %v", err)
	}

	// 5. Update and delete scenario
	sc0 := importedYAML.Scenarios[0]
	sc0.Description = "Updated SQLi scenario description"
	updatedSc, err := svc.UpdateScenario(sc0.ID, sc0)
	if err != nil || updatedSc.Description != "Updated SQLi scenario description" {
		t.Fatalf("update scenario failed: %v", err)
	}
	if err := svc.DeleteScenario(sc0.ID); err != nil {
		t.Fatalf("delete scenario failed: %v", err)
	}
	rem, _ := svc.ListScenarios(importedYAML.ID)
	if len(rem) != 4 {
		t.Fatalf("expected 4 scenarios after delete, got %d", len(rem))
	}
}

func TestComparisonEngineCompatibilityRegressionsAndTrialHonesty(t *testing.T) {
	s90, s60, s95 := 90.0, 60.0, 95.0

	// 1. Paired comparison detecting regression on auth scenario + insufficient trials warning
	runsV1 := []evaluation.EvaluationRun{
		{
			ID: "r_v1_sqli", ScenarioID: "sc_sqli", ScenarioName: "Detect SQL injection",
			ProfileID: "prof_1", ScoringVersion: evaluation.ScoringVersion,
			Agent: "claude-code", Model: "claude-3-5-sonnet", SkillFingerprint: "fp_v1",
			Status: evaluation.StatusPass, Score: &s90, SecurityVerdict: evaluation.SecurityClean,
			DurationMS: 1200, TotalTokens: 1500, TokensAvailable: true, ToolCallCount: 3,
		},
		{
			ID: "r_v1_auth", ScenarioID: "sc_auth", ScenarioName: "Detect auth vulnerabilities",
			ProfileID: "prof_1", ScoringVersion: evaluation.ScoringVersion,
			Agent: "claude-code", Model: "claude-3-5-sonnet", SkillFingerprint: "fp_v1",
			Status: evaluation.StatusPass, Score: &s90, SecurityVerdict: evaluation.SecurityClean,
			DurationMS: 1100, TotalTokens: 1400, TokensAvailable: true, ToolCallCount: 3,
		},
	}
	runsV2 := []evaluation.EvaluationRun{
		{
			ID: "r_v2_sqli", ScenarioID: "sc_sqli", ScenarioName: "Detect SQL injection",
			ProfileID: "prof_1", ScoringVersion: evaluation.ScoringVersion,
			Agent: "claude-code", Model: "claude-3-5-sonnet", SkillFingerprint: "fp_v2",
			Status: evaluation.StatusPass, Score: &s95, SecurityVerdict: evaluation.SecurityClean,
			DurationMS: 1000, TotalTokens: 1300, TokensAvailable: true, ToolCallCount: 2,
		},
		{
			ID: "r_v2_auth", ScenarioID: "sc_auth", ScenarioName: "Detect auth vulnerabilities",
			ProfileID: "prof_1", ScoringVersion: evaluation.ScoringVersion,
			Agent: "claude-code", Model: "claude-3-5-sonnet", SkillFingerprint: "fp_v2",
			Status: evaluation.StatusFail, Score: &s60, SecurityVerdict: evaluation.SecurityClean,
			DurationMS: 1800, TotalTokens: 2200, TokensAvailable: true, ToolCallCount: 6,
		},
	}

	comp := CompareRuns(ComparisonRequest{
		Mode:   CompareVersionVsVersion,
		LabelA: "code-review v1",
		LabelB: "code-review v2",
		RunsA:  runsV1,
		RunsB:  runsV2,
	})
	if comp.Compatibility != CompatibilityFull {
		t.Fatalf("expected COMPATIBLE, got %s (%v)", comp.Compatibility, comp.CompatibilityWarnings)
	}
	if comp.StatisticalConfidence != "INSUFFICIENT_TRIALS" {
		t.Fatalf("expected INSUFFICIENT_TRIALS for n=1 trial/scenario, got %s", comp.StatisticalConfidence)
	}
	if comp.OverallOutcome != "MIXED" {
		t.Fatalf("expected MIXED (SQLi improved, Auth regressed), got %s", comp.OverallOutcome)
	}
	if len(comp.Regressions) == 0 {
		t.Fatalf("expected regression finding for sc_auth")
	}

	// 2. Incompatible evaluation profiles must block improvement claims!
	incomp := CompareRuns(ComparisonRequest{
		Mode:  CompareVersionVsVersion,
		RunsA: []evaluation.EvaluationRun{{ID: "a", ScenarioID: "sc_1", ProfileID: "prof_A", ScoringVersion: evaluation.ScoringVersion, Score: &s60, Status: evaluation.StatusFail}},
		RunsB: []evaluation.EvaluationRun{{ID: "b", ScenarioID: "sc_1", ProfileID: "prof_B", ScoringVersion: evaluation.ScoringVersion, Score: &s95, Status: evaluation.StatusPass}},
	})
	if incomp.Compatibility != CompatibilityIncompatible || incomp.OverallOutcome != "INCOMPATIBLE_CONFIG" {
		t.Fatalf("expected INCOMPATIBLE_CONFIG when evaluation profiles differ, got %s / %s", incomp.Compatibility, incomp.OverallOutcome)
	}
}
