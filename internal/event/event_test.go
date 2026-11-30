package event

import (
	"testing"
	"time"
)

func TestFromToolCall(t *testing.T) {
	now := time.Now()
	exit0 := 0
	tc := ToolCall{
		ID:             "tool-123",
		Agent:          "claude-code",
		Model:          "claude-3-5-sonnet",
		SessionID:      "test-session-uuid",
		Tool:           "bash",
		Kind:           "tool",
		UnderlyingTool: "bash",
		Input:          `{"command":"git status"}`,
		CWD:            "/tmp",
		Source:         "/path/to/transcript.jsonl",
		Timestamp:      now,
		Status:         "success",
		ExitCode:       &exit0,
		Duration:       150 * time.Millisecond,
		Output:         "On branch main",
		InputTokens:    500,
		OutputTokens:   120,
	}

	evt := FromToolCall(tc, "prev-hash-abc")

	if evt.EventID != "tool-123" {
		t.Errorf("expected EventID 'tool-123', got %s", evt.EventID)
	}
	if evt.Actor.AgentID != "claude-code" {
		t.Errorf("expected AgentID 'claude-code', got %s", evt.Actor.AgentID)
	}
	if evt.Actor.ModelName != "claude-3-5-sonnet" {
		t.Errorf("expected ModelName 'claude-3-5-sonnet', got %s", evt.Actor.ModelName)
	}
	if evt.Correlation.SessionID != "test-session-uuid" {
		t.Errorf("expected Correlation SessionID 'test-session-uuid', got %s", evt.Correlation.SessionID)
	}
	if evt.Action.Tool != "bash" {
		t.Errorf("expected Action Tool 'bash', got %s", evt.Action.Tool)
	}
	if evt.Action.DurationMs != 150 {
		t.Errorf("expected DurationMs 150, got %d", evt.Action.DurationMs)
	}
	if evt.Integrity.PreviousEventHash != "prev-hash-abc" {
		t.Errorf("expected PreviousEventHash 'prev-hash-abc', got %s", evt.Integrity.PreviousEventHash)
	}
	if evt.Security.Severity != SeverityInfo {
		t.Errorf("expected SeverityInfo, got %v", evt.Security.Severity)
	}
}

func TestFromToolCallWithMCPAndSkill(t *testing.T) {
	tcMCP := ToolCall{
		ID:        "mcp-call-1",
		Agent:     "gemini",
		Tool:      "mcp__github__create_issue",
		Kind:      "tool",
		Timestamp: time.Now(),
	}
	evtMCP := FromToolCall(tcMCP, "")
	if evtMCP.Source.MCPServer == nil || evtMCP.Source.MCPServer.ID != "github" {
		t.Errorf("expected MCP server id 'github', got %+v", evtMCP.Source.MCPServer)
	}

	tcSkill := ToolCall{
		ID:        "skill-call-1",
		Agent:     "codex",
		Tool:      "skill-creator",
		Kind:      "skill",
		Timestamp: time.Now(),
	}
	evtSkill := FromToolCall(tcSkill, "")
	if evtSkill.Source.Skill == nil || evtSkill.Source.Skill.ID != "skill-creator" {
		t.Errorf("expected Skill id 'skill-creator', got %+v", evtSkill.Source.Skill)
	}
}
