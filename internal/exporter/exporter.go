package exporter

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"chakshu/internal/audit"
	"chakshu/internal/event"
)

// ExportRecord represents an enriched tool call formatted for export.
type ExportRecord struct {
	ID             string   `json:"id"`
	Agent          string   `json:"agent"`
	SessionID      string   `json:"session_id"`
	Tool           string   `json:"tool"`
	Kind           string   `json:"kind"`
	UnderlyingTool string   `json:"underlying_tool,omitempty"`
	Status         string   `json:"status"`
	ExitCode       *int     `json:"exit_code,omitempty"`
	DurationMS     int64    `json:"duration_ms"`
	Timestamp      string   `json:"timestamp"`
	CWD            string   `json:"cwd"`
	Input          string   `json:"input"`
	Output         string   `json:"output,omitempty"`
	Risks          []string `json:"risks,omitempty"`
}

// ToRecord converts an event.ToolCall into an ExportRecord.
func ToRecord(c event.ToolCall) ExportRecord {
	ts := ""
	if !c.Timestamp.IsZero() {
		ts = c.Timestamp.UTC().Format(time.RFC3339Nano)
	}
	reports := audit.AnalyzeCall(c)
	var risks []string
	for _, r := range reports {
		risks = append(risks, fmt.Sprintf("%s:%s", r.Level, r.Category))
	}
	return ExportRecord{
		ID:             c.ID,
		Agent:          c.Agent,
		SessionID:      c.SessionID,
		Tool:           c.Tool,
		Kind:           c.Kind,
		UnderlyingTool: c.UnderlyingTool,
		Status:         c.Status,
		ExitCode:       c.ExitCode,
		DurationMS:     c.Duration.Milliseconds(),
		Timestamp:      ts,
		CWD:            c.CWD,
		Input:          c.Input,
		Output:         c.Output,
		Risks:          risks,
	}
}

// ExportJSON writes tool calls as formatted JSON or JSONL.
func ExportJSON(w io.Writer, calls []event.ToolCall, indent bool) error {
	records := make([]ExportRecord, len(calls))
	for i, c := range calls {
		records[i] = ToRecord(c)
	}
	enc := json.NewEncoder(w)
	if indent {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(records)
}

// ExportCSV writes tool calls in standard CSV format.
func ExportCSV(w io.Writer, calls []event.ToolCall) error {
	writer := csv.NewWriter(w)
	defer writer.Flush()

	header := []string{
		"id", "agent", "session_id", "tool", "kind", "underlying_tool",
		"status", "exit_code", "duration_ms", "timestamp", "cwd", "input", "risks",
	}
	if err := writer.Write(header); err != nil {
		return err
	}

	for _, c := range calls {
		rec := ToRecord(c)
		exitStr := ""
		if rec.ExitCode != nil {
			exitStr = strconv.Itoa(*rec.ExitCode)
		}
		risksStr := ""
		if len(rec.Risks) > 0 {
			risksStr = fmt.Sprintf("%v", rec.Risks)
		}
		row := []string{
			rec.ID,
			rec.Agent,
			rec.SessionID,
			rec.Tool,
			rec.Kind,
			rec.UnderlyingTool,
			rec.Status,
			exitStr,
			strconv.FormatInt(rec.DurationMS, 10),
			rec.Timestamp,
			rec.CWD,
			rec.Input,
			risksStr,
		}
		if err := writer.Write(row); err != nil {
			return err
		}
	}

	return writer.Error()
}
