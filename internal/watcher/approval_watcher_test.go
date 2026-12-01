package watcher

import (
	"os"
	"path/filepath"
	"testing"

	"chakshu/internal/adapter"
	"chakshu/internal/event"
	"chakshu/internal/importer"
	"chakshu/internal/store"
)

func TestIncrementalApprovalCorrelationAcrossWatcherPasses(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "watch_appr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	rolloutPath := filepath.Join(tmpDir, "rollout-2026-12-01T10-00-00-11111111-2222-3333-4444-555555555555.jsonl")

	// Pass 1: Approval request arrives, no decision yet
	pass1 := `{"type":"event_msg","timestamp":"2026-12-01T10:00:00Z","payload":{"type":"exec_approval_request","request_id":"inc-req-1","call_id":"inc-call-1","command":["git","push","origin","main"],"cwd":"/workspace/app"}}` + "\n"
	if err := os.WriteFile(rolloutPath, []byte(pass1), 0o644); err != nil {
		t.Fatal(err)
	}

	ad := adapter.Codex{}
	if err := ingest(st, ad, rolloutPath); err != nil {
		t.Fatalf("pass 1 ingest failed: %v", err)
	}

	apprs, err := st.ApprovalsBySession("11111111-2222-3333-4444-555555555555")
	if err != nil || len(apprs) != 1 {
		t.Fatalf("pass 1 expected 1 approval, got %d (err=%v)", len(apprs), err)
	}
	if apprs[0].LifecycleStatus != event.ApprovalStatusRequested {
		t.Fatalf("pass 1 status = %s, want REQUESTED", apprs[0].LifecycleStatus)
	}

	// Pass 2: Human decision + tool execution result appended incrementally
	f, err := os.OpenFile(rolloutPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	pass2 := `{"type":"event_msg","timestamp":"2026-12-01T10:00:03Z","payload":{"type":"exec_approval_decision","request_id":"inc-req-1","call_id":"inc-call-1","decision":"approved"}}` + "\n" +
		`{"type":"response_item","timestamp":"2026-12-01T10:00:04Z","payload":{"type":"custom_tool_call_output","call_id":"inc-call-1","output":"ok","exit_code":0}}` + "\n"
	_, _ = f.WriteString(pass2)
	f.Close()

	if err := ingest(st, ad, rolloutPath); err != nil {
		t.Fatalf("pass 2 ingest failed: %v", err)
	}

	apprs, err = st.ApprovalsBySession("11111111-2222-3333-4444-555555555555")
	if err != nil || len(apprs) != 1 {
		t.Fatalf("pass 2 expected 1 correlated approval, got %d (err=%v)", len(apprs), err)
	}
	if apprs[0].LifecycleStatus != event.ApprovalStatusApproved || apprs[0].ExecutionStatus != event.ExecutionStatusExecutedSuccess || apprs[0].LatencyMS != 3000 {
		t.Fatalf("pass 2 correlation mismatch: %+v", apprs[0])
	}

	// Re-importing the exact same file must be idempotent (still 1 approval)
	if _, err := importer.ImportPath(st, rolloutPath, "codex"); err != nil {
		t.Fatalf("importer re-import failed: %v", err)
	}
	apprs, _ = st.ApprovalsBySession("11111111-2222-3333-4444-555555555555")
	if len(apprs) != 1 {
		t.Fatalf("re-import duplicated approval events: got %d", len(apprs))
	}
}

func TestBackfillTrackedApprovalsPopulatesAlreadyOffsetTranscript(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "backfill.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Simulate an upgraded DB where transcript was already read to EOF before approval tracking existed.
	transcriptDir := filepath.Join(tmpDir, ".gemini", "antigravity-cli", "brain", "12d49a72-a336-4608-bb62-ca574c1ab1fe", ".system_generated", "logs")
	if err := os.MkdirAll(transcriptDir, 0o755); err != nil {
		t.Fatal(err)
	}
	transcriptPath := filepath.Join(transcriptDir, "transcript.jsonl")
	content := `{"step_index":10,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-01T14:36:17Z","model":"gemini-4-neon-high","tool_calls":[{"name":"run_command","args":{"BypassSandbox":"true","CommandLine":"\"echo backfill\""}}]}` + "\n" +
		`{"step_index":11,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-01T14:36:20Z","content":"Command exited with code 0.\nbackfill\n"}` + "\n"
	if err := os.WriteFile(transcriptPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	// Commit only the offset (no approvals yet), simulating legacy ingestion.
	if err := st.Commit(transcriptPath, nil, int64(len(content))); err != nil {
		t.Fatal(err)
	}

	countBefore, _ := st.ApprovalCount()
	if countBefore != 0 {
		t.Fatalf("expected 0 approvals before backfill, got %d", countBefore)
	}

	backfilled := BackfillTrackedApprovals(st)
	if backfilled != 1 {
		t.Fatalf("BackfillTrackedApprovals() = %d, want 1", backfilled)
	}

	apprs, err := st.ApprovalsBySession("12d49a72-a336-4608-bb62-ca574c1ab1fe")
	if err != nil || len(apprs) != 1 || apprs[0].RequestedAction != "echo backfill" {
		t.Fatalf("unexpected backfilled approvals: %+v err=%v", apprs, err)
	}
}
