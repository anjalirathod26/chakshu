package incident

import (
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/store"
)

func TestIncidentManagementAndKillSwitch(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	mgr := NewManager(st)

	// 1. Ingest clean event (should not create incident)
	cleanEvt := event.SecurityEvent{
		EventID:   "evt_01",
		Timestamp: time.Now(),
		Correlation: event.Correlation{
			SessionID: "sess_clean",
		},
		Security: event.SecurityContext{
			Severity: event.SeverityInfo,
		},
	}
	inc, err := mgr.IngestEvent(cleanEvt)
	if err != nil || inc != nil {
		t.Fatalf("expected nil incident for clean event, got %+v", inc)
	}

	// 2. Ingest critical event (should create incident)
	critEvt := event.SecurityEvent{
		EventID:   "evt_02",
		Timestamp: time.Now(),
		Correlation: event.Correlation{
			SessionID: "sess_alert",
		},
		Action: event.ActionRecord{
			Tool: "run_command",
		},
		Security: event.SecurityContext{
			Severity:       event.SeverityCritical,
			ThreatCategory: "DESTRUCTIVE_EXEC",
			PolicyViolations: []event.PolicyViolation{
				{PolicyID: "POL-CMD-001", Name: "Prohibit Destructive Shell Operations"},
			},
		},
	}
	inc, err = mgr.IngestEvent(critEvt)
	if err != nil || inc == nil {
		t.Fatalf("expected created incident for critical event, got error: %v", err)
	}
	if inc.Status != "OPEN" || inc.Severity != "CRITICAL" {
		t.Errorf("expected OPEN critical incident, got status=%s severity=%s", inc.Status, inc.Severity)
	}

	// 3. Resolve incident
	err = mgr.ResolveIncident(inc.ID, "Quarantined agent and reset workspace")
	if err != nil {
		t.Fatalf("ResolveIncident failed: %v", err)
	}
	list, _ := st.ListIncidents(10)
	if len(list) != 1 || list[0].Status != "RESOLVED" {
		t.Errorf("expected RESOLVED status, got %+v", list)
	}

	// 4. Test KillSwitch validation
	res := EnforceKillSwitch(-1, ActionTerminate)
	if res.Success {
		t.Errorf("expected failure for invalid PID")
	}

	// 5. Test ExtractTargetResource on various formats
	target1 := ExtractTargetResource("edit_file", `{"Path":"\"/Users/test/workspace/.env\""}`)
	if target1 != "/Users/test/workspace/.env" && target1 != "~/.env" {
		t.Errorf("expected clean target path, got %q", target1)
	}

	target2 := ExtractTargetResource("run_command", `{"CommandLine":"cat .env"}`)
	if target2 != ".env" {
		t.Errorf("expected .env, got %q", target2)
	}

	target3 := ExtractTargetResource("apply_patch", `*** Begin Patch\n*** Update File: /workspace/internal/audit/audit.go`)
	if target3 != "/workspace/internal/audit/audit.go" {
		t.Errorf("expected audit.go, got %q", target3)
	}
}

func TestParseProcessOutputWithMemory(t *testing.T) {
	samplePS := `  PID   RSS    VSZ %MEM COMMAND
 1001 25600 500000  0.5 node /usr/local/bin/claude
 1002 512000 1200000 2.5 python3 -m gemini
 1003  1024  10000  0.1 /bin/bash -c ls
 1004 1258291 2500000 6.0 codex app-server
`
	procs, err := ParseProcessOutput(samplePS, 9999)
	if err != nil {
		t.Fatalf("ParseProcessOutput error: %v", err)
	}

	if len(procs) != 3 {
		t.Fatalf("expected 3 detected agents, got %d", len(procs))
	}

	// 1001: claude, RSS = 25600 KB = 25 MB
	if procs[0].Agent != "claude" || procs[0].RSSMB != 25.0 || procs[0].MemoryStatus != "normal" {
		t.Errorf("unexpected proc 0: %+v", procs[0])
	}

	// 1002: gemini, RSS = 512000 KB = 500 MB (elevated)
	if procs[1].Agent != "gemini" || procs[1].RSSMB != 500.0 || procs[1].MemoryStatus != "elevated" {
		t.Errorf("unexpected proc 1: %+v", procs[1])
	}

	// 1004: codex, RSS = 1258291 KB = ~1228.8 MB (leak_warning)
	if procs[2].Agent != "codex" || procs[2].MemoryStatus != "leak_warning" {
		t.Errorf("unexpected proc 2: %+v", procs[2])
	}
}

func TestParseProcessOutputFallbackFormat(t *testing.T) {
	samplePS := `  PID COMMAND
 2001 claude
 2002 node /usr/local/bin/gemini --flag a b
`
	procs, err := ParseProcessOutput(samplePS, 9999)
	if err != nil {
		t.Fatalf("ParseProcessOutput error: %v", err)
	}
	if len(procs) != 2 {
		t.Fatalf("expected 2 detected agents, got %d", len(procs))
	}
	if procs[0].PID != 2001 || procs[0].Agent != "claude" || procs[0].Command != "claude" || procs[0].RSSMB != 0 {
		t.Errorf("unexpected fallback proc 0: %+v", procs[0])
	}
	if procs[1].PID != 2002 || procs[1].Agent != "gemini" || procs[1].Command != "node /usr/local/bin/gemini --flag a b" || procs[1].RSSMB != 0 {
		t.Errorf("unexpected fallback proc 1: %+v", procs[1])
	}
}
