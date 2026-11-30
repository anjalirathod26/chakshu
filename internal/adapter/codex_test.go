package adapter

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCodexParseToolCall(t *testing.T) {
	line := []byte(`{"type":"response_item","timestamp":"2026-11-29T10:20:30.123Z","payload":{"type":"custom_tool_call","id":"item-1","call_id":"call-1","name":"exec","input":"ls -la"}}`)
	calls := (Codex{}).Parse(line)
	if len(calls) != 1 {
		t.Fatalf("Parse() returned %d calls, want 1", len(calls))
	}
	got := calls[0]
	if got.ID != "call-1" || got.Agent != "codex" || got.Tool != "exec" || got.Kind != "tool" {
		t.Fatalf("unexpected call metadata: %+v", got)
	}
	if got.Input != `"ls -la"` {
		t.Errorf("Input = %q, want JSON encoded command", got.Input)
	}
	if want := time.Date(2026, 11, 29, 10, 20, 30, 123000000, time.UTC); !got.Timestamp.Equal(want) {
		t.Errorf("Timestamp = %v, want %v", got.Timestamp, want)
	}
}

func TestCodexParseIgnoresNonToolItems(t *testing.T) {
	for _, line := range []string{
		`{"type":"event_msg","payload":{"type":"item_completed"}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","name":"exec"}}`,
		`not json`,
	} {
		if calls := (Codex{}).Parse([]byte(line)); len(calls) != 0 {
			t.Errorf("Parse(%q) returned %d calls, want none", line, len(calls))
		}
	}
}

func TestCodexParseToolCallResult(t *testing.T) {
	line := []byte(`{"type":"response_item","timestamp":"2026-11-29T10:20:31Z","payload":{"type":"custom_tool_call_output","call_id":"call-1","output":"done","exit_code":0}}`)
	calls := (Codex{}).Parse(line)
	if len(calls) != 1 || !calls[0].Completed || calls[0].Status != "success" || calls[0].ExitCode == nil || *calls[0].ExitCode != 0 || calls[0].Output != "done" || calls[0].Agent != "codex" {
		t.Fatalf("Parse() = %+v, want successful result with Agent=codex", calls)
	}
}

func TestCodexParseSkillRead(t *testing.T) {
	arguments := `{"cmd":"cat /Users/me/.codex/skills/openai-docs/SKILL.md","workdir":"/workspace"}`
	input, _ := json.Marshal(arguments)
	line := []byte(`{"type":"response_item","timestamp":"2026-11-29T10:20:30Z","payload":{"type":"custom_tool_call","call_id":"call-skill","name":"exec","input":` + string(input) + `}}`)
	calls := (Codex{}).Parse(line)
	if len(calls) != 1 {
		t.Fatalf("Parse() returned %d calls, want 1", len(calls))
	}
	if calls[0].Kind != "skill" || calls[0].Tool != "openai-docs" {
		t.Fatalf("got kind=%q tool=%q, want skill/openai-docs", calls[0].Kind, calls[0].Tool)
	}
}

func TestCodexParseSkillReadFromExecWrapper(t *testing.T) {
	input, _ := json.Marshal(`const r = await tools.exec_command({cmd:"cat /Users/me/.codex/skills/openai-docs/SKILL.md",workdir:"/workspace"}); text(r.output);`)
	line := []byte(`{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"call-skill-wrapper","name":"exec","input":` + string(input) + `}}`)
	calls := (Codex{}).Parse(line)
	if len(calls) != 1 || calls[0].Kind != "skill" || calls[0].Tool != "openai-docs" {
		t.Fatalf("Parse() = %+v, want openai-docs skill event", calls)
	}
}

func TestCodexParseNestedToolCalls(t *testing.T) {
	input, _ := json.Marshal(`const [a,b] = await Promise.all([tools.web__run({search_query:[]}), tools.exec_command({cmd:"pwd"})]); text(a); text(b);`)
	line := []byte(`{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"call-nested","name":"exec","input":` + string(input) + `}}`)
	calls := (Codex{}).Parse(line)
	if len(calls) != 2 {
		t.Fatalf("Parse() returned %d calls, want 2: %+v", len(calls), calls)
	}
	if calls[0].Tool != "web__run" || calls[1].Tool != "exec_command" {
		t.Fatalf("tools = %q, %q; want web__run, exec_command", calls[0].Tool, calls[1].Tool)
	}
	if calls[0].ID == calls[1].ID {
		t.Fatalf("nested calls share ID %q", calls[0].ID)
	}
}

func TestCodexParseOnlyClassifiesSkillFileReads(t *testing.T) {
	for _, command := range []string{
		"echo /Users/me/skills/openai-docs/SKILL.md",
		"cat /Users/me/skills/openai-docs/README.md",
		"cat > script.go <<EOF\nconst p = \"/Users/me/skills/openai-docs/SKILL.md\"\nEOF",
	} {
		encoded, _ := json.Marshal(command)
		line := []byte(`{"type":"response_item","payload":{"type":"custom_tool_call","call_id":"call-1","name":"exec","input":` + string(encoded) + `}}`)
		calls := (Codex{}).Parse(line)
		if len(calls) != 1 || calls[0].Kind != "tool" || calls[0].Tool != "exec" {
			t.Errorf("command %q was not retained as a regular tool call", command)
		}
	}
}

func TestCodexMatch(t *testing.T) {
	ad := Codex{}
	if !ad.Match("/home/user/.codex/sessions/2026/01/rollout-abc.jsonl") {
		t.Error("Match() rejected a Codex rollout")
	}
	if ad.Match("/home/user/.codex/sessions/other.jsonl") || ad.Match("/home/user/.codex/history.jsonl") {
		t.Error("Match() accepted a non-rollout file")
	}
}

func TestCodexSessionIDFromPath(t *testing.T) {
	got := (Codex{}).SessionID("/home/user/.codex/sessions/2026/01/rollout-2026-01-02T03-04-05-01234567-89ab-cdef-0123-456789abcdef.jsonl")
	if got != "01234567-89ab-cdef-0123-456789abcdef" {
		t.Fatalf("SessionID() = %q", got)
	}
	if got := (Codex{}).SessionID("rollout-invalid.jsonl"); got != "" {
		t.Errorf("SessionID() for invalid path = %q, want empty", got)
	}
}

func TestCodexParseChatMessages(t *testing.T) {
	user := []byte(`{"timestamp":"2026-11-29T08:51:31.606Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"UserMessage","id":"u1","content":[{"type":"text","text":"hi"}]}}}`)
	calls := (Codex{}).Parse(user)
	if len(calls) != 1 || calls[0].Tool != "user_prompt" || calls[0].Input != "hi" || calls[0].Kind != "message" || !calls[0].Completed {
		t.Fatalf("unexpected user message parse: %+v", calls)
	}
	agent := []byte(`{"timestamp":"2026-11-29T08:51:33.019Z","type":"event_msg","payload":{"type":"item_completed","item":{"type":"AgentMessage","id":"a1","content":[{"type":"Text","text":"Hi there"}]}}}`)
	calls = (Codex{}).Parse(agent)
	if len(calls) != 1 || calls[0].Tool != "agent_chat" || calls[0].Input != "Hi there" {
		t.Fatalf("unexpected agent message parse: %+v", calls)
	}
	other := []byte(`{"type":"event_msg","payload":{"type":"task_started"}}`)
	if got := (Codex{}).Parse(other); len(got) != 0 {
		t.Fatalf("expected no calls for task_started, got %+v", got)
	}
}
