package importer

import (
	"os"
	"path/filepath"
	"testing"

	"chakshu/internal/store"
)

func TestImportPath(t *testing.T) {
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// Create sample codex rollout file
	rolloutDir := filepath.Join(tempDir, "sessions", "2026", "11")
	if err := os.MkdirAll(rolloutDir, 0o755); err != nil {
		t.Fatal(err)
	}
	rolloutPath := filepath.Join(rolloutDir, "rollout-2026-11-29T10-00-00-01936b8e-0000-0000-0000-0000ab12cd34.jsonl")

	content := `{"type":"response_item","timestamp":"2026-11-29T10:00:00.100Z","payload":{"type":"custom_tool_call","id":"item-1","call_id":"call-1","name":"exec","input":"git status"}}
{"type":"response_item","timestamp":"2026-11-29T10:00:00.300Z","payload":{"type":"custom_tool_call_output","call_id":"call-1","output":"On branch main","exit_code":0}}
`
	if err := os.WriteFile(rolloutPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	stats, err := ImportPath(st, rolloutDir, "")
	if err != nil {
		t.Fatal(err)
	}
	if stats.FilesProcessed != 1 {
		t.Errorf("FilesProcessed = %d, want 1", stats.FilesProcessed)
	}
	if stats.CallsImported != 2 {
		t.Errorf("CallsImported = %d, want 2 (1 call + 1 output)", stats.CallsImported)
	}

	recent, err := st.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 {
		t.Fatalf("Recent() returned %d calls, want 1 paired call", len(recent))
	}
	if recent[0].Tool != "exec" || recent[0].Status != "success" {
		t.Errorf("unexpected imported call: %+v", recent[0])
	}
}
