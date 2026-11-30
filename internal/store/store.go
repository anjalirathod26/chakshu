// Package store persists tool calls and per-file read offsets in SQLite.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"chakshu/internal/event"
)

const schema = `
CREATE TABLE IF NOT EXISTS tool_calls (
  id TEXT PRIMARY KEY, agent TEXT NOT NULL DEFAULT '', model TEXT NOT NULL DEFAULT '', session_id TEXT,
  tool TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL DEFAULT '', input TEXT, cwd TEXT, ts TEXT, source TEXT,
  status TEXT, exit_code INTEGER, duration_ms INTEGER, output TEXT, underlying_tool TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS offsets (path TEXT PRIMARY KEY, off INTEGER NOT NULL);

CREATE TABLE IF NOT EXISTS security_events (
  event_id TEXT PRIMARY KEY,
  session_id TEXT,
  trace_id TEXT,
  parent_event_id TEXT,
  timestamp TEXT,
  agent_id TEXT,
  model_name TEXT,
  tool TEXT,
  kind TEXT,
  action_type TEXT,
  risk_score INTEGER,
  severity TEXT,
  decision TEXT,
  raw_json TEXT,
  prev_hash TEXT,
  event_hash TEXT
);

CREATE TABLE IF NOT EXISTS incidents (
  id TEXT PRIMARY KEY,
  session_id TEXT,
  title TEXT,
  severity TEXT,
  status TEXT,
  threat_category TEXT,
  summary TEXT,
  target_resource TEXT,
  agent TEXT,
  model TEXT,
  tool TEXT,
  cwd TEXT,
  lineage TEXT,
  payload_preview TEXT,
  created_at TEXT,
  updated_at TEXT
);

CREATE TABLE IF NOT EXISTS mcp_inventory (
  id TEXT PRIMARY KEY,
  server_name TEXT,
  command TEXT,
  config_path TEXT,
  trust_status TEXT,
  env_secrets_count INTEGER,
  flags TEXT,
  env_vars TEXT,
  args TEXT,
  recommendations TEXT,
  discovered_at TEXT,
  last_seen_at TEXT
);

CREATE TABLE IF NOT EXISTS skill_inventory (
  id TEXT PRIMARY KEY,
  skill_name TEXT,
  manifest_path TEXT,
  sha256_hash TEXT,
  trust_status TEXT,
  findings_count INTEGER,
  findings TEXT,
  discovered_at TEXT,
  last_seen_at TEXT
);`

const indices = `
CREATE INDEX IF NOT EXISTS idx_calls_session ON tool_calls(session_id);
CREATE INDEX IF NOT EXISTS idx_calls_agent ON tool_calls(agent);
CREATE INDEX IF NOT EXISTS idx_calls_model ON tool_calls(model);
CREATE INDEX IF NOT EXISTS idx_sec_events_session ON security_events(session_id);
CREATE INDEX IF NOT EXISTS idx_sec_events_severity ON security_events(severity);
CREATE INDEX IF NOT EXISTS idx_sec_events_ts ON security_events(timestamp);
CREATE INDEX IF NOT EXISTS idx_incidents_session ON incidents(session_id);
CREATE INDEX IF NOT EXISTS idx_incidents_severity ON incidents(severity);`

type Store struct {
	db *sql.DB
	mu sync.Mutex
}

// DefaultPath is ~/.chakshu/chakshu.db.
func DefaultPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".chakshu", "chakshu.db"), nil
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec("PRAGMA busy_timeout = 10000;"); err != nil {
		return nil, err
	}
	if _, err := db.Exec("PRAGMA journal_mode = WAL;"); err != nil {
		return nil, err
	}
	if _, err := db.Exec("PRAGMA synchronous = NORMAL;"); err != nil {
		return nil, err
	}
	if _, err := db.Exec(schema); err != nil {
		return nil, err
	}
	for _, column := range []string{"status TEXT", "exit_code INTEGER", "duration_ms INTEGER", "output TEXT", "underlying_tool TEXT", "input_tokens INTEGER", "output_tokens INTEGER", "model TEXT"} {
		if _, err := db.Exec("ALTER TABLE tool_calls ADD COLUMN " + column); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return nil, err
		}
	}
	for _, column := range []string{"target_resource TEXT", "agent TEXT", "model TEXT", "tool TEXT", "cwd TEXT", "lineage TEXT", "payload_preview TEXT"} {
		if _, err := db.Exec("ALTER TABLE incidents ADD COLUMN " + column); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return nil, err
		}
	}
	for _, column := range []string{"flags TEXT", "env_vars TEXT", "args TEXT", "recommendations TEXT"} {
		if _, err := db.Exec("ALTER TABLE mcp_inventory ADD COLUMN " + column); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return nil, err
		}
	}
	for _, column := range []string{"findings TEXT"} {
		if _, err := db.Exec("ALTER TABLE skill_inventory ADD COLUMN " + column); err != nil && !strings.Contains(err.Error(), "duplicate column") {
			return nil, err
		}
	}
	if _, err := db.Exec(indices); err != nil {
		return nil, err
	}
	// Remove blank rows created by orphaned results in earlier versions.
	_, _ = db.Exec(`DELETE FROM tool_calls WHERE agent = '' AND tool = ''`)

	// Backfill model within sessions where at least one call recorded a model.
	_, _ = db.Exec(`UPDATE tool_calls
		SET model = (
			SELECT m.model
			FROM tool_calls m
			WHERE m.session_id = tool_calls.session_id
			  AND m.model IS NOT NULL
			  AND m.model != ''
			LIMIT 1
		)
		WHERE (model IS NULL OR model = '')
		  AND EXISTS (
			SELECT 1
			FROM tool_calls m
			WHERE m.session_id = tool_calls.session_id
			  AND m.model IS NOT NULL
			  AND m.model != ''
		  )`)

	// Backfill default agent models for legacy sessions with no recorded model.
	_, _ = db.Exec(`UPDATE tool_calls SET model = 'gpt-4o' WHERE agent = 'codex' AND (model IS NULL OR model = '')`)
	_, _ = db.Exec(`UPDATE tool_calls SET model = 'gemini-2.5-flash' WHERE agent = 'gemini' AND (model IS NULL OR model = '')`)
	_, _ = db.Exec(`UPDATE tool_calls SET model = 'claude-3-5-sonnet' WHERE agent = 'claudecode' AND (model IS NULL OR model = '')`)

	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// Reset clears calls and offsets so every transcript is read again next run.
func (s *Store) Reset() (calls, files int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`SELECT COUNT(*) FROM tool_calls`).Scan(&calls); err != nil {
		return 0, 0, err
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM offsets`).Scan(&files); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(`DELETE FROM tool_calls`); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(`DELETE FROM offsets`); err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return calls, files, nil
}

// ResetFromNow clears calls and records current file offsets so transcripts are
// not rescanned, and only new events from this point forward will be ingested.
func (s *Store) ResetFromNow(fileOffsets map[string]int64) (calls, files int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	if err := tx.QueryRow(`SELECT COUNT(*) FROM tool_calls`).Scan(&calls); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(`DELETE FROM tool_calls`); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(`DELETE FROM offsets`); err != nil {
		return 0, 0, err
	}

	stmt, err := tx.Prepare(`INSERT INTO offsets (path, off) VALUES (?, ?)`)
	if err != nil {
		return 0, 0, err
	}
	defer stmt.Close()

	for p, off := range fileOffsets {
		if _, err := stmt.Exec(p, off); err != nil {
			return 0, 0, err
		}
		files++
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	return calls, files, nil
}

// Offset returns how many bytes of path have already been ingested.
func (s *Store) Offset(path string) (int64, error) {
	var off int64
	err := s.db.QueryRow(`SELECT off FROM offsets WHERE path = ?`, path).Scan(&off)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return off, err
}

// Commit stores calls and advances the file offset in one transaction, so a
// crash can never skip or double-count lines.
func (s *Store) Commit(path string, calls []event.ToolCall, newOff int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var err error
	for attempt := 0; attempt < 10; attempt++ {
		err = s.commitTx(path, calls, newOff)
		if err == nil {
			return nil
		}
		if strings.Contains(err.Error(), "locked") || strings.Contains(err.Error(), "busy") {
			time.Sleep(time.Duration(50*(attempt+1)) * time.Millisecond)
			continue
		}
		return err
	}
	return err
}

func (s *Store) commitTx(path string, calls []event.ToolCall, newOff int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range calls {
		if c.Completed {
			var started string
			_ = tx.QueryRow(`SELECT COALESCE(ts,'') FROM tool_calls WHERE id=?`, c.ID).Scan(&started)
			durationMS := int64(0)
			if start, err := time.Parse(time.RFC3339Nano, started); err == nil && !c.Timestamp.IsZero() && c.Timestamp.After(start) {
				durationMS = c.Timestamp.Sub(start).Milliseconds()
			}
			res, err := tx.Exec(`UPDATE tool_calls SET status=?,exit_code=?,duration_ms=?,output=?,model=CASE WHEN ? != '' THEN ? ELSE model END WHERE id=?`,
				c.Status, c.ExitCode, durationMS, c.Output, c.Model, c.Model, c.ID)
			if err != nil {
				return err
			}
			if affected, _ := res.RowsAffected(); affected > 0 {
				continue
			}
			// Parallel tool calls are stored as "<id>-<n>"; attach an otherwise
			// unmatched result to the first still-pending sibling.
			if c.Agent == "" {
				res, err := tx.Exec(`UPDATE tool_calls SET status=?,exit_code=?,duration_ms=?,output=?,model=CASE WHEN ? != '' THEN ? ELSE model END
					WHERE id = (SELECT id FROM tool_calls WHERE id LIKE ? AND COALESCE(status,'') IN ('','pending') ORDER BY id LIMIT 1)`,
					c.Status, c.ExitCode, durationMS, c.Output, c.Model, c.Model, c.ID+"-%")
				if err != nil {
					return err
				}
				_ = res
				// Orphan result without a known call: nothing to attach it to.
				continue
			}
		}
		ts := ""
		if !c.Timestamp.IsZero() {
			ts = c.Timestamp.UTC().Format(time.RFC3339Nano)
		}
		status := c.Status
		if status == "" {
			status = "pending"
		}
		durationMS := c.Duration.Milliseconds()
		if _, err := tx.Exec(
			`INSERT OR IGNORE INTO tool_calls(id,agent,model,session_id,tool,kind,input,cwd,ts,source,underlying_tool,status,exit_code,duration_ms,output,input_tokens,output_tokens)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			c.ID, c.Agent, c.Model, c.SessionID, c.Tool, c.Kind, c.Input, c.CWD, ts, c.Source, c.UnderlyingTool, status, c.ExitCode, durationMS, c.Output, c.InputTokens, c.OutputTokens); err != nil {
			return err
		}
		if c.Model != "" {
			if _, err := tx.Exec(`UPDATE tool_calls SET model=? WHERE id=? AND COALESCE(model,'')=''`, c.Model, c.ID); err != nil {
				return err
			}
			if c.SessionID != "" {
				_, _ = tx.Exec(`UPDATE tool_calls SET model=? WHERE session_id=? AND COALESCE(model,'')=''`, c.Model, c.SessionID)
			}
		}
		if c.InputTokens > 0 || c.OutputTokens > 0 {
			// backfill real token counts for rows stored by earlier versions
			if _, err := tx.Exec(`UPDATE tool_calls SET input_tokens=?, output_tokens=? WHERE id=? AND COALESCE(input_tokens,0)=0 AND COALESCE(output_tokens,0)=0`,
				c.InputTokens, c.OutputTokens, c.ID); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(
		`INSERT INTO offsets(path,off) VALUES(?,?)
		 ON CONFLICT(path) DO UPDATE SET off = excluded.off`, path, newOff); err != nil {
		return err
	}
	return tx.Commit()
}

type Row struct {
	Key string
	N   int
}

var groupCols = map[string]string{
	"session": "session_id", "agent": "agent", "tool": "tool", "kind": "kind", "model": "model",
}

// CountBy groups call counts by session | agent | tool | kind.
func (s *Store) CountBy(by string) ([]Row, error) {
	col, ok := groupCols[by]
	if !ok {
		return nil, fmt.Errorf("unknown grouping %q (use session, agent, tool or kind)", by)
	}
	rows, err := s.db.Query(fmt.Sprintf(
		`SELECT COALESCE(%s,''), COUNT(*) FROM tool_calls GROUP BY 1 ORDER BY 2 DESC`, col))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Row
	for rows.Next() {
		var r Row
		if err := rows.Scan(&r.Key, &r.N); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

const callColumns = `id,agent,COALESCE(model,''),COALESCE(session_id,''),tool,kind,COALESCE(input,''),COALESCE(cwd,''),COALESCE(ts,''),COALESCE(status,''),exit_code,COALESCE(duration_ms,0),COALESCE(output,''),COALESCE(underlying_tool,''),COALESCE(input_tokens,0),COALESCE(output_tokens,0)`

func (s *Store) queryCalls(query string, args ...any) ([]event.ToolCall, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []event.ToolCall
	for rows.Next() {
		var c event.ToolCall
		var ts string
		var exitCode sql.NullInt64
		var durationMS int64
		if err := rows.Scan(&c.ID, &c.Agent, &c.Model, &c.SessionID, &c.Tool, &c.Kind, &c.Input, &c.CWD, &ts, &c.Status, &exitCode, &durationMS, &c.Output, &c.UnderlyingTool, &c.InputTokens, &c.OutputTokens); err != nil {
			return nil, err
		}
		c.Timestamp, _ = time.Parse(time.RFC3339Nano, ts)
		c.Duration = time.Duration(durationMS) * time.Millisecond
		if exitCode.Valid {
			value := int(exitCode.Int64)
			c.ExitCode = &value
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Recent returns the newest calls.
func (s *Store) Recent(limit int) ([]event.ToolCall, error) {
	return s.queryCalls(`SELECT `+callColumns+` FROM tool_calls ORDER BY ts DESC LIMIT ?`, limit)
}

// RecentPage returns newest calls skipping offset rows, for pagination.
func (s *Store) RecentPage(limit, offset int) ([]event.ToolCall, error) {
	return s.queryCalls(`SELECT `+callColumns+` FROM tool_calls ORDER BY ts DESC LIMIT ? OFFSET ?`, limit, offset)
}

// Total returns the number of stored calls.
func (s *Store) Total() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM tool_calls`).Scan(&n)
	return n, err
}

// BySession returns calls for a given full or short session ID in chronological order (ts ASC).
func (s *Store) BySession(sessionID string) ([]event.ToolCall, error) {
	cleanID := strings.TrimPrefix(sessionID, "#")
	return s.queryCalls(`SELECT `+callColumns+` FROM tool_calls WHERE session_id = ? OR session_id LIKE ? ORDER BY ts ASC`,
		cleanID, "%"+cleanID)
}

// Since returns calls whose timestamp is strictly after ts, in ascending chronological order.
func (s *Store) Since(ts time.Time, limit int) ([]event.ToolCall, error) {
	if limit <= 0 {
		limit = 100
	}
	return s.queryCalls(`SELECT `+callColumns+` FROM tool_calls WHERE ts > ? ORDER BY ts ASC LIMIT ?`,
		ts.UTC().Format(time.RFC3339Nano), limit)
}

// SaveSecurityEvent inserts or updates a SecurityEvent and returns its stored hash.
func (s *Store) SaveSecurityEvent(evt event.SecurityEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rawJSON, err := json.Marshal(evt)
	if err != nil {
		return err
	}

	tsStr := evt.Timestamp.UTC().Format(time.RFC3339Nano)

	_, err = s.db.Exec(`INSERT INTO security_events (
		event_id, session_id, trace_id, parent_event_id, timestamp,
		agent_id, model_name, tool, kind, action_type,
		risk_score, severity, decision, raw_json, prev_hash, event_hash
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(event_id) DO UPDATE SET
		risk_score = excluded.risk_score,
		severity = excluded.severity,
		decision = excluded.decision,
		raw_json = excluded.raw_json,
		event_hash = excluded.event_hash`,
		evt.EventID, evt.Correlation.SessionID, evt.Correlation.TraceID, evt.Correlation.ParentEventID, tsStr,
		evt.Actor.AgentID, evt.Actor.ModelName, evt.Action.Tool, evt.Action.Kind, evt.Action.ActionType,
		evt.Security.RiskScore, string(evt.Security.Severity), string(evt.Security.Decision),
		string(rawJSON), evt.Integrity.PreviousEventHash, evt.Integrity.EventHash,
	)
	return err
}

// GetLatestEventHash returns the event_hash of the most recently recorded security event.
func (s *Store) GetLatestEventHash() (string, error) {
	var hash string
	err := s.db.QueryRow(`SELECT event_hash FROM security_events ORDER BY timestamp DESC, rowid DESC LIMIT 1`).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return hash, err
}

// ListSecurityEvents queries security events by session ID and optional severity limit.
func (s *Store) ListSecurityEvents(sessionID string, limit int) ([]event.SecurityEvent, error) {
	if limit <= 0 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if sessionID != "" {
		cleanID := strings.TrimPrefix(sessionID, "#")
		rows, err = s.db.Query(`SELECT raw_json FROM security_events WHERE session_id = ? OR session_id LIKE ? ORDER BY timestamp ASC LIMIT ?`,
			cleanID, "%"+cleanID, limit)
	} else {
		rows, err = s.db.Query(`SELECT raw_json FROM security_events ORDER BY timestamp DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []event.SecurityEvent
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var evt event.SecurityEvent
		if err := json.Unmarshal([]byte(raw), &evt); err != nil {
			continue
		}
		events = append(events, evt)
	}
	return events, rows.Err()
}

// Incident represents a tracked security incident aggregating policy violations.
type Incident struct {
	ID             string    `json:"id"`
	SessionID      string    `json:"session_id"`
	Title          string    `json:"title"`
	Severity       string    `json:"severity"` // CRITICAL, HIGH, MEDIUM, LOW
	Status         string    `json:"status"`   // OPEN, INVESTIGATING, MITIGATED, RESOLVED
	ThreatCategory string    `json:"threat_category"`
	Summary        string    `json:"summary"`
	TargetResource string    `json:"target_resource,omitempty"`
	Agent          string    `json:"agent,omitempty"`
	Model          string    `json:"model,omitempty"`
	Tool           string    `json:"tool,omitempty"`
	CWD            string    `json:"cwd,omitempty"`
	Lineage        []string  `json:"lineage,omitempty"`
	PayloadPreview string    `json:"payload_preview,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// SaveIncident stores or updates an incident record.
func (s *Store) SaveIncident(inc Incident) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	createdStr := inc.CreatedAt.UTC().Format(time.RFC3339Nano)
	updatedStr := inc.UpdatedAt.UTC().Format(time.RFC3339Nano)
	lineageJSON, _ := json.Marshal(inc.Lineage)

	_, err := s.db.Exec(`INSERT INTO incidents (
		id, session_id, title, severity, status, threat_category, summary,
		target_resource, agent, model, tool, cwd, lineage, payload_preview,
		created_at, updated_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		status = excluded.status,
		severity = excluded.severity,
		summary = excluded.summary,
		target_resource = excluded.target_resource,
		agent = excluded.agent,
		model = excluded.model,
		tool = excluded.tool,
		cwd = excluded.cwd,
		lineage = excluded.lineage,
		payload_preview = excluded.payload_preview,
		updated_at = excluded.updated_at`,
		inc.ID, inc.SessionID, inc.Title, inc.Severity, inc.Status, inc.ThreatCategory, inc.Summary,
		inc.TargetResource, inc.Agent, inc.Model, inc.Tool, inc.CWD, string(lineageJSON), inc.PayloadPreview,
		createdStr, updatedStr,
	)
	return err
}

// ListIncidents returns tracked security incidents.
func (s *Store) ListIncidents(limit int) ([]Incident, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT id, session_id, title, severity, status, threat_category, summary,
		COALESCE(target_resource,''), COALESCE(agent,''), COALESCE(model,''), COALESCE(tool,''), COALESCE(cwd,''), COALESCE(lineage,''), COALESCE(payload_preview,''),
		created_at, updated_at
		FROM incidents ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var incidents []Incident
	for rows.Next() {
		var inc Incident
		var createdStr, updatedStr, lineageStr string
		if err := rows.Scan(&inc.ID, &inc.SessionID, &inc.Title, &inc.Severity, &inc.Status, &inc.ThreatCategory, &inc.Summary,
			&inc.TargetResource, &inc.Agent, &inc.Model, &inc.Tool, &inc.CWD, &lineageStr, &inc.PayloadPreview,
			&createdStr, &updatedStr); err != nil {
			return nil, err
		}
		inc.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
		inc.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedStr)
		if lineageStr != "" && lineageStr != "null" {
			_ = json.Unmarshal([]byte(lineageStr), &inc.Lineage)
		}
		incidents = append(incidents, inc)
	}
	return incidents, rows.Err()
}

// MCPServerRecord models an entry in the MCP inventory catalog.
type MCPServerRecord struct {
	ID              string            `json:"id"`
	ServerName      string            `json:"server_name"`
	Command         string            `json:"command"`
	ConfigPath      string            `json:"config_path"`
	TrustStatus     string            `json:"trust_status"`
	EnvSecretsCount int               `json:"env_secrets_count"`
	Flags           []string          `json:"flags"`
	EnvVars         map[string]string `json:"env_vars"`
	Args            []string          `json:"args"`
	Recommendations []string          `json:"recommendations"`
	DiscoveredAt    time.Time         `json:"discovered_at"`
	LastSeenAt      time.Time         `json:"last_seen_at"`
}

// UpsertMCPServer adds or refreshes an MCP server record in the inventory.
func (s *Store) UpsertMCPServer(rec MCPServerRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	discStr := rec.DiscoveredAt.UTC().Format(time.RFC3339Nano)
	lastStr := rec.LastSeenAt.UTC().Format(time.RFC3339Nano)

	flagsBytes, _ := json.Marshal(rec.Flags)
	envBytes, _ := json.Marshal(rec.EnvVars)
	argsBytes, _ := json.Marshal(rec.Args)
	recBytes, _ := json.Marshal(rec.Recommendations)

	_, err := s.db.Exec(`INSERT INTO mcp_inventory (
		id, server_name, command, config_path, trust_status, env_secrets_count,
		flags, env_vars, args, recommendations, discovered_at, last_seen_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		command = excluded.command,
		config_path = excluded.config_path,
		trust_status = excluded.trust_status,
		env_secrets_count = excluded.env_secrets_count,
		flags = excluded.flags,
		env_vars = excluded.env_vars,
		args = excluded.args,
		recommendations = excluded.recommendations,
		last_seen_at = excluded.last_seen_at`,
		rec.ID, rec.ServerName, rec.Command, rec.ConfigPath, rec.TrustStatus, rec.EnvSecretsCount,
		string(flagsBytes), string(envBytes), string(argsBytes), string(recBytes), discStr, lastStr,
	)
	return err
}

// ListMCPServers returns all cataloged MCP servers.
func (s *Store) ListMCPServers() ([]MCPServerRecord, error) {
	rows, err := s.db.Query(`SELECT id, server_name, command, config_path, trust_status, env_secrets_count,
		COALESCE(flags, ''), COALESCE(env_vars, ''), COALESCE(args, ''), COALESCE(recommendations, ''),
		discovered_at, last_seen_at
		FROM mcp_inventory ORDER BY server_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var servers []MCPServerRecord
	for rows.Next() {
		var rec MCPServerRecord
		var discStr, lastStr, flagsStr, envStr, argsStr, recStr string
		if err := rows.Scan(&rec.ID, &rec.ServerName, &rec.Command, &rec.ConfigPath, &rec.TrustStatus, &rec.EnvSecretsCount,
			&flagsStr, &envStr, &argsStr, &recStr, &discStr, &lastStr); err != nil {
			return nil, err
		}
		rec.DiscoveredAt, _ = time.Parse(time.RFC3339Nano, discStr)
		rec.LastSeenAt, _ = time.Parse(time.RFC3339Nano, lastStr)
		if flagsStr != "" && flagsStr != "null" {
			_ = json.Unmarshal([]byte(flagsStr), &rec.Flags)
		}
		if envStr != "" && envStr != "null" {
			_ = json.Unmarshal([]byte(envStr), &rec.EnvVars)
		}
		if argsStr != "" && argsStr != "null" {
			_ = json.Unmarshal([]byte(argsStr), &rec.Args)
		}
		if recStr != "" && recStr != "null" {
			_ = json.Unmarshal([]byte(recStr), &rec.Recommendations)
		}
		if rec.Flags == nil {
			rec.Flags = []string{}
		}
		if rec.Args == nil {
			rec.Args = []string{}
		}
		if rec.Recommendations == nil {
			rec.Recommendations = []string{}
		}
		servers = append(servers, rec)
	}
	return servers, rows.Err()
}

// SkillRecord models an entry in the skill inventory catalog.
type SkillRecord struct {
	ID            string    `json:"id"`
	SkillName     string    `json:"skill_name"`
	ManifestPath  string    `json:"manifest_path"`
	SHA256Hash    string    `json:"sha256_hash"`
	TrustStatus   string    `json:"trust_status"`
	FindingsCount int       `json:"findings_count"`
	Findings      []string  `json:"findings"`
	DiscoveredAt  time.Time `json:"discovered_at"`
	LastSeenAt    time.Time `json:"last_seen_at"`
}

// UpsertSkill adds or refreshes an agent skill record in the inventory.
func (s *Store) UpsertSkill(rec SkillRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	discStr := rec.DiscoveredAt.UTC().Format(time.RFC3339Nano)
	lastStr := rec.LastSeenAt.UTC().Format(time.RFC3339Nano)
	findingsBytes, _ := json.Marshal(rec.Findings)

	_, err := s.db.Exec(`INSERT INTO skill_inventory (
		id, skill_name, manifest_path, sha256_hash, trust_status, findings_count, findings, discovered_at, last_seen_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(id) DO UPDATE SET
		manifest_path = excluded.manifest_path,
		sha256_hash = excluded.sha256_hash,
		trust_status = excluded.trust_status,
		findings_count = excluded.findings_count,
		findings = excluded.findings,
		last_seen_at = excluded.last_seen_at`,
		rec.ID, rec.SkillName, rec.ManifestPath, rec.SHA256Hash, rec.TrustStatus, rec.FindingsCount, string(findingsBytes), discStr, lastStr,
	)
	return err
}

// ListSkills returns all cataloged agent skills.
func (s *Store) ListSkills() ([]SkillRecord, error) {
	rows, err := s.db.Query(`SELECT id, skill_name, manifest_path, sha256_hash, trust_status, findings_count, COALESCE(findings, ''), discovered_at, last_seen_at
		FROM skill_inventory ORDER BY skill_name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var skills []SkillRecord
	for rows.Next() {
		var rec SkillRecord
		var discStr, lastStr, findingsStr string
		if err := rows.Scan(&rec.ID, &rec.SkillName, &rec.ManifestPath, &rec.SHA256Hash, &rec.TrustStatus, &rec.FindingsCount, &findingsStr, &discStr, &lastStr); err != nil {
			return nil, err
		}
		rec.DiscoveredAt, _ = time.Parse(time.RFC3339Nano, discStr)
		rec.LastSeenAt, _ = time.Parse(time.RFC3339Nano, lastStr)
		if findingsStr != "" && findingsStr != "null" {
			_ = json.Unmarshal([]byte(findingsStr), &rec.Findings)
		}
		if rec.Findings == nil {
			rec.Findings = []string{}
		}
		skills = append(skills, rec)
	}
	return skills, rows.Err()
}
