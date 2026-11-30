package adapter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"chakshu/internal/event"
)

// Gemini reads local transcripts from ~/.gemini/antigravity-cli/brain/ or ~/.gemini/sessions/.
type Gemini struct{}

var (
	geminiSessionIDRegex = regexp.MustCompile(`([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)
	geminiExitCodeRegex  = regexp.MustCompile(`Command exited with code\s+(\d+)`)
)

func (Gemini) Name() string { return "gemini" }

func (Gemini) Roots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{
		filepath.Join(home, ".gemini", "antigravity-cli", "brain"),
		filepath.Join(home, ".gemini", "sessions"),
	}
}

func (Gemini) Match(path string) bool {
	base := filepath.Base(path)
	clean := filepath.ToSlash(path)
	if strings.Contains(clean, "/chunks/") || base == "transcript_full.jsonl" {
		return false
	}
	if base == "transcript.jsonl" {
		return true
	}
	return strings.Contains(clean, "/.gemini/") && strings.HasSuffix(clean, ".jsonl")
}

// SessionID extracts the conversation UUID from the file path.
func (Gemini) SessionID(path string) string {
	m := geminiSessionIDRegex.FindStringSubmatch(path)
	if len(m) >= 2 {
		return m[1]
	}
	return ""
}

type geminiLine struct {
	StepIndex    int              `json:"step_index"`
	Source       string           `json:"source"`
	Type         string           `json:"type"`
	Status       string           `json:"status"`
	CreatedAt    string           `json:"created_at"`
	Model        string           `json:"model"`
	Content      string           `json:"content"`
	ToolCalls    []geminiToolCall `json:"tool_calls"`
	InputTokens  int              `json:"input_tokens"`
	OutputTokens int              `json:"output_tokens"`
}

type geminiToolCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

func (g Gemini) Parse(line []byte) []event.ToolCall {
	var l geminiLine
	if json.Unmarshal(line, &l) != nil {
		return nil
	}

	ts, _ := time.Parse(time.RFC3339Nano, l.CreatedAt)

	// Step result event
	if l.Type == "GENERIC" && l.StepIndex > 0 {
		callID := fmt.Sprintf("gemini-step-%d", l.StepIndex-1)
		status := "success"
		var exitCode *int

		if m := geminiExitCodeRegex.FindStringSubmatch(l.Content); len(m) == 2 {
			if code, err := strconv.Atoi(m[1]); err == nil {
				exitCode = &code
				if code != 0 {
					status = "failed"
				}
			}
		} else if strings.Contains(l.Content, "Error") || strings.Contains(l.Content, "failed") {
			status = "failed"
		}

		return []event.ToolCall{
			{
				ID:        callID,
				Status:    status,
				ExitCode:  exitCode,
				Output:    l.Content,
				Timestamp: ts,
				Completed: true,
			},
		}
	}

	// Tool call invocation event
	if l.Type == "PLANNER_RESPONSE" && len(l.ToolCalls) > 0 {
		calls := make([]event.ToolCall, 0, len(l.ToolCalls))
		for i, tc := range l.ToolCalls {
			if tc.Name == "" {
				continue
			}
			callID := fmt.Sprintf("gemini-step-%d", l.StepIndex)
			if len(l.ToolCalls) > 1 {
				callID += fmt.Sprintf("-%d", i)
			}

			kind := "tool"
			toolName := tc.Name
			underlying := ""
			if sName, k := extractGeminiSkill(tc.Name, tc.Args); k == "skill" {
				kind = "skill"
				underlying = tc.Name
				toolName = sName
			}
			cwd := ""

			// Extract cwd from args if available
			var argsMap map[string]interface{}
			if json.Unmarshal(tc.Args, &argsMap) == nil {
				if c, ok := argsMap["Cwd"].(string); ok && c != "" {
					cwd = c
				} else if c, ok := argsMap["cwd"].(string); ok && c != "" {
					cwd = c
				}
			}

			inTok, outTok := 0, 0
			if i == 0 { // tokens belong to the planner step; count them once
				inTok, outTok = l.InputTokens, l.OutputTokens
			}

			calls = append(calls, event.ToolCall{
				ID:             callID,
				Agent:          g.Name(),
				Model:          l.Model,
				Tool:           toolName,
				Kind:           kind,
				UnderlyingTool: underlying,
				Input:          string(tc.Args),
				CWD:            cwd,
				Timestamp:      ts,
				InputTokens:    inTok,
				OutputTokens:   outTok,
			})
		}
		return calls
	}

	// Assistant chat message without tool calls
	if l.Type == "PLANNER_RESPONSE" && len(l.ToolCalls) == 0 && strings.TrimSpace(l.Content) != "" {
		callID := fmt.Sprintf("gemini-msg-%d", l.StepIndex)
		exit0 := 0
		return []event.ToolCall{
			{
				ID:           callID,
				Agent:        g.Name(),
				Model:        l.Model,
				Tool:         "agent_chat",
				Kind:         "message",
				Input:        strings.TrimSpace(l.Content),
				Status:       "success",
				ExitCode:     &exit0,
				Timestamp:    ts,
				InputTokens:  l.InputTokens,
				OutputTokens: l.OutputTokens,
				Completed:    true,
			},
		}
	}

	// User prompt event (tracks session creation and user interaction turns)
	if l.Type == "USER_INPUT" && strings.TrimSpace(l.Content) != "" {
		callID := fmt.Sprintf("gemini-user-%d", l.StepIndex)
		cleanContent := l.Content
		if start := strings.Index(cleanContent, "<USER_REQUEST>"); start != -1 {
			cleanContent = cleanContent[start+len("<USER_REQUEST>"):]
			if end := strings.Index(cleanContent, "</USER_REQUEST>"); end != -1 {
				cleanContent = cleanContent[:end]
			}
		}
		cleanContent = strings.TrimSpace(cleanContent)
		if cleanContent == "" {
			cleanContent = strings.TrimSpace(l.Content)
		}
		exit0 := 0
		return []event.ToolCall{
			{
				ID:        callID,
				Agent:     g.Name(),
				Tool:      "user_prompt",
				Kind:      "message",
				Input:     cleanContent,
				Status:    "success",
				ExitCode:  &exit0,
				Timestamp: ts,
				Completed: true,
			},
		}
	}

	return nil
}

func extractGeminiSkill(toolName string, args json.RawMessage) (string, string) {
	str := string(args)
	clean := strings.ReplaceAll(str, "\\", "/")
	idx := strings.Index(clean, "/skills/")
	if idx != -1 {
		sub := clean[idx+len("/skills/"):]
		end := strings.Index(sub, "/SKILL.md")
		if end != -1 {
			raw := strings.Trim(sub[:end], "\"' ")
			parts := strings.Split(raw, "/")
			if len(parts) > 0 && parts[len(parts)-1] != "" {
				return parts[len(parts)-1], "skill"
			}
		}
	}
	if strings.HasPrefix(toolName, "skill_") {
		return toolName, "skill"
	}
	return toolName, "tool"
}
