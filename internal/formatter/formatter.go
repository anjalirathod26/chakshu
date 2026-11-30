package formatter

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"chakshu/internal/event"
)

// Secret redaction regexes.
var (
	secretAssignment = regexp.MustCompile(`(?i)(["']?(?:api[_-]?key|access[_-]?token|refresh[_-]?token|token|password|secret|authorization)["']?\s*[:=]\s*["']?)[^"' ,;}\s]+`)
	secretFlag       = regexp.MustCompile(`(?i)(--?(?:api[-_]?key|token|password|secret|authorization)(?:=|\s+))[^\s,;]+`)
	bearerToken      = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`)
	jsToolWrapper    = regexp.MustCompile(`(?s)(?:const\s+\w+\s*=\s*)?(?:await\s+)?tools\.([A-Za-z0-9_]+)\s*\(\s*\{`)
	cmdKeyRegex      = regexp.MustCompile(`(?s)(?:cmd|command)\s*:\s*`)
)

// CallStatus represents the resolved state of a tool call.
type CallStatus string

const (
	StatusPending CallStatus = "pending"
	StatusOk      CallStatus = "ok"
	StatusFail    CallStatus = "fail"
	StatusStale   CallStatus = "stale"
)

// FormatOptions configures row and table formatting.
type FormatOptions struct {
	TermWidth    int
	NoEmoji      bool
	FullWidth    bool
	Now          time.Time
	HomeDir      string
	MaxNameWidth int
}

// DefaultOptions returns standard options detected from environment.
func DefaultOptions() FormatOptions {
	return FormatOptions{
		TermWidth:    detectTerminalWidth(),
		NoEmoji:      detectNoEmoji(),
		FullWidth:    false,
		Now:          time.Now(),
		HomeDir:      detectHomeDir(),
		MaxNameWidth: 30,
	}
}

func detectHomeDir() string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return os.Getenv("HOME")
}

func detectNoEmoji() bool {
	if os.Getenv("NO_COLOR") != "" {
		return true
	}
	// Check if stdout is a terminal
	fileInfo, err := os.Stdout.Stat()
	if err != nil {
		return true
	}
	return (fileInfo.Mode() & os.ModeCharDevice) == 0
}

func detectTerminalWidth() int {
	if s := os.Getenv("COLUMNS"); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n > 0 {
			return n
		}
	}
	var ws struct {
		Row    uint16
		Col    uint16
		Xpixel uint16
		Ypixel uint16
	}
	_, _, err := syscall.Syscall(
		syscall.SYS_IOCTL,
		os.Stdout.Fd(),
		uintptr(syscall.TIOCGWINSZ),
		uintptr(unsafe.Pointer(&ws)),
	)
	if err == 0 && ws.Col > 0 {
		return int(ws.Col)
	}
	return 120
}

// UnwrapPayload extracts inner command strings from JS wrappers or JSON payloads.
// If unwrapping fails or input is malformed, it falls back safely to the raw payload.
func UnwrapPayload(input string) (result string) {
	defer func() {
		if r := recover(); r != nil {
			result = input
		}
	}()

	if input == "" {
		return ""
	}

	trimmed := strings.TrimSpace(input)

	// Step 1: Decode outer JSON string if wrapped
	if strings.HasPrefix(trimmed, `"`) && strings.HasSuffix(trimmed, `"`) {
		var decoded string
		if err := json.Unmarshal([]byte(trimmed), &decoded); err == nil {
			input = decoded
			trimmed = strings.TrimSpace(input)
		}
	}

	// Step 2: Check for JSON object with cmd or command
	if strings.HasPrefix(trimmed, `{`) && strings.HasSuffix(trimmed, `}`) {
		var obj map[string]interface{}
		if err := json.Unmarshal([]byte(trimmed), &obj); err == nil {
			if cmdVal, ok := obj["cmd"].(string); ok && cmdVal != "" {
				return cmdVal
			}
			if cmdVal, ok := obj["command"].(string); ok && cmdVal != "" {
				return cmdVal
			}
		}
	}

	// Step 3: Check for JS tool wrapper like tools.exec_command({cmd:"..."})
	if loc := cmdKeyRegex.FindStringIndex(input); loc != nil {
		afterKey := input[loc[1]:]
		if val, ok := parseJSQuotedString(afterKey); ok && val != "" {
			return val
		}
	}

	return input
}

// parseJSQuotedString extracts a single-quoted, double-quoted, or backtick string literal.
func parseJSQuotedString(s string) (string, bool) {
	s = strings.TrimLeft(s, " \t\r\n")
	if len(s) == 0 {
		return "", false
	}
	quote := s[0]
	if quote != '"' && quote != '\'' && quote != '`' {
		return "", false
	}
	var sb strings.Builder
	escaped := false
	for i := 1; i < len(s); i++ {
		b := s[i]
		if escaped {
			switch b {
			case 'n':
				sb.WriteByte('\n')
			case 'r':
				sb.WriteByte('\r')
			case 't':
				sb.WriteByte('\t')
			case '\\':
				sb.WriteByte('\\')
			case '"':
				sb.WriteByte('"')
			case '\'':
				sb.WriteByte('\'')
			case '`':
				sb.WriteByte('`')
			default:
				sb.WriteByte('\\')
				sb.WriteByte(b)
			}
			escaped = false
			continue
		}
		if b == '\\' {
			escaped = true
			continue
		}
		if b == quote {
			return sb.String(), true
		}
		sb.WriteByte(b)
	}
	// If unclosed quote, return what we parsed so far or fail gracefully
	return sb.String(), false
}

// ExtractUnderlyingTool extracts the tool name from a JS wrapper if present.
func ExtractUnderlyingTool(input string) string {
	m := jsToolWrapper.FindStringSubmatch(input)
	if len(m) == 2 {
		return m[1]
	}
	return ""
}

// RedactSecrets masks credentials and authorization tokens.
func RedactSecrets(s string) string {
	s = secretAssignment.ReplaceAllString(s, `${1}[REDACTED]`)
	s = secretFlag.ReplaceAllString(s, `${1}[REDACTED]`)
	s = bearerToken.ReplaceAllString(s, `${1}[REDACTED]`)
	return s
}

// CollapseHome replaces home directory occurrences with ~.
func CollapseHome(s string) string {
	return CollapseHomeWith(s, detectHomeDir())
}

// CollapseHomeWith replaces occurrences of homeDir in s with ~.
func CollapseHomeWith(s, homeDir string) string {
	if homeDir == "" || homeDir == "/" {
		return s
	}
	homeDir = filepath.Clean(homeDir)

	// Replace exact matches or prefixes with slash/separator
	homeWithSlash := homeDir + "/"
	s = strings.ReplaceAll(s, homeWithSlash, "~/")

	if filepath.Separator != '/' {
		homeWithSep := homeDir + string(filepath.Separator)
		s = strings.ReplaceAll(s, homeWithSep, "~"+string(filepath.Separator))
	}

	// Also replace if path appears at word boundaries or ends cleanly
	if s == homeDir {
		return "~"
	}
	for _, suffix := range []string{" ", "'", "\"", "`", ";", ")", "}", ",", "\n"} {
		s = strings.ReplaceAll(s, homeDir+suffix, "~"+suffix)
	}

	return s
}

// cleanHex removes hyphens and leading # from an ID.
func cleanHex(id string) string {
	id = strings.TrimPrefix(id, "#")
	return strings.ReplaceAll(id, "-", "")
}

// ShortSessionID computes the short session ID (# + last 8 hex chars).
func ShortSessionID(id string) string {
	hex := cleanHex(id)
	if len(hex) <= 8 {
		if hex == "" {
			return ""
		}
		return "#" + hex
	}
	return "#" + hex[len(hex)-8:]
}

// ShortSessionIDs derives short IDs for a slice of IDs, extending length if collisions occur.
func ShortSessionIDs(ids []string) map[string]string {
	result := make(map[string]string, len(ids))
	cleanMap := make(map[string]string, len(ids)) // fullID -> cleanHex
	uniqueClean := make([]string, 0, len(ids))

	for _, id := range ids {
		if id == "" {
			continue
		}
		if _, exists := cleanMap[id]; !exists {
			c := cleanHex(id)
			cleanMap[id] = c
			uniqueClean = append(uniqueClean, id)
		}
	}

	lengths := make(map[string]int, len(uniqueClean))
	for _, id := range uniqueClean {
		lengths[id] = 8
	}

	// Resolve collisions
	for {
		hasCollision := false
		counts := make(map[string][]string)
		for _, id := range uniqueClean {
			c := cleanMap[id]
			l := lengths[id]
			var short string
			if len(c) <= l {
				short = "#" + c
			} else {
				short = "#" + c[len(c)-l:]
			}
			counts[short] = append(counts[short], id)
		}

		for _, collidedIDs := range counts {
			if len(collidedIDs) > 1 {
				for _, id := range collidedIDs {
					c := cleanMap[id]
					if lengths[id] < len(c) {
						lengths[id]++
						hasCollision = true
					}
				}
			}
		}

		if !hasCollision {
			for _, id := range uniqueClean {
				c := cleanMap[id]
				l := lengths[id]
				if len(c) <= l {
					result[id] = "#" + c
				} else {
					result[id] = "#" + c[len(c)-l:]
				}
			}
			break
		}
	}

	return result
}

// MatchSessionID tests whether query matches a session ID (full, prefix, or suffix short ID).
func MatchSessionID(query, sessionID string) bool {
	q := strings.ToLower(cleanHex(query))
	s := strings.ToLower(cleanHex(sessionID))
	if q == "" || s == "" {
		return false
	}
	if q == s {
		return true
	}
	if strings.HasSuffix(s, q) || strings.HasPrefix(s, q) {
		return true
	}
	return false
}

// FormatDuration formats a time duration into a compact readable string like "0.2s" or "1.5s".
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return "0s"
	}
	if d >= time.Minute {
		m := int(d.Minutes())
		s := int(d.Seconds()) % 60
		if s == 0 {
			return fmt.Sprintf("%dm", m)
		}
		return fmt.Sprintf("%dm%ds", m, s)
	}
	if d >= 100*time.Millisecond {
		sec := float64(d.Round(100*time.Millisecond).Milliseconds()) / 1000.0
		return fmt.Sprintf("%.1fs", sec)
	}
	return fmt.Sprintf("%dms", d.Milliseconds())
}

// ResolveCallStatus resolves a call into pending, ok, fail, or stale.
func ResolveCallStatus(c event.ToolCall, now time.Time, staleThreshold time.Duration) (CallStatus, time.Duration) {
	if staleThreshold <= 0 {
		staleThreshold = 5 * time.Minute
	}
	status := strings.ToLower(c.Status)
	duration := c.Duration

	switch status {
	case "success", "ok":
		return StatusOk, duration
	case "failed", "fail", "error":
		return StatusFail, duration
	default:
		// Not completed yet
		if !c.Timestamp.IsZero() && now.Sub(c.Timestamp) > staleThreshold {
			return StatusStale, 0
		}
		return StatusPending, 0
	}
}

// FormatStatusText formats the status text with or without emojis.
func FormatStatusText(status CallStatus, duration time.Duration, noEmoji bool) string {
	durStr := ""
	if status == StatusOk || status == StatusFail {
		durStr = " " + FormatDuration(duration)
	}

	if noEmoji {
		switch status {
		case StatusOk:
			return "ok" + durStr
		case StatusFail:
			return "fail" + durStr
		case StatusStale:
			return "stale"
		case StatusPending:
			return "pending"
		default:
			return string(status)
		}
	}

	switch status {
	case StatusOk:
		return "✓ ok" + durStr
	case StatusFail:
		return "✗ fail" + durStr
	case StatusStale:
		return "? stale"
	case StatusPending:
		return "⏳ pending"
	default:
		return string(status)
	}
}

// PairEvents merges start and end events by call ID, computing durations and resolving statuses.
func PairEvents(calls []event.ToolCall, now time.Time, staleThreshold time.Duration) []event.ToolCall {
	starts := make(map[string]event.ToolCall)
	var order []string

	for _, c := range calls {
		if c.Completed {
			if existing, ok := starts[c.ID]; ok {
				if c.Status != "" {
					existing.Status = c.Status
				}
				if c.ExitCode != nil {
					existing.ExitCode = c.ExitCode
				}
				if c.Output != "" {
					existing.Output = c.Output
				}
				if !existing.Timestamp.IsZero() && !c.Timestamp.IsZero() && c.Timestamp.After(existing.Timestamp) {
					existing.Duration = c.Timestamp.Sub(existing.Timestamp)
				}
				existing.Completed = true
				starts[c.ID] = existing
			} else {
				// Standalone completed record
				starts[c.ID] = c
				order = append(order, c.ID)
			}
			continue
		}

		if existing, ok := starts[c.ID]; ok {
			// Merge with existing start
			if existing.Status != "" {
				c.Status = existing.Status
			}
			if existing.ExitCode != nil {
				c.ExitCode = existing.ExitCode
			}
			if existing.Output != "" {
				c.Output = existing.Output
			}
			if existing.Duration > 0 {
				c.Duration = existing.Duration
			}
			c.Completed = existing.Completed
			starts[c.ID] = c
		} else {
			starts[c.ID] = c
			order = append(order, c.ID)
		}
	}

	result := make([]event.ToolCall, 0, len(order))
	for _, id := range order {
		result = append(result, starts[id])
	}
	return result
}

// DisplayName returns the tool or skill name, showing "<skill> via <tool>" when underlying tool is known.
func DisplayName(c event.ToolCall) string {
	if c.Kind == "skill" && c.UnderlyingTool != "" {
		return fmt.Sprintf("%s via %s", c.Tool, c.UnderlyingTool)
	}
	return c.Tool
}

// TruncateString truncates a string to maxRunes, appending … if truncated.
func TruncateString(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	if maxRunes == 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

// CleanPayload processes payload: unwrap, home directory collapse, secret redaction, and whitespace cleanup.
func CleanPayload(input, homeDir string) string {
	unwrapped := UnwrapPayload(input)
	collapsed := CollapseHomeWith(unwrapped, homeDir)
	redacted := RedactSecrets(collapsed)
	return strings.Join(strings.Fields(redacted), " ")
}

// FormatRow formats a single tool call event into a line string.
func FormatRow(c event.ToolCall, opts FormatOptions) string {
	rows := FormatTable([]event.ToolCall{c}, opts)
	if len(rows) > 0 {
		return rows[0]
	}
	return ""
}

// FormatTable formats a slice of tool calls into aligned column rows.
func FormatTable(calls []event.ToolCall, opts FormatOptions) []string {
	if len(calls) == 0 {
		return nil
	}

	if opts.Now.IsZero() {
		opts.Now = time.Now()
	}
	if opts.TermWidth <= 0 {
		opts.TermWidth = 120
	}
	if opts.MaxNameWidth <= 0 {
		opts.MaxNameWidth = 30
	}
	if opts.HomeDir == "" {
		opts.HomeDir = detectHomeDir()
	}

	// Compute short session IDs with collision resolution
	sessionIDs := make([]string, len(calls))
	for i, c := range calls {
		sessionIDs[i] = c.SessionID
	}
	shortIDMap := ShortSessionIDs(sessionIDs)

	type rowData struct {
		ts       string
		agent    string
		kind     string
		name     string
		status   string
		exitCode string
		payload  string
		shortID  string
	}

	data := make([]rowData, len(calls))
	hasExitCode := false

	for i, c := range calls {
		tsStr := c.Timestamp.Local().Format("2006-01-02 15:04:05 MST")
		name := DisplayName(c)
		if len([]rune(name)) > opts.MaxNameWidth {
			name = TruncateString(name, opts.MaxNameWidth)
		}
		status, dur := ResolveCallStatus(c, opts.Now, 5*time.Minute)
		statusStr := FormatStatusText(status, dur, opts.NoEmoji)

		exitStr := ""
		if c.ExitCode != nil {
			exitStr = fmt.Sprintf("exit=%d", *c.ExitCode)
			hasExitCode = true
		}

		payload := CleanPayload(c.Input, opts.HomeDir)
		shortID := shortIDMap[c.SessionID]
		if shortID == "" && c.SessionID != "" {
			shortID = ShortSessionID(c.SessionID)
		}

		data[i] = rowData{
			ts:       tsStr,
			agent:    c.Agent,
			kind:     c.Kind,
			name:     name,
			status:   statusStr,
			exitCode: exitStr,
			payload:  payload,
			shortID:  shortID,
		}
	}

	// If only 1 call is formatted (like in unit tests or single record inspection),
	// match exact spacing of the columns without forcing extra padding.
	if len(calls) == 1 {
		r := data[0]
		var sb strings.Builder
		sb.WriteString(r.ts)
		sb.WriteString("  ")
		sb.WriteString(r.agent)
		sb.WriteString("  ")
		sb.WriteString(r.kind)
		sb.WriteString("  ")
		sb.WriteString(r.name)
		sb.WriteString("  ")
		sb.WriteString(r.status)
		if r.exitCode != "" {
			sb.WriteString("  ")
			sb.WriteString(r.exitCode)
		}

		prefix := sb.String()
		suffix := ""
		if r.shortID != "" {
			suffix = "  " + r.shortID
		}

		payload := r.payload
		if !opts.FullWidth {
			fixedWidth := utf8.RuneCountInString(prefix) + 2 + utf8.RuneCountInString(suffix)
			rem := opts.TermWidth - fixedWidth
			if rem > 0 && utf8.RuneCountInString(payload) > rem {
				payload = TruncateString(payload, rem)
			}
		}

		sb.WriteString("  ")
		sb.WriteString(payload)
		if suffix != "" {
			sb.WriteString(suffix)
		}
		return []string{sb.String()}
	}

	// Multiple rows: calculate aligned column widths
	maxTS := 0
	maxAgent := 0
	maxKind := 0
	maxName := 0
	maxStatus := 0
	maxExit := 0
	maxShortID := 0

	for _, r := range data {
		if l := utf8.RuneCountInString(r.ts); l > maxTS {
			maxTS = l
		}
		if l := utf8.RuneCountInString(r.agent); l > maxAgent {
			maxAgent = l
		}
		if l := utf8.RuneCountInString(r.kind); l > maxKind {
			maxKind = l
		}
		if l := utf8.RuneCountInString(r.name); l > maxName {
			maxName = l
		}
		if l := utf8.RuneCountInString(r.status); l > maxStatus {
			maxStatus = l
		}
		if l := utf8.RuneCountInString(r.exitCode); l > maxExit {
			maxExit = l
		}
		if l := utf8.RuneCountInString(r.shortID); l > maxShortID {
			maxShortID = l
		}
	}

	lines := make([]string, len(data))
	for i, r := range data {
		var sb strings.Builder
		sb.WriteString(r.ts)
		sb.WriteString(strings.Repeat(" ", maxTS-utf8.RuneCountInString(r.ts)))
		sb.WriteString("  ")

		sb.WriteString(r.agent)
		sb.WriteString(strings.Repeat(" ", maxAgent-utf8.RuneCountInString(r.agent)))
		sb.WriteString("  ")

		sb.WriteString(r.kind)
		sb.WriteString(strings.Repeat(" ", maxKind-utf8.RuneCountInString(r.kind)))
		sb.WriteString("  ")

		sb.WriteString(r.name)
		sb.WriteString(strings.Repeat(" ", maxName-utf8.RuneCountInString(r.name)))
		sb.WriteString("  ")

		sb.WriteString(r.status)
		sb.WriteString(strings.Repeat(" ", maxStatus-utf8.RuneCountInString(r.status)))

		if hasExitCode {
			sb.WriteString("  ")
			sb.WriteString(r.exitCode)
			sb.WriteString(strings.Repeat(" ", maxExit-utf8.RuneCountInString(r.exitCode)))
		}

		prefix := sb.String()
		suffix := ""
		if maxShortID > 0 {
			suffix = "  " + r.shortID + strings.Repeat(" ", maxShortID-utf8.RuneCountInString(r.shortID))
		}

		payload := r.payload
		if !opts.FullWidth {
			fixedWidth := utf8.RuneCountInString(prefix) + 2 + utf8.RuneCountInString(suffix)
			rem := opts.TermWidth - fixedWidth
			if rem > 0 && utf8.RuneCountInString(payload) > rem {
				payload = TruncateString(payload, rem)
			}
		}

		sb.WriteString("  ")
		sb.WriteString(payload)
		if suffix != "" {
			sb.WriteString(suffix)
		}

		lines[i] = sb.String()
	}

	return lines
}
