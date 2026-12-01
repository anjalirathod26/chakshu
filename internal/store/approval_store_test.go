package store

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"chakshu/internal/event"
)

func TestApprovalStoreMigrationPreservesLegacyDB(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy.db")

	// Simulate an older Chakshu database that has only tool_calls and offsets tables.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE tool_calls (
			id TEXT PRIMARY KEY, agent TEXT, session_id TEXT, tool TEXT, kind TEXT, input TEXT, cwd TEXT, ts TEXT, source TEXT
		);
		CREATE TABLE offsets (path TEXT PRIMARY KEY, off INTEGER NOT NULL);
		INSERT INTO tool_calls(id, agent, session_id, tool, kind, input, cwd, ts, source)
		VALUES ('legacy-1', 'codex', 'sess-legacy', 'exec', 'tool', 'ls', '/work', '2026-11-01T00:00:00Z', 'file.jsonl');
	`)
	if err != nil {
		t.Fatal(err)
	}
	rawDB.Close()

	// Re-open with modern Store: migration must preserve legacy row and create approval_events cleanly.
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open() on legacy DB failed: %v", err)
	}
	defer st.Close()

	calls, err := st.Recent(10)
	if err != nil || len(calls) != 1 || calls[0].ID != "legacy-1" {
		t.Fatalf("legacy tool_call was not preserved: calls=%+v err=%v", calls, err)
	}

	// Write an approval event to verify migrated schema works.
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	decAt := now.Add(2 * time.Second)
	appr := event.ApprovalEvent{
		ID:                "appr_legacy_test_1",
		SessionID:         "sess-legacy",
		AgentName:         "codex",
		ModelName:         "gpt-5-codex",
		ApprovalType:      event.ApprovalTypeCommandExecution,
		ActionCategory:    event.ActionCategoryTerminalShell,
		ToolName:          "exec_command",
		RequestedAction:   "git push origin main",
		RiskLevel:         event.ApprovalRiskMedium,
		RiskReasons:       []string{"Git repository state modification"},
		LifecycleStatus:   event.ApprovalStatusApproved,
		Decision:          event.HumanDecisionApproved,
		DecisionSource:    event.DecisionSourceUserExplicit,
		RequestedAt:       now,
		DecidedAt:         &decAt,
		LatencyMS:         2000,
		ExecutionStatus:   event.ExecutionStatusExecutedSuccess,
		RelatedToolCallID: "legacy-1",
		EvidenceSource:    "codex.event_msg.exec_approval_request",
		EvidenceType:      event.EvidenceConfirmed,
		CWD:               "/work",
	}
	if err := st.UpsertApprovalEvents([]event.ApprovalEvent{appr}); err != nil {
		t.Fatalf("UpsertApprovalEvents failed: %v", err)
	}

	got, err := st.GetApprovalEvent("appr_legacy_test_1")
	if err != nil || got == nil || got.RequestedAction != "git push origin main" {
		t.Fatalf("GetApprovalEvent = %+v, err=%v", got, err)
	}
}

func TestApprovalStoreDuplicateIdempotencyAndQueries(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "approvals.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	base := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	d1 := base.Add(1500 * time.Millisecond)
	d2 := base.Add(5000 * time.Millisecond)

	a1 := event.ApprovalEvent{
		ID:              "appr_1",
		SessionID:       "01936b8e-0000-0000-0000-0000aaaa1111",
		AgentName:       "codex",
		ActionCategory:  event.ActionCategoryGit,
		ApprovalType:    event.ApprovalTypeGitOperation,
		ToolName:        "exec_command",
		RequestedAction: "git push --force origin main",
		RiskLevel:       event.ApprovalRiskHigh,
		LifecycleStatus: event.ApprovalStatusRequested,
		Decision:        event.HumanDecisionPending,
		DecisionSource:  event.DecisionSourceUnavailable,
		RequestedAt:     base,
		ExecutionStatus: event.ExecutionStatusPending,
		CWD:             "/repo/payments",
	}
	a2 := event.ApprovalEvent{
		ID:              "appr_2",
		SessionID:       "01936b8e-0000-0000-0000-0000bbbb2222",
		AgentName:       "claude-code",
		ActionCategory:  event.ActionCategoryInfrastructureDB,
		ApprovalType:    event.ApprovalTypeDatabase,
		ToolName:        "mcp__postgres__query",
		RequestedAction: "DROP TABLE audit_logs;",
		RiskLevel:       event.ApprovalRiskCritical,
		LifecycleStatus: event.ApprovalStatusRejected,
		Decision:        event.HumanDecisionRejected,
		DecisionSource:  event.DecisionSourceUserExplicit,
		RequestedAt:     base.Add(time.Minute),
		DecidedAt:       &d2,
		LatencyMS:       5000,
		ExecutionStatus: event.ExecutionStatusSkipped,
		CWD:             "/repo/billing",
	}

	if err := st.UpsertApprovalEvents([]event.ApprovalEvent{a1, a2}); err != nil {
		t.Fatal(err)
	}

	// Duplicate ingestion with lifecycle transition on a1 (REQUESTED -> APPROVED)
	a1Updated := a1
	a1Updated.LifecycleStatus = event.ApprovalStatusApproved
	a1Updated.Decision = event.HumanDecisionApproved
	a1Updated.DecisionSource = event.DecisionSourceUserExplicit
	a1Updated.DecidedAt = &d1
	a1Updated.LatencyMS = 1500
	a1Updated.ExecutionStatus = event.ExecutionStatusExecutedSuccess

	if err := st.UpsertApprovalEvents([]event.ApprovalEvent{a1Updated, a2}); err != nil {
		t.Fatal(err)
	}

	all, total, err := st.ListApprovalEvents(ApprovalFilter{})
	if err != nil || total != 2 || len(all) != 2 {
		t.Fatalf("expected 2 deduplicated approvals, got len=%d total=%d err=%v", len(all), total, err)
	}

	// Verify updated status persisted
	got1, err := st.GetApprovalEvent("appr_1")
	if err != nil || got1.LifecycleStatus != event.ApprovalStatusApproved || got1.LatencyMS != 1500 {
		t.Fatalf("expected a1 transitioned to APPROVED with 1500ms latency, got %+v", got1)
	}

	// Short session ID lookup
	bySess, err := st.ApprovalsBySession("#aaaa1111")
	if err != nil || len(bySess) != 1 || bySess[0].ID != "appr_1" {
		t.Fatalf("short session lookup failed: %+v err=%v", bySess, err)
	}

	// Filtered query (risk=CRITICAL, project=billing)
	filtered, fTotal, err := st.ListApprovalEvents(ApprovalFilter{
		RiskLevel: "CRITICAL",
		Project:   "billing",
		SortBy:    "risk_level",
		Order:     "desc",
		Limit:     10,
	})
	if err != nil || fTotal != 1 || len(filtered) != 1 || filtered[0].ID != "appr_2" {
		t.Fatalf("filtered query failed: len=%d total=%d err=%v", len(filtered), fTotal, err)
	}

	// Date range filter
	ranged, rTotal, err := st.ListApprovalEvents(ApprovalFilter{
		From: base.Add(30 * time.Second),
		To:   base.Add(2 * time.Minute),
	})
	if err != nil || rTotal != 1 || ranged[0].ID != "appr_2" {
		t.Fatalf("date range query failed: len=%d total=%d err=%v", len(ranged), rTotal, err)
	}

	// Reset clears approvals too
	if _, _, err := st.Reset(); err != nil {
		t.Fatal(err)
	}
	afterReset, totalAfter, _ := st.ListApprovalEvents(ApprovalFilter{})
	if totalAfter != 0 || len(afterReset) != 0 {
		t.Fatalf("Reset() did not clear approval_events: %d remaining", totalAfter)
	}
}
