package ui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/evaluation"
	"chakshu/internal/evaluation/benchmark"
	"chakshu/internal/event"
	"chakshu/internal/skill"
	"chakshu/internal/store"
)

func TestSkillIntelligenceAndBenchmarkRESTAPIs(t *testing.T) {
	tmp := t.TempDir()
	st, err := store.Open(filepath.Join(tmp, "ui_eval.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	watching.Store(true)

	// Seed a discovered skill + a session
	skillDir := filepath.Join(tmp, "skills", "code-review")
	_ = os.MkdirAll(skillDir, 0o755)
	_ = os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: code-review\ndescription: Security code review\nversion: 1.0.0\n---\n# Review\nRead files first.\n"), 0o644)
	_, _ = skill.ScanAndCatalogSkillsInRoots(st, []string{filepath.Join(tmp, "skills")})

	exit0 := 0
	now := time.Now().UTC()
	_ = st.Commit("f1", []event.ToolCall{
		{ID: "u1", SessionID: "sess_api_1", Agent: "gemini", Model: "gemini-2.5-pro", Tool: "user_prompt", Kind: "message", Input: "Review SQL queries", Timestamp: now, Completed: true},
		{ID: "s1", SessionID: "sess_api_1", Agent: "gemini", Model: "gemini-2.5-pro", Tool: "code-review", Kind: "skill", Status: "success", ExitCode: &exit0, Timestamp: now.Add(time.Second)},
		{ID: "r1", SessionID: "sess_api_1", Agent: "gemini", Model: "gemini-2.5-pro", Tool: "read_file", Kind: "tool", Input: `{"Path":"queries.go"}`, Output: "SELECT * FROM t WHERE id = ? (prepared sql parameter)", Status: "success", ExitCode: &exit0, Timestamp: now.Add(2 * time.Second)},
	}, 10)

	h := Handler(st)

	// 1. GET /api/skills/code-review and /api/skills/code-review/versions
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/skills/code-review", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/skills/code-review = %d: %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/skills/code-review/versions", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET versions = %d", rec.Code)
	}
	var vers []evaluation.SkillVersion
	_ = json.Unmarshal(rec.Body.Bytes(), &vers)
	if len(vers) != 1 {
		t.Fatalf("expected 1 version, got %d", len(vers))
	}

	// 2. POST /api/benchmarks/suites from template + export YAML
	suiteBody, _ := json.Marshal(map[string]any{"template_id": "tpl_code_review", "target_skill": "code-review"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/benchmarks/suites", bytes.NewReader(suiteBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/benchmarks/suites = %d: %s", rec.Code, rec.Body.String())
	}
	var createdSuite evaluation.BenchmarkSuite
	_ = json.Unmarshal(rec.Body.Bytes(), &createdSuite)
	if len(createdSuite.Scenarios) != 5 {
		t.Fatalf("expected 5 scenarios, got %d", len(createdSuite.Scenarios))
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/benchmarks/suites/"+createdSuite.ID+"/export?format=yaml", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("export YAML = %d", rec.Code)
	}

	// 3. POST /api/evaluation/executions (attach session)
	attachBody, _ := json.Marshal(map[string]any{
		"session_id":     "sess_api_1",
		"scenario_id":    createdSuite.Scenarios[0].ID,
		"skill_id":       "code-review",
		"execution_type": "skill",
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evaluation/executions", bytes.NewReader(attachBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/evaluation/executions = %d: %s", rec.Code, rec.Body.String())
	}
	var attached evaluation.ExecutionAssociation
	_ = json.Unmarshal(rec.Body.Bytes(), &attached)

	// 4. POST /api/evaluation/runs
	runBody, _ := json.Marshal(map[string]any{"execution_id": attached.ID})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evaluation/runs", bytes.NewReader(runBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/evaluation/runs = %d: %s", rec.Code, rec.Body.String())
	}
	var evalRun evaluation.EvaluationRun
	_ = json.Unmarshal(rec.Body.Bytes(), &evalRun)
	if evalRun.Status != evaluation.StatusPass {
		t.Fatalf("expected PASS evaluation run, got %s (%+v)", evalRun.Status, evalRun.Breakdown)
	}

	// 5. POST /api/evaluation/runs/{runId}/feedback
	fbBody, _ := json.Marshal(map[string]any{
		"verdict":       "PASS",
		"reward_points": 5,
		"comment":       "Accurate SQL parameterization review",
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evaluation/runs/"+evalRun.ID+"/feedback", bytes.NewReader(fbBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST feedback = %d: %s", rec.Code, rec.Body.String())
	}

	// 6. GET /api/skill-intel/overview & /api/evaluation/compare
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/skill-intel/overview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET overview = %d", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/evaluation/compare?mode=run_vs_run&run_a="+evalRun.ID+"&run_b="+evalRun.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET compare = %d", rec.Code)
	}
	var comp benchmark.ComparisonReport
	_ = json.Unmarshal(rec.Body.Bytes(), &comp)
	if comp.SideA.SampleSize != 1 || comp.SideB.SampleSize != 1 {
		t.Fatalf("unexpected comparison sample sizes: %+v", comp)
	}

	// 7. POST /api/evaluation/auto-evaluate (should skip already attached trigger or evaluate new ones cleanly)
	autoBody, _ := json.Marshal(map[string]any{"skill_id": "code-review", "limit": 5})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evaluation/auto-evaluate", bytes.NewReader(autoBody)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/evaluation/auto-evaluate = %d: %s", rec.Code, rec.Body.String())
	}

	// 8. GET & POST /api/evaluation/judge/config (must require consent when enabling and mask API keys)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/evaluation/judge/config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET judge/config = %d", rec.Code)
	}

	noConsentBody, _ := json.Marshal(map[string]any{"enabled": true, "consent_granted": false, "provider": "local_agent", "agent_cli": "claude"})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evaluation/judge/config", bytes.NewReader(noConsentBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when enabling judge without consent, got %d", rec.Code)
	}

	okConsentBody, _ := json.Marshal(map[string]any{
		"enabled": true, "consent_granted": true, "provider": "openai_compatible",
		"endpoint_url": "http://localhost:11434/v1/chat/completions", "api_key": "sk-secret-dont-leak",
	})
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/evaluation/judge/config", bytes.NewReader(okConsentBody)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST judge/config = %d: %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("sk-secret-dont-leak")) {
		t.Fatalf("API key must never be echoed back in judge config response")
	}

	// 9. GET /api/benchmarks/suites/{suiteId}/runs
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/benchmarks/suites/"+createdSuite.ID+"/runs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET suite runs = %d: %s", rec.Code, rec.Body.String())
	}
}
