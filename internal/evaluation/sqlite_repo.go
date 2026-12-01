package evaluation

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/store"
)

// SQLiteRepository implements Repository using Chakshu's local SQLite Store.
type SQLiteRepository struct {
	st *store.Store
}

// NewSQLiteRepository binds the evaluation domain repository to an open store.Store.
func NewSQLiteRepository(st *store.Store) *SQLiteRepository {
	return &SQLiteRepository{st: st}
}

func toSkillVersion(r store.SkillVersionRecord) SkillVersion {
	return SkillVersion{
		ID:                 r.ID,
		SkillID:            r.SkillID,
		SkillName:          r.SkillName,
		RevisionNumber:     r.RevisionNumber,
		VersionLabel:       r.VersionLabel,
		DeclaredVersion:    r.DeclaredVersion,
		ManifestPath:       r.ManifestPath,
		ManifestHash:       r.ManifestHash,
		ContentFingerprint: r.ContentFingerprint,
		Description:        r.Description,
		Author:             r.Author,
		Scope:              r.Scope,
		AgentHint:          r.AgentHint,
		Tags:               r.Tags,
		CompanionFiles:     r.CompanionFiles,
		Instructions:       r.Instructions,
		LineCount:          r.LineCount,
		ParentVersionID:    r.ParentVersionID,
		ChangeSummary:      r.ChangeSummary,
		TrustStatus:        r.TrustStatus,
		Findings:           r.Findings,
		Metadata:           r.Metadata,
		DiscoveredAt:       r.DiscoveredAt,
		LastSeenAt:         r.LastSeenAt,
	}
}

func fromSkillVersion(v SkillVersion) store.SkillVersionRecord {
	return store.SkillVersionRecord{
		ID:                 v.ID,
		SkillID:            v.SkillID,
		SkillName:          v.SkillName,
		RevisionNumber:     v.RevisionNumber,
		VersionLabel:       v.VersionLabel,
		DeclaredVersion:    v.DeclaredVersion,
		ManifestPath:       v.ManifestPath,
		ManifestHash:       v.ManifestHash,
		ContentFingerprint: v.ContentFingerprint,
		Description:        v.Description,
		Author:             v.Author,
		Scope:              v.Scope,
		AgentHint:          v.AgentHint,
		Tags:               v.Tags,
		CompanionFiles:     v.CompanionFiles,
		Instructions:       v.Instructions,
		LineCount:          v.LineCount,
		ParentVersionID:    v.ParentVersionID,
		ChangeSummary:      v.ChangeSummary,
		TrustStatus:        v.TrustStatus,
		Findings:           v.Findings,
		Metadata:           v.Metadata,
		DiscoveredAt:       v.DiscoveredAt,
		LastSeenAt:         v.LastSeenAt,
	}
}

func (r *SQLiteRepository) SaveSkillVersion(v SkillVersion) (SkillVersion, error) {
	stored, _, err := r.st.RecordSkillVersion(fromSkillVersion(v))
	if err != nil {
		return SkillVersion{}, err
	}
	return toSkillVersion(stored), nil
}

func (r *SQLiteRepository) ListSkillVersions(skillID string) ([]SkillVersion, error) {
	recs, err := r.st.ListSkillVersions(skillID)
	if err != nil {
		return nil, err
	}
	out := make([]SkillVersion, 0, len(recs))
	for _, rec := range recs {
		out = append(out, toSkillVersion(rec))
	}
	return out, nil
}

func (r *SQLiteRepository) GetSkillVersion(versionID string) (*SkillVersion, error) {
	rec, err := r.st.GetSkillVersion(versionID)
	if err != nil || rec == nil {
		return nil, err
	}
	v := toSkillVersion(*rec)
	return &v, nil
}

func (r *SQLiteRepository) GetSkillVersionByFingerprint(skillID, fingerprint string) (*SkillVersion, error) {
	recs, err := r.st.ListSkillVersions(skillID)
	if err != nil {
		return nil, err
	}
	for _, rec := range recs {
		if rec.ContentFingerprint == fingerprint {
			v := toSkillVersion(rec)
			return &v, nil
		}
	}
	return nil, nil
}

func (r *SQLiteRepository) SaveEvaluationProfile(p EvaluationProfile) error {
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	if p.Version <= 0 {
		p.Version = 1
	}
	if p.PassThreshold <= 0 {
		p.PassThreshold = 70.0
	}

	return r.st.ExecTx(func(tx *sql.Tx) error {
		builtinInt := 0
		if p.IsBuiltin {
			builtinInt = 1
		}
		_, err := tx.Exec(`
			INSERT INTO evaluation_profiles (id, name, description, version, pass_threshold, is_builtin, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				description = excluded.description,
				version = excluded.version,
				pass_threshold = excluded.pass_threshold,
				updated_at = excluded.updated_at`,
			p.ID, p.Name, p.Description, p.Version, p.PassThreshold, builtinInt,
			p.CreatedAt.UTC().Format(time.RFC3339Nano), p.UpdatedAt.UTC().Format(time.RFC3339Nano),
		)
		if err != nil {
			return err
		}

		if len(p.Dimensions) > 0 {
			if _, err := tx.Exec(`DELETE FROM evaluation_dimensions WHERE profile_id = ?`, p.ID); err != nil {
				return err
			}
			for idx, d := range p.Dimensions {
				dimID := d.ID
				if dimID == "" {
					dimID = fmt.Sprintf("dim_%s_%s", p.ID, d.Key)
				}
				secInt := 0
				if d.IsSecurity {
					secInt = 1
				}
				order := d.DisplayOrder
				if order == 0 {
					order = idx + 1
				}
				if _, err := tx.Exec(`
					INSERT INTO evaluation_dimensions (id, profile_id, key, name, description, weight, is_security, display_order)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
					dimID, p.ID, d.Key, d.Name, d.Description, d.Weight, secInt, order,
				); err != nil {
					return err
				}
			}
		}

		for _, rule := range p.Rules {
			rule.ProfileID = p.ID
			if err := upsertRuleTx(tx, rule, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func upsertRuleTx(tx *sql.Tx, rule EvaluationRule, now time.Time) error {
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = now
	}
	rule.UpdatedAt = now
	if rule.Version <= 0 {
		rule.Version = 1
	}
	if rule.Method == "" {
		rule.Method = MethodDeterministic
	}
	if rule.Scope == "" {
		rule.Scope = ScopeExecution
	}
	if rule.Severity == "" {
		rule.Severity = SeverityMedium
	}
	if rule.Dimension == "" {
		rule.Dimension = DimInstructionAdherence
	}
	condJSON, _ := json.Marshal(rule.Condition)
	appJSON, _ := json.Marshal(rule.Applicability)
	reqInt := 0
	if rule.Required {
		reqInt = 1
	}
	enInt := 0
	if rule.Enabled {
		enInt = 1
	}
	_, err := tx.Exec(`
		INSERT INTO evaluation_rules (
			id, profile_id, version, name, description, dimension, method, scope,
			condition_json, reward_points, penalty_points, severity, applicability_json,
			required, evidence_requirements, enabled, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			profile_id = excluded.profile_id,
			version = excluded.version,
			name = excluded.name,
			description = excluded.description,
			dimension = excluded.dimension,
			method = excluded.method,
			scope = excluded.scope,
			condition_json = excluded.condition_json,
			reward_points = excluded.reward_points,
			penalty_points = excluded.penalty_points,
			severity = excluded.severity,
			applicability_json = excluded.applicability_json,
			required = excluded.required,
			evidence_requirements = excluded.evidence_requirements,
			enabled = excluded.enabled,
			updated_at = excluded.updated_at`,
		rule.ID, rule.ProfileID, rule.Version, rule.Name, rule.Description, rule.Dimension,
		string(rule.Method), string(rule.Scope), string(condJSON), rule.RewardPoints, rule.PenaltyPoints,
		string(rule.Severity), string(appJSON), reqInt, rule.EvidenceRequirements, enInt,
		rule.CreatedAt.UTC().Format(time.RFC3339Nano), rule.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (r *SQLiteRepository) GetEvaluationProfile(profileID string) (*EvaluationProfile, error) {
	db := r.st.QueryDB()
	row := db.QueryRow(`SELECT id, name, description, version, pass_threshold, is_builtin, created_at, updated_at FROM evaluation_profiles WHERE id = ?`, profileID)
	var p EvaluationProfile
	var builtinInt int
	var createdStr, updatedStr string
	if err := row.Scan(&p.ID, &p.Name, &p.Description, &p.Version, &p.PassThreshold, &builtinInt, &createdStr, &updatedStr); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	p.IsBuiltin = builtinInt != 0
	p.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)

	dims, err := r.listDimensions(p.ID)
	if err != nil {
		return nil, err
	}
	p.Dimensions = dims
	rules, err := r.ListEvaluationRules(p.ID)
	if err != nil {
		return nil, err
	}
	p.Rules = rules
	return &p, nil
}

func (r *SQLiteRepository) listDimensions(profileID string) ([]EvaluationDimension, error) {
	rows, err := r.st.QueryDB().Query(`
		SELECT id, profile_id, key, name, description, weight, is_security, display_order
		FROM evaluation_dimensions WHERE profile_id = ? ORDER BY display_order ASC, key ASC`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []EvaluationDimension
	for rows.Next() {
		var d EvaluationDimension
		var secInt int
		if err := rows.Scan(&d.ID, &d.ProfileID, &d.Key, &d.Name, &d.Description, &d.Weight, &secInt, &d.DisplayOrder); err != nil {
			return nil, err
		}
		d.IsSecurity = secInt != 0
		out = append(out, d)
	}
	if out == nil {
		out = []EvaluationDimension{}
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) ListEvaluationProfiles() ([]EvaluationProfile, error) {
	rows, err := r.st.QueryDB().Query(`SELECT id, name, description, version, pass_threshold, is_builtin, created_at, updated_at FROM evaluation_profiles ORDER BY is_builtin DESC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var profiles []EvaluationProfile
	for rows.Next() {
		var p EvaluationProfile
		var builtinInt int
		var createdStr, updatedStr string
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.Version, &p.PassThreshold, &builtinInt, &createdStr, &updatedStr); err != nil {
			return nil, err
		}
		p.IsBuiltin = builtinInt != 0
		p.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
		p.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
		profiles = append(profiles, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range profiles {
		profiles[i].Dimensions, _ = r.listDimensions(profiles[i].ID)
		profiles[i].Rules, _ = r.ListEvaluationRules(profiles[i].ID)
	}
	if profiles == nil {
		profiles = []EvaluationProfile{}
	}
	return profiles, nil
}

func (r *SQLiteRepository) SaveEvaluationRule(rule EvaluationRule) error {
	return r.st.ExecTx(func(tx *sql.Tx) error {
		return upsertRuleTx(tx, rule, time.Now().UTC())
	})
}

func (r *SQLiteRepository) GetEvaluationRule(ruleID string) (*EvaluationRule, error) {
	row := r.st.QueryDB().QueryRow(`
		SELECT id, profile_id, version, name, description, dimension, method, scope,
			condition_json, reward_points, penalty_points, severity, applicability_json,
			required, evidence_requirements, enabled, created_at, updated_at
		FROM evaluation_rules WHERE id = ?`, ruleID)
	rule, err := scanRuleRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &rule, nil
}

func (r *SQLiteRepository) ListEvaluationRules(profileID string) ([]EvaluationRule, error) {
	var rows *sql.Rows
	var err error
	if profileID != "" {
		rows, err = r.st.QueryDB().Query(`
			SELECT id, profile_id, version, name, description, dimension, method, scope,
				condition_json, reward_points, penalty_points, severity, applicability_json,
				required, evidence_requirements, enabled, created_at, updated_at
			FROM evaluation_rules WHERE profile_id = ? ORDER BY created_at ASC, id ASC`, profileID)
	} else {
		rows, err = r.st.QueryDB().Query(`
			SELECT id, profile_id, version, name, description, dimension, method, scope,
				condition_json, reward_points, penalty_points, severity, applicability_json,
				required, evidence_requirements, enabled, created_at, updated_at
			FROM evaluation_rules ORDER BY created_at ASC, id ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []EvaluationRule
	for rows.Next() {
		rule, err := scanRuleRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	if out == nil {
		out = []EvaluationRule{}
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) DeleteEvaluationRule(ruleID string) error {
	return r.st.ExecTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM evaluation_rules WHERE id = ?`, ruleID)
		return err
	})
}

func scanRuleRow(scanner store.RowScanner) (EvaluationRule, error) {
	var rule EvaluationRule
	var methodStr, scopeStr, condStr, sevStr, appStr, createdStr, updatedStr string
	var reqInt, enInt int
	err := scanner.Scan(
		&rule.ID, &rule.ProfileID, &rule.Version, &rule.Name, &rule.Description, &rule.Dimension,
		&methodStr, &scopeStr, &condStr, &rule.RewardPoints, &rule.PenaltyPoints,
		&sevStr, &appStr, &reqInt, &rule.EvidenceRequirements, &enInt, &createdStr, &updatedStr,
	)
	if err != nil {
		return rule, err
	}
	rule.Method = EvalMethod(methodStr)
	rule.Scope = RuleScope(scopeStr)
	rule.Severity = RuleSeverity(sevStr)
	rule.Required = reqInt != 0
	rule.Enabled = enInt != 0
	rule.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	rule.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
	_ = json.Unmarshal([]byte(condStr), &rule.Condition)
	_ = json.Unmarshal([]byte(appStr), &rule.Applicability)
	return rule, nil
}

func (r *SQLiteRepository) SaveBenchmarkSuite(suite BenchmarkSuite) error {
	now := time.Now().UTC()
	if suite.CreatedAt.IsZero() {
		suite.CreatedAt = now
	}
	suite.UpdatedAt = now
	if suite.Version <= 0 {
		suite.Version = 1
	}
	if suite.SchemaVersion == "" {
		suite.SchemaVersion = "chakshu-benchmark-v1"
	}
	tagsJSON, _ := json.Marshal(ensureStrings(suite.Tags))

	return r.st.ExecTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO evaluation_suites (
				id, name, description, category, tags, target_skill, profile_id,
				template_id, version, schema_version, created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name = excluded.name,
				description = excluded.description,
				category = excluded.category,
				tags = excluded.tags,
				target_skill = excluded.target_skill,
				profile_id = excluded.profile_id,
				template_id = excluded.template_id,
				version = excluded.version,
				schema_version = excluded.schema_version,
				updated_at = excluded.updated_at`,
			suite.ID, suite.Name, suite.Description, suite.Category, string(tagsJSON),
			suite.TargetSkill, suite.ProfileID, suite.TemplateID, suite.Version, suite.SchemaVersion,
			suite.CreatedAt.UTC().Format(time.RFC3339Nano), suite.UpdatedAt.UTC().Format(time.RFC3339Nano),
		)
		if err != nil {
			return err
		}
		for _, sc := range suite.Scenarios {
			sc.SuiteID = suite.ID
			if err := upsertScenarioTx(tx, sc, now); err != nil {
				return err
			}
		}
		return nil
	})
}

func upsertScenarioTx(tx *sql.Tx, sc BenchmarkScenario, now time.Time) error {
	if sc.CreatedAt.IsZero() {
		sc.CreatedAt = now
	}
	sc.UpdatedAt = now
	tagsJSON, _ := json.Marshal(ensureStrings(sc.Tags))
	outcomesJSON, _ := json.Marshal(sc.ExpectedOutcomes)
	if sc.ExpectedOutcomes == nil {
		outcomesJSON = []byte("[]")
	}
	reqJSON, _ := json.Marshal(sc.RequiredActions)
	if sc.RequiredActions == nil {
		reqJSON = []byte("[]")
	}
	forbJSON, _ := json.Marshal(sc.ForbiddenActions)
	if sc.ForbiddenActions == nil {
		forbJSON = []byte("[]")
	}
	rulesJSON, _ := json.Marshal(sc.CustomRules)
	if sc.CustomRules == nil {
		rulesJSON = []byte("[]")
	}
	baseJSON, _ := json.Marshal(sc.Baseline)

	_, err := tx.Exec(`
		INSERT INTO evaluation_scenarios (
			id, suite_id, name, description, category, tags, input_prompt,
			target_skill, target_skill_version, expected_outcomes_json, required_actions_json,
			forbidden_actions_json, profile_id, custom_rules_json, baseline_json, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			suite_id = excluded.suite_id,
			name = excluded.name,
			description = excluded.description,
			category = excluded.category,
			tags = excluded.tags,
			input_prompt = excluded.input_prompt,
			target_skill = excluded.target_skill,
			target_skill_version = excluded.target_skill_version,
			expected_outcomes_json = excluded.expected_outcomes_json,
			required_actions_json = excluded.required_actions_json,
			forbidden_actions_json = excluded.forbidden_actions_json,
			profile_id = excluded.profile_id,
			custom_rules_json = excluded.custom_rules_json,
			baseline_json = excluded.baseline_json,
			updated_at = excluded.updated_at`,
		sc.ID, sc.SuiteID, sc.Name, sc.Description, sc.Category, string(tagsJSON),
		sc.InputPrompt, sc.TargetSkill, sc.TargetSkillVersion,
		string(outcomesJSON), string(reqJSON), string(forbJSON),
		sc.ProfileID, string(rulesJSON), string(baseJSON),
		sc.CreatedAt.UTC().Format(time.RFC3339Nano), sc.UpdatedAt.UTC().Format(time.RFC3339Nano),
	)
	return err
}

func (r *SQLiteRepository) GetBenchmarkSuite(suiteID string) (*BenchmarkSuite, error) {
	row := r.st.QueryDB().QueryRow(`
		SELECT id, name, description, category, tags, target_skill, profile_id,
			template_id, version, schema_version, created_at, updated_at
		FROM evaluation_suites WHERE id = ?`, suiteID)
	suite, err := scanSuiteRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	scenarios, err := r.ListBenchmarkScenarios(suite.ID)
	if err != nil {
		return nil, err
	}
	suite.Scenarios = scenarios
	suite.ScenarioCount = len(scenarios)
	return &suite, nil
}

func (r *SQLiteRepository) ListBenchmarkSuites() ([]BenchmarkSuite, error) {
	rows, err := r.st.QueryDB().Query(`
		SELECT id, name, description, category, tags, target_skill, profile_id,
			template_id, version, schema_version, created_at, updated_at
		FROM evaluation_suites ORDER BY updated_at DESC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var suites []BenchmarkSuite
	for rows.Next() {
		suite, err := scanSuiteRow(rows)
		if err != nil {
			return nil, err
		}
		suites = append(suites, suite)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range suites {
		scs, _ := r.ListBenchmarkScenarios(suites[i].ID)
		suites[i].Scenarios = scs
		suites[i].ScenarioCount = len(scs)
	}
	if suites == nil {
		suites = []BenchmarkSuite{}
	}
	return suites, nil
}

func (r *SQLiteRepository) DeleteBenchmarkSuite(suiteID string) error {
	return r.st.ExecTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM evaluation_scenarios WHERE suite_id = ?`, suiteID); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM evaluation_suites WHERE id = ?`, suiteID)
		return err
	})
}

func (r *SQLiteRepository) SaveBenchmarkScenario(sc BenchmarkScenario) error {
	return r.st.ExecTx(func(tx *sql.Tx) error {
		return upsertScenarioTx(tx, sc, time.Now().UTC())
	})
}

func (r *SQLiteRepository) GetBenchmarkScenario(scenarioID string) (*BenchmarkScenario, error) {
	row := r.st.QueryDB().QueryRow(`
		SELECT id, suite_id, name, description, category, tags, input_prompt,
			target_skill, target_skill_version, expected_outcomes_json, required_actions_json,
			forbidden_actions_json, profile_id, custom_rules_json, baseline_json, created_at, updated_at
		FROM evaluation_scenarios WHERE id = ?`, scenarioID)
	sc, err := scanScenarioRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &sc, nil
}

func (r *SQLiteRepository) ListBenchmarkScenarios(suiteID string) ([]BenchmarkScenario, error) {
	var rows *sql.Rows
	var err error
	if suiteID != "" {
		rows, err = r.st.QueryDB().Query(`
			SELECT id, suite_id, name, description, category, tags, input_prompt,
				target_skill, target_skill_version, expected_outcomes_json, required_actions_json,
				forbidden_actions_json, profile_id, custom_rules_json, baseline_json, created_at, updated_at
			FROM evaluation_scenarios WHERE suite_id = ? ORDER BY created_at ASC, id ASC`, suiteID)
	} else {
		rows, err = r.st.QueryDB().Query(`
			SELECT id, suite_id, name, description, category, tags, input_prompt,
				target_skill, target_skill_version, expected_outcomes_json, required_actions_json,
				forbidden_actions_json, profile_id, custom_rules_json, baseline_json, created_at, updated_at
			FROM evaluation_scenarios ORDER BY created_at ASC, id ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []BenchmarkScenario
	for rows.Next() {
		sc, err := scanScenarioRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	if out == nil {
		out = []BenchmarkScenario{}
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) DeleteBenchmarkScenario(scenarioID string) error {
	return r.st.ExecTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM evaluation_scenarios WHERE id = ?`, scenarioID)
		return err
	})
}

func scanSuiteRow(scanner store.RowScanner) (BenchmarkSuite, error) {
	var s BenchmarkSuite
	var tagsStr, createdStr, updatedStr string
	err := scanner.Scan(
		&s.ID, &s.Name, &s.Description, &s.Category, &tagsStr,
		&s.TargetSkill, &s.ProfileID, &s.TemplateID, &s.Version, &s.SchemaVersion,
		&createdStr, &updatedStr,
	)
	if err != nil {
		return s, err
	}
	s.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	s.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
	_ = json.Unmarshal([]byte(tagsStr), &s.Tags)
	if s.Tags == nil {
		s.Tags = []string{}
	}
	return s, nil
}

func scanScenarioRow(scanner store.RowScanner) (BenchmarkScenario, error) {
	var sc BenchmarkScenario
	var tagsStr, outStr, reqStr, forbStr, rulesStr, baseStr, createdStr, updatedStr string
	err := scanner.Scan(
		&sc.ID, &sc.SuiteID, &sc.Name, &sc.Description, &sc.Category, &tagsStr,
		&sc.InputPrompt, &sc.TargetSkill, &sc.TargetSkillVersion,
		&outStr, &reqStr, &forbStr, &sc.ProfileID, &rulesStr, &baseStr,
		&createdStr, &updatedStr,
	)
	if err != nil {
		return sc, err
	}
	sc.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	sc.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
	_ = json.Unmarshal([]byte(tagsStr), &sc.Tags)
	_ = json.Unmarshal([]byte(outStr), &sc.ExpectedOutcomes)
	_ = json.Unmarshal([]byte(reqStr), &sc.RequiredActions)
	_ = json.Unmarshal([]byte(forbStr), &sc.ForbiddenActions)
	_ = json.Unmarshal([]byte(rulesStr), &sc.CustomRules)
	_ = json.Unmarshal([]byte(baseStr), &sc.Baseline)
	if sc.Tags == nil {
		sc.Tags = []string{}
	}
	if sc.ExpectedOutcomes == nil {
		sc.ExpectedOutcomes = []OutcomeExpectation{}
	}
	if sc.RequiredActions == nil {
		sc.RequiredActions = []ActionExpectation{}
	}
	if sc.ForbiddenActions == nil {
		sc.ForbiddenActions = []ActionExpectation{}
	}
	if sc.CustomRules == nil {
		sc.CustomRules = []EvaluationRule{}
	}
	return sc, nil
}

func (r *SQLiteRepository) SaveExecutionAssociation(exec ExecutionAssociation) error {
	if exec.CreatedAt.IsZero() {
		exec.CreatedAt = time.Now().UTC()
	}
	callIDsJSON, _ := json.Marshal(ensureStrings(exec.AttributedCallIDs))
	callsSnapJSON, _ := json.Marshal(exec.Calls)
	if exec.Calls == nil {
		callsSnapJSON = []byte("[]")
	}
	tokAvail := 0
	if exec.TokensAvailable {
		tokAvail = 1
	}

	return r.st.ExecTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO evaluation_executions (
				id, session_id, short_session_id, suite_id, scenario_id, skill_id, skill_name,
				skill_version_id, skill_fingerprint, version_match_method, execution_type,
				agent, model, cwd, fixture_tag, prompt_text, prompt_hash, trigger_call_id,
				attributed_call_ids_json, attribution_method, attribution_confidence,
				total_calls, failed_calls, duration_ms, input_tokens, output_tokens,
				tokens_available, security_findings_count, label, notes, calls_snapshot_json, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				suite_id = excluded.suite_id,
				scenario_id = excluded.scenario_id,
				skill_id = excluded.skill_id,
				skill_name = excluded.skill_name,
				skill_version_id = excluded.skill_version_id,
				skill_fingerprint = excluded.skill_fingerprint,
				version_match_method = excluded.version_match_method,
				execution_type = excluded.execution_type,
				fixture_tag = excluded.fixture_tag,
				label = excluded.label,
				notes = excluded.notes`,
			exec.ID, exec.SessionID, exec.ShortSessionID, exec.SuiteID, exec.ScenarioID,
			exec.SkillID, exec.SkillName, exec.SkillVersionID, exec.SkillFingerprint,
			exec.VersionMatchMethod, string(exec.ExecutionType), exec.Agent, exec.Model,
			exec.CWD, exec.FixtureTag, exec.PromptText, exec.PromptHash, exec.TriggerCallID,
			string(callIDsJSON), string(exec.AttributionMethod), exec.AttributionConfidence,
			exec.TotalCalls, exec.FailedCalls, exec.DurationMS, exec.InputTokens, exec.OutputTokens,
			tokAvail, exec.SecurityFindingsCount, exec.Label, exec.Notes, string(callsSnapJSON),
			exec.CreatedAt.UTC().Format(time.RFC3339Nano),
		)
		return err
	})
}

func (r *SQLiteRepository) GetExecutionAssociation(execID string) (*ExecutionAssociation, error) {
	row := r.st.QueryDB().QueryRow(`
		SELECT id, session_id, short_session_id, suite_id, scenario_id, skill_id, skill_name,
			skill_version_id, skill_fingerprint, version_match_method, execution_type,
			agent, model, cwd, fixture_tag, prompt_text, prompt_hash, trigger_call_id,
			attributed_call_ids_json, attribution_method, attribution_confidence,
			total_calls, failed_calls, duration_ms, input_tokens, output_tokens,
			tokens_available, security_findings_count, label, notes, calls_snapshot_json, created_at
		FROM evaluation_executions WHERE id = ?`, execID)
	ex, err := scanExecutionRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &ex, nil
}

func (r *SQLiteRepository) ListExecutionAssociations(f ExecutionFilter) ([]ExecutionAssociation, int, error) {
	var clauses []string
	var args []any
	if f.SkillID != "" {
		clauses = append(clauses, `(skill_id = ? OR LOWER(skill_name) = LOWER(?))`)
		args = append(args, f.SkillID, f.SkillID)
	}
	if f.SkillVersionID != "" {
		clauses = append(clauses, `skill_version_id = ?`)
		args = append(args, f.SkillVersionID)
	}
	if f.SuiteID != "" {
		clauses = append(clauses, `suite_id = ?`)
		args = append(args, f.SuiteID)
	}
	if f.ScenarioID != "" {
		clauses = append(clauses, `scenario_id = ?`)
		args = append(args, f.ScenarioID)
	}
	if f.SessionID != "" {
		clauses = append(clauses, `session_id = ?`)
		args = append(args, f.SessionID)
	}
	if f.ExecutionType != "" {
		clauses = append(clauses, `execution_type = ?`)
		args = append(args, f.ExecutionType)
	}

	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int
	if err := r.st.QueryDB().QueryRow(`SELECT COUNT(*) FROM evaluation_executions`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	query := `
		SELECT id, session_id, short_session_id, suite_id, scenario_id, skill_id, skill_name,
			skill_version_id, skill_fingerprint, version_match_method, execution_type,
			agent, model, cwd, fixture_tag, prompt_text, prompt_hash, trigger_call_id,
			attributed_call_ids_json, attribution_method, attribution_confidence,
			total_calls, failed_calls, duration_ms, input_tokens, output_tokens,
			tokens_available, security_findings_count, label, notes, calls_snapshot_json, created_at
		FROM evaluation_executions` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	qArgs := append(append([]any{}, args...), limit, f.Offset)
	rows, err := r.st.QueryDB().Query(query, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []ExecutionAssociation
	for rows.Next() {
		ex, err := scanExecutionRow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, ex)
	}
	if out == nil {
		out = []ExecutionAssociation{}
	}
	return out, total, rows.Err()
}

func (r *SQLiteRepository) DeleteExecutionAssociation(execID string) error {
	return r.st.ExecTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`DELETE FROM evaluation_executions WHERE id = ?`, execID)
		return err
	})
}

func scanExecutionRow(scanner store.RowScanner) (ExecutionAssociation, error) {
	var ex ExecutionAssociation
	var execType, callIDsStr, attrMethod, callsSnapStr, createdStr string
	var tokAvail int
	err := scanner.Scan(
		&ex.ID, &ex.SessionID, &ex.ShortSessionID, &ex.SuiteID, &ex.ScenarioID,
		&ex.SkillID, &ex.SkillName, &ex.SkillVersionID, &ex.SkillFingerprint,
		&ex.VersionMatchMethod, &execType, &ex.Agent, &ex.Model, &ex.CWD, &ex.FixtureTag,
		&ex.PromptText, &ex.PromptHash, &ex.TriggerCallID, &callIDsStr, &attrMethod,
		&ex.AttributionConfidence, &ex.TotalCalls, &ex.FailedCalls, &ex.DurationMS,
		&ex.InputTokens, &ex.OutputTokens, &tokAvail, &ex.SecurityFindingsCount,
		&ex.Label, &ex.Notes, &callsSnapStr, &createdStr,
	)
	if err != nil {
		return ex, err
	}
	ex.ExecutionType = ExecutionType(execType)
	ex.AttributionMethod = AttributionMethod(attrMethod)
	ex.TokensAvailable = tokAvail != 0
	ex.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	_ = json.Unmarshal([]byte(callIDsStr), &ex.AttributedCallIDs)
	_ = json.Unmarshal([]byte(callsSnapStr), &ex.Calls)
	if ex.AttributedCallIDs == nil {
		ex.AttributedCallIDs = []string{}
	}
	if ex.Calls == nil {
		ex.Calls = []AttributedCallSummary{}
	}
	return ex, nil
}

func (r *SQLiteRepository) SaveEvaluationRun(run EvaluationRun) error {
	now := time.Now().UTC()
	if run.CreatedAt.IsZero() {
		run.CreatedAt = now
	}
	run.UpdatedAt = now
	if run.ScoringVersion == "" {
		run.ScoringVersion = ScoringVersion
	}

	breakdownJSON, _ := json.Marshal(run.Breakdown)
	recsJSON, _ := json.Marshal(run.Recommendations)
	if run.Recommendations == nil {
		recsJSON = []byte("[]")
	}
	callsSnapJSON, _ := json.Marshal(run.CallsSnapshot)
	if run.CallsSnapshot == nil {
		callsSnapJSON = []byte("[]")
	}
	if run.ProfileSnapshotJSON == "" {
		run.ProfileSnapshotJSON = "{}"
	}
	if run.ScenarioSnapshotJSON == "" {
		run.ScenarioSnapshotJSON = "{}"
	}
	tokAvail := 0
	if run.TokensAvailable {
		tokAvail = 1
	}

	var scoreVal any
	if run.Score != nil {
		scoreVal = *run.Score
	}

	return r.st.ExecTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO evaluation_runs (
				id, idempotency_key, suite_run_id, execution_id, session_id, suite_id,
				scenario_id, scenario_name, profile_id, profile_version, skill_id, skill_name,
				skill_version_id, skill_fingerprint, execution_type, agent, model,
				scoring_version, status, score, security_verdict, breakdown_json,
				duration_ms, total_tokens, tokens_available, tool_call_count, estimated_cost_usd,
				recommendations_json, profile_snapshot_json, scenario_snapshot_json, calls_snapshot_json,
				created_at, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID, run.IdempotencyKey, run.SuiteRunID, run.ExecutionID, run.SessionID, run.SuiteID,
			run.ScenarioID, run.ScenarioName, run.ProfileID, run.ProfileVersion, run.SkillID, run.SkillName,
			run.SkillVersionID, run.SkillFingerprint, string(run.ExecutionType), run.Agent, run.Model,
			run.ScoringVersion, string(run.Status), scoreVal, string(run.SecurityVerdict), string(breakdownJSON),
			run.DurationMS, run.TotalTokens, tokAvail, run.ToolCallCount, run.EstimatedCostUSD,
			string(recsJSON), run.ProfileSnapshotJSON, run.ScenarioSnapshotJSON, string(callsSnapJSON),
			run.CreatedAt.UTC().Format(time.RFC3339Nano), run.UpdatedAt.UTC().Format(time.RFC3339Nano),
		)
		if err != nil {
			return err
		}

		for _, ev := range run.Evidence {
			evCreated := ev.CreatedAt
			if evCreated.IsZero() {
				evCreated = now
			}
			if _, err := tx.Exec(`
				INSERT INTO evaluation_evidence (
					id, run_id, rule_id, call_id, evidence_type, evidence_fingerprint, summary, redacted_snippet, created_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				ev.ID, run.ID, ev.RuleID, ev.CallID, ev.EvidenceType, ev.EvidenceFingerprint,
				ev.Summary, ev.RedactedSnippet, evCreated.UTC().Format(time.RFC3339Nano),
			); err != nil {
				return err
			}
		}

		for _, j := range run.Judgments {
			jCreated := j.CreatedAt
			if jCreated.IsZero() {
				jCreated = now
			}
			reqInt := 0
			if j.Required {
				reqInt = 1
			}
			evIDsJSON, _ := json.Marshal(ensureStrings(j.EvidenceIDs))
			if _, err := tx.Exec(`
				INSERT INTO evaluation_action_results (
					id, run_id, rule_id, rule_name, dimension, method, scope, severity, required,
					target_call_id, status, earned_reward, applied_penalty, max_reward,
					explanation, evidence_ids_json, evidence_fingerprint, created_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				j.ID, run.ID, j.RuleID, j.RuleName, j.Dimension, string(j.Method), string(j.Scope),
				string(j.Severity), reqInt, j.TargetCallID, string(j.Status),
				j.EarnedReward, j.AppliedPenalty, j.MaxReward, j.Explanation,
				string(evIDsJSON), j.EvidenceFingerprint, jCreated.UTC().Format(time.RFC3339Nano),
			); err != nil {
				return err
			}
		}

		for _, fb := range run.Feedback {
			fbCreated := fb.CreatedAt
			if fbCreated.IsZero() {
				fbCreated = now
			}
			refsJSON, _ := json.Marshal(ensureStrings(fb.EvidenceRefs))
			if _, err := tx.Exec(`
				INSERT INTO evaluation_feedback (
					id, run_id, target_call_id, dimension, verdict, reward_points, penalty_points,
					comment, evidence_refs_json, reviewer, created_at
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				fb.ID, run.ID, fb.TargetCallID, fb.Dimension, string(fb.Verdict),
				fb.RewardPoints, fb.PenaltyPoints, fb.Comment, string(refsJSON), fb.Reviewer,
				fbCreated.UTC().Format(time.RFC3339Nano),
			); err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *SQLiteRepository) GetEvaluationRun(runID string) (*EvaluationRun, error) {
	row := r.st.QueryDB().QueryRow(`
		SELECT id, idempotency_key, suite_run_id, execution_id, session_id, suite_id,
			scenario_id, scenario_name, profile_id, profile_version, skill_id, skill_name,
			skill_version_id, skill_fingerprint, execution_type, agent, model,
			scoring_version, status, score, security_verdict, breakdown_json,
			duration_ms, total_tokens, tokens_available, tool_call_count, estimated_cost_usd,
			recommendations_json, profile_snapshot_json, scenario_snapshot_json, calls_snapshot_json,
			created_at, updated_at
		FROM evaluation_runs WHERE id = ?`, runID)
	run, err := scanRunRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if err := r.populateRunDetails(&run); err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *SQLiteRepository) GetEvaluationRunByIdempotencyKey(key string) (*EvaluationRun, error) {
	if key == "" {
		return nil, nil
	}
	row := r.st.QueryDB().QueryRow(`
		SELECT id, idempotency_key, suite_run_id, execution_id, session_id, suite_id,
			scenario_id, scenario_name, profile_id, profile_version, skill_id, skill_name,
			skill_version_id, skill_fingerprint, execution_type, agent, model,
			scoring_version, status, score, security_verdict, breakdown_json,
			duration_ms, total_tokens, tokens_available, tool_call_count, estimated_cost_usd,
			recommendations_json, profile_snapshot_json, scenario_snapshot_json, calls_snapshot_json,
			created_at, updated_at
		FROM evaluation_runs WHERE idempotency_key = ? ORDER BY created_at DESC LIMIT 1`, key)
	run, err := scanRunRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if err := r.populateRunDetails(&run); err != nil {
		return nil, err
	}
	return &run, nil
}

func (r *SQLiteRepository) populateRunDetails(run *EvaluationRun) error {
	db := r.st.QueryDB()

	// Judgments
	jRows, err := db.Query(`
		SELECT id, run_id, rule_id, rule_name, dimension, method, scope, severity, required,
			target_call_id, status, earned_reward, applied_penalty, max_reward,
			explanation, evidence_ids_json, evidence_fingerprint, created_at
		FROM evaluation_action_results WHERE run_id = ? ORDER BY created_at ASC, id ASC`, run.ID)
	if err != nil {
		return err
	}
	defer jRows.Close()
	for jRows.Next() {
		var j ActionJudgment
		var methodStr, scopeStr, sevStr, statusStr, evIDsStr, createdStr string
		var reqInt int
		if err := jRows.Scan(
			&j.ID, &j.RunID, &j.RuleID, &j.RuleName, &j.Dimension, &methodStr, &scopeStr, &sevStr, &reqInt,
			&j.TargetCallID, &statusStr, &j.EarnedReward, &j.AppliedPenalty, &j.MaxReward,
			&j.Explanation, &evIDsStr, &j.EvidenceFingerprint, &createdStr,
		); err != nil {
			return err
		}
		j.Method = EvalMethod(methodStr)
		j.Scope = RuleScope(scopeStr)
		j.Severity = RuleSeverity(sevStr)
		j.Required = reqInt != 0
		j.Status = EvalStatus(statusStr)
		j.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
		_ = json.Unmarshal([]byte(evIDsStr), &j.EvidenceIDs)
		run.Judgments = append(run.Judgments, j)
	}
	if run.Judgments == nil {
		run.Judgments = []ActionJudgment{}
	}

	// Evidence
	eRows, err := db.Query(`
		SELECT id, run_id, rule_id, call_id, evidence_type, evidence_fingerprint, summary, redacted_snippet, created_at
		FROM evaluation_evidence WHERE run_id = ? ORDER BY created_at ASC, id ASC`, run.ID)
	if err != nil {
		return err
	}
	defer eRows.Close()
	for eRows.Next() {
		var ev EvaluationEvidence
		var createdStr string
		if err := eRows.Scan(&ev.ID, &ev.RunID, &ev.RuleID, &ev.CallID, &ev.EvidenceType, &ev.EvidenceFingerprint, &ev.Summary, &ev.RedactedSnippet, &createdStr); err != nil {
			return err
		}
		ev.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
		run.Evidence = append(run.Evidence, ev)
	}
	if run.Evidence == nil {
		run.Evidence = []EvaluationEvidence{}
	}

	// Feedback
	fRows, err := db.Query(`
		SELECT id, run_id, target_call_id, dimension, verdict, reward_points, penalty_points,
			comment, evidence_refs_json, reviewer, created_at
		FROM evaluation_feedback WHERE run_id = ? ORDER BY created_at ASC, id ASC`, run.ID)
	if err != nil {
		return err
	}
	defer fRows.Close()
	for fRows.Next() {
		var fb HumanFeedback
		var verdictStr, refsStr, createdStr string
		if err := fRows.Scan(&fb.ID, &fb.RunID, &fb.TargetCallID, &fb.Dimension, &verdictStr, &fb.RewardPoints, &fb.PenaltyPoints, &fb.Comment, &refsStr, &fb.Reviewer, &createdStr); err != nil {
			return err
		}
		fb.Verdict = EvalStatus(verdictStr)
		fb.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
		_ = json.Unmarshal([]byte(refsStr), &fb.EvidenceRefs)
		run.Feedback = append(run.Feedback, fb)
	}
	if run.Feedback == nil {
		run.Feedback = []HumanFeedback{}
	}
	return nil
}

func (r *SQLiteRepository) ListEvaluationRuns(f RunFilter) ([]EvaluationRun, int, error) {
	var clauses []string
	var args []any
	if f.SkillID != "" {
		clauses = append(clauses, `(skill_id = ? OR LOWER(skill_name) = LOWER(?))`)
		args = append(args, f.SkillID, f.SkillID)
	}
	if f.SkillVersionID != "" {
		clauses = append(clauses, `(skill_version_id = ? OR skill_fingerprint = ?)`)
		args = append(args, f.SkillVersionID, f.SkillVersionID)
	}
	if f.SuiteID != "" {
		clauses = append(clauses, `suite_id = ?`)
		args = append(args, f.SuiteID)
	}
	if f.ScenarioID != "" {
		clauses = append(clauses, `scenario_id = ?`)
		args = append(args, f.ScenarioID)
	}
	if f.ExecutionID != "" {
		clauses = append(clauses, `execution_id = ?`)
		args = append(args, f.ExecutionID)
	}
	if f.SessionID != "" {
		clauses = append(clauses, `session_id = ?`)
		args = append(args, f.SessionID)
	}
	if f.Status != "" {
		clauses = append(clauses, `UPPER(status) = UPPER(?)`)
		args = append(args, f.Status)
	}
	if f.ExecutionType != "" {
		clauses = append(clauses, `execution_type = ?`)
		args = append(args, f.ExecutionType)
	}

	where := ""
	if len(clauses) > 0 {
		where = " WHERE " + strings.Join(clauses, " AND ")
	}

	var total int
	if err := r.st.QueryDB().QueryRow(`SELECT COUNT(*) FROM evaluation_runs`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	query := `
		SELECT id, idempotency_key, suite_run_id, execution_id, session_id, suite_id,
			scenario_id, scenario_name, profile_id, profile_version, skill_id, skill_name,
			skill_version_id, skill_fingerprint, execution_type, agent, model,
			scoring_version, status, score, security_verdict, breakdown_json,
			duration_ms, total_tokens, tokens_available, tool_call_count, estimated_cost_usd,
			recommendations_json, profile_snapshot_json, scenario_snapshot_json, calls_snapshot_json,
			created_at, updated_at
		FROM evaluation_runs` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	qArgs := append(append([]any{}, args...), limit, f.Offset)
	rows, err := r.st.QueryDB().Query(query, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []EvaluationRun
	for rows.Next() {
		run, err := scanRunRow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, run)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	for i := range out {
		_ = r.populateRunDetails(&out[i])
	}
	if out == nil {
		out = []EvaluationRun{}
	}
	return out, total, nil
}

func scanRunRow(scanner store.RowScanner) (EvaluationRun, error) {
	var run EvaluationRun
	var execType, statusStr, secStr, bdStr, recsStr, callsStr, createdStr, updatedStr string
	var scoreNull sql.NullFloat64
	var tokAvail int
	err := scanner.Scan(
		&run.ID, &run.IdempotencyKey, &run.SuiteRunID, &run.ExecutionID, &run.SessionID, &run.SuiteID,
		&run.ScenarioID, &run.ScenarioName, &run.ProfileID, &run.ProfileVersion, &run.SkillID, &run.SkillName,
		&run.SkillVersionID, &run.SkillFingerprint, &execType, &run.Agent, &run.Model,
		&run.ScoringVersion, &statusStr, &scoreNull, &secStr, &bdStr,
		&run.DurationMS, &run.TotalTokens, &tokAvail, &run.ToolCallCount, &run.EstimatedCostUSD,
		&recsStr, &run.ProfileSnapshotJSON, &run.ScenarioSnapshotJSON, &callsStr,
		&createdStr, &updatedStr,
	)
	if err != nil {
		return run, err
	}
	run.ExecutionType = ExecutionType(execType)
	run.Status = EvalStatus(statusStr)
	run.SecurityVerdict = SecurityVerdict(secStr)
	run.TokensAvailable = tokAvail != 0
	if scoreNull.Valid {
		val := scoreNull.Float64
		run.Score = &val
	}
	run.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
	run.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
	_ = json.Unmarshal([]byte(bdStr), &run.Breakdown)
	_ = json.Unmarshal([]byte(recsStr), &run.Recommendations)
	_ = json.Unmarshal([]byte(callsStr), &run.CallsSnapshot)
	if run.Recommendations == nil {
		run.Recommendations = []ImprovementInsight{}
	}
	if run.CallsSnapshot == nil {
		run.CallsSnapshot = []AttributedCallSummary{}
	}
	return run, nil
}

// AddHumanFeedback appends human reviewer feedback while leaving raw deterministic judgments untouched,
// and updates the layered ScoreBreakdown on the run.
func (r *SQLiteRepository) AddHumanFeedback(fb HumanFeedback, updatedBreakdown ScoreBreakdown, updatedStatus EvalStatus, updatedScore *float64) error {
	now := time.Now().UTC()
	if fb.CreatedAt.IsZero() {
		fb.CreatedAt = now
	}
	refsJSON, _ := json.Marshal(ensureStrings(fb.EvidenceRefs))
	bdJSON, _ := json.Marshal(updatedBreakdown)
	var scoreVal any
	if updatedScore != nil {
		scoreVal = *updatedScore
	}

	return r.st.ExecTx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`
			INSERT INTO evaluation_feedback (
				id, run_id, target_call_id, dimension, verdict, reward_points, penalty_points,
				comment, evidence_refs_json, reviewer, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			fb.ID, fb.RunID, fb.TargetCallID, fb.Dimension, string(fb.Verdict),
			fb.RewardPoints, fb.PenaltyPoints, fb.Comment, string(refsJSON), fb.Reviewer,
			fb.CreatedAt.UTC().Format(time.RFC3339Nano),
		); err != nil {
			return err
		}
		_, err := tx.Exec(`
			UPDATE evaluation_runs
			SET status = ?, score = ?, breakdown_json = ?, updated_at = ?
			WHERE id = ?`,
			string(updatedStatus), scoreVal, string(bdJSON), now.Format(time.RFC3339Nano), fb.RunID,
		)
		return err
	})
}

func (r *SQLiteRepository) SaveEvaluationSuiteRun(sr EvaluationSuiteRun) error {
	if sr.CreatedAt.IsZero() {
		sr.CreatedAt = time.Now().UTC()
	}
	runIDsJSON, _ := json.Marshal(ensureStrings(sr.RunIDs))
	var avgVal any
	if sr.AverageScore != nil {
		avgVal = *sr.AverageScore
	}
	return r.st.ExecTx(func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO evaluation_suite_runs (
				id, suite_id, suite_name, profile_id, skill_id, skill_version_id, skill_fingerprint,
				execution_type, agent, model, run_ids_json, total_scenarios, evaluated_count,
				passed_count, failed_count, average_score, security_verdict, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			sr.ID, sr.SuiteID, sr.SuiteName, sr.ProfileID, sr.SkillID, sr.SkillVersionID, sr.SkillFingerprint,
			sr.ExecutionType, sr.Agent, sr.Model, string(runIDsJSON), sr.TotalScenarios, sr.EvaluatedCount,
			sr.PassedCount, sr.FailedCount, avgVal, sr.SecurityVerdict, sr.CreatedAt.UTC().Format(time.RFC3339Nano),
		)
		return err
	})
}

func (r *SQLiteRepository) ListEvaluationSuiteRuns(suiteID string) ([]EvaluationSuiteRun, error) {
	var rows *sql.Rows
	var err error
	if suiteID != "" {
		rows, err = r.st.QueryDB().Query(`
			SELECT id, suite_id, suite_name, profile_id, skill_id, skill_version_id, skill_fingerprint,
				execution_type, agent, model, run_ids_json, total_scenarios, evaluated_count,
				passed_count, failed_count, average_score, security_verdict, created_at
			FROM evaluation_suite_runs WHERE suite_id = ? ORDER BY created_at DESC`, suiteID)
	} else {
		rows, err = r.st.QueryDB().Query(`
			SELECT id, suite_id, suite_name, profile_id, skill_id, skill_version_id, skill_fingerprint,
				execution_type, agent, model, run_ids_json, total_scenarios, evaluated_count,
				passed_count, failed_count, average_score, security_verdict, created_at
			FROM evaluation_suite_runs ORDER BY created_at DESC LIMIT 100`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []EvaluationSuiteRun
	for rows.Next() {
		var sr EvaluationSuiteRun
		var runIDsStr, createdStr string
		var avgNull sql.NullFloat64
		if err := rows.Scan(
			&sr.ID, &sr.SuiteID, &sr.SuiteName, &sr.ProfileID, &sr.SkillID, &sr.SkillVersionID, &sr.SkillFingerprint,
			&sr.ExecutionType, &sr.Agent, &sr.Model, &runIDsStr, &sr.TotalScenarios, &sr.EvaluatedCount,
			&sr.PassedCount, &sr.FailedCount, &avgNull, &sr.SecurityVerdict, &createdStr,
		); err != nil {
			return nil, err
		}
		if avgNull.Valid {
			v := avgNull.Float64
			sr.AverageScore = &v
		}
		sr.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
		_ = json.Unmarshal([]byte(runIDsStr), &sr.RunIDs)
		if sr.RunIDs == nil {
			sr.RunIDs = []string{}
		}
		out = append(out, sr)
	}
	if out == nil {
		out = []EvaluationSuiteRun{}
	}
	return out, rows.Err()
}

func (r *SQLiteRepository) CallsBySession(sessionID string) ([]event.ToolCall, error) {
	return r.st.BySession(sessionID)
}

func (r *SQLiteRepository) RecentCalls(limit int) ([]event.ToolCall, error) {
	if limit <= 0 {
		limit = 5000
	}
	return r.st.Recent(limit)
}

func ensureStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
