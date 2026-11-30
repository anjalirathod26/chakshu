package exporter

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"chakshu/internal/event"
)

func TestExportJSON(t *testing.T) {
	exit0 := 0
	calls := []event.ToolCall{
		{
			ID:        "call-1",
			Agent:     "codex",
			SessionID: "sess-1",
			Tool:      "exec_command",
			Kind:      "tool",
			Status:    "success",
			Duration:  200 * time.Millisecond,
			ExitCode:  &exit0,
			Input:     `ls -la`,
			Timestamp: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		},
	}

	var buf bytes.Buffer
	if err := ExportJSON(&buf, calls, true); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, `"agent": "codex"`) || !strings.Contains(out, `"tool": "exec_command"`) {
		t.Errorf("unexpected JSON export:\n%s", out)
	}
}

func TestExportCSV(t *testing.T) {
	exit0 := 0
	calls := []event.ToolCall{
		{
			ID:        "call-1",
			Agent:     "codex",
			SessionID: "sess-1",
			Tool:      "exec_command",
			Kind:      "tool",
			Status:    "success",
			Duration:  200 * time.Millisecond,
			ExitCode:  &exit0,
			Input:     `cat /workspace/.env`,
			Timestamp: time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC),
		},
	}

	var buf bytes.Buffer
	if err := ExportCSV(&buf, calls); err != nil {
		t.Fatal(err)
	}

	out := buf.String()
	if !strings.Contains(out, "id,agent,session_id") || !strings.Contains(out, "sensitive_file") {
		t.Errorf("unexpected CSV export:\n%s", out)
	}
}
