package adapter

import "testing"

func TestClaudeCodeParseToolResult(t *testing.T) {
	line := []byte(`{"type":"user","timestamp":"2026-11-29T10:20:31Z","message":{"content":[{"type":"tool_result","tool_use_id":"tool-1","content":"command failed","is_error":true}]}}`)
	calls := (ClaudeCode{}).Parse(line)
	if len(calls) != 1 || !calls[0].Completed || calls[0].ID != "tool-1" || calls[0].Status != "failed" || calls[0].Output != `"command failed"` {
		t.Fatalf("Parse() = %+v, want failed tool result", calls)
	}
}

func TestClaudeCodeParseChatMessages(t *testing.T) {
	ad := ClaudeCode{}
	plain := []byte(`{"type":"user","uuid":"u1","sessionId":"s1","cwd":"/w","timestamp":"2026-11-29T08:51:31.606Z","message":{"content":"hi"}}`)
	calls := ad.Parse(plain)
	if len(calls) != 1 || calls[0].Tool != "user_prompt" || calls[0].Input != "hi" || calls[0].SessionID != "s1" || calls[0].Kind != "message" {
		t.Fatalf("unexpected plain user parse: %+v", calls)
	}
	reply := []byte(`{"type":"assistant","uuid":"a1","sessionId":"s1","timestamp":"2026-11-29T08:51:33.000Z","message":{"content":[{"type":"text","text":"Hello!"}]}}`)
	calls = ad.Parse(reply)
	if len(calls) != 1 || calls[0].Tool != "agent_chat" || calls[0].Input != "Hello!" {
		t.Fatalf("unexpected assistant parse: %+v", calls)
	}
	withTool := []byte(`{"type":"assistant","uuid":"a2","sessionId":"s1","message":{"content":[{"type":"text","text":"running"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}}`)
	calls = ad.Parse(withTool)
	if len(calls) != 1 || calls[0].Tool != "Bash" {
		t.Fatalf("tool_use turn should yield only the tool call: %+v", calls)
	}
	synthetic := []byte(`{"type":"user","uuid":"u2","sessionId":"s1","message":{"content":"<command-name>/clear</command-name>"}}`)
	if got := ad.Parse(synthetic); len(got) != 0 {
		t.Fatalf("synthetic wrapper should be ignored: %+v", got)
	}
}

func TestClaudeCodeParseModel(t *testing.T) {
	ad := ClaudeCode{}
	line := []byte(`{"type":"assistant","uuid":"a-mod","sessionId":"s1","message":{"model":"claude-3-5-sonnet-20241022","content":[{"type":"tool_use","id":"t-mod","name":"Bash","input":{"command":"pwd"}}]}}`)
	calls := ad.Parse(line)
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if calls[0].Model != "claude-3-5-sonnet-20241022" {
		t.Errorf("expected model 'claude-3-5-sonnet-20241022', got %q", calls[0].Model)
	}
}

func TestClaudeCodeMatchAndSessionID(t *testing.T) {
	ad := ClaudeCode{}
	if !ad.Match("/home/user/.claude/projects/proj1/session-123.jsonl") {
		t.Error("Match() rejected a valid Claude Code session transcript")
	}
	if ad.Match("/home/user/.codex/sessions/rollout-123.jsonl") {
		t.Error("Match() accepted a Codex rollout file")
	}
	if ad.Match("/home/user/.gemini/antigravity-cli/brain/session/transcript.jsonl") {
		t.Error("Match() accepted a Gemini transcript")
	}

	sessionID := ad.SessionID("/home/user/.claude/projects/proj1/session-123.jsonl")
	if sessionID != "session-123" {
		t.Errorf("SessionID() = %q, want session-123", sessionID)
	}
}

func TestClaudeCodeParseToolResultAttributes(t *testing.T) {
	line := []byte(`{"type":"user","sessionId":"sess-abc","timestamp":"2026-11-29T10:20:31Z","message":{"content":[{"type":"tool_result","tool_use_id":"tool-1","content":"done","is_error":false}]}}`)
	calls := (ClaudeCode{}).Parse(line)
	if len(calls) != 1 {
		t.Fatalf("Parse() returned %d calls, want 1", len(calls))
	}
	got := calls[0]
	if got.Agent != "claude-code" {
		t.Errorf("Agent = %q, want claude-code", got.Agent)
	}
	if got.SessionID != "sess-abc" {
		t.Errorf("SessionID = %q, want sess-abc", got.SessionID)
	}
	if got.Status != "success" || !got.Completed {
		t.Errorf("expected completed success tool call, got status=%s completed=%v", got.Status, got.Completed)
	}
}
