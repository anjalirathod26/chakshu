package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"chakshu/internal/event"
)

// GenesisHash is the root sentinel hash for an audit log chain.
const GenesisHash = "0000000000000000000000000000000000000000000000000000000000000000"

// ComputeEventHash computes a deterministic SHA-256 hash pointer
// linking the previous event hash with the canonical payload of the current event.
func ComputeEventHash(prevHash string, evt event.SecurityEvent) string {
	if prevHash == "" {
		prevHash = GenesisHash
	}

	// Create canonical payload omitting the event_hash itself
	canonical := struct {
		EventID     string            `json:"event_id"`
		Timestamp   string            `json:"timestamp"`
		SessionID   string            `json:"session_id"`
		AgentID     string            `json:"agent_id"`
		Tool        string            `json:"tool"`
		ActionType  string            `json:"action_type"`
		RiskScore   int               `json:"risk_score"`
		Severity    string            `json:"severity"`
		Decision    string            `json:"decision"`
		PrevHash    string            `json:"previous_event_hash"`
	}{
		EventID:    evt.EventID,
		Timestamp:  evt.Timestamp.UTC().Format("2006-01-02T15:04:05.999999999Z"),
		SessionID:  evt.Correlation.SessionID,
		AgentID:    evt.Actor.AgentID,
		Tool:       evt.Action.Tool,
		ActionType: evt.Action.ActionType,
		RiskScore:  evt.Security.RiskScore,
		Severity:   string(evt.Security.Severity),
		Decision:   string(evt.Security.Decision),
		PrevHash:   prevHash,
	}

	payloadBytes, err := json.Marshal(canonical)
	if err != nil {
		// Fallback deterministic string
		payloadBytes = []byte(fmt.Sprintf("%s|%s|%s|%s|%s|%d|%s",
			prevHash, evt.EventID, evt.Correlation.SessionID, evt.Actor.AgentID,
			evt.Action.Tool, evt.Security.RiskScore, evt.Security.Severity))
	}

	hasher := sha256.New()
	hasher.Write([]byte(prevHash))
	hasher.Write(payloadBytes)
	return hex.EncodeToString(hasher.Sum(nil))
}

// ChainEvent links an event to the audit chain by setting its previous and computed hashes.
func ChainEvent(prevHash string, evt *event.SecurityEvent) string {
	if prevHash == "" {
		prevHash = GenesisHash
	}
	evt.Integrity.PreviousEventHash = prevHash
	evt.Integrity.EventHash = ComputeEventHash(prevHash, *evt)
	return evt.Integrity.EventHash
}

// VerifyChain verifies the cryptographic hash continuity of an ordered sequence of events.
// Returns (valid, failingIndex, error).
func VerifyChain(events []event.SecurityEvent) (bool, int, error) {
	if len(events) == 0 {
		return true, -1, nil
	}

	currentExpectedPrev := events[0].Integrity.PreviousEventHash

	for i, evt := range events {
		// 1. Verify previous hash linkage
		if evt.Integrity.PreviousEventHash != currentExpectedPrev {
			return false, i, fmt.Errorf("hash chain broken at event %s (index %d): expected previous hash %s, got %s",
				evt.EventID, i, currentExpectedPrev, evt.Integrity.PreviousEventHash)
		}

		// 2. Recompute and verify current hash
		computed := ComputeEventHash(evt.Integrity.PreviousEventHash, evt)
		if evt.Integrity.EventHash != computed {
			return false, i, fmt.Errorf("tamper detected at event %s (index %d): stored hash %s does not match computed hash %s",
				evt.EventID, i, evt.Integrity.EventHash, computed)
		}

		currentExpectedPrev = evt.Integrity.EventHash
	}

	return true, -1, nil
}
