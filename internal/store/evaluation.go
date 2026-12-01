package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	ddlEvaluationSchema = `
CREATE TABLE IF NOT EXISTS skill_versions (
  id TEXT PRIMARY KEY,
  skill_id TEXT NOT NULL,
  skill_name TEXT NOT NULL,
  revision_number INTEGER NOT NULL DEFAULT 1,
  version_label TEXT NOT NULL DEFAULT '',
  declared_version TEXT NOT NULL DEFAULT '',
  manifest_path TEXT NOT NULL DEFAULT '',
  manifest_hash TEXT NOT NULL DEFAULT '',
  content_fingerprint TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  author TEXT NOT NULL DEFAULT '',
  scope TEXT NOT NULL DEFAULT '',
  agent_hint TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]',
  companion_files TEXT NOT NULL DEFAULT '[]',
  instructions TEXT NOT NULL DEFAULT '',
  line_count INTEGER NOT NULL DEFAULT 0,
  parent_version_id TEXT NOT NULL DEFAULT '',
  change_summary TEXT NOT NULL DEFAULT '',
  trust_status TEXT NOT NULL DEFAULT 'verified',
  findings TEXT NOT NULL DEFAULT '[]',
  metadata TEXT NOT NULL DEFAULT '{}',
  discovered_at TEXT NOT NULL DEFAULT '',
  last_seen_at TEXT NOT NULL DEFAULT '',
  UNIQUE(skill_id, content_fingerprint)
);

CREATE TABLE IF NOT EXISTS evaluation_profiles (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1,
  pass_threshold REAL NOT NULL DEFAULT 70.0,
  is_builtin INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS evaluation_dimensions (
  id TEXT PRIMARY KEY,
  profile_id TEXT NOT NULL,
  key TEXT NOT NULL,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  weight REAL NOT NULL DEFAULT 1.0,
  is_security INTEGER NOT NULL DEFAULT 0,
  display_order INTEGER NOT NULL DEFAULT 0,
  FOREIGN KEY(profile_id) REFERENCES evaluation_profiles(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS evaluation_rules (
  id TEXT PRIMARY KEY,
  profile_id TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  dimension TEXT NOT NULL DEFAULT 'instruction_adherence',
  method TEXT NOT NULL DEFAULT 'deterministic',
  scope TEXT NOT NULL DEFAULT 'execution',
  condition_json TEXT NOT NULL DEFAULT '{}',
  reward_points REAL NOT NULL DEFAULT 0,
  penalty_points REAL NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'medium',
  applicability_json TEXT NOT NULL DEFAULT '{}',
  required INTEGER NOT NULL DEFAULT 0,
  evidence_requirements TEXT NOT NULL DEFAULT '',
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT '',
  FOREIGN KEY(profile_id) REFERENCES evaluation_profiles(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS evaluation_suites (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]',
  target_skill TEXT NOT NULL DEFAULT '',
  profile_id TEXT NOT NULL DEFAULT '',
  template_id TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1,
  schema_version TEXT NOT NULL DEFAULT 'chakshu-benchmark-v1',
  created_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS evaluation_scenarios (
  id TEXT PRIMARY KEY,
  suite_id TEXT NOT NULL,
  name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT '',
  tags TEXT NOT NULL DEFAULT '[]',
  input_prompt TEXT NOT NULL DEFAULT '',
  target_skill TEXT NOT NULL DEFAULT '',
  target_skill_version TEXT NOT NULL DEFAULT '',
  expected_outcomes_json TEXT NOT NULL DEFAULT '[]',
  required_actions_json TEXT NOT NULL DEFAULT '[]',
  forbidden_actions_json TEXT NOT NULL DEFAULT '[]',
  profile_id TEXT NOT NULL DEFAULT '',
  custom_rules_json TEXT NOT NULL DEFAULT '[]',
  baseline_json TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT '',
  FOREIGN KEY(suite_id) REFERENCES evaluation_suites(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS evaluation_executions (
  id TEXT PRIMARY KEY,
  session_id TEXT NOT NULL,
  short_session_id TEXT NOT NULL DEFAULT '',
  suite_id TEXT NOT NULL DEFAULT '',
  scenario_id TEXT NOT NULL DEFAULT '',
  skill_id TEXT NOT NULL DEFAULT '',
  skill_name TEXT NOT NULL DEFAULT '',
  skill_version_id TEXT NOT NULL DEFAULT '',
  skill_fingerprint TEXT NOT NULL DEFAULT '',
  version_match_method TEXT NOT NULL DEFAULT 'none',
  execution_type TEXT NOT NULL DEFAULT 'skill',
  agent TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  cwd TEXT NOT NULL DEFAULT '',
  fixture_tag TEXT NOT NULL DEFAULT '',
  prompt_text TEXT NOT NULL DEFAULT '',
  prompt_hash TEXT NOT NULL DEFAULT '',
  trigger_call_id TEXT NOT NULL DEFAULT '',
  attributed_call_ids_json TEXT NOT NULL DEFAULT '[]',
  attribution_method TEXT NOT NULL DEFAULT 'manual_selection',
  attribution_confidence REAL NOT NULL DEFAULT 1.0,
  total_calls INTEGER NOT NULL DEFAULT 0,
  failed_calls INTEGER NOT NULL DEFAULT 0,
  duration_ms INTEGER NOT NULL DEFAULT 0,
  input_tokens INTEGER NOT NULL DEFAULT 0,
  output_tokens INTEGER NOT NULL DEFAULT 0,
  tokens_available INTEGER NOT NULL DEFAULT 0,
  security_findings_count INTEGER NOT NULL DEFAULT 0,
  label TEXT NOT NULL DEFAULT '',
  notes TEXT NOT NULL DEFAULT '',
  calls_snapshot_json TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS evaluation_suite_runs (
  id TEXT PRIMARY KEY,
  suite_id TEXT NOT NULL,
  suite_name TEXT NOT NULL DEFAULT '',
  profile_id TEXT NOT NULL DEFAULT '',
  skill_id TEXT NOT NULL DEFAULT '',
  skill_version_id TEXT NOT NULL DEFAULT '',
  skill_fingerprint TEXT NOT NULL DEFAULT '',
  execution_type TEXT NOT NULL DEFAULT 'skill',
  agent TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  run_ids_json TEXT NOT NULL DEFAULT '[]',
  total_scenarios INTEGER NOT NULL DEFAULT 0,
  evaluated_count INTEGER NOT NULL DEFAULT 0,
  passed_count INTEGER NOT NULL DEFAULT 0,
  failed_count INTEGER NOT NULL DEFAULT 0,
  average_score REAL,
  security_verdict TEXT NOT NULL DEFAULT 'CLEAN',
  created_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS evaluation_runs (
  id TEXT PRIMARY KEY,
  idempotency_key TEXT NOT NULL DEFAULT '',
  suite_run_id TEXT NOT NULL DEFAULT '',
  execution_id TEXT NOT NULL,
  session_id TEXT NOT NULL,
  suite_id TEXT NOT NULL DEFAULT '',
  scenario_id TEXT NOT NULL DEFAULT '',
  scenario_name TEXT NOT NULL DEFAULT '',
  profile_id TEXT NOT NULL,
  profile_version INTEGER NOT NULL DEFAULT 1,
  skill_id TEXT NOT NULL DEFAULT '',
  skill_name TEXT NOT NULL DEFAULT '',
  skill_version_id TEXT NOT NULL DEFAULT '',
  skill_fingerprint TEXT NOT NULL DEFAULT '',
  execution_type TEXT NOT NULL DEFAULT 'skill',
  agent TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  scoring_version TEXT NOT NULL DEFAULT 'chakshu-eval-v1.0',
  status TEXT NOT NULL DEFAULT 'UNEVALUATED',
  score REAL,
  security_verdict TEXT NOT NULL DEFAULT 'CLEAN',
  breakdown_json TEXT NOT NULL DEFAULT '{}',
  duration_ms INTEGER NOT NULL DEFAULT 0,
  total_tokens INTEGER NOT NULL DEFAULT 0,
  tokens_available INTEGER NOT NULL DEFAULT 0,
  tool_call_count INTEGER NOT NULL DEFAULT 0,
  estimated_cost_usd REAL NOT NULL DEFAULT 0,
  recommendations_json TEXT NOT NULL DEFAULT '[]',
  profile_snapshot_json TEXT NOT NULL DEFAULT '{}',
  scenario_snapshot_json TEXT NOT NULL DEFAULT '{}',
  calls_snapshot_json TEXT NOT NULL DEFAULT '[]',
  created_at TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS evaluation_action_results (
  id TEXT PRIMARY KEY,
  run_id TEXT NOT NULL,
  rule_id TEXT NOT NULL,
  rule_name TEXT NOT NULL DEFAULT '',
  dimension TEXT NOT NULL DEFAULT '',
  method TEXT NOT NULL DEFAULT 'deterministic',
  scope TEXT NOT NULL DEFAULT 'execution',
  severity TEXT NOT NULL DEFAULT 'medium',
  required INTEGER NOT NULL DEFAULT 0,
  target_call_id TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL DEFAULT 'PASS',
  earned_reward REAL NOT NULL DEFAULT 0,
  applied_penalty REAL NOT NULL DEFAULT 0,
  max_reward REAL NOT NULL DEFAULT 0,
  explanation TEXT NOT NULL DEFAULT '',
  evidence_ids_json TEXT NOT NULL DEFAULT '[]',
  evidence_fingerprint TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT '',
  FOREIGN KEY(run_id) REFERENCES evaluation_runs(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS evaluation_evidence (
  id TEXT PRIMARY KEY,
  run_id TEXT NOT NULL,
  rule_id TEXT NOT NULL DEFAULT '',
  call_id TEXT NOT NULL DEFAULT '',
  evidence_type TEXT NOT NULL DEFAULT 'tool_call',
  evidence_fingerprint TEXT NOT NULL DEFAULT '',
  summary TEXT NOT NULL DEFAULT '',
  redacted_snippet TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL DEFAULT '',
  FOREIGN KEY(run_id) REFERENCES evaluation_runs(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS evaluation_feedback (
  id TEXT PRIMARY KEY,
  run_id TEXT NOT NULL,
  target_call_id TEXT NOT NULL DEFAULT '',
  dimension TEXT NOT NULL DEFAULT '',
  verdict TEXT NOT NULL DEFAULT 'PASS',
  reward_points REAL NOT NULL DEFAULT 0,
  penalty_points REAL NOT NULL DEFAULT 0,
  comment TEXT NOT NULL DEFAULT '',
  evidence_refs_json TEXT NOT NULL DEFAULT '[]',
  reviewer TEXT NOT NULL DEFAULT 'developer',
  created_at TEXT NOT NULL DEFAULT '',
  FOREIGN KEY(run_id) REFERENCES evaluation_runs(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS evaluation_judge_config (
  id TEXT PRIMARY KEY,
  enabled INTEGER NOT NULL DEFAULT 0,
  consent_granted INTEGER NOT NULL DEFAULT 0,
  provider TEXT NOT NULL DEFAULT 'local_agent',
  agent_cli TEXT NOT NULL DEFAULT 'claude',
  endpoint_url TEXT NOT NULL DEFAULT '',
  model TEXT NOT NULL DEFAULT '',
  api_key_env TEXT NOT NULL DEFAULT '',
  api_key TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL DEFAULT ''
);`

	ddlEvaluationIndices = `
CREATE INDEX IF NOT EXISTS idx_skill_versions_skill ON skill_versions(skill_id, revision_number DESC);
CREATE INDEX IF NOT EXISTS idx_skill_versions_fp ON skill_versions(content_fingerprint);
CREATE INDEX IF NOT EXISTS idx_eval_dims_profile ON evaluation_dimensions(profile_id);
CREATE INDEX IF NOT EXISTS idx_eval_rules_profile ON evaluation_rules(profile_id);
CREATE INDEX IF NOT EXISTS idx_eval_scenarios_suite ON evaluation_scenarios(suite_id);
CREATE INDEX IF NOT EXISTS idx_eval_exec_session ON evaluation_executions(session_id);
CREATE INDEX IF NOT EXISTS idx_eval_exec_scenario ON evaluation_executions(scenario_id);
CREATE INDEX IF NOT EXISTS idx_eval_exec_skill ON evaluation_executions(skill_id);
CREATE INDEX IF NOT EXISTS idx_eval_runs_skill ON evaluation_runs(skill_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_eval_runs_suite ON evaluation_runs(suite_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_eval_runs_scenario ON evaluation_runs(scenario_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_eval_runs_exec ON evaluation_runs(execution_id);
CREATE INDEX IF NOT EXISTS idx_eval_runs_idem ON evaluation_runs(idempotency_key);
CREATE INDEX IF NOT EXISTS idx_eval_results_run ON evaluation_action_results(run_id);
CREATE INDEX IF NOT EXISTS idx_eval_evidence_run ON evaluation_evidence(run_id);
CREATE INDEX IF NOT EXISTS idx_eval_feedback_run ON evaluation_feedback(run_id);`
)

// QueryDB exposes read access to the underlying *sql.DB for domain repositories.
func (s *Store) QueryDB() *sql.DB {
	return s.db
}

// ExecTx runs fn inside a serialized SQLite write transaction with busy-timeout retries.
func (s *Store) ExecTx(fn func(*sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var err error
	for attempt := 0; attempt < 8; attempt++ {
		var tx *sql.Tx
		tx, err = s.db.Begin()
		if err != nil {
			return err
		}
		err = fn(tx)
		if err == nil {
			err = tx.Commit()
			if err == nil {
				return nil
			}
		} else {
			_ = tx.Rollback()
		}
		if strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "busy") {
			time.Sleep(time.Duration(40*(attempt+1)) * time.Millisecond)
			continue
		}
		return err
	}
	return err
}

// GetSkillByManifestPath looks up an inventory skill record by its manifest_path.
func (s *Store) GetSkillByManifestPath(manifestPath string) (*SkillRecord, error) {
	row := s.db.QueryRow(`SELECT `+querySkillColumns+` FROM skill_inventory WHERE manifest_path = ? LIMIT 1`, manifestPath)
	var rec SkillRecord
	if err := rec.Scan(row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &rec, nil
}

// GetSkillByIDOrName looks up a cataloged skill by exact ID first, then by skill_name.
func (s *Store) GetSkillByIDOrName(idOrName string) (*SkillRecord, error) {
	row := s.db.QueryRow(`SELECT `+querySkillColumns+` FROM skill_inventory WHERE id = ? OR LOWER(skill_name) = LOWER(?) ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END LIMIT 1`, idOrName, idOrName, idOrName)
	var rec SkillRecord
	if err := rec.Scan(row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &rec, nil
}

// RecordSkillVersion persists a content-addressed skill revision if its fingerprint is new,
// or updates last_seen_at if already recorded. Returns the stored record, whether a new version was created, and error.
func (s *Store) RecordSkillVersion(rec SkillVersionRecord) (SkillVersionRecord, bool, error) {
	var stored SkillVersionRecord
	created := false

	err := s.ExecTx(func(tx *sql.Tx) error {
		now := time.Now().UTC()
		if rec.DiscoveredAt.IsZero() {
			rec.DiscoveredAt = now
		}
		if rec.LastSeenAt.IsZero() {
			rec.LastSeenAt = now
		}

		// 1. Check if this (skill_id, content_fingerprint) already exists
		row := tx.QueryRow(`
			SELECT id, skill_id, skill_name, revision_number, version_label, declared_version,
				manifest_path, manifest_hash, content_fingerprint, description, author, scope, agent_hint,
				tags, companion_files, instructions, line_count, parent_version_id, change_summary,
				trust_status, findings, metadata, discovered_at, last_seen_at
			FROM skill_versions
			WHERE skill_id = ? AND content_fingerprint = ? LIMIT 1`,
			rec.SkillID, rec.ContentFingerprint,
		)
		existing, scanErr := scanSkillVersionRow(row)
		if scanErr == nil {
			lastStr := rec.LastSeenAt.UTC().Format(time.RFC3339Nano)
			_, _ = tx.Exec(`UPDATE skill_versions SET last_seen_at = ?, manifest_path = ? WHERE id = ?`, lastStr, rec.ManifestPath, existing.ID)
			existing.LastSeenAt = rec.LastSeenAt
			existing.ManifestPath = rec.ManifestPath
			stored = existing
			created = false
			return nil
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}

		// 2. Determine next revision number and parent version
		var maxRev int
		var prevID string
		_ = tx.QueryRow(`SELECT COALESCE(MAX(revision_number), 0) FROM skill_versions WHERE skill_id = ?`, rec.SkillID).Scan(&maxRev)
		if maxRev > 0 {
			_ = tx.QueryRow(`SELECT id FROM skill_versions WHERE skill_id = ? AND revision_number = ? LIMIT 1`, rec.SkillID, maxRev).Scan(&prevID)
		}

		rec.RevisionNumber = maxRev + 1
		if rec.ParentVersionID == "" {
			rec.ParentVersionID = prevID
		}
		if rec.ID == "" {
			fpShort := rec.ContentFingerprint
			if len(fpShort) > 10 {
				fpShort = fpShort[:10]
			}
			rec.ID = fmt.Sprintf("sv_%s_r%d_%s", sanitizeIDPart(rec.SkillID), rec.RevisionNumber, fpShort)
		}
		if rec.VersionLabel == "" {
			if rec.DeclaredVersion != "" {
				rec.VersionLabel = fmt.Sprintf("r%d (v%s)", rec.RevisionNumber, strings.TrimPrefix(rec.DeclaredVersion, "v"))
			} else {
				rec.VersionLabel = fmt.Sprintf("r%d (%s)", rec.RevisionNumber, shortFingerprint(rec.ContentFingerprint))
			}
		}
		if rec.ChangeSummary == "" {
			if rec.RevisionNumber == 1 {
				rec.ChangeSummary = "Initial discovered revision"
			} else {
				rec.ChangeSummary = fmt.Sprintf("Updated content fingerprint (%s)", shortFingerprint(rec.ContentFingerprint))
			}
		}

		tagsJSON, _ := json.Marshal(nonNilSlice(rec.Tags))
		compJSON, _ := json.Marshal(nonNilSlice(rec.CompanionFiles))
		findingsJSON, _ := json.Marshal(nonNilSlice(rec.Findings))
		metaMap := rec.Metadata
		if metaMap == nil {
			metaMap = map[string]string{}
		}
		metaJSON, _ := json.Marshal(metaMap)

		_, err := tx.Exec(`
			INSERT INTO skill_versions (
				id, skill_id, skill_name, revision_number, version_label, declared_version,
				manifest_path, manifest_hash, content_fingerprint, description, author, scope, agent_hint,
				tags, companion_files, instructions, line_count, parent_version_id, change_summary,
				trust_status, findings, metadata, discovered_at, last_seen_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			rec.ID, rec.SkillID, rec.SkillName, rec.RevisionNumber, rec.VersionLabel, rec.DeclaredVersion,
			rec.ManifestPath, rec.ManifestHash, rec.ContentFingerprint, rec.Description, rec.Author, rec.Scope, rec.AgentHint,
			string(tagsJSON), string(compJSON), rec.Instructions, rec.LineCount, rec.ParentVersionID, rec.ChangeSummary,
			rec.TrustStatus, string(findingsJSON), string(metaJSON),
			rec.DiscoveredAt.UTC().Format(time.RFC3339Nano), rec.LastSeenAt.UTC().Format(time.RFC3339Nano),
		)
		if err != nil {
			return err
		}
		stored = rec
		created = true
		return nil
	})

	return stored, created, err
}

// ListSkillVersions returns all revisions of a skill ordered from newest revision to oldest.
// Matches exact skill_id first so disambiguated skills sharing a skill_name never collide.
func (s *Store) ListSkillVersions(skillID string) ([]SkillVersionRecord, error) {
	queryExact := `
		SELECT id, skill_id, skill_name, revision_number, version_label, declared_version,
			manifest_path, manifest_hash, content_fingerprint, description, author, scope, agent_hint,
			tags, companion_files, instructions, line_count, parent_version_id, change_summary,
			trust_status, findings, metadata, discovered_at, last_seen_at
		FROM skill_versions
		WHERE skill_id = ?
		ORDER BY revision_number DESC`
	out, err := s.querySkillVersions(queryExact, skillID)
	if err != nil || len(out) > 0 {
		return out, err
	}
	queryByName := `
		SELECT id, skill_id, skill_name, revision_number, version_label, declared_version,
			manifest_path, manifest_hash, content_fingerprint, description, author, scope, agent_hint,
			tags, companion_files, instructions, line_count, parent_version_id, change_summary,
			trust_status, findings, metadata, discovered_at, last_seen_at
		FROM skill_versions
		WHERE LOWER(skill_name) = LOWER(?)
		ORDER BY revision_number DESC`
	return s.querySkillVersions(queryByName, skillID)
}

func (s *Store) querySkillVersions(q string, arg string) ([]SkillVersionRecord, error) {
	rows, err := s.db.Query(q, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []SkillVersionRecord
	for rows.Next() {
		v, err := scanSkillVersionRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	if out == nil {
		out = []SkillVersionRecord{}
	}
	return out, rows.Err()
}

// GetSkillVersion retrieves a single SkillVersionRecord by ID or content fingerprint.
func (s *Store) GetSkillVersion(idOrFingerprint string) (*SkillVersionRecord, error) {
	row := s.db.QueryRow(`
		SELECT id, skill_id, skill_name, revision_number, version_label, declared_version,
			manifest_path, manifest_hash, content_fingerprint, description, author, scope, agent_hint,
			tags, companion_files, instructions, line_count, parent_version_id, change_summary,
			trust_status, findings, metadata, discovered_at, last_seen_at
		FROM skill_versions
		WHERE id = ? OR content_fingerprint = ? LIMIT 1`, idOrFingerprint, idOrFingerprint)
	v, err := scanSkillVersionRow(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &v, nil
}

func scanSkillVersionRow(scanner RowScanner) (SkillVersionRecord, error) {
	var v SkillVersionRecord
	var tagsStr, compStr, findingsStr, metaStr, discStr, lastStr string
	err := scanner.Scan(
		&v.ID, &v.SkillID, &v.SkillName, &v.RevisionNumber, &v.VersionLabel, &v.DeclaredVersion,
		&v.ManifestPath, &v.ManifestHash, &v.ContentFingerprint, &v.Description, &v.Author, &v.Scope, &v.AgentHint,
		&tagsStr, &compStr, &v.Instructions, &v.LineCount, &v.ParentVersionID, &v.ChangeSummary,
		&v.TrustStatus, &findingsStr, &metaStr, &discStr, &lastStr,
	)
	if err != nil {
		return v, err
	}
	v.DiscoveredAt, _ = time.Parse(time.RFC3339Nano, discStr)
	v.LastSeenAt, _ = time.Parse(time.RFC3339Nano, lastStr)
	_ = json.Unmarshal([]byte(tagsStr), &v.Tags)
	_ = json.Unmarshal([]byte(compStr), &v.CompanionFiles)
	_ = json.Unmarshal([]byte(findingsStr), &v.Findings)
	_ = json.Unmarshal([]byte(metaStr), &v.Metadata)
	if v.Tags == nil {
		v.Tags = []string{}
	}
	if v.CompanionFiles == nil {
		v.CompanionFiles = []string{}
	}
	if v.Findings == nil {
		v.Findings = []string{}
	}
	if v.Metadata == nil {
		v.Metadata = map[string]string{}
	}
	return v, nil
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func shortFingerprint(fp string) string {
	if len(fp) > 8 {
		return fp[:8]
	}
	return fp
}

func sanitizeIDPart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	out := b.String()
	if out == "" {
		return "skill"
	}
	return out
}

// JudgeConfigRecord stores the opt-in LLM-as-a-Judge configuration in SQLite.
type JudgeConfigRecord struct {
	ID             string    `json:"id"`
	Enabled        bool      `json:"enabled"`
	ConsentGranted bool      `json:"consent_granted"`
	Provider       string    `json:"provider"`  // "local_agent" | "openai_compatible" | "anthropic" | "gemini"
	AgentCLI       string    `json:"agent_cli"` // "claude" | "agy" | "codex" | "gemini"
	EndpointURL    string    `json:"endpoint_url"`
	Model          string    `json:"model"`
	APIKeyEnv      string    `json:"api_key_env"`
	APIKey         string    `json:"-"` // write-only; never serialized back to UI
	HasAPIKey      bool      `json:"has_api_key"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// GetJudgeConfig returns the persisted LLM judge config, defaulting to disabled + local_agent.
func (s *Store) GetJudgeConfig() (JudgeConfigRecord, error) {
	cfg := JudgeConfigRecord{
		ID:       "default",
		Provider: "local_agent",
		AgentCLI: "claude",
	}
	row := s.db.QueryRow(`
		SELECT id, enabled, consent_granted, provider, agent_cli, endpoint_url, model, api_key_env, api_key, updated_at
		FROM evaluation_judge_config WHERE id = 'default' LIMIT 1`)
	var enInt, consInt int
	var updatedStr string
	err := row.Scan(
		&cfg.ID, &enInt, &consInt, &cfg.Provider, &cfg.AgentCLI,
		&cfg.EndpointURL, &cfg.Model, &cfg.APIKeyEnv, &cfg.APIKey, &updatedStr,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return cfg, nil
		}
		return cfg, err
	}
	cfg.Enabled = enInt != 0
	cfg.ConsentGranted = consInt != 0
	cfg.HasAPIKey = cfg.APIKey != ""
	cfg.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
	return cfg, nil
}

// SaveJudgeConfig persists the opt-in LLM judge config. Empty newAPIKey preserves any existing key unless clearAPIKey is true.
func (s *Store) SaveJudgeConfig(cfg JudgeConfigRecord, newAPIKey string, clearAPIKey bool) (JudgeConfigRecord, error) {
	now := time.Now().UTC()
	if cfg.ID == "" {
		cfg.ID = "default"
	}
	if cfg.Provider == "" {
		cfg.Provider = "local_agent"
	}
	err := s.ExecTx(func(tx *sql.Tx) error {
		existingKey := ""
		_ = tx.QueryRow(`SELECT api_key FROM evaluation_judge_config WHERE id = ?`, cfg.ID).Scan(&existingKey)
		finalKey := existingKey
		if clearAPIKey {
			finalKey = ""
		} else if newAPIKey != "" {
			finalKey = newAPIKey
		}

		enInt, consInt := 0, 0
		if cfg.Enabled {
			enInt = 1
		}
		if cfg.ConsentGranted {
			consInt = 1
		}
		_, err := tx.Exec(`
			INSERT INTO evaluation_judge_config (
				id, enabled, consent_granted, provider, agent_cli, endpoint_url, model, api_key_env, api_key, updated_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				enabled = excluded.enabled,
				consent_granted = excluded.consent_granted,
				provider = excluded.provider,
				agent_cli = excluded.agent_cli,
				endpoint_url = excluded.endpoint_url,
				model = excluded.model,
				api_key_env = excluded.api_key_env,
				api_key = excluded.api_key,
				updated_at = excluded.updated_at`,
			cfg.ID, enInt, consInt, cfg.Provider, cfg.AgentCLI, cfg.EndpointURL,
			cfg.Model, cfg.APIKeyEnv, finalKey, now.Format(time.RFC3339Nano),
		)
		return err
	})
	if err != nil {
		return JudgeConfigRecord{}, err
	}
	return s.GetJudgeConfig()
}
