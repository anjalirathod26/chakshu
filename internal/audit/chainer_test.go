package audit

import (
	"testing"
	"time"

	"chakshu/internal/event"
)

func TestAuditHashChainingAndTamperDetection(t *testing.T) {
	now := time.Now()

	e1 := event.SecurityEvent{
		EventID:   "evt_01",
		Timestamp: now,
		Correlation: event.Correlation{
			SessionID: "sess_01",
		},
		Actor: event.Actor{
			AgentID: "codex",
		},
		Action: event.ActionRecord{
			Tool:       "run_command",
			ActionType: "execute_shell",
		},
		Security: event.SecurityContext{
			RiskScore: 0,
			Severity:  event.SeverityInfo,
			Decision:  event.DecisionObservedClean,
		},
	}

	e2 := event.SecurityEvent{
		EventID:   "evt_02",
		Timestamp: now.Add(time.Second),
		Correlation: event.Correlation{
			SessionID: "sess_01",
		},
		Actor: event.Actor{
			AgentID: "codex",
		},
		Action: event.ActionRecord{
			Tool:       "read_file",
			ActionType: "file_read",
		},
		Security: event.SecurityContext{
			RiskScore: 40,
			Severity:  event.SeverityCritical,
			Decision:  event.DecisionDetectedViolation,
		},
	}

	// 1. Chain events
	h1 := ChainEvent(GenesisHash, &e1)
	h2 := ChainEvent(h1, &e2)

	if h1 == "" || h2 == "" || h1 == h2 {
		t.Fatalf("expected unique valid hashes, got h1=%s, h2=%s", h1, h2)
	}

	// 2. Verify legitimate chain
	valid, failIdx, err := VerifyChain([]event.SecurityEvent{e1, e2})
	if !valid || err != nil {
		t.Fatalf("expected valid chain, got failIdx=%d, err=%v", failIdx, err)
	}

	// 3. Test tamper detection (modify payload of e2)
	tamperedE2 := e2
	tamperedE2.Security.RiskScore = 0 // Tamperer tried to hide critical risk!
	valid, failIdx, err = VerifyChain([]event.SecurityEvent{e1, tamperedE2})
	if valid || err == nil {
		t.Fatalf("expected tamper detection to fail chain verification, but passed")
	}
	if failIdx != 1 {
		t.Errorf("expected failure at index 1, got %d", failIdx)
	}
}
