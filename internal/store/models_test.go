package store

import (
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/event"
)

func TestToolCallRecordConversion(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Millisecond)
	exit0 := 0

	call := event.ToolCall{
		ID:             "call-conv-1",
		Agent:          "gemini",
		Model:          "gemini-3.8-flash",
		SessionID:      "sess-conv-1",
		Tool:           "run_command",
		Kind:           "tool",
		Input:          "echo hello",
		CWD:            "/test",
		Source:         "gemini-cli",
		Status:         "success",
		ExitCode:       &exit0,
		Duration:       150 * time.Millisecond,
		Output:         "hello\n",
		UnderlyingTool: "bash",
		InputTokens:    50,
		OutputTokens:   20,
		Timestamp:      now,
	}

	var rec ToolCallRecord
	rec.FromEvent(call)

	if rec.ID != call.ID || rec.Agent != call.Agent || rec.Model != call.Model {
		t.Fatalf("unexpected record fields from event: %+v", rec)
	}
	if !rec.ExitCode.Valid || rec.ExitCode.Int64 != 0 {
		t.Fatalf("expected valid exit code 0, got %+v", rec.ExitCode)
	}
	if rec.DurationMS != 150 {
		t.Fatalf("expected duration 150ms, got %d", rec.DurationMS)
	}

	converted := rec.ToEvent()
	if converted.ID != call.ID || converted.Agent != call.Agent || converted.Model != call.Model {
		t.Fatalf("unexpected converted call: %+v", converted)
	}
	if converted.ExitCode == nil || *converted.ExitCode != 0 {
		t.Fatalf("expected converted exit code 0, got %v", converted.ExitCode)
	}
	if converted.Duration != 150*time.Millisecond {
		t.Fatalf("expected converted duration 150ms, got %v", converted.Duration)
	}
}

func TestModelsDatabaseLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "models_lifecycle.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC().Truncate(time.Millisecond)

	// Test ToolCallRecord persistence and model query
	call := event.ToolCall{
		ID:          "rec-call-1",
		Agent:       "codex",
		Model:       "gpt-4o",
		SessionID:   "rec-sess-1",
		Tool:        "exec",
		Kind:        "tool",
		Input:       "ls",
		Timestamp:   now,
		InputTokens: 100,
	}
	if err := st.Commit("trans1", []event.ToolCall{call}, 50); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}

	calls, err := st.Recent(5)
	if err != nil {
		t.Fatalf("Recent failed: %v", err)
	}
	if len(calls) != 1 || calls[0].Model != "gpt-4o" || calls[0].InputTokens != 100 {
		t.Fatalf("unexpected recent calls: %+v", calls)
	}

	// Test Incident Record model
	inc := IncidentRecord{
		ID:             "inc-rec-1",
		SessionID:      "rec-sess-1",
		Title:          "Unauthorized Shell Exec",
		Severity:       "HIGH",
		Status:         "OPEN",
		ThreatCategory: "EXEC",
		Summary:        "Attempted curl to bash",
		Lineage:        []string{"bash", "curl"},
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := st.SaveIncident(inc); err != nil {
		t.Fatalf("SaveIncident failed: %v", err)
	}

	incList, err := st.ListIncidents(5)
	if err != nil {
		t.Fatalf("ListIncidents failed: %v", err)
	}
	if len(incList) != 1 || len(incList[0].Lineage) != 2 || incList[0].Lineage[0] != "bash" {
		t.Fatalf("unexpected incident record scan: %+v", incList[0])
	}

	// Test Offset record
	off, err := st.Offset("trans1")
	if err != nil {
		t.Fatalf("Offset failed: %v", err)
	}
	if off != 50 {
		t.Fatalf("expected offset 50, got %d", off)
	}

	// Test Row / GroupCount model
	counts, err := st.CountBy("agent")
	if err != nil {
		t.Fatalf("CountBy failed: %v", err)
	}
	if len(counts) != 1 || counts[0].Key != "codex" || counts[0].N != 1 {
		t.Fatalf("unexpected counts: %+v", counts)
	}
}
