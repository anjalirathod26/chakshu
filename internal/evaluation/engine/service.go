// Package engine coordinates Chakshu's Skill Intelligence, Benchmarking, Scoring, and Comparison services.
package engine

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"chakshu/internal/evaluation"
	"chakshu/internal/evaluation/benchmark"
	"chakshu/internal/evaluation/human"
	"chakshu/internal/evaluation/rules"
	"chakshu/internal/event"
	"chakshu/internal/skill"
	"chakshu/internal/stats"
	"chakshu/internal/store"
)

// JudgeRunner is an optional hook injected when opt-in LLM judging is configured (M9).
// By default it is nil/disabled and evaluation operates 100% offline.
type JudgeRunner interface {
	Enabled() bool
	Evaluate(runID string, exec evaluation.ExecutionAssociation, sc *evaluation.BenchmarkScenario, calls []event.ToolCall) ([]evaluation.ActionJudgment, []evaluation.EvaluationEvidence, error)
}

// InsightGenerator is an optional hook for generating evidence-linked recommendations (M8).
type InsightGenerator func(run evaluation.EvaluationRun, priorRuns []evaluation.EvaluationRun) []evaluation.ImprovementInsight

// Service is the main application service for Skill Intelligence & Benchmarking.
type Service struct {
	st          *store.Store
	repo        *evaluation.SQLiteRepository
	Benchmarks  *benchmark.Service
	judge       JudgeRunner
	insightHook InsightGenerator
}

// New creates a ready-to-use Skill Intelligence Service and ensures the default evaluation profile exists.
func New(st *store.Store) *Service {
	repo := evaluation.NewSQLiteRepository(st)
	svc := &Service{
		st:         st,
		repo:       repo,
		Benchmarks: benchmark.NewService(repo),
	}
	svc.EnsureDefaultProfile()
	return svc
}

// SetJudge configures an optional JudgeRunner (disabled by default).
func (s *Service) SetJudge(j JudgeRunner) {
	s.judge = j
}

// SetInsightGenerator registers the M8 recommendation engine.
func (s *Service) SetInsightGenerator(fn InsightGenerator) {
	s.insightHook = fn
}

// Repo exposes the underlying evaluation Repository.
func (s *Service) Repo() evaluation.Repository {
	return s.repo
}

// EnsureDefaultProfile seeds Chakshu's built-in deterministic evaluation profile if missing.
func (s *Service) EnsureDefaultProfile() {
	existing, err := s.repo.GetEvaluationProfile(evaluation.DefaultProfileID)
	if err == nil && existing == nil {
		_ = s.repo.SaveEvaluationProfile(rules.DefaultProfile())
	}
}

// SkillIntelOverview summarizes KPIs, regressions, and skills needing attention for the Overview dashboard.
type SkillIntelOverview struct {
	TotalSkills         int                             `json:"total_skills"`
	TotalSkillVersions  int                             `json:"total_skill_versions"`
	TotalSuites         int                             `json:"total_suites"`
	TotalExecutions     int                             `json:"total_executions"`
	TotalEvaluationRuns int                             `json:"total_evaluation_runs"`
	EvaluatedRunsCount  int                             `json:"evaluated_runs_count"`
	AverageScore        *float64                        `json:"average_score"`
	PassRate            float64                         `json:"pass_rate"`
	RegressionAlerts    []benchmark.RegressionFinding   `json:"regression_alerts"`
	SkillsNeedingWork   []SkillHealthItem               `json:"skills_needing_improvement"`
	RecentRuns          []evaluation.EvaluationRun      `json:"recent_runs"`
	Insights            []evaluation.ImprovementInsight `json:"insights"`
}

// SkillHealthItem summarizes benchmark health for a discovered skill.
type SkillHealthItem struct {
	SkillID            string   `json:"skill_id"`
	SkillName          string   `json:"skill_name"`
	LatestVersionLabel string   `json:"latest_version_label,omitempty"`
	ContentFingerprint string   `json:"content_fingerprint,omitempty"`
	VersionCount       int      `json:"version_count"`
	RunCount           int      `json:"run_count"`
	AverageScore       *float64 `json:"average_score"`
	PassRate           float64  `json:"pass_rate"`
	Status             string   `json:"status"` // "healthy", "needs_improvement", "regressed", "untested"
	Reason             string   `json:"reason"`
}

// SkillDetail bundles metadata, version history, agent/model telemetry, executions, and benchmark history.
type SkillDetail struct {
	Skill               store.SkillRecord                 `json:"skill"`
	LatestVersion       *evaluation.SkillVersion          `json:"latest_version,omitempty"`
	Versions            []evaluation.SkillVersion         `json:"versions"`
	AgentsUsed          []string                          `json:"agents_used"`
	ModelsUsed          []string                          `json:"models_used"`
	AttachedExecutions  []evaluation.ExecutionAssociation `json:"attached_executions"`
	DetectedInvocations []evaluation.CandidateInvocation  `json:"detected_invocations"`
	BenchmarkRuns       []evaluation.EvaluationRun        `json:"benchmark_runs"`
	ScoreTrend          []ScoreTrendPoint                 `json:"score_trend"`
	AverageScore        *float64                          `json:"average_score"`
	PassRate            float64                           `json:"pass_rate"`
	Insights            []evaluation.ImprovementInsight   `json:"insights"`
}

// ScoreTrendPoint represents one chronological score data point for a skill.
type ScoreTrendPoint struct {
	RunID          string    `json:"run_id"`
	SkillVersionID string    `json:"skill_version_id,omitempty"`
	ScenarioName   string    `json:"scenario_name,omitempty"`
	Score          float64   `json:"score"`
	Status         string    `json:"status"`
	Timestamp      time.Time `json:"timestamp"`
}

// GetOverview computes the global Skill Intelligence overview.
func (s *Service) GetOverview(workspaceRoot string) (SkillIntelOverview, error) {
	skills, _ := s.st.ListSkills()
	if len(skills) == 0 && workspaceRoot != "" {
		skills, _ = skill.ScanAndCatalogSkills(s.st, workspaceRoot)
	}
	suites, _ := s.repo.ListBenchmarkSuites()
	_, totalExecs, _ := s.repo.ListExecutionAssociations(evaluation.ExecutionFilter{Limit: 1})
	runs, totalRuns, _ := s.repo.ListEvaluationRuns(evaluation.RunFilter{Limit: 200})

	totalVersions := 0
	for _, sk := range skills {
		if sk.VersionCount > 0 {
			totalVersions += sk.VersionCount
		} else {
			vers, _ := s.repo.ListSkillVersions(sk.ID)
			totalVersions += len(vers)
		}
	}

	var scoreSum float64
	evalCount, passCount := 0, 0
	runsBySkill := make(map[string][]evaluation.EvaluationRun)
	var allInsights []evaluation.ImprovementInsight
	seenInsight := make(map[string]bool)

	for _, r := range runs {
		if r.SkillID != "" {
			runsBySkill[r.SkillID] = append(runsBySkill[r.SkillID], r)
		} else if r.SkillName != "" {
			runsBySkill[r.SkillName] = append(runsBySkill[r.SkillName], r)
		}
		if r.Score != nil && r.Status != evaluation.StatusUnevaluated {
			evalCount++
			scoreSum += *r.Score
			if r.Status == evaluation.StatusPass {
				passCount++
			}
		}
		for _, ins := range r.Recommendations {
			key := ins.SkillID + "|" + ins.Category + "|" + ins.Title
			if !seenInsight[key] {
				seenInsight[key] = true
				allInsights = append(allInsights, ins)
			}
		}
	}

	var avgScore *float64
	passRate := 0.0
	if evalCount > 0 {
		v := math.Round((scoreSum/float64(evalCount))*100) / 100
		avgScore = &v
		passRate = math.Round((float64(passCount)/float64(evalCount))*10000) / 100
	}

	regressions := s.DetectAllRegressions()
	regBySkill := make(map[string]bool)
	for _, reg := range regressions {
		if reg.RunIDAfter != "" {
			if r, _ := s.repo.GetEvaluationRun(reg.RunIDAfter); r != nil {
				regBySkill[r.SkillID] = true
				regBySkill[r.SkillName] = true
			}
		}
	}

	var needingWork []SkillHealthItem
	for _, sk := range skills {
		sRuns := runsBySkill[sk.ID]
		if len(sRuns) == 0 && sk.SkillName != sk.ID {
			sRuns = runsBySkill[sk.SkillName]
		}
		vers, _ := s.repo.ListSkillVersions(sk.ID)
		vLabel := ""
		if len(vers) > 0 {
			vLabel = vers[0].VersionLabel
		}
		item := SkillHealthItem{
			SkillID:            sk.ID,
			SkillName:          sk.SkillName,
			LatestVersionLabel: vLabel,
			ContentFingerprint: sk.ContentFingerprint,
			VersionCount:       len(vers),
			RunCount:           len(sRuns),
		}
		if len(sRuns) == 0 {
			item.Status = "untested"
			item.Reason = "Discovered skill has no benchmark runs yet"
			needingWork = append(needingWork, item)
			continue
		}
		var sSum float64
		sEval, sPass := 0, 0
		for _, r := range sRuns {
			if r.Score != nil && r.Status != evaluation.StatusUnevaluated {
				sEval++
				sSum += *r.Score
				if r.Status == evaluation.StatusPass {
					sPass++
				}
			}
		}
		if sEval > 0 {
			sv := math.Round((sSum/float64(sEval))*100) / 100
			item.AverageScore = &sv
			item.PassRate = math.Round((float64(sPass)/float64(sEval))*10000) / 100
			if regBySkill[sk.ID] || regBySkill[sk.SkillName] {
				item.Status = "regressed"
				item.Reason = "Latest skill revision regressed compared to prior version"
				needingWork = append(needingWork, item)
			} else if sv < 75.0 || item.PassRate < 80.0 {
				item.Status = "needs_improvement"
				item.Reason = fmt.Sprintf("Average score %.1f (pass rate %.0f%%) below target", sv, item.PassRate)
				needingWork = append(needingWork, item)
			}
		}
		if sk.TrustStatus != "verified" && item.Status == "" {
			item.Status = "needs_improvement"
			item.Reason = fmt.Sprintf("Static security audit status: %s (%d finding(s))", sk.TrustStatus, sk.FindingsCount)
			needingWork = append(needingWork, item)
		}
	}

	recent := runs
	if len(recent) > 10 {
		recent = recent[:10]
	}
	if regressions == nil {
		regressions = []benchmark.RegressionFinding{}
	}
	if needingWork == nil {
		needingWork = []SkillHealthItem{}
	}
	if allInsights == nil {
		allInsights = []evaluation.ImprovementInsight{}
	}

	return SkillIntelOverview{
		TotalSkills:         len(skills),
		TotalSkillVersions:  totalVersions,
		TotalSuites:         len(suites),
		TotalExecutions:     totalExecs,
		TotalEvaluationRuns: totalRuns,
		EvaluatedRunsCount:  evalCount,
		AverageScore:        avgScore,
		PassRate:            passRate,
		RegressionAlerts:    regressions,
		SkillsNeedingWork:   needingWork,
		RecentRuns:          recent,
		Insights:            allInsights,
	}, nil
}

// GetSkillDetail assembles complete discovery, revision, execution, and benchmark details for one skill.
func (s *Service) GetSkillDetail(skillID string) (*SkillDetail, error) {
	rec, err := s.st.GetSkillByIDOrName(skillID)
	if err != nil {
		return nil, err
	}
	if rec == nil {
		return nil, nil
	}

	versions, _ := s.repo.ListSkillVersions(rec.ID)
	var latest *evaluation.SkillVersion
	if len(versions) > 0 {
		v := versions[0]
		latest = &v
	}

	attached, _, _ := s.repo.ListExecutionAssociations(evaluation.ExecutionFilter{SkillID: rec.ID, Limit: 100})
	recentCalls, _ := s.repo.RecentCalls(5000)
	detected := evaluation.DiscoverSkillInvocations(recentCalls, rec.SkillName)
	runs, _, _ := s.repo.ListEvaluationRuns(evaluation.RunFilter{SkillID: rec.ID, Limit: 100})

	agentSet := make(map[string]bool)
	modelSet := make(map[string]bool)
	for _, d := range detected {
		if d.Agent != "" {
			agentSet[d.Agent] = true
		}
		if d.Model != "" {
			modelSet[d.Model] = true
		}
	}
	for _, ex := range attached {
		if ex.Agent != "" {
			agentSet[ex.Agent] = true
		}
		if ex.Model != "" {
			modelSet[ex.Model] = true
		}
	}

	var agents, models []string
	for a := range agentSet {
		agents = append(agents, a)
	}
	for m := range modelSet {
		models = append(models, m)
	}
	sort.Strings(agents)
	sort.Strings(models)
	if agents == nil {
		agents = []string{}
	}
	if models == nil {
		models = []string{}
	}

	var trend []ScoreTrendPoint
	var scoreSum float64
	evalCount, passCount := 0, 0
	var insights []evaluation.ImprovementInsight
	seenIns := make(map[string]bool)

	// Chronological trend (oldest -> newest)
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if r.Score != nil && r.Status != evaluation.StatusUnevaluated {
			trend = append(trend, ScoreTrendPoint{
				RunID:          r.ID,
				SkillVersionID: r.SkillVersionID,
				ScenarioName:   r.ScenarioName,
				Score:          *r.Score,
				Status:         string(r.Status),
				Timestamp:      r.CreatedAt,
			})
			evalCount++
			scoreSum += *r.Score
			if r.Status == evaluation.StatusPass {
				passCount++
			}
		}
		for _, ins := range r.Recommendations {
			if !seenIns[ins.Title] {
				seenIns[ins.Title] = true
				insights = append(insights, ins)
			}
		}
	}
	if trend == nil {
		trend = []ScoreTrendPoint{}
	}
	if insights == nil {
		insights = []evaluation.ImprovementInsight{}
	}

	var avg *float64
	passRate := 0.0
	if evalCount > 0 {
		v := math.Round((scoreSum/float64(evalCount))*100) / 100
		avg = &v
		passRate = math.Round((float64(passCount)/float64(evalCount))*10000) / 100
	}

	return &SkillDetail{
		Skill:               *rec,
		LatestVersion:       latest,
		Versions:            versions,
		AgentsUsed:          agents,
		ModelsUsed:          models,
		AttachedExecutions:  attached,
		DetectedInvocations: detected,
		BenchmarkRuns:       runs,
		ScoreTrend:          trend,
		AverageScore:        avg,
		PassRate:            passRate,
		Insights:            insights,
	}, nil
}

// AttachExecution links a captured Chakshu session window to a scenario and/or skill.
func (s *Service) AttachExecution(req evaluation.AssociateExecutionRequest) (evaluation.ExecutionAssociation, error) {
	if strings.TrimSpace(req.SessionID) == "" {
		return evaluation.ExecutionAssociation{}, errors.New("session_id is required")
	}
	sessionCalls, err := s.repo.CallsBySession(req.SessionID)
	if err != nil {
		return evaluation.ExecutionAssociation{}, err
	}
	if len(sessionCalls) == 0 {
		return evaluation.ExecutionAssociation{}, fmt.Errorf("no captured calls found for session %q", req.SessionID)
	}

	if req.ScenarioID != "" {
		sc, err := s.repo.GetBenchmarkScenario(req.ScenarioID)
		if err != nil {
			return evaluation.ExecutionAssociation{}, err
		}
		if sc == nil {
			return evaluation.ExecutionAssociation{}, fmt.Errorf("scenario %q not found", req.ScenarioID)
		}
		if req.SuiteID == "" {
			req.SuiteID = sc.SuiteID
		}
		if req.ExecutionType != evaluation.ExecutionBaseline {
			if req.SkillName == "" && sc.TargetSkill != "" {
				req.SkillName = sc.TargetSkill
			}
			if req.SkillVersionID == "" && sc.TargetSkillVersion != "" {
				req.SkillVersionID = sc.TargetSkillVersion
			}
		}
		if req.FixtureTag == "" && sc.Baseline.FixtureTag != "" {
			req.FixtureTag = sc.Baseline.FixtureTag
		}
	}

	lookupKey := req.SkillID
	if lookupKey == "" {
		lookupKey = req.SkillName
	}
	var versions []evaluation.SkillVersion
	if lookupKey != "" {
		if skRec, _ := s.st.GetSkillByIDOrName(lookupKey); skRec != nil {
			req.SkillID = skRec.ID
			if req.SkillName == "" {
				req.SkillName = skRec.SkillName
			}
			versions, _ = s.repo.ListSkillVersions(skRec.ID)
		} else {
			versions, _ = s.repo.ListSkillVersions(lookupKey)
		}
	}

	assoc, err := evaluation.BuildExecutionAssociation(req, sessionCalls, versions)
	if err != nil {
		return evaluation.ExecutionAssociation{}, err
	}
	// If skill was auto-detected from transcript, resolve its versions if not already resolved
	if assoc.SkillVersionID == "" && assoc.SkillName != "" && assoc.ExecutionType == evaluation.ExecutionSkill {
		if skRec, _ := s.st.GetSkillByIDOrName(assoc.SkillName); skRec != nil {
			assoc.SkillID = skRec.ID
			vers, _ := s.repo.ListSkillVersions(skRec.ID)
			if len(vers) > 0 {
				assoc.SkillVersionID = vers[0].ID
				assoc.SkillFingerprint = vers[0].ContentFingerprint
				assoc.VersionMatchMethod = "latest_known"
			}
		}
	}

	if err := s.repo.SaveExecutionAssociation(assoc); err != nil {
		return evaluation.ExecutionAssociation{}, err
	}
	return assoc, nil
}

// AutoEvaluateSkill discovers recent skill invocation windows in captured sessions,
// skips any that were already evaluated on the same (session_id, trigger_call_id, skill_version_id),
// attaches them, and runs deterministic evaluation using the default profile.
func (s *Service) AutoEvaluateSkill(skillID string, limit int) ([]evaluation.EvaluationRun, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}

	recentCalls, err := s.repo.RecentCalls(5000)
	if err != nil {
		return nil, err
	}

	filterName := ""
	resolvedSkillID := skillID
	if skillID != "" {
		if rec, _ := s.st.GetSkillByIDOrName(skillID); rec != nil {
			filterName = rec.SkillName
			resolvedSkillID = rec.ID
		} else {
			filterName = skillID
		}
	}

	candidates := evaluation.DiscoverSkillInvocations(recentCalls, filterName)
	if len(candidates) == 0 {
		return []evaluation.EvaluationRun{}, nil
	}

	existingExecs, _, _ := s.repo.ListExecutionAssociations(evaluation.ExecutionFilter{Limit: 500})
	existingRuns, _, _ := s.repo.ListEvaluationRuns(evaluation.RunFilter{Limit: 500})

	evaluatedExecIDs := make(map[string]bool, len(existingRuns))
	for _, r := range existingRuns {
		evaluatedExecIDs[r.ExecutionID] = true
	}

	alreadyEvaluatedTrigger := make(map[string]bool)
	for _, ex := range existingExecs {
		if evaluatedExecIDs[ex.ID] && ex.SessionID != "" && ex.TriggerCallID != "" {
			alreadyEvaluatedTrigger[ex.SessionID+"|"+ex.TriggerCallID] = true
		}
	}

	var runs []evaluation.EvaluationRun
	for _, c := range candidates {
		if len(runs) >= limit {
			break
		}
		if alreadyEvaluatedTrigger[c.SessionID+"|"+c.TriggerCallID] {
			continue
		}

		req := evaluation.AssociateExecutionRequest{
			SessionID:     c.SessionID,
			SkillID:       resolvedSkillID,
			SkillName:     c.SkillName,
			ExecutionType: evaluation.ExecutionSkill,
			TriggerCallID: c.TriggerCallID,
			Label:         fmt.Sprintf("Auto-evaluated %s (%s)", c.SkillName, c.ShortSessionID),
		}
		assoc, err := s.AttachExecution(req)
		if err != nil {
			continue
		}
		run, err := s.RunEvaluation(StartEvaluationRequest{
			ExecutionID: assoc.ID,
			ProfileID:   evaluation.DefaultProfileID,
		})
		if err != nil {
			continue
		}
		alreadyEvaluatedTrigger[c.SessionID+"|"+c.TriggerCallID] = true
		runs = append(runs, run)
	}
	if runs == nil {
		runs = []evaluation.EvaluationRun{}
	}
	return runs, nil
}

// StartEvaluationRequest triggers an immutable EvaluationRun on a single ExecutionID or across all executions in SuiteID.
type StartEvaluationRequest struct {
	ExecutionID    string `json:"execution_id,omitempty"`
	SuiteID        string `json:"suite_id,omitempty"`
	ProfileID      string `json:"profile_id,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
	EnableLLMJudge bool   `json:"enable_llm_judge,omitempty"`
}

// RunEvaluation evaluates one ExecutionAssociation deterministically (and optionally with an opt-in JudgeRunner),
// persisting an immutable EvaluationRun snapshot.
func (s *Service) RunEvaluation(req StartEvaluationRequest) (evaluation.EvaluationRun, error) {
	if req.IdempotencyKey != "" {
		if existing, err := s.repo.GetEvaluationRunByIdempotencyKey(req.IdempotencyKey); err == nil && existing != nil {
			return *existing, nil
		}
	}

	exec, err := s.repo.GetExecutionAssociation(req.ExecutionID)
	if err != nil {
		return evaluation.EvaluationRun{}, err
	}
	if exec == nil {
		return evaluation.EvaluationRun{}, errors.New("execution association not found")
	}

	var sc *evaluation.BenchmarkScenario
	var tags []string
	if exec.ScenarioID != "" {
		sc, _ = s.repo.GetBenchmarkScenario(exec.ScenarioID)
		if sc != nil {
			tags = append(tags, sc.Tags...)
		}
	}
	if exec.SuiteID != "" {
		if suite, _ := s.repo.GetBenchmarkSuite(exec.SuiteID); suite != nil {
			tags = append(tags, suite.Tags...)
		}
	}

	profileID := req.ProfileID
	if profileID == "" && sc != nil && sc.ProfileID != "" {
		profileID = sc.ProfileID
	}
	if profileID == "" {
		profileID = evaluation.DefaultProfileID
	}

	s.EnsureDefaultProfile()
	profile, err := s.repo.GetEvaluationProfile(profileID)
	if err != nil {
		return evaluation.EvaluationRun{}, err
	}
	if profile == nil {
		p := rules.DefaultProfile()
		profile = &p
	}

	sessionCalls, err := s.repo.CallsBySession(exec.SessionID)
	if err != nil {
		return evaluation.EvaluationRun{}, err
	}
	windowCalls := evaluation.FilterWindowCalls(sessionCalls, *exec)

	runID := generateID("run")
	now := time.Now().UTC()

	// Combine profile rules + scenario-synthesized rules
	combinedRules := make([]evaluation.EvaluationRule, 0, len(profile.Rules)+8)
	combinedRules = append(combinedRules, profile.Rules...)
	combinedRules = append(combinedRules, rules.SynthesizeScenarioRules(sc)...)

	targetSkill := exec.SkillName
	if targetSkill == "" && sc != nil {
		targetSkill = sc.TargetSkill
	}

	evalOut := rules.EvaluateAll(combinedRules, rules.EvalContext{
		RunID:       runID,
		Execution:   *exec,
		Scenario:    sc,
		WindowCalls: windowCalls,
		TargetSkill: targetSkill,
		Tags:        tags,
		Now:         now,
	})

	judgments := evalOut.Judgments
	evidence := evalOut.Evidence
	missingNotes := append([]string{}, evalOut.MissingTelemetryNotes...)

	// Optional LLM-as-a-Judge (disabled unless explicitly configured with consent or opted-in)
	if (req.EnableLLMJudge || (s.judge != nil && s.judge.Enabled())) && s.judge != nil && s.judge.Enabled() {
		jList, jEv, jErr := s.judge.Evaluate(runID, *exec, sc, windowCalls)
		if jErr == nil {
			judgments = append(judgments, jList...)
			evidence = append(evidence, jEv...)
		} else {
			missingNotes = append(missingNotes, "Optional LLM judge skipped: "+jErr.Error())
		}
	}

	breakdown := evaluation.ComputeScore(evaluation.ScorerInput{
		Judgments:             judgments,
		Dimensions:            profile.Dimensions,
		WindowCalls:           windowCalls,
		PassThreshold:         profile.PassThreshold,
		DeduplicatedMatches:   evalOut.DeduplicatedMatches,
		MissingTelemetryNotes: missingNotes,
	})

	profSnapBytes, _ := json.Marshal(profile)
	scSnapBytes := []byte("{}")
	scenarioName := ""
	if sc != nil {
		scSnapBytes, _ = json.Marshal(sc)
		scenarioName = sc.Name
	}

	totalTok := exec.InputTokens + exec.OutputTokens
	cost := stats.CostForModel(exec.Model, exec.Agent, exec.InputTokens, exec.OutputTokens)

	run := evaluation.EvaluationRun{
		ID:                   runID,
		IdempotencyKey:       req.IdempotencyKey,
		ExecutionID:          exec.ID,
		SessionID:            exec.SessionID,
		SuiteID:              exec.SuiteID,
		ScenarioID:           exec.ScenarioID,
		ScenarioName:         scenarioName,
		ProfileID:            profile.ID,
		ProfileVersion:       profile.Version,
		SkillID:              exec.SkillID,
		SkillName:            exec.SkillName,
		SkillVersionID:       exec.SkillVersionID,
		SkillFingerprint:     exec.SkillFingerprint,
		ExecutionType:        exec.ExecutionType,
		Agent:                exec.Agent,
		Model:                exec.Model,
		ScoringVersion:       evaluation.ScoringVersion,
		Status:               breakdown.Status,
		Score:                breakdown.FinalScore,
		SecurityVerdict:      breakdown.SecurityVerdict,
		Breakdown:            breakdown,
		DurationMS:           exec.DurationMS,
		TotalTokens:          totalTok,
		TokensAvailable:      exec.TokensAvailable,
		ToolCallCount:        exec.TotalCalls,
		EstimatedCostUSD:     cost,
		Judgments:            judgments,
		Evidence:             evidence,
		Feedback:             []evaluation.HumanFeedback{},
		Recommendations:      []evaluation.ImprovementInsight{},
		ProfileSnapshotJSON:  string(profSnapBytes),
		ScenarioSnapshotJSON: string(scSnapBytes),
		CallsSnapshot:        exec.Calls,
		CreatedAt:            now,
		UpdatedAt:            now,
	}

	if s.insightHook != nil {
		var prior []evaluation.EvaluationRun
		if run.SkillID != "" {
			prior, _, _ = s.repo.ListEvaluationRuns(evaluation.RunFilter{SkillID: run.SkillID, Limit: 25})
		}
		run.Recommendations = s.insightHook(run, prior)
	}

	if err := s.repo.SaveEvaluationRun(run); err != nil {
		return evaluation.EvaluationRun{}, err
	}
	return run, nil
}

// RunSuiteEvaluation evaluates all attached executions for a BenchmarkSuite and records an EvaluationSuiteRun.
func (s *Service) RunSuiteEvaluation(suiteID, profileID, executionType string) (evaluation.EvaluationSuiteRun, []evaluation.EvaluationRun, error) {
	suite, err := s.repo.GetBenchmarkSuite(suiteID)
	if err != nil {
		return evaluation.EvaluationSuiteRun{}, nil, err
	}
	if suite == nil {
		return evaluation.EvaluationSuiteRun{}, nil, errors.New("benchmark suite not found")
	}
	execs, _, err := s.repo.ListExecutionAssociations(evaluation.ExecutionFilter{
		SuiteID:       suiteID,
		ExecutionType: executionType,
		Limit:         200,
	})
	if err != nil {
		return evaluation.EvaluationSuiteRun{}, nil, err
	}
	if len(execs) == 0 {
		return evaluation.EvaluationSuiteRun{}, nil, errors.New("no executions attached to this benchmark suite yet")
	}

	var runs []evaluation.EvaluationRun
	var runIDs []string
	var scoreSum float64
	evalCount, passed, failed := 0, 0, 0
	secVerdict := string(evaluation.SecurityClean)
	var skillID, skillVerID, skillFP, agent, model string

	for _, ex := range execs {
		r, err := s.RunEvaluation(StartEvaluationRequest{
			ExecutionID: ex.ID,
			ProfileID:   profileID,
		})
		if err != nil {
			continue
		}
		runs = append(runs, r)
		runIDs = append(runIDs, r.ID)
		if skillID == "" && r.SkillID != "" {
			skillID, skillVerID, skillFP = r.SkillID, r.SkillVersionID, r.SkillFingerprint
		}
		if agent == "" && r.Agent != "" {
			agent, model = r.Agent, r.Model
		}
		if r.Score != nil && r.Status != evaluation.StatusUnevaluated {
			evalCount++
			scoreSum += *r.Score
			if r.Status == evaluation.StatusPass {
				passed++
			} else if r.Status == evaluation.StatusFail {
				failed++
			}
		}
		if r.SecurityVerdict == evaluation.SecurityViolation {
			secVerdict = string(evaluation.SecurityViolation)
		} else if r.SecurityVerdict == evaluation.SecurityWarning && secVerdict != string(evaluation.SecurityViolation) {
			secVerdict = string(evaluation.SecurityWarning)
		}
	}

	var avg *float64
	if evalCount > 0 {
		v := math.Round((scoreSum/float64(evalCount))*100) / 100
		avg = &v
	}
	if profileID == "" {
		profileID = suite.ProfileID
	}
	if executionType == "" {
		executionType = string(evaluation.ExecutionSkill)
	}

	sr := evaluation.EvaluationSuiteRun{
		ID:               generateID("suiterun"),
		SuiteID:          suite.ID,
		SuiteName:        suite.Name,
		ProfileID:        profileID,
		SkillID:          skillID,
		SkillVersionID:   skillVerID,
		SkillFingerprint: skillFP,
		ExecutionType:    executionType,
		Agent:            agent,
		Model:            model,
		RunIDs:           runIDs,
		TotalScenarios:   len(suite.Scenarios),
		EvaluatedCount:   evalCount,
		PassedCount:      passed,
		FailedCount:      failed,
		AverageScore:     avg,
		SecurityVerdict:  secVerdict,
		CreatedAt:        time.Now().UTC(),
	}
	_ = s.repo.SaveEvaluationSuiteRun(sr)
	return sr, runs, nil
}

// SubmitHumanFeedback validates human scoring, preserves raw deterministic judgments, and updates layered score breakdown.
func (s *Service) SubmitHumanFeedback(runID string, sub human.Submission) (evaluation.EvaluationRun, error) {
	run, err := s.repo.GetEvaluationRun(runID)
	if err != nil {
		return evaluation.EvaluationRun{}, err
	}
	if run == nil {
		return evaluation.EvaluationRun{}, errors.New("evaluation run not found")
	}

	fb, err := human.ValidateAndBuild(runID, sub)
	if err != nil {
		return evaluation.EvaluationRun{}, err
	}

	var prof evaluation.EvaluationProfile
	if run.ProfileSnapshotJSON != "" && run.ProfileSnapshotJSON != "{}" {
		_ = json.Unmarshal([]byte(run.ProfileSnapshotJSON), &prof)
	}
	sessionCalls, _ := s.repo.CallsBySession(run.SessionID)
	var windowCalls []event.ToolCall
	if exec, _ := s.repo.GetExecutionAssociation(run.ExecutionID); exec != nil {
		windowCalls = evaluation.FilterWindowCalls(sessionCalls, *exec)
	}

	allFeedback := append(append([]evaluation.HumanFeedback{}, run.Feedback...), fb)
	updatedBD := evaluation.ComputeScore(evaluation.ScorerInput{
		Judgments:             run.Judgments,
		Feedback:              allFeedback,
		Dimensions:            prof.Dimensions,
		WindowCalls:           windowCalls,
		PassThreshold:         run.Breakdown.PassThreshold,
		DeduplicatedMatches:   run.Breakdown.DeduplicatedMatches,
		MissingTelemetryNotes: run.Breakdown.MissingTelemetryNotes,
	})

	if err := s.repo.AddHumanFeedback(fb, updatedBD, updatedBD.Status, updatedBD.FinalScore); err != nil {
		return evaluation.EvaluationRun{}, err
	}
	updated, err := s.repo.GetEvaluationRun(runID)
	if err != nil || updated == nil {
		return *run, err
	}
	return *updated, nil
}

// CompareQuery specifies flexible cohort filters for Comparison Dashboard requests.
type CompareQuery struct {
	Mode     benchmark.ComparisonMode `json:"mode"`
	SuiteID  string                   `json:"suite_id,omitempty"`
	SkillID  string                   `json:"skill_id,omitempty"`
	SkillB   string                   `json:"skill_b,omitempty"`
	VersionA string                   `json:"version_a,omitempty"`
	VersionB string                   `json:"version_b,omitempty"`
	RunIDsA  []string                 `json:"run_ids_a,omitempty"`
	RunIDsB  []string                 `json:"run_ids_b,omitempty"`
	AgentA   string                   `json:"agent_a,omitempty"`
	AgentB   string                   `json:"agent_b,omitempty"`
	ModelA   string                   `json:"model_a,omitempty"`
	ModelB   string                   `json:"model_b,omitempty"`
	LabelA   string                   `json:"label_a,omitempty"`
	LabelB   string                   `json:"label_b,omitempty"`
}

// Compare resolves both run cohorts from CompareQuery and executes benchmark.CompareRuns.
func (s *Service) Compare(q CompareQuery) (benchmark.ComparisonReport, error) {
	var runsA, runsB []evaluation.EvaluationRun
	labelA, labelB := q.LabelA, q.LabelB

	loadByIDs := func(ids []string) []evaluation.EvaluationRun {
		var out []evaluation.EvaluationRun
		for _, id := range ids {
			if r, err := s.repo.GetEvaluationRun(id); err == nil && r != nil {
				out = append(out, *r)
			}
		}
		return out
	}

	switch {
	case len(q.RunIDsA) > 0 || len(q.RunIDsB) > 0:
		runsA = loadByIDs(q.RunIDsA)
		runsB = loadByIDs(q.RunIDsB)
		if q.Mode == "" {
			q.Mode = benchmark.CompareRunVsRun
		}

	case q.Mode == benchmark.CompareSkillVsBaseline:
		runsA, _, _ = s.repo.ListEvaluationRuns(evaluation.RunFilter{
			SuiteID:       q.SuiteID,
			ExecutionType: string(evaluation.ExecutionBaseline),
			Limit:         200,
		})
		runsB, _, _ = s.repo.ListEvaluationRuns(evaluation.RunFilter{
			SuiteID:        q.SuiteID,
			SkillID:        q.SkillID,
			SkillVersionID: q.VersionB,
			ExecutionType:  string(evaluation.ExecutionSkill),
			Limit:          200,
		})
		if labelA == "" {
			labelA = "No-Skill Baseline"
		}
		if labelB == "" {
			labelB = "Skill-Enabled (" + nonEmptyStr(q.SkillID, "Target Skill") + ")"
		}

	case q.Mode == benchmark.CompareSkillVsSkill:
		runsA, _, _ = s.repo.ListEvaluationRuns(evaluation.RunFilter{
			SuiteID: q.SuiteID, SkillID: q.SkillID, ExecutionType: string(evaluation.ExecutionSkill), Limit: 200,
		})
		runsB, _, _ = s.repo.ListEvaluationRuns(evaluation.RunFilter{
			SuiteID: q.SuiteID, SkillID: q.SkillB, ExecutionType: string(evaluation.ExecutionSkill), Limit: 200,
		})
		if labelA == "" {
			labelA = q.SkillID
		}
		if labelB == "" {
			labelB = q.SkillB
		}

	case q.Mode == benchmark.CompareAgentModel:
		allRuns, _, _ := s.repo.ListEvaluationRuns(evaluation.RunFilter{
			SuiteID: q.SuiteID, SkillID: q.SkillID, Limit: 400,
		})
		for _, r := range allRuns {
			matchA := (q.AgentA == "" || strings.EqualFold(r.Agent, q.AgentA)) && (q.ModelA == "" || strings.EqualFold(r.Model, q.ModelA))
			matchB := (q.AgentB == "" || strings.EqualFold(r.Agent, q.AgentB)) && (q.ModelB == "" || strings.EqualFold(r.Model, q.ModelB))
			if matchA && (q.AgentA != "" || q.ModelA != "") {
				runsA = append(runsA, r)
			}
			if matchB && (q.AgentB != "" || q.ModelB != "") {
				runsB = append(runsB, r)
			}
		}
		if labelA == "" {
			labelA = strings.Trim(q.AgentA+"/"+q.ModelA, "/")
		}
		if labelB == "" {
			labelB = strings.Trim(q.AgentB+"/"+q.ModelB, "/")
		}

	default:
		q.Mode = benchmark.CompareVersionVsVersion
		runsA, _, _ = s.repo.ListEvaluationRuns(evaluation.RunFilter{
			SuiteID:        q.SuiteID,
			SkillID:        q.SkillID,
			SkillVersionID: q.VersionA,
			ExecutionType:  string(evaluation.ExecutionSkill),
			Limit:          200,
		})
		runsB, _, _ = s.repo.ListEvaluationRuns(evaluation.RunFilter{
			SuiteID:        q.SuiteID,
			SkillID:        q.SkillID,
			SkillVersionID: q.VersionB,
			ExecutionType:  string(evaluation.ExecutionSkill),
			Limit:          200,
		})
		if labelA == "" {
			labelA = nonEmptyStr(q.VersionA, "Version A")
		}
		if labelB == "" {
			labelB = nonEmptyStr(q.VersionB, "Version B")
		}
	}

	var scenarios []evaluation.BenchmarkScenario
	if q.SuiteID != "" {
		scenarios, _ = s.repo.ListBenchmarkScenarios(q.SuiteID)
	}

	return benchmark.CompareRuns(benchmark.ComparisonRequest{
		Mode:      q.Mode,
		LabelA:    labelA,
		LabelB:    labelB,
		RunsA:     runsA,
		RunsB:     runsB,
		Scenarios: scenarios,
	}), nil
}

// DetectAllRegressions scans skills with >= 2 versions and reports regressions between adjacent versions.
func (s *Service) DetectAllRegressions() []benchmark.RegressionFinding {
	skills, err := s.st.ListSkills()
	if err != nil {
		return []benchmark.RegressionFinding{}
	}
	var all []benchmark.RegressionFinding
	for _, sk := range skills {
		vers, _ := s.repo.ListSkillVersions(sk.ID)
		if len(vers) < 2 {
			continue
		}
		// vers[0] is newest, vers[1] is prior revision
		rep, err := s.Compare(CompareQuery{
			Mode:     benchmark.CompareVersionVsVersion,
			SkillID:  sk.ID,
			VersionA: vers[1].ID,
			VersionB: vers[0].ID,
			LabelA:   vers[1].VersionLabel,
			LabelB:   vers[0].VersionLabel,
		})
		if err == nil && rep.Compatibility != benchmark.CompatibilityIncompatible {
			all = append(all, rep.Regressions...)
		}
	}
	if all == nil {
		return []benchmark.RegressionFinding{}
	}
	return all
}

func generateID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UTC().UnixMilli(), hex.EncodeToString(b[:]))
}

func nonEmptyStr(a, fallback string) string {
	if a != "" {
		return a
	}
	return fallback
}
