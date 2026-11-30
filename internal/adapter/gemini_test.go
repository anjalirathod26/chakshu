package adapter

import (
	"testing"
	"time"
)

func TestGeminiParseToolCall(t *testing.T) {
	line := []byte(`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T20:18:29Z","model":"gemini-3.8-flash-medium","tool_calls":[{"name":"run_command","args":{"CommandLine":"go test ./...","WaitMsBeforeAsync":5000}}]}`)
	ad := Gemini{}
	calls := ad.Parse(line)
	if len(calls) != 1 {
		t.Fatalf("Parse() returned %d calls, want 1", len(calls))
	}
	c := calls[0]
	if c.ID != "gemini-step-1" || c.Agent != "gemini" || c.Model != "gemini-3.8-flash-medium" || c.Tool != "run_command" || c.Kind != "tool" {
		t.Errorf("unexpected tool call: %+v", c)
	}
	if want := time.Date(2026, 11, 28, 20, 18, 29, 0, time.UTC); !c.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want %v", c.Timestamp, want)
	}
}

func TestGeminiParseToolResult(t *testing.T) {
	line := []byte(`{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-11-28T20:18:34Z","content":"Created At: 2026-11-29T01:48:34+05:30\nCommand exited with code 0.\n"}`)
	ad := Gemini{}
	calls := ad.Parse(line)
	if len(calls) != 1 {
		t.Fatalf("Parse() returned %d calls, want 1", len(calls))
	}
	c := calls[0]
	if c.ID != "gemini-step-1" || !c.Completed || c.Status != "success" || c.ExitCode == nil || *c.ExitCode != 0 {
		t.Errorf("unexpected tool result: %+v", c)
	}
}

func TestGeminiSessionID(t *testing.T) {
	ad := Gemini{}
	path := "/Users/test/.gemini/antigravity-cli/brain/3149e9d1-a4f2-49ab-b794-2fb7e4385d8a/.system_generated/logs/transcript.jsonl"
	if !ad.Match(path) {
		t.Errorf("Match(%q) = false, want true", path)
	}
	id := ad.SessionID(path)
	if id != "3149e9d1-a4f2-49ab-b794-2fb7e4385d8a" {
		t.Errorf("SessionID(%q) = %q, want 3149e9d1-a4f2-49ab-b794-2fb7e4385d8a", path, id)
	}
}

func TestGeminiParseUserAndChatResponse(t *testing.T) {
	ad := Gemini{}

	userLine := []byte(`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-29T08:38:37Z","content":"<USER_REQUEST>\nhi\n</USER_REQUEST>"}`)
	userCalls := ad.Parse(userLine)
	if len(userCalls) != 1 {
		t.Fatalf("expected 1 user prompt call, got %d", len(userCalls))
	}
	if userCalls[0].Tool != "user_prompt" || userCalls[0].Input != "hi" {
		t.Errorf("unexpected user call: %+v", userCalls[0])
	}

	modelLine := []byte(`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-29T08:38:37Z","model":"gemini-3.8-flash-medium","input_tokens":11033,"output_tokens":12,"content":"Hello! How can I help you today?"}`)
	modelCalls := ad.Parse(modelLine)
	if len(modelCalls) != 1 {
		t.Fatalf("expected 1 model chat call, got %d", len(modelCalls))
	}
	if modelCalls[0].Tool != "agent_chat" || modelCalls[0].InputTokens != 11033 || modelCalls[0].OutputTokens != 12 {
		t.Errorf("unexpected model call: %+v", modelCalls[0])
	}
}

func TestGeminiParseSkillCall(t *testing.T) {
	ad := Gemini{}
	line := []byte(`{"step_index":731,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-28T20:20:00Z","model":"gemini-3.8-flash-medium","tool_calls":[{"name":"read_file","args":{"Path":"/Users/test/.gemini/antigravity-cli/builtin/skills/conversations/SKILL.md","StartLine":1}}]}`)
	calls := ad.Parse(line)
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if calls[0].Kind != "skill" || calls[0].Tool != "conversations" || calls[0].UnderlyingTool != "read_file" {
		t.Errorf("expected skill 'conversations' via read_file, got: %+v", calls[0])
	}
}
