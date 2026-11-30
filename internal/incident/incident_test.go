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
