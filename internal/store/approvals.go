package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"chakshu/internal/event"
)

// ApprovalFilter specifies filtering, sorting, and pagination options for approval queries.
type ApprovalFilter struct {
	SessionID       string
	Agent           string
	ActionCategory  string
	ApprovalType    string
	Decision        string
	LifecycleStatus string
	RiskLevel       string
	ToolName        string
	Project         string // matches CWD substring
	Search          string
	From            time.Time
	To              time.Time
	SortBy          string // requested_at | risk_level | latency_ms
	Order           string // asc | desc
	Limit           int
	Offset          int
}

func scanApprovalEvent(scanner RowScanner) (event.ApprovalEvent, error) {
	var (
		evt             event.ApprovalEvent
		approvalType    string
		actionCategory  string
		riskLevel       string
		riskReasonsJSON string
		lifecycleStatus string
		decision        string
		decisionSource  string
		requestedAtStr  string
		decidedAtStr    string
		executedAtStr   string
		executionStatus string
		evidenceType    string
		transitionsJSON string
		metadataJSON    string
	)

	err := scanner.Scan(
		&evt.ID,
		&evt.SessionID,
		&evt.AgentName,
		&evt.ModelName,
		&approvalType,
		&actionCategory,
		&evt.ToolName,
		&evt.RequestedAction,
		&evt.RedactedArguments,
		&evt.TargetResource,
		&evt.PermissionMode,
		&riskLevel,
		&riskReasonsJSON,
		&evt.ApprovalReason,
		&evt.PolicyReference,
		&lifecycleStatus,
		&decision,
		&decisionSource,
		&requestedAtStr,
		&decidedAtStr,
		&executedAtStr,
		&evt.LatencyMS,
		&executionStatus,
		&evt.RelatedEventID,
		&evt.RelatedToolCallID,
		&evt.RequestID,
		&evt.EvidenceSource,
		&evidenceType,
		&evt.RawEvidence,
		&evt.CWD,
		&evt.SourcePath,
		&transitionsJSON,
		&metadataJSON,
	)
	if err != nil {
		return evt, err
	}

	evt.ApprovalType = event.ApprovalType(approvalType)
	evt.ActionCategory = event.ActionCategory(actionCategory)
	evt.RiskLevel = event.ApprovalRiskLevel(riskLevel)
	evt.LifecycleStatus = event.ApprovalLifecycleStatus(lifecycleStatus)
	evt.Decision = event.HumanDecision(decision)
	evt.DecisionSource = event.DecisionSource(decisionSource)
	evt.ExecutionStatus = event.ApprovalExecutionStatus(executionStatus)
	evt.EvidenceType = event.EvidenceProvenance(evidenceType)

	if requestedAtStr != "" {
		evt.RequestedAt, _ = time.Parse(time.RFC3339Nano, requestedAtStr)
	}
	if decidedAtStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, decidedAtStr); err == nil && !t.IsZero() {
			evt.DecidedAt = &t
		}
	}
	if executedAtStr != "" {
		if t, err := time.Parse(time.RFC3339Nano, executedAtStr); err == nil && !t.IsZero() {
			evt.ExecutedAt = &t
		}
	}
	if riskReasonsJSON != "" && riskReasonsJSON != "null" {
		_ = json.Unmarshal([]byte(riskReasonsJSON), &evt.RiskReasons)
	}
	if evt.RiskReasons == nil {
		evt.RiskReasons = []string{}
	}
	if transitionsJSON != "" && transitionsJSON != "null" {
		_ = json.Unmarshal([]byte(transitionsJSON), &evt.Transitions)
	}
	if evt.Transitions == nil {
		evt.Transitions = []event.LifecycleTransition{}
	}
	if metadataJSON != "" && metadataJSON != "null" {
		_ = json.Unmarshal([]byte(metadataJSON), &evt.Metadata)
	}
	return evt, nil
}

func execUpsertApprovalTx(tx *sql.Tx, a event.ApprovalEvent) error {
	if a.ID == "" {
		return nil
	}
	if a.ApprovalType == "" {
		a.ApprovalType = event.ApprovalTypeUnknown
	}
	if a.ActionCategory == "" {
		a.ActionCategory = event.ActionCategoryUnknown
	}
	if a.RiskLevel == "" {
		a.RiskLevel = event.ApprovalRiskInfo
	}
	if a.LifecycleStatus == "" {
		a.LifecycleStatus = event.ApprovalStatusRequested
	}
	if a.Decision == "" {
		a.Decision = event.HumanDecisionPending
	}
	if a.DecisionSource == "" {
		a.DecisionSource = event.DecisionSourceUnavailable
	}
	if a.ExecutionStatus == "" {
		a.ExecutionStatus = event.ExecutionStatusPending
	}
	if a.EvidenceType == "" {
		a.EvidenceType = event.EvidenceConfirmed
	}

	reqStr := ""
	if !a.RequestedAt.IsZero() {
		reqStr = a.RequestedAt.UTC().Format(time.RFC3339Nano)
	}
	decStr := ""
	if a.DecidedAt != nil && !a.DecidedAt.IsZero() {
		decStr = a.DecidedAt.UTC().Format(time.RFC3339Nano)
	}
	execStr := ""
	if a.ExecutedAt != nil && !a.ExecutedAt.IsZero() {
		execStr = a.ExecutedAt.UTC().Format(time.RFC3339Nano)
	}

	reasonsBytes, _ := json.Marshal(a.RiskReasons)
	if len(reasonsBytes) == 0 || string(reasonsBytes) == "null" {
		reasonsBytes = []byte("[]")
	}
	transBytes, _ := json.Marshal(a.Transitions)
	if len(transBytes) == 0 || string(transBytes) == "null" {
		transBytes = []byte("[]")
	}
	metaBytes, _ := json.Marshal(a.Metadata)
	if len(metaBytes) == 0 || string(metaBytes) == "null" {
		metaBytes = []byte("{}")
	}

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)

	_, err := tx.Exec(
		queryUpsertApprovalEvent,
		a.ID,
		a.SessionID,
		a.AgentName,
		a.ModelName,
		string(a.ApprovalType),
		string(a.ActionCategory),
		a.ToolName,
		a.RequestedAction,
		a.RedactedArguments,
		a.TargetResource,
		a.PermissionMode,
		string(a.RiskLevel),
		string(reasonsBytes),
		a.ApprovalReason,
		a.PolicyReference,
		string(a.LifecycleStatus),
		string(a.Decision),
		string(a.DecisionSource),
		reqStr,
		decStr,
		execStr,
		a.LatencyMS,
		string(a.ExecutionStatus),
		a.RelatedEventID,
		a.RelatedToolCallID,
		a.RequestID,
		a.EvidenceSource,
		string(a.EvidenceType),
		a.RawEvidence,
		a.CWD,
		a.SourcePath,
		string(transBytes),
		string(metaBytes),
		nowStr,
	)
	return err
}

// UpsertApprovalEvents persists one or more approval events in a single transaction.
func (s *Store) UpsertApprovalEvents(approvals []event.ApprovalEvent) error {
	if len(approvals) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var err error
	for attempt := 0; attempt < 10; attempt++ {
		err = s.upsertApprovalsTx(approvals)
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

func (s *Store) upsertApprovalsTx(approvals []event.ApprovalEvent) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, a := range approvals {
		if err := execUpsertApprovalTx(tx, a); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// CommitWithApprovals stores tool calls, correlated approval events, and the file offset
// atomically in a single SQLite transaction.
func (s *Store) CommitWithApprovals(path string, calls []event.ToolCall, approvals []event.ApprovalEvent, newOff int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var err error
	for attempt := 0; attempt < 10; attempt++ {
		err = s.commitWithApprovalsTx(path, calls, approvals, newOff)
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

func (s *Store) commitWithApprovalsTx(path string, calls []event.ToolCall, approvals []event.ApprovalEvent, newOff int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := s.writeCallsInTx(tx, calls); err != nil {
		return err
	}
	for _, a := range approvals {
		if err := execUpsertApprovalTx(tx, a); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(queryUpsertOffset, path, newOff); err != nil {
		return err
	}
	return tx.Commit()
}

// GetApprovalEvent fetches a single approval event by ID.
func (s *Store) GetApprovalEvent(id string) (*event.ApprovalEvent, error) {
	row := s.db.QueryRow(queryGetApprovalByID, id)
	evt, err := scanApprovalEvent(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &evt, nil
}

// ApprovalsBySession returns all approval events for a full or short session ID in chronological order.
func (s *Store) ApprovalsBySession(sessionID string) ([]event.ApprovalEvent, error) {
	cleanID := strings.TrimPrefix(sessionID, "#")
	rows, err := s.db.Query(queryApprovalsBySession, cleanID, "%"+cleanID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []event.ApprovalEvent
	for rows.Next() {
		evt, err := scanApprovalEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, evt)
	}
	return out, rows.Err()
}

// ListApprovalEvents queries approval events with rich filtering, sorting, and pagination.
// It returns the page slice and the total matching count.
func (s *Store) ListApprovalEvents(f ApprovalFilter) ([]event.ApprovalEvent, int, error) {
	var where []string
	var args []any

	if f.SessionID != "" {
		cleanID := strings.TrimPrefix(f.SessionID, "#")
		where = append(where, "(session_id = ? OR session_id LIKE ?)")
		args = append(args, cleanID, "%"+cleanID)
	}
	if f.Agent != "" {
		where = append(where, "LOWER(agent_name) = LOWER(?)")
		args = append(args, f.Agent)
	}
	if f.ActionCategory != "" {
		where = append(where, "UPPER(action_category) = UPPER(?)")
		args = append(args, f.ActionCategory)
	}
	if f.ApprovalType != "" {
		where = append(where, "UPPER(approval_type) = UPPER(?)")
		args = append(args, f.ApprovalType)
	}
	if f.Decision != "" {
		where = append(where, "UPPER(decision) = UPPER(?)")
		args = append(args, f.Decision)
	}
	if f.LifecycleStatus != "" {
		where = append(where, "UPPER(lifecycle_status) = UPPER(?)")
		args = append(args, f.LifecycleStatus)
	}
	if f.RiskLevel != "" {
		where = append(where, "UPPER(risk_level) = UPPER(?)")
		args = append(args, f.RiskLevel)
	}
	if f.ToolName != "" {
		where = append(where, "LOWER(tool_name) LIKE LOWER(?)")
		args = append(args, "%"+f.ToolName+"%")
	}
	if f.Project != "" {
		where = append(where, "LOWER(cwd) LIKE LOWER(?)")
		args = append(args, "%"+f.Project+"%")
	}
	if !f.From.IsZero() {
		where = append(where, "requested_at >= ?")
		args = append(args, f.From.UTC().Format(time.RFC3339Nano))
	}
	if !f.To.IsZero() {
		where = append(where, "requested_at <= ?")
		args = append(args, f.To.UTC().Format(time.RFC3339Nano))
	}
	if f.Search != "" {
		pattern := "%" + strings.ToLower(f.Search) + "%"
		where = append(where, "(LOWER(requested_action) LIKE ? OR LOWER(tool_name) LIKE ? OR LOWER(approval_reason) LIKE ? OR LOWER(target_resource) LIKE ? OR LOWER(session_id) LIKE ?)")
		args = append(args, pattern, pattern, pattern, pattern, pattern)
	}

	whereClause := ""
	if len(where) > 0 {
		whereClause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	countQuery := "SELECT COUNT(*) FROM approval_events" + whereClause
	if err := s.db.QueryRow(countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	dir := "DESC"
	if strings.EqualFold(f.Order, "asc") {
		dir = "ASC"
	}

	var orderBy string
	switch strings.ToLower(f.SortBy) {
	case "latency_ms", "latency":
		orderBy = fmt.Sprintf(" ORDER BY latency_ms %s, requested_at DESC", dir)
	case "risk", "risk_level":
		orderBy = fmt.Sprintf(` ORDER BY CASE UPPER(risk_level)
			WHEN 'CRITICAL' THEN 5
			WHEN 'HIGH' THEN 4
			WHEN 'MEDIUM' THEN 3
			WHEN 'LOW' THEN 2
			WHEN 'INFO' THEN 1
			ELSE 0 END %s, requested_at DESC`, dir)
	default:
		orderBy = fmt.Sprintf(" ORDER BY requested_at %s, rowid %s", dir, dir)
	}

	query := "SELECT " + queryApprovalColumns + " FROM approval_events" + whereClause + orderBy
	queryArgs := append([]any{}, args...)
	if f.Limit > 0 {
		query += " LIMIT ?"
		queryArgs = append(queryArgs, f.Limit)
		if f.Offset > 0 {
			query += " OFFSET ?"
			queryArgs = append(queryArgs, f.Offset)
		}
	}

	rows, err := s.db.Query(query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []event.ApprovalEvent
	for rows.Next() {
		evt, err := scanApprovalEvent(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, evt)
	}
	return out, total, rows.Err()
}

// GetToolCallByID fetches a single tool call by ID for approval correlation views.
func (s *Store) GetToolCallByID(id string) (*event.ToolCall, error) {
	if id == "" {
		return nil, nil
	}
	calls, err := s.queryCalls("SELECT "+queryCallColumns+" FROM tool_calls WHERE id = ? LIMIT 1", id)
	if err != nil {
		return nil, err
	}
	if len(calls) == 0 {
		return nil, nil
	}
	return &calls[0], nil
}

// ApprovalCount returns the total number of stored approval events.
func (s *Store) ApprovalCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM approval_events`).Scan(&n)
	return n, err
}

// TrackedOffsetPaths returns all transcript file paths recorded in the offsets table.
func (s *Store) TrackedOffsetPaths() ([]string, error) {
	rows, err := s.db.Query(`SELECT path FROM offsets ORDER BY path ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		if p != "" {
			paths = append(paths, p)
		}
	}
	return paths, rows.Err()
}
