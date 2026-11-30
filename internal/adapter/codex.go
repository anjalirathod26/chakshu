package adapter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"chakshu/internal/event"
)

// Codex reads local rollout transcripts from ~/.codex/sessions.
type Codex struct{}

var codexSessionID = regexp.MustCompile(`-([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.jsonl$`)
var codexToolCommand = regexp.MustCompile(`(?s)tools\.exec_command\(\s*\{\s*cmd:\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*')`)
var codexNestedTool = regexp.MustCompile(`\btools\.([A-Za-z][A-Za-z0-9_]*)\s*\(`)
var codexWorkingDir = regexp.MustCompile(`(?i)(?:workdir|cwd)\s*[:=]\s*("(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*')`)

func (Codex) Name() string { return "codex" }

func (Codex) Roots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{filepath.Join(home, ".codex", "sessions")}
}

func (Codex) Match(path string) bool {
	name := filepath.Base(path)
	return strings.HasPrefix(name, "rollout-") && strings.HasSuffix(name, ".jsonl")
}

// SessionID returns the thread UUID embedded in a Codex rollout filename.
func (Codex) SessionID(path string) string {
	m := codexSessionID.FindStringSubmatch(filepath.Base(path))
	if len(m) != 2 {
		return ""
	}
	return m[1]
}

type codexLine struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Model     string `json:"model"`
	Payload   struct {
		Type     string          `json:"type"`
		Model    string          `json:"model"`
		ID       string          `json:"id"`
		Call     string          `json:"call_id"`
		Name     string          `json:"name"`
		Input    json.RawMessage `json:"input"`
		Output   string          `json:"output"`
		ExitCode *int            `json:"exit_code"`
		IsError  bool            `json:"is_error"`
		Item     struct {
			Type    string `json:"type"`
			ID      string `json:"id"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"item"`
	} `json:"payload"`
}

// parseChatItem converts completed user/agent chat turns into message events so
// sessions without tool calls are still visible.
func (Codex) parseChatItem(l codexLine) []event.ToolCall {
	if l.Type != "event_msg" || l.Payload.Type != "item_completed" {
		return nil
	}
	var tool string
	switch l.Payload.Item.Type {
	case "UserMessage":
		tool = "user_prompt"
	case "AgentMessage":
		tool = "agent_chat"
	default:
		return nil
	}
	var parts []string
	for _, c := range l.Payload.Item.Content {
		if strings.TrimSpace(c.Text) != "" {
			parts = append(parts, c.Text)
		}
	}
	text := strings.TrimSpace(strings.Join(parts, "\n"))
	if text == "" || l.Payload.Item.ID == "" {
		return nil
	}
	ts, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	exit0 := 0
	model := l.Model
	if model == "" {
		model = l.Payload.Model
	}
	return []event.ToolCall{{
		ID: "codex-msg-" + l.Payload.Item.ID, Agent: "codex", Model: model, Tool: tool, Kind: "message",
		Input: text, Status: "success", ExitCode: &exit0, Timestamp: ts, Completed: true,
	}}
}

func (c Codex) Parse(line []byte) []event.ToolCall {
	var l codexLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}
	if l.Type == "event_msg" {
		return c.parseChatItem(l)
	}
	if l.Type != "response_item" {
		return nil
	}
	if l.Payload.Type == "custom_tool_call_output" || l.Payload.Type == "function_call_output" {
		id := l.Payload.Call
		if id == "" {
			id = l.Payload.ID
		}
		if id == "" {
			return nil
		}
		status := "success"
		if l.Payload.IsError || (l.Payload.ExitCode != nil && *l.Payload.ExitCode != 0) {
			status = "failed"
		}
		return []event.ToolCall{{
			ID:        id,
			Agent:     "codex",
			Status:    status,
			ExitCode:  l.Payload.ExitCode,
			Output:    l.Payload.Output,
			Timestamp: func() time.Time { ts, _ := time.Parse(time.RFC3339Nano, l.Timestamp); return ts }(),
			Completed: true,
		}}
	}
	if l.Payload.Type != "custom_tool_call" && l.Payload.Type != "function_call" {
		return nil
	}
	id := l.Payload.Call
	if id == "" {
		id = l.Payload.ID
	}
	if id == "" || l.Payload.Name == "" {
		return nil
	}
	ts, _ := time.Parse(time.RFC3339Nano, l.Timestamp)
	toolNames := []string{l.Payload.Name}
	kind := "tool"
	cwd := ""
	underlyingTool := ""
	if l.Payload.Name == "exec" {
		var command string
		if json.Unmarshal(l.Payload.Input, &command) == nil {
			originalInput := command
			cwd = codexExecWorkdir(command)
			if wrapped := codexExecCommand(command); wrapped != "" {
				command = wrapped
			}
			var arguments struct {
				Command string `json:"cmd"`
			}
			if json.Unmarshal([]byte(command), &arguments) == nil && arguments.Command != "" {
				command = arguments.Command
			}
			if skill := codexSkillRead(command); skill != "" {
				toolNames, kind = []string{skill}, "skill"
				if nested := codexNestedTool.FindStringSubmatch(originalInput); len(nested) > 1 {
					underlyingTool = nested[1]
				} else if codexToolCommand.MatchString(originalInput) {
					underlyingTool = "exec_command"
				}
			} else {
				matches := codexNestedTool.FindAllStringSubmatch(originalInput, -1)
				if len(matches) > 0 {
					toolNames = make([]string, 0, len(matches))
					for _, match := range matches {
						toolNames = append(toolNames, match[1])
					}
				}
			}
		}
	}
	model := l.Model
	if model == "" {
		model = l.Payload.Model
	}
	calls := make([]event.ToolCall, 0, len(toolNames))
	for i, tool := range toolNames {
		callID := id
		if len(toolNames) > 1 {
			callID += ":" + strconv.Itoa(i)
		}
		calls = append(calls, event.ToolCall{
			ID: callID, Agent: "codex", Model: model, Tool: tool, Kind: kind, UnderlyingTool: underlyingTool, CWD: cwd,
			Input: string(l.Payload.Input), Timestamp: ts,
		})
	}
	return calls
}

func codexExecWorkdir(input string) string {
	m := codexWorkingDir.FindStringSubmatch(input)
	if len(m) != 2 {
		return ""
	}
	if strings.HasPrefix(m[1], `"`) {
		cwd, err := strconv.Unquote(m[1])
		if err == nil {
			return cwd
		}
	}
	return strings.Trim(m[1], "'\"")
}

func codexExecCommand(input string) string {
	m := codexToolCommand.FindStringSubmatch(input)
	if len(m) != 2 {
		return ""
	}
	if strings.HasPrefix(m[1], `"`) {
		command, err := strconv.Unquote(m[1])
		if err == nil {
			return command
		}
	}
	return strings.Trim(m[1], "'\"")
}

func codexSkillRead(command string) string {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return ""
	}
	reader := strings.Trim(filepath.Base(fields[0]), "'\"")
	switch strings.ToLower(reader) {
	case "cat", "sed", "head", "less", "more", "type", "get-content":
	default:
		return ""
	}
	for _, field := range fields[1:] {
		switch field {
		case ";", "&&", "||", "|", ">", ">>":
			return ""
		}
		if strings.HasPrefix(field, ">") || strings.HasPrefix(field, "<<") {
			return ""
		}
		candidate := strings.Trim(field, "'\"(),")
		candidate = strings.ReplaceAll(candidate, "\\", "/")
		parts := strings.Split(strings.TrimSuffix(candidate, "/"), "/")
		if len(parts) >= 2 && strings.EqualFold(parts[len(parts)-1], "SKILL.md") {
			return parts[len(parts)-2]
		}
	}
	return ""
}
