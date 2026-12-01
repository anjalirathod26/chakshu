package ui

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"chakshu/internal/evaluation"
	"chakshu/internal/evaluation/benchmark"
	"chakshu/internal/evaluation/engine"
	"chakshu/internal/evaluation/human"
	"chakshu/internal/evaluation/judge"
	"chakshu/internal/evaluation/report"
	"chakshu/internal/evaluation/rules"
	"chakshu/internal/formatter"
	"chakshu/internal/skill"
	"chakshu/internal/stats"
	"chakshu/internal/store"
)

func newEvalService(st *store.Store) *engine.Service {
	svc := engine.New(st)
	if cfg, err := st.GetJudgeConfig(); err == nil {
		svc.SetJudge(judge.NewConfiguredJudge(cfg))
	}
	attachM8AndM9Hooks(svc)
	return svc
}

// attachM8AndM9Hooks is extended in M8 (insights) and M9 (optional LLM judge).
var attachM8AndM9Hooks = func(svc *engine.Service) {
	svc.SetInsightGenerator(evaluation.GenerateInsights)
}

func decodePathID(r *http.Request, name string) string {
	raw := r.PathValue(name)
	if decoded, err := url.PathUnescape(raw); err == nil && decoded != "" {
		return decoded
	}
	return raw
}

func writeErrorJSON(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func registerEvaluationRoutes(mux *http.ServeMux, st *store.Store) {
	// 1. Overview KPIs, Regression Alerts & Skills Needing Improvement
	mux.HandleFunc("/api/skill-intel/overview", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		refresh(st)
		cwd, _ := os.Getwd()
		if r.URL.Query().Get("scan") == "true" {
			_, _ = skill.ScanAndCatalogSkills(st, cwd)
		}
		svc := newEvalService(st)
		ov, err := svc.GetOverview(cwd)
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, ov)
	})

	// 2. Skill Details, Versions & Executions
	mux.HandleFunc("/api/skills/{skillId}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		refresh(st)
		id := decodePathID(r, "skillId")
		svc := newEvalService(st)
		detail, err := svc.GetSkillDetail(id)
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		if detail == nil {
			writeErrorJSON(w, http.StatusNotFound, "skill not found")
			return
		}
		writeJSON(w, detail)
	})

	mux.HandleFunc("/api/skills/{skillId}/versions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		id := decodePathID(r, "skillId")
		svc := newEvalService(st)
		versions, err := svc.Repo().ListSkillVersions(id)
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, versions)
	})

	mux.HandleFunc("/api/skills/{skillId}/executions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		refresh(st)
		id := decodePathID(r, "skillId")
		svc := newEvalService(st)
		detail, err := svc.GetSkillDetail(id)
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		if detail == nil {
			writeErrorJSON(w, http.StatusNotFound, "skill not found")
			return
		}
		writeJSON(w, map[string]any{
			"skill_id":             detail.Skill.ID,
			"skill_name":           detail.Skill.SkillName,
			"attached_executions":  detail.AttachedExecutions,
			"detected_invocations": detail.DetectedInvocations,
		})
	})

	// 3. Benchmark Templates, Suites & Import/Export
	mux.HandleFunc("/api/benchmarks/templates", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		writeJSON(w, benchmark.BuiltinTemplates())
	})

	mux.HandleFunc("/api/benchmarks/suites", func(w http.ResponseWriter, r *http.Request) {
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			suites, err := svc.Benchmarks.ListSuites()
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, suites)
		case http.MethodPost:
			var payload evaluation.BenchmarkSuite
			if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&payload); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid JSON payload: "+err.Error())
				return
			}
			created, err := svc.Benchmarks.CreateSuite(payload)
			if err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, created)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/benchmarks/suites/import", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "failed to read body")
			return
		}
		formatHint := r.URL.Query().Get("format")
		payloadBytes := rawBody

		// Support JSON wrapper {"format":"yaml","content":"..."} from UI as well as direct raw JSON/YAML
		var wrapper struct {
			Format  string `json:"format"`
			Content string `json:"content"`
		}
		if json.Unmarshal(rawBody, &wrapper) == nil && strings.TrimSpace(wrapper.Content) != "" {
			payloadBytes = []byte(wrapper.Content)
			if wrapper.Format != "" {
				formatHint = wrapper.Format
			}
		}

		svc := newEvalService(st)
		imported, err := svc.Benchmarks.ImportAndSave(payloadBytes, formatHint)
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, err.Error())
			return
		}
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, imported)
	})

	mux.HandleFunc("/api/benchmarks/suites/{suiteId}", func(w http.ResponseWriter, r *http.Request) {
		id := decodePathID(r, "suiteId")
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			suite, err := svc.Benchmarks.GetSuite(id)
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			if suite == nil {
				writeErrorJSON(w, http.StatusNotFound, "benchmark suite not found")
				return
			}
			writeJSON(w, suite)
		case http.MethodPut:
			var patch evaluation.BenchmarkSuite
			if err := json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&patch); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid JSON payload")
				return
			}
			updated, err := svc.Benchmarks.UpdateSuite(id, patch)
			if err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, updated)
		case http.MethodDelete:
			if err := svc.Benchmarks.DeleteSuite(id); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, map[string]string{"status": "deleted", "id": id})
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/benchmarks/suites/{suiteId}/export", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		id := decodePathID(r, "suiteId")
		format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
		if format == "" {
			format = "json"
		}
		svc := newEvalService(st)
		suite, err := svc.Benchmarks.GetSuite(id)
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		if suite == nil {
			writeErrorJSON(w, http.StatusNotFound, "benchmark suite not found")
			return
		}
		outBytes, err := benchmark.ExportSuite(*suite, format)
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, err.Error())
			return
		}
		if format == "yaml" || format == "yml" {
			w.Header().Set("Content-Type", "application/x-yaml; charset=utf-8")
		} else {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		}
		w.Write(outBytes)
	})

	mux.HandleFunc("/api/benchmarks/suites/{suiteId}/runs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		suiteID := decodePathID(r, "suiteId")
		svc := newEvalService(st)
		runs, err := svc.Repo().ListEvaluationSuiteRuns(suiteID)
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, runs)
	})

	// 4. Scenarios CRUD
	mux.HandleFunc("/api/benchmarks/suites/{suiteId}/scenarios", func(w http.ResponseWriter, r *http.Request) {
		suiteID := decodePathID(r, "suiteId")
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			list, err := svc.Benchmarks.ListScenarios(suiteID)
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, list)
		case http.MethodPost:
			var sc evaluation.BenchmarkScenario
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&sc); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid scenario JSON")
				return
			}
			created, err := svc.Benchmarks.CreateScenario(suiteID, sc)
			if err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, created)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/benchmarks/scenarios/{scenarioId}", func(w http.ResponseWriter, r *http.Request) {
		scID := decodePathID(r, "scenarioId")
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodPut:
			var sc evaluation.BenchmarkScenario
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&sc); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid scenario JSON")
				return
			}
			updated, err := svc.Benchmarks.UpdateScenario(scID, sc)
			if err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			writeJSON(w, updated)
		case http.MethodDelete:
			if err := svc.Benchmarks.DeleteScenario(scID); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, map[string]string{"status": "deleted", "id": scID})
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	// 5. Executions: List available candidates & attached associations, Attach, Inspect, Detach
	mux.HandleFunc("/api/evaluation/executions", func(w http.ResponseWriter, r *http.Request) {
		refresh(st)
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			q := r.URL.Query()
			limit, offset := 100, 0
			if l, err := strconv.Atoi(q.Get("limit")); err == nil && l > 0 {
				limit = l
			}
			if o, err := strconv.Atoi(q.Get("offset")); err == nil && o >= 0 {
				offset = o
			}
			items, total, err := svc.Repo().ListExecutionAssociations(evaluation.ExecutionFilter{
				SkillID:        q.Get("skill_id"),
				SkillVersionID: q.Get("skill_version_id"),
				SuiteID:        q.Get("suite_id"),
				ScenarioID:     q.Get("scenario_id"),
				SessionID:      q.Get("session_id"),
				ExecutionType:  q.Get("execution_type"),
				Limit:          limit,
				Offset:         offset,
			})
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			w.Header().Set("X-Total-Count", strconv.Itoa(total))
			w.Header().Set("X-Has-More", strconv.FormatBool(total > offset+len(items)))

			if q.Get("include_candidates") == "1" {
				calls, _ := st.Recent(maxScan)
				candidates := evaluation.DiscoverSkillInvocations(calls, q.Get("skill_name"))
				sessions := stats.ComputeSessions(calls, time.Now())
				writeJSON(w, map[string]any{
					"items":                 items,
					"total":                 total,
					"candidate_invocations": candidates,
					"available_sessions":    sessions,
				})
				return
			}
			writeJSON(w, items)

		case http.MethodPost:
			var body struct {
				SessionID       string   `json:"session_id"`
				SuiteID         string   `json:"suite_id"`
				ScenarioID      string   `json:"scenario_id"`
				SkillID         string   `json:"skill_id"`
				SkillName       string   `json:"skill_name"`
				SkillVersionID  string   `json:"skill_version_id"`
				ExecutionType   string   `json:"execution_type"`
				TriggerCallID   string   `json:"trigger_call_id"`
				SelectedCallIDs []string `json:"selected_call_ids"`
				FixtureTag      string   `json:"fixture_tag"`
				Label           string   `json:"label"`
				Notes           string   `json:"notes"`
				EvaluateNow     bool     `json:"evaluate_now"`
				ProfileID       string   `json:"profile_id"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid request JSON")
				return
			}
			assoc, err := svc.AttachExecution(evaluation.AssociateExecutionRequest{
				SessionID:       body.SessionID,
				SuiteID:         body.SuiteID,
				ScenarioID:      body.ScenarioID,
				SkillID:         body.SkillID,
				SkillName:       body.SkillName,
				SkillVersionID:  body.SkillVersionID,
				ExecutionType:   evaluation.ExecutionType(body.ExecutionType),
				TriggerCallID:   body.TriggerCallID,
				SelectedCallIDs: body.SelectedCallIDs,
				FixtureTag:      body.FixtureTag,
				Label:           body.Label,
				Notes:           body.Notes,
			})
			if err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			if body.EvaluateNow {
				run, evalErr := svc.RunEvaluation(engine.StartEvaluationRequest{
					ExecutionID: assoc.ID,
					ProfileID:   body.ProfileID,
				})
				if evalErr != nil {
					writeErrorJSON(w, http.StatusBadRequest, evalErr.Error())
					return
				}
				w.WriteHeader(http.StatusCreated)
				writeJSON(w, map[string]any{
					"execution": assoc,
					"run":       run,
				})
				return
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, assoc)

		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	// 5b. Auto-evaluate detected skill sessions in one click
	mux.HandleFunc("/api/evaluation/auto-evaluate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		refresh(st)
		var body struct {
			SkillID string `json:"skill_id"`
			Limit   int    `json:"limit"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)

		svc := newEvalService(st)
		runs, err := svc.AutoEvaluateSkill(body.SkillID, body.Limit)
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, err.Error())
			return
		}
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, map[string]any{
			"evaluated_count": len(runs),
			"runs":            runs,
		})
	})

	mux.HandleFunc("/api/evaluation/executions/{executionId}", func(w http.ResponseWriter, r *http.Request) {
		execID := decodePathID(r, "executionId")
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			ex, err := svc.Repo().GetExecutionAssociation(execID)
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			if ex == nil {
				writeErrorJSON(w, http.StatusNotFound, "execution association not found")
				return
			}
			// Enrich with full timeline + runs evaluated on this execution
			sessionCalls, _ := st.BySession(ex.SessionID)
			now := time.Now()
			opts := formatter.DefaultOptions()
			windowCalls := evaluation.FilterWindowCalls(sessionCalls, *ex)
			uiWindow := make([]UICall, 0, len(windowCalls))
			for _, c := range windowCalls {
				uiWindow = append(uiWindow, toUICall(c, now, opts))
			}
			runs, _, _ := svc.Repo().ListEvaluationRuns(evaluation.RunFilter{ExecutionID: ex.ID, Limit: 25})
			writeJSON(w, map[string]any{
				"execution":    ex,
				"window_calls": uiWindow,
				"runs":         runs,
			})
		case http.MethodDelete:
			if err := svc.Repo().DeleteExecutionAssociation(execID); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, map[string]string{"status": "deleted", "id": execID})
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	// 6. Evaluation Profiles & Rules
	mux.HandleFunc("/api/evaluation/profiles", func(w http.ResponseWriter, r *http.Request) {
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			list, err := svc.Repo().ListEvaluationProfiles()
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, list)
		case http.MethodPost:
			var p evaluation.EvaluationProfile
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&p); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid profile JSON")
				return
			}
			p.Name = strings.TrimSpace(p.Name)
			if p.Name == "" {
				writeErrorJSON(w, http.StatusBadRequest, "profile name is required")
				return
			}
			if p.ID == "" {
				p.ID = newShortAPIID("prof")
			}
			if len(p.Dimensions) == 0 {
				p.Dimensions = rules.DefaultDimensions(p.ID)
			}
			for i := range p.Rules {
				if p.Rules[i].ID == "" {
					p.Rules[i].ID = newShortAPIID("rule")
				}
				if err := rules.ValidateRule(&p.Rules[i]); err != nil {
					writeErrorJSON(w, http.StatusBadRequest, err.Error())
					return
				}
			}
			if err := svc.Repo().SaveEvaluationProfile(p); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			saved, _ := svc.Repo().GetEvaluationProfile(p.ID)
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, saved)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/evaluation/profiles/{profileId}", func(w http.ResponseWriter, r *http.Request) {
		pid := decodePathID(r, "profileId")
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			p, err := svc.Repo().GetEvaluationProfile(pid)
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			if p == nil {
				writeErrorJSON(w, http.StatusNotFound, "evaluation profile not found")
				return
			}
			writeJSON(w, p)
		case http.MethodPut:
			existing, _ := svc.Repo().GetEvaluationProfile(pid)
			if existing == nil {
				writeErrorJSON(w, http.StatusNotFound, "evaluation profile not found")
				return
			}
			var patch evaluation.EvaluationProfile
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&patch); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid profile JSON")
				return
			}
			if patch.Name != "" {
				existing.Name = patch.Name
			}
			if patch.Description != "" {
				existing.Description = patch.Description
			}
			if patch.PassThreshold > 0 {
				existing.PassThreshold = patch.PassThreshold
			}
			if len(patch.Dimensions) > 0 {
				existing.Dimensions = patch.Dimensions
			}
			existing.Version++
			if err := svc.Repo().SaveEvaluationProfile(*existing); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			updated, _ := svc.Repo().GetEvaluationProfile(pid)
			writeJSON(w, updated)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/evaluation/profiles/{profileId}/rules", func(w http.ResponseWriter, r *http.Request) {
		pid := decodePathID(r, "profileId")
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			list, err := svc.Repo().ListEvaluationRules(pid)
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, list)
		case http.MethodPost:
			var rule evaluation.EvaluationRule
			if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&rule); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid rule JSON")
				return
			}
			rule.ProfileID = pid
			if rule.ID == "" {
				rule.ID = newShortAPIID("rule")
			}
			rule.Enabled = true
			if err := rules.ValidateRule(&rule); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			if err := svc.Repo().SaveEvaluationRule(rule); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, rule)
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/evaluation/rules/{ruleId}", func(w http.ResponseWriter, r *http.Request) {
		rid := decodePathID(r, "ruleId")
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodPut:
			existing, _ := svc.Repo().GetEvaluationRule(rid)
			if existing == nil {
				writeErrorJSON(w, http.StatusNotFound, "rule not found")
				return
			}
			var patch evaluation.EvaluationRule
			if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&patch); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid rule JSON")
				return
			}
			patch.ID = rid
			if patch.ProfileID == "" {
				patch.ProfileID = existing.ProfileID
			}
			patch.Version = existing.Version + 1
			if err := rules.ValidateRule(&patch); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			if err := svc.Repo().SaveEvaluationRule(patch); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, patch)
		case http.MethodDelete:
			if err := svc.Repo().DeleteEvaluationRule(rid); err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, map[string]string{"status": "deleted", "id": rid})
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	// 7. Evaluation Runs, Reports & Human Feedback
	mux.HandleFunc("/api/evaluation/runs", func(w http.ResponseWriter, r *http.Request) {
		svc := newEvalService(st)
		switch r.Method {
		case http.MethodGet:
			q := r.URL.Query()
			limit, offset := 100, 0
			if l, err := strconv.Atoi(q.Get("limit")); err == nil && l > 0 {
				limit = l
			}
			if o, err := strconv.Atoi(q.Get("offset")); err == nil && o >= 0 {
				offset = o
			}
			items, total, err := svc.Repo().ListEvaluationRuns(evaluation.RunFilter{
				SkillID:        q.Get("skill_id"),
				SkillVersionID: q.Get("skill_version_id"),
				SuiteID:        q.Get("suite_id"),
				ScenarioID:     q.Get("scenario_id"),
				ExecutionID:    q.Get("execution_id"),
				SessionID:      q.Get("session_id"),
				Status:         q.Get("status"),
				ExecutionType:  q.Get("execution_type"),
				Limit:          limit,
				Offset:         offset,
			})
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			w.Header().Set("X-Total-Count", strconv.Itoa(total))
			w.Header().Set("X-Has-More", strconv.FormatBool(total > offset+len(items)))
			writeJSON(w, items)

		case http.MethodPost:
			var body struct {
				ExecutionID    string `json:"execution_id"`
				SuiteID        string `json:"suite_id"`
				ProfileID      string `json:"profile_id"`
				ExecutionType  string `json:"execution_type"`
				IdempotencyKey string `json:"idempotency_key"`
				EnableLLMJudge bool   `json:"enable_llm_judge"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&body); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid request JSON")
				return
			}
			if body.SuiteID != "" && body.ExecutionID == "" {
				sr, runs, err := svc.RunSuiteEvaluation(body.SuiteID, body.ProfileID, body.ExecutionType)
				if err != nil {
					writeErrorJSON(w, http.StatusBadRequest, err.Error())
					return
				}
				w.WriteHeader(http.StatusCreated)
				writeJSON(w, map[string]any{"suite_run": sr, "runs": runs})
				return
			}
			run, err := svc.RunEvaluation(engine.StartEvaluationRequest{
				ExecutionID:    body.ExecutionID,
				ProfileID:      body.ProfileID,
				IdempotencyKey: body.IdempotencyKey,
				EnableLLMJudge: body.EnableLLMJudge,
			})
			if err != nil {
				writeErrorJSON(w, http.StatusBadRequest, err.Error())
				return
			}
			w.WriteHeader(http.StatusCreated)
			writeJSON(w, run)

		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/evaluation/runs/{runId}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		runID := decodePathID(r, "runId")
		svc := newEvalService(st)
		run, err := svc.Repo().GetEvaluationRun(runID)
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		if run == nil {
			writeErrorJSON(w, http.StatusNotFound, "evaluation run not found")
			return
		}
		writeJSON(w, run)
	})

	mux.HandleFunc("/api/evaluation/runs/{runId}/feedback", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		runID := decodePathID(r, "runId")
		var sub human.Submission
		if err := json.NewDecoder(io.LimitReader(r.Body, 512<<10)).Decode(&sub); err != nil {
			writeErrorJSON(w, http.StatusBadRequest, "invalid feedback JSON")
			return
		}
		svc := newEvalService(st)
		updated, err := svc.SubmitHumanFeedback(runID, sub)
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, updated)
	})

	// 8. Comparison & Regressions
	mux.HandleFunc("/api/evaluation/compare", func(w http.ResponseWriter, r *http.Request) {
		svc := newEvalService(st)
		var q engine.CompareQuery
		switch r.Method {
		case http.MethodGet:
			qp := r.URL.Query()
			q = engine.CompareQuery{
				Mode:     benchmark.ComparisonMode(qp.Get("mode")),
				SuiteID:  qp.Get("suite_id"),
				SkillID:  qp.Get("skill_id"),
				SkillB:   qp.Get("skill_b"),
				VersionA: qp.Get("version_a"),
				VersionB: qp.Get("version_b"),
				AgentA:   qp.Get("agent_a"),
				AgentB:   qp.Get("agent_b"),
				ModelA:   qp.Get("model_a"),
				ModelB:   qp.Get("model_b"),
				LabelA:   qp.Get("label_a"),
				LabelB:   qp.Get("label_b"),
			}
			if ra := qp.Get("run_a"); ra != "" {
				q.RunIDsA = strings.Split(ra, ",")
			}
			if rb := qp.Get("run_b"); rb != "" {
				q.RunIDsB = strings.Split(rb, ",")
			}
		case http.MethodPost:
			if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&q); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid compare request JSON")
				return
			}
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		rep, err := svc.Compare(q)
		if err != nil {
			writeErrorJSON(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, rep)
	})

	mux.HandleFunc("/api/evaluation/regressions", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		svc := newEvalService(st)
		writeJSON(w, svc.DetectAllRegressions())
	})

	registerM8ExportAndInsightsRoutes(mux, st)
}

// registerM8ExportAndInsightsRoutes is populated in M8.
var registerM8ExportAndInsightsRoutes = func(mux *http.ServeMux, st *store.Store) {
	mux.HandleFunc("/api/evaluation/judge/config", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			cfg, err := st.GetJudgeConfig()
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			localAgents := judge.DiscoverLocalAgentCLIs()
			// Auto-select the first actually installed local agent if the default isn't installed
			if cfg.UpdatedAt.IsZero() && cfg.Provider == "local_agent" {
				for _, ag := range localAgents {
					if ag.Available {
						cfg.AgentCLI = ag.ID
						break
					}
				}
			}
			writeJSON(w, map[string]any{
				"config":                 cfg,
				"available_local_agents": localAgents,
				"available_env_keys":     judge.DiscoverLocalEnvKeys(),
			})
		case http.MethodPost, http.MethodPut:
			var body struct {
				Enabled        bool   `json:"enabled"`
				ConsentGranted bool   `json:"consent_granted"`
				Provider       string `json:"provider"`
				AgentCLI       string `json:"agent_cli"`
				EndpointURL    string `json:"endpoint_url"`
				Model          string `json:"model"`
				APIKeyEnv      string `json:"api_key_env"`
				APIKey         string `json:"api_key"`
				ClearAPIKey    bool   `json:"clear_api_key"`
			}
			if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&body); err != nil {
				writeErrorJSON(w, http.StatusBadRequest, "invalid JSON")
				return
			}
			if body.Enabled && !body.ConsentGranted {
				writeErrorJSON(w, http.StatusBadRequest, "explicit user consent is required before enabling LLM-as-a-Judge")
				return
			}
			saved, err := st.SaveJudgeConfig(store.JudgeConfigRecord{
				ID:             "default",
				Enabled:        body.Enabled,
				ConsentGranted: body.ConsentGranted,
				Provider:       body.Provider,
				AgentCLI:       body.AgentCLI,
				EndpointURL:    body.EndpointURL,
				Model:          body.Model,
				APIKeyEnv:      body.APIKeyEnv,
			}, body.APIKey, body.ClearAPIKey)
			if err != nil {
				writeErrorJSON(w, http.StatusInternalServerError, err.Error())
				return
			}
			writeJSON(w, map[string]any{
				"config":                 saved,
				"available_local_agents": judge.DiscoverLocalAgentCLIs(),
				"available_env_keys":     judge.DiscoverLocalEnvKeys(),
			})
		default:
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
		}
	})

	mux.HandleFunc("/api/evaluation/judge/test", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		var body struct {
			Provider    string `json:"provider"`
			AgentCLI    string `json:"agent_cli"`
			EndpointURL string `json:"endpoint_url"`
			Model       string `json:"model"`
			APIKeyEnv   string `json:"api_key_env"`
			APIKey      string `json:"api_key"`
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)
		existing, _ := st.GetJudgeConfig()
		key := body.APIKey
		if key == "" {
			key = existing.APIKey
		}
		err := judge.TestConnection(store.JudgeConfigRecord{
			Provider:    body.Provider,
			AgentCLI:    body.AgentCLI,
			EndpointURL: body.EndpointURL,
			Model:       body.Model,
			APIKeyEnv:   body.APIKeyEnv,
			APIKey:      key,
		})
		if err != nil {
			writeJSON(w, map[string]any{"ok": false, "message": err.Error()})
			return
		}
		writeJSON(w, map[string]any{"ok": true, "message": "Judge connection verified"})
	})

	mux.HandleFunc("/api/evaluation/runs/{runId}/export", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeErrorJSON(w, http.StatusMethodNotAllowed, "method not allowed")
			return
		}
		run, err := evaluation.NewSQLiteRepository(st).GetEvaluationRun(decodePathID(r, "runId"))
		if err != nil {
			writeErrorJSON(w, http.StatusInternalServerError, err.Error())
			return
		}
		if run == nil {
			writeErrorJSON(w, http.StatusNotFound, "evaluation run not found")
			return
		}
		w.Header().Set("Content-Disposition", "attachment; filename=chakshu-report-"+run.ID+".json")
		writeJSON(w, report.Build(*run))
	})
}

func newShortAPIID(prefix string) string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UTC().UnixMilli(), hex.EncodeToString(b[:]))
}
