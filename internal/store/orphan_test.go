package store

import (
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/event"
)

func TestOrphanResultsDoNotCreateBlankRows(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Now()
	calls := []event.ToolCall{
		{ID: "step-5-0", Agent: "gemini", SessionID: "s", Tool: "run_command", Kind: "tool", Timestamp: now},
		{ID: "step-5-1", Agent: "gemini", SessionID: "s", Tool: "read_file", Kind: "tool", Timestamp: now},
		// result addressed to "step-5": attaches to first pending sibling
		{ID: "step-5", Status: "success", Completed: true, Timestamp: now.Add(time.Second)},
		// result with no call at all: must be dropped, not inserted blank
		{ID: "step-99", Status: "success", Completed: true, Timestamp: now},
	}
	if err := st.Commit("p", calls, 1); err != nil {
		t.Fatal(err)
	}
	got, err := st.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 rows, got %d: %+v", len(got), got)
	}
	done := 0
	for _, c := range got {
		if c.Agent == "" {
			t.Errorf("blank agent row: %+v", c)
		}
		if c.Status == "success" {
			done++
		}
	}
	if done != 1 {
		t.Errorf("expected exactly one sibling completed, got %d", done)
	}
}
