// Package event defines the agent-agnostic record Chakshu stores.
package event

import "time"

// ToolCall is one tool invocation (or skill use) made by an agent.
type ToolCall struct {
	ID             string // unique per call (the agent's own tool-use id)
	Agent          string // e.g. "claude-code"
	Model          string // e.g. "gemini-3.8-flash-medium", "claude-3-5-sonnet"
	SessionID      string
	Tool           string // tool name, or skill name when Kind == "skill"
	Kind           string // "tool" | "skill"
	UnderlyingTool string // underlying tool name when Kind == "skill"
	Input          string // raw JSON input of the call
	CWD            string
	Source         string // transcript file the call was read from
	Timestamp      time.Time
	Status         string // "success", "failed", or empty while running
	ExitCode       *int
	Duration       time.Duration
	Output         string
	InputTokens    int
	OutputTokens   int
	Completed      bool // marks a transcript result record rather than a new call
}
