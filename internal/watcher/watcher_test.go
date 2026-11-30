package watcher

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/store"
)

type mockAdapter struct {
	rootDir string
}

func (m *mockAdapter) Name() string {
	return "mock"
}

func (m *mockAdapter) Roots() []string {
	return []string{m.rootDir}
}

func (m *mockAdapter) Match(path string) bool {
	return filepath.Ext(path) == ".jsonl"
}

func (m *mockAdapter) Parse(line []byte) []event.ToolCall {
	if len(line) == 0 {
		return nil
	}
	return []event.ToolCall{
		{
			ID:        "mock-call-" + string(line),
			Agent:     "mock",
			SessionID: "mock-session-1",
			Tool:      "bash",
			Kind:      "tool",
			Input:     string(line),
			Timestamp: time.Now(),
		},
	}
}

func TestWatcherIngestAndRun(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("failed to open store: %v", err)
	}
	defer st.Close()

	logsDir := filepath.Join(tmpDir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	logFile := filepath.Join(logsDir, "test.jsonl")
	if err := os.WriteFile(logFile, []byte("{\"command\":\"echo 1\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ad := &mockAdapter{rootDir: logsDir}

	ctx, cancel := context.WithCancel(context.Background())
	// Ingest via scan
	scan(st, ad)

	// Verify offset is updated and calls committed
	off, err := st.Offset(logFile)
	if err != nil {
		t.Fatalf("failed to get offset: %v", err)
	}
	if off == 0 {
		t.Fatalf("expected non-zero offset after scan, got %d", off)
	}

	calls, err := st.Recent(10)
	if err != nil {
		t.Fatalf("failed to get calls: %v", err)
	}
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if calls[0].Tool != "bash" {
		t.Fatalf("expected tool 'bash', got %s", calls[0].Tool)
	}

	// Append more data and verify Run with cancel context
	f, err := os.OpenFile(logFile, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("{\"command\":\"echo 2\"}\n")
	f.Close()

	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()

	Run(ctx, st, ad, 20*time.Millisecond)

	calls, err = st.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("expected 2 calls after Run, got %d", len(calls))
	}
}

func TestWatcherScanAll(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// ScanAll should run without panic even if adapter roots do not exist on test machine
	ScanAll(st)
}
