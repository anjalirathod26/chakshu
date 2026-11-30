package stats

import (
	"strings"
	"testing"
	"time"

	"chakshu/internal/event"
)

func TestComputeSummary(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	exit0 := 0
	exit1 := 1

	calls := []event.ToolCall{
		{
			ID:        "c1",
			Agent:     "codex",
			Tool:      "exec_command",
			Kind:      "tool",
			Status:    "success",
			Duration:  200 * time.Millisecond,
			ExitCode:  &exit0,
			Input:     `ls -la`,
			Timestamp: now.Add(-5 * time.Minute),
		},
		{
			ID:        "c2",
			Agent:     "codex",
			Tool:      "skill-creator",
			Kind:      "skill",
			Status:    "failed",
			Duration:  800 * time.Millisecond,
			ExitCode:  &exit1,
			Input:     `cat /secret/.env`,
			Timestamp: now.Add(-4 * time.Minute),
		},
		{
			ID:        "c3",
			Agent:     "claude-code",
			Tool:      "bash",
			Kind:      "tool",
			Status:    "",
			Timestamp: now.Add(-1 * time.Minute), // pending
		},
	}

	summary := ComputeSummary(calls, now)

	if summary.TotalCalls != 3 {
		t.Errorf("TotalCalls = %d, want 3", summary.TotalCalls)
	}
	if summary.CompletedCalls != 2 {
		t.Errorf("CompletedCalls = %d, want 2", summary.CompletedCalls)
	}
	if summary.SuccessCalls != 1 || summary.FailedCalls != 1 {
		t.Errorf("Success/Failed = %d/%d, want 1/1", summary.SuccessCalls, summary.FailedCalls)
	}
	if summary.PendingCalls != 1 {
		t.Errorf("PendingCalls = %d, want 1", summary.PendingCalls)
	}
	if summary.FailureRate != 50.0 {
		t.Errorf("FailureRate = %f, want 50.0", summary.FailureRate)
	}
	if summary.TotalDuration != 1000*time.Millisecond {
		t.Errorf("TotalDuration = %v, want 1s", summary.TotalDuration)
	}
	if summary.RisksDetected != 1 {
		t.Errorf("RisksDetected = %d, want 1 (for .env)", summary.RisksDetected)
	}

	report := FormatSummary(summary, true)
	if !strings.Contains(report, "Total Tool Calls:") || !strings.Contains(report, "3") {
		t.Errorf("report missing call count, got:\n%s", report)
	}
	if !strings.Contains(report, "codex") {
		t.Errorf("report missing codex, got:\n%s", report)
	}
}

func TestComputeSessions(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	exit0 := 0

	calls := []event.ToolCall{
		{
			ID:        "c1",
			SessionID: "01936c00-0000-7000-8000-111122223333",
			Agent:     "codex",
			Tool:      "exec_command",
			Status:    "success",
			ExitCode:  &exit0,
			Duration:  300 * time.Millisecond,
			Timestamp: now.Add(-10 * time.Minute),
			Input:     `cat /workspace/src/main.go`,
		},
		{
			ID:        "c2",
			SessionID: "01936c00-0000-7000-8000-111122223333",
			Agent:     "codex",
			Tool:      "exec_command",
			Status:    "success",
			ExitCode:  &exit0,
			Duration:  700 * time.Millisecond,
			Timestamp: now.Add(-9 * time.Minute),
			Input:     `go test ./...`,
		},
		{
			ID:        "c3",
			SessionID: "01936c00-0000-7000-8000-444455556666",
			Agent:     "claude-code",
			Tool:      "bash",
			Status:    "",
			Timestamp: now.Add(-1 * time.Minute),
		},
	}

	sessions := ComputeSessions(calls, now)
	if len(sessions) != 2 {
		t.Fatalf("ComputeSessions returned %d sessions, want 2", len(sessions))
	}

	s1 := sessions[1] // older session
	if s1.SessionID != "01936c00-0000-7000-8000-111122223333" {
		t.Errorf("SessionID = %s", s1.SessionID)
	}
	if s1.ShortSessionID != "#22223333" {
		t.Errorf("ShortSessionID = %s, want #22223333", s1.ShortSessionID)
	}
	if s1.TotalCalls != 2 {
		t.Errorf("TotalCalls = %d, want 2", s1.TotalCalls)
	}
	if s1.CompletedCalls != 2 {
		t.Errorf("CompletedCalls = %d, want 2", s1.CompletedCalls)
	}
	if s1.ActiveDurationMS != 1000 {
		t.Errorf("ActiveDurationMS = %d, want 1000", s1.ActiveDurationMS)
	}

	detail := ComputeSessionDetail("01936c00-0000-7000-8000-111122223333", calls[:2], now)
	if detail == nil {
		t.Fatal("ComputeSessionDetail returned nil")
	}
	if len(detail.Tools) != 1 || detail.Tools[0].Tool != "exec_command" {
		t.Errorf("unexpected tools: %+v", detail.Tools)
	}
	if len(detail.Files) == 0 {
		t.Errorf("expected extracted files, got none")
	}
}

func TestSessionActiveWindowTitleAndMessages(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	exit0 := 0
	mk := func(id, sid, tool, kind, input string, age time.Duration) event.ToolCall {
		return event.ToolCall{ID: id, SessionID: sid, Agent: "gemini", Tool: tool, Kind: kind, Input: input,
			Status: "success", ExitCode: &exit0, Timestamp: now.Add(-age)}
	}
	calls := []event.ToolCall{
		mk("m1", "recent", "user_prompt", "message", "fix the   build\nplease", 2*time.Minute),
		mk("t1", "recent", "run_command", "tool", "go test", 1*time.Minute),
		mk("m2", "old", "user_prompt", "message", "old chat", 40*time.Minute),
	}
	got := ComputeSessions(calls, now)
	by := map[string]SessionSummary{}
	for _, s := range got {
		by[s.SessionID] = s
	}
	r, o := by["recent"], by["old"]
	if !r.IsActive || r.Status != "active" {
		t.Errorf("recent session should be active: %+v", r)
	}
	if o.IsActive || o.Status != "completed" {
		t.Errorf("old session should be completed: %+v", o)
	}
	if r.Title != "fix the build please" {
		t.Errorf("Title = %q", r.Title)
	}
	if r.TotalCalls != 1 || r.MessageCount != 1 {
		t.Errorf("messages must not count as calls: calls=%d messages=%d", r.TotalCalls, r.MessageCount)
	}
	if o.TotalCalls != 0 || o.SuccessRate != 100 {
		t.Errorf("chat-only session should be 0 calls / 100%%: %+v", o)
	}
}

func TestSessionTokensRealVersusEstimated(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	real := []event.ToolCall{{ID: "a", SessionID: "r", Agent: "gemini", Tool: "x", Kind: "tool", Input: "abcdefgh",
		InputTokens: 1000, OutputTokens: 50, Timestamp: now}}
	s := ComputeSessions(real, now)[0]
	if s.TokensEstimated || s.InputTokens != 1000 || s.OutputTokens != 50 || s.TotalTokens != 1050 {
		t.Errorf("real tokens not used: %+v", s)
	}
	est := []event.ToolCall{{ID: "b", SessionID: "e", Agent: "codex", Tool: "x", Kind: "tool", Input: "abcdefgh", Output: "abcd", Timestamp: now}}
	s = ComputeSessions(est, now)[0]
	if !s.TokensEstimated || s.InputTokens != 2 || s.OutputTokens != 1 {
		t.Errorf("estimate wrong: %+v", s)
	}
}

func TestSummaryExcludesMessages(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	calls := []event.ToolCall{
		{ID: "m", Agent: "codex", Tool: "agent_chat", Kind: "message", Timestamp: now},
		{ID: "t", Agent: "codex", Tool: "exec", Kind: "tool", Status: "success", Duration: time.Second, Timestamp: now},
	}
	sum := ComputeSummary(calls, now)
	if sum.TotalCalls != 1 || sum.MessageCount != 1 {
		t.Errorf("TotalCalls=%d MessageCount=%d", sum.TotalCalls, sum.MessageCount)
	}
}

func TestSessionModelMetrics(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	exit0 := 0

	calls := []event.ToolCall{
		{
			ID:           "c1",
			SessionID:    "sess-mod",
			Agent:        "gemini",
			Model:        "gemini-3.8-flash-medium",
			Tool:         "run_command",
			Kind:         "tool",
			Status:       "success",
			ExitCode:     &exit0,
			Duration:     500 * time.Millisecond,
			InputTokens:  1000,
			OutputTokens: 200,
			Timestamp:    now.Add(-2 * time.Minute),
		},
		{
			ID:           "c2",
			SessionID:    "sess-mod",
			Agent:        "gemini",
			Model:        "gemini-2.5-pro",
			Tool:         "edit_file",
			Kind:         "tool",
			Status:       "success",
			ExitCode:     &exit0,
			Duration:     1500 * time.Millisecond,
			InputTokens:  2000,
			OutputTokens: 500,
			Timestamp:    now.Add(-1 * time.Minute),
		},
	}

	detail := ComputeSessionDetail("sess-mod", calls, now)
	if detail == nil {
		t.Fatal("expected non-nil detail")
	}

	if len(detail.Models) != 2 {
		t.Fatalf("expected 2 models, got %d", len(detail.Models))
	}

	m0 := detail.Models[0]
	if m0.TotalCalls != 1 || m0.CallPercentage != 50.0 {
		t.Errorf("unexpected model 0 calls: %+v", m0)
	}

	if detail.Summary.PrimaryModel == "" {
		t.Error("expected non-empty primary model in session summary")
	}
	if len(detail.Summary.Models) != 2 {
		t.Errorf("expected 2 model names in session summary, got %v", detail.Summary.Models)
	}
}

func TestCostForModel(t *testing.T) {
	// gemini-3.8-flash: $0.10 in / $0.40 out per MTok
	costFlash := CostForModel("gemini-3.8-flash-medium", "gemini", 1_000_000, 1_000_000)
	expectedFlash := 0.10 + 0.40
	if costFlash != expectedFlash {
		t.Errorf("CostForModel flash = %f, want %f", costFlash, expectedFlash)
	}

	// fallback to agent rate when model unknown
	costDefault := CostForModel("unknown-model", "gemini", 1_000_000, 1_000_000)
	expectedDefault := 1.25 + 10.0
	if costDefault != expectedDefault {
		t.Errorf("CostForModel default = %f, want %f", costDefault, expectedDefault)
	}
}
