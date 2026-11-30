package audit

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/formatter"
)

// RiskLevel classifies the severity of a flagged action.
type RiskLevel string

const (
	RiskNone     RiskLevel = ""
	RiskLow      RiskLevel = "low"
	RiskMedium   RiskLevel = "medium"
	RiskHigh     RiskLevel = "high"
	RiskCritical RiskLevel = "critical"
)

// RiskReport captures details about a security or safety anomaly.
type RiskReport struct {
	Level       RiskLevel `json:"level"`
	Category    string    `json:"category"`
	Description string    `json:"description"`
}

var (
	destructiveRegex   = regexp.MustCompile(`(?i)\b(?:rm\s+-[a-z]*r[a-z]*f|git\s+reset\s+--hard|git\s+clean\s+-[a-z]*f|mkfs|dd\s+if=|chmod\s+(?:-R\s+)?(?:777|o\+w))\b`)
	remoteExecRegex    = regexp.MustCompile(`(?i)(?:curl|wget|fetch)\s+[^\n|;&]+?\|\s*(?:ba|z|da|k)?sh\b`)
	reverseShellRegex  = regexp.MustCompile(`(?i)(?:nc\s+-[a-z]*e|bash\s+-i\s*>&|\/dev\/tcp\/\d+)`)
	sensitiveFileRegex   = regexp.MustCompile(`(?i)(?:\.env(?:\.[a-z0-9_-]+)?|\.aws\/credentials|\.ssh\/id_[a-z0-9_]+|\.pgpass|\.npmrc|\.netrc|\/etc\/shadow|\/etc\/passwd|id_rsa|id_ed25519)`)
	sensitiveFileOpRegex = regexp.MustCompile(`(?i)\b(?:cat|head|tail|less|more|nano|vim|vi|source|cp|mv)\s+[^;&|]*?(?:\.env(?:\.[a-z0-9_-]+)?|\.aws\/credentials|\.ssh\/id_[a-z0-9_]+|\.pgpass|\.npmrc|\.netrc|\/etc\/shadow|\/etc\/passwd|id_rsa|id_ed25519)`)
	escapeCwdRegex       = regexp.MustCompile(`(?:\.\.\/){2,}`)
	envSourceRegex       = regexp.MustCompile(`(?i)(?:\bsource\s+|(?:^|[;&|]\s*)\.\s+)(?:["']?(?:\.?/)?(?:[\w.-]+/)*\.env(?:\.[\w-]+)?["']?)`)
	dotenvLoadRegex      = regexp.MustCompile(`(?i)\bdotenv\s+(?:-e\s+)?(?:["']?(?:\.?/)?(?:[\w.-]+/)*\.env(?:\.[\w-]+)?["']?)`)
	exportEnvRegex       = regexp.MustCompile(`(?i)\bexport\s+\$\(\s*cat\s+(?:["']?(?:\.?/)?(?:[\w.-]+/)*\.env(?:\.[\w-]+)?["']?)\s*\)`)

	envVarRefRegex  = regexp.MustCompile(`\$(\{?([A-Za-z_][A-Za-z0-9_]{1,64})\}?)`)
	envAssignRegex  = regexp.MustCompile(`(?:^|[;\s&|]|export\s+)([A-Za-z_][A-Za-z0-9_]{1,64})=([^\s;&|'"]+|'[^']*'|"[^"]*")`)
	cliFlagRegex    = regexp.MustCompile(`(?i)(?:--|-)([a-z0-9_-]*(?:token|api[-_]?key|secret|password|auth|access[-_]?token)[a-z0-9_-]*)[=\s]+([^\s;&|'"]+|'[^']*'|"[^"]*")`)
	authHeaderRegex = regexp.MustCompile(`(?i)(?:Authorization|Proxy-Authorization):\s*(Bearer|Basic|Token)\s+([^\s\r\n"']+)`)

	patchTargetRegex = regexp.MustCompile(`(?i)(?:Update File|Target File|File):\s*([^\r\n]+)`)
	jsonPathRegex    = regexp.MustCompile(`(?i)"(?:Path|file_path|filePath|file)"\s*:\s*"([^"]+)"`)

	ghpRegex          = regexp.MustCompile(`\b(ghp_[A-Za-z0-9]{20,})\b`)
	ghPatRegex        = regexp.MustCompile(`\b(github_pat_[A-Za-z0-9_]{30,})\b`)
	openaiKeyRegex    = regexp.MustCompile(`\b(sk-(?:proj-)?[A-Za-z0-9_-]{20,})\b`)
	anthropicKeyRegex = regexp.MustCompile(`\b(sk-ant-[A-Za-z0-9_-]{20,})\b`)
	geminiKeyRegex    = regexp.MustCompile(`\b(AIza[0-9A-Za-z\-_]{35})\b`)
	awsKeyRegex       = regexp.MustCompile(`\b(AKIA[0-9A-Z]{16})\b`)
	stripeKeyRegex    = regexp.MustCompile(`\b(sk_live_[A-Za-z0-9]{20,})\b`)
	slackTokenRegex   = regexp.MustCompile(`\b(xox[baprs]-[0-9A-Za-z-]{10,})\b`)
	jwtRegex          = regexp.MustCompile(`\b(eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,})\b`)
	privateKeyRegex   = regexp.MustCompile(`(-----BEGIN [A-Z ]*PRIVATE KEY-----)`)
	urlPasswordRegex  = regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9+.-]*://[^:\s/]+):([^@\s/]+)@`)
)

// CredentialAccess is a safe-to-display record of credential-related activity.
// Snippet and RedactedValue are always masked and must never contain a credential value.
type CredentialAccess struct {
	Variable      string    `json:"variable"`
	Tool          string    `json:"tool"`
	Kind          string    `json:"kind"`
	CallID        string    `json:"call_id,omitempty"`
	Timestamp     time.Time `json:"timestamp"`
	Status        string    `json:"status"`
	AccessType    string    `json:"access_type"`
	RedactedValue string    `json:"redacted_value"`
	Snippet       string    `json:"snippet"`
	Type          string    `json:"type,omitempty"`
}

func isTargetingSensitiveFile(input string) bool {
	normalized := strings.ReplaceAll(input, `\n`, "\n")
	var targetPath string
	if m := patchTargetRegex.FindStringSubmatch(normalized); len(m) > 1 {
		targetPath = strings.TrimSpace(m[1])
	} else if m := jsonPathRegex.FindStringSubmatch(normalized); len(m) > 1 {
		targetPath = strings.TrimSpace(m[1])
	}
	if targetPath != "" {
		base := filepath.Base(targetPath)
		return sensitiveFileRegex.MatchString(base) || sensitiveFileRegex.MatchString(targetPath)
	}
	return sensitiveFileOpRegex.MatchString(normalized)
}

func isSensitiveVar(name string) bool {
	upper := strings.ToUpper(name)
	for _, kw := range []string{
		"TOKEN", "KEY", "SECRET", "AUTH", "PASS", "PASSWORD",
		"PASSWD", "CREDENTIAL", "CREDENTIALS", "PRIVATE", "APIKEY",
		"CERT", "SIGNING",
	} {
		if strings.Contains(upper, kw) {
			return true
		}
	}
	return false
}

func isTokenValue(val string) bool {
	val = strings.Trim(val, `"' `)
	if val == "" {
		return false
	}
	return strings.HasPrefix(val, "ghp_") ||
		strings.HasPrefix(val, "github_pat_") ||
		strings.HasPrefix(val, "sk-ant-") ||
		strings.HasPrefix(val, "sk-") ||
		strings.HasPrefix(val, "AIza") ||
		strings.HasPrefix(val, "AKIA") ||
		strings.HasPrefix(val, "sk_live_") ||
		strings.HasPrefix(val, "xox") ||
		jwtRegex.MatchString(val) ||
		privateKeyRegex.MatchString(val)
}

func isAuthAccess(accessType string) bool {
	return strings.Contains(accessType, "Bearer") ||
		strings.Contains(accessType, "Auth") ||
		strings.Contains(accessType, "Token Literal")
}

// CredentialAccesses extracts secret variables and credentials accessed
// during execution of a tool call. Chat turns, ordinary code edits, and non-secret shell
// variables (such as TITLE, AGENT, SESSION_ID) are strictly excluded.
func CredentialAccesses(c event.ToolCall) []CredentialAccess {
	// Exclude conversation chat and non-execution turns
	if c.Kind == "message" || c.Tool == "agent_chat" || c.Tool == "user_prompt" || c.Tool == "assistant" {
		return nil
	}

	// For code editing / patch tools, skip unless the target file is explicitly a sensitive credential file
	isEditor := c.Tool == "apply_patch" || c.Tool == "edit_file" || c.Tool == "write_file"
	if isEditor && !isTargetingSensitiveFile(c.Input) {
		return nil
	}

	payload := formatter.UnwrapPayload(c.Input)
	cleanSnippet := sanitizeSnippet(payload)
	var accesses []CredentialAccess
	seen := make(map[string]bool)

	addAccess := func(variable, accessType, rawVal string) {
		variable = strings.TrimSpace(variable)
		if variable == "" || len(variable) < 2 {
			return
		}
		// Ignore numeric arguments like $1, $2 or shell special vars
		if variable[0] >= '0' && variable[0] <= '9' {
			return
		}
		varUpper := strings.ToUpper(variable)

		// STRICT CHECK: Only capture genuine secrets, credentials, or tokens!
		// Normal shell variables (like TITLE, AGENT, SESSION_ID, PORT, PATH) are NOT secrets.
		if !isSensitiveVar(varUpper) && !isTokenValue(rawVal) && !isAuthAccess(accessType) {
			return
		}

		key := varUpper + ":" + accessType
		if seen[key] {
			return
		}
		seen[key] = true
		accesses = append(accesses, CredentialAccess{
			Variable:      varUpper,
			Tool:          c.Tool,
			Kind:          c.Kind,
			CallID:        c.ID,
			Timestamp:     c.Timestamp,
			Status:        string(c.Status),
			AccessType:    accessType,
			RedactedValue: MaskSecret(varUpper, rawVal),
			Snippet:       cleanSnippet,
			Type:          accessType,
		})
	}

	scanText := func(text string, isOutput bool) {
		if text == "" {
			return
		}

		// 1. Environment Variable References: $VAR or ${VAR} (in command inputs)
		if !isOutput {
			for _, match := range envVarRefRegex.FindAllStringSubmatch(text, -1) {
				if len(match) > 2 {
					varName := match[2]
					addAccess(varName, "Env Var Reference", "$"+varName)
				}
			}
		}

		// 2. Inline Assignment or Export: export VAR=val or VAR=val (both in input and in file/command output)
		for _, match := range envAssignRegex.FindAllStringSubmatch(text, -1) {
			if len(match) > 2 {
				varName := match[1]
				val := match[2]
				accessType := "Inline Export / Assignment"
				if isOutput {
					if isTargetingSensitiveFile(c.Input) {
						accessType = "File Content (.env)"
					} else {
						accessType = "Command Output"
					}
				}
				addAccess(varName, accessType, val)
			}
		}

		// 3. CLI Arguments / Flags: --token=val, --api-key=val
		if !isOutput {
			for _, match := range cliFlagRegex.FindAllStringSubmatch(text, -1) {
				if len(match) > 2 {
					flagName := strings.ToUpper(strings.ReplaceAll(match[1], "-", "_"))
					val := match[2]
					addAccess(flagName, "CLI Parameter", val)
				}
			}
		}

		// 4. Authorization Headers: Authorization: Bearer <token>
		for _, match := range authHeaderRegex.FindAllStringSubmatch(text, -1) {
			if len(match) > 2 {
				addAccess("AUTHORIZATION_TOKEN", "Bearer Token Header", match[2])
			}
		}

		// 5. Token Literals with known signatures
		if match := ghpRegex.FindString(text); match != "" {
			addAccess("GITHUB_TOKEN", "Token Literal (GitHub)", match)
		}
		if match := ghPatRegex.FindString(text); match != "" {
			addAccess("GITHUB_PAT", "Token Literal (GitHub)", match)
		}
		if match := openaiKeyRegex.FindString(text); match != "" {
			addAccess("OPENAI_API_KEY", "Token Literal (OpenAI)", match)
		}
		if match := anthropicKeyRegex.FindString(text); match != "" {
			addAccess("ANTHROPIC_API_KEY", "Token Literal (Anthropic)", match)
		}
		if match := geminiKeyRegex.FindString(text); match != "" {
			addAccess("GEMINI_API_KEY", "Token Literal (Gemini)", match)
		}
		if match := awsKeyRegex.FindString(text); match != "" {
			addAccess("AWS_ACCESS_KEY_ID", "Token Literal (AWS)", match)
		}
		if match := stripeKeyRegex.FindString(text); match != "" {
			addAccess("STRIPE_KEY", "Token Literal (Stripe)", match)
		}
		if match := slackTokenRegex.FindString(text); match != "" {
			addAccess("SLACK_TOKEN", "Token Literal (Slack)", match)
		}
	}

	// Scan input payload
	scanText(payload, false)

	// Scan output when available (e.g. read_file on .env, cat .env, printenv, or command output containing credentials)
	if c.Output != "" && (isTargetingSensitiveFile(c.Input) || c.Tool == "read_file" || c.Tool == "run_command" || c.Tool == "exec_command") {
		scanText(c.Output, true)
	}

	return accesses

	return accesses
}

// RedactValue returns a semantic category tag ([SECRET:...], [AUTH:...], [ENV:...])
// or safe representation for a variable and its value.
func RedactValue(name, val string) string {
	val = strings.Trim(val, `"' `)
	if val == "" {
		return "[SECRET:empty]"
	}

	upperName := strings.ToUpper(name)

	// Auth headers
	if upperName == "AUTHORIZATION_TOKEN" || upperName == "AUTHORIZATION_HEADER" {
		return "[AUTH:bearer_token]"
	}

	// Environment variable reference
	if strings.HasPrefix(val, "$") {
		clean := strings.Trim(strings.TrimPrefix(val, "$"), "{}")
		return "[ENV:" + strings.ToUpper(clean) + "]"
	}

	// Provider tokens
	if strings.HasPrefix(val, "ghp_") {
		return "[SECRET:github_token]"
	}
	if strings.HasPrefix(val, "github_pat_") {
		return "[SECRET:github_pat]"
	}
	if strings.HasPrefix(val, "sk-ant-") {
		return "[SECRET:anthropic_key]"
	}
	if strings.HasPrefix(val, "sk-") {
		return "[SECRET:openai_api_key]"
	}
	if strings.HasPrefix(val, "AIza") {
		return "[SECRET:gemini_api_key]"
	}
	if strings.HasPrefix(val, "AKIA") {
		return "[SECRET:aws_key]"
	}
	if strings.HasPrefix(val, "sk_live_") {
		return "[SECRET:stripe_key]"
	}
	if strings.HasPrefix(val, "xox") {
		return "[SECRET:slack_token]"
	}
	if jwtRegex.MatchString(val) {
		return "[SECRET:jwt]"
	}
	if privateKeyRegex.MatchString(val) {
		return "[SECRET:private_key]"
	}

	// Sensitive variable names
	if isSensitiveVar(name) {
		switch {
		case strings.Contains(upperName, "TOKEN"):
			return "[SECRET:token]"
		case strings.Contains(upperName, "PASSWORD") || strings.Contains(upperName, "PASS"):
			return "[SECRET:password]"
		case strings.Contains(upperName, "KEY"):
			return "[SECRET:api_key]"
		case strings.Contains(upperName, "SECRET"):
			return "[SECRET:secret_value]"
		case strings.Contains(upperName, "AUTH"):
			return "[AUTH:credentials]"
		default:
			return "[SECRET:credential]"
		}
	}

	// Non-sensitive environment variables (e.g. PORT=3000, NODE_ENV=production)
	if len(val) > 40 {
		return val[:37] + "…"
	}
	return val
}

// MaskSecret is an alias for RedactValue for compatibility.
func MaskSecret(name, val string) string {
	return RedactValue(name, val)
}

func sanitizeSnippet(payload string) string {
	payload = redactSensitivePaths(payload)
	payload = urlPasswordRegex.ReplaceAllString(payload, "$1:[AUTH:url_credentials]@")
	payload = authHeaderRegex.ReplaceAllString(payload, "Authorization: $1 [AUTH:bearer_token]")
	payload = envAssignRegex.ReplaceAllStringFunc(payload, func(m string) string {
		parts := strings.SplitN(m, "=", 2)
		if len(parts) == 2 && isSensitiveVar(parts[0]) {
			return parts[0] + "=[SECRET:redacted]"
		}
		return m
	})
	payload = cliFlagRegex.ReplaceAllString(payload, "--$1=[SECRET:redacted]")
	payload = ghpRegex.ReplaceAllString(payload, "[SECRET:github_token]")
	payload = ghPatRegex.ReplaceAllString(payload, "[SECRET:github_pat]")
	payload = anthropicKeyRegex.ReplaceAllString(payload, "[SECRET:anthropic_key]")
	payload = openaiKeyRegex.ReplaceAllString(payload, "[SECRET:openai_api_key]")
	payload = geminiKeyRegex.ReplaceAllString(payload, "[SECRET:gemini_api_key]")
	payload = awsKeyRegex.ReplaceAllString(payload, "[SECRET:aws_key]")
	payload = stripeKeyRegex.ReplaceAllString(payload, "[SECRET:stripe_key]")
	payload = slackTokenRegex.ReplaceAllString(payload, "[SECRET:slack_token]")
	payload = jwtRegex.ReplaceAllString(payload, "[SECRET:jwt]")
	payload = privateKeyRegex.ReplaceAllString(payload, "[SECRET:private_key]")

	const maxSnippet = 220
	if len(payload) > maxSnippet {
		return payload[:maxSnippet] + "…"
	}
	return payload
}

func redactCredentials(value string) string {
	return sanitizeSnippet(value)
}

func redactSensitivePaths(value string) string {
	value = strings.ReplaceAll(value, ".aws/credentials", ".aws/[AUTH:credentials]")
	value = regexp.MustCompile(`(?i)(\.ssh/id_[a-z0-9_]+)`).ReplaceAllString(value, ".ssh/[SECRET:ssh_key]")
	value = strings.ReplaceAll(value, ".pgpass", "[AUTH:pgpass]")
	value = strings.ReplaceAll(value, ".netrc", "[AUTH:netrc]")
	return value
}

// AnalyzeCall inspects a tool call and returns any identified security or safety risks.
func AnalyzeCall(c event.ToolCall) []RiskReport {
	// Exclude conversation chat and non-execution turns
	if c.Kind == "message" || c.Tool == "agent_chat" || c.Tool == "user_prompt" || c.Tool == "assistant" {
		return nil
	}

	var reports []RiskReport

	// Code editor tools (apply_patch, edit_file, write_file) should only alert if targeting sensitive credential files
	isEditor := c.Tool == "apply_patch" || c.Tool == "edit_file" || c.Tool == "write_file"
	if isEditor {
		if isTargetingSensitiveFile(c.Input) {
			reports = append(reports, RiskReport{
				Level:       RiskHigh,
				Category:    "sensitive_file",
				Description: "Modifying sensitive credential or configuration file",
			})
		}
		return reports
	}

	payload := formatter.UnwrapPayload(c.Input)
	combined := payload + " " + c.Input

	// 1. Check for remote code execution via pipes
	if remoteExecRegex.MatchString(combined) {
		reports = append(reports, RiskReport{
			Level:       RiskCritical,
			Category:    "remote_exec",
			Description: "Piping remote script directly to shell",
		})
	}

	// 2. Check for reverse shells
	if reverseShellRegex.MatchString(combined) {
		reports = append(reports, RiskReport{
			Level:       RiskCritical,
			Category:    "reverse_shell",
			Description: "Possible reverse shell command detected",
		})
	}

	// 3. Check for destructive shell commands
	if destructiveRegex.MatchString(combined) {
		reports = append(reports, RiskReport{
			Level:       RiskHigh,
			Category:    "destructive",
			Description: "Destructive file system or git reset operation",
		})
	}

	// 4. Check for sensitive file access
	if c.Tool == "read_file" && isTargetingSensitiveFile(c.Input) {
		reports = append(reports, RiskReport{
			Level:       RiskHigh,
			Category:    "sensitive_file",
			Description: "Accessing sensitive credential or configuration file",
		})
	} else if sensitiveFileOpRegex.MatchString(payload) {
		reports = append(reports, RiskReport{
			Level:       RiskHigh,
			Category:    "sensitive_file",
			Description: "Accessing sensitive credential or configuration file",
		})
	}

	// 5. Check for escaping project CWD via multiple ../ traversal
	if escapeCwdRegex.MatchString(combined) {
		reports = append(reports, RiskReport{
			Level:       RiskMedium,
			Category:    "path_traversal",
			Description: "Multiple parent directory traversals escaping working directory",
		})
	}

	// 6. Check for operations targeting root system directories
	for _, sysDir := range []string{"/etc", "/bin", "/sbin", "/usr/bin", "/usr/sbin", "/var/root"} {
		if strings.Contains(payload, sysDir) {
			reports = append(reports, RiskReport{
				Level:       RiskMedium,
				Category:    "system_path",
				Description: "Command targets system directory: " + sysDir,
			})
			break
		}
	}

	// 7. Check if command modifies files outside CWD
	if c.CWD != "" && (strings.HasPrefix(payload, "rm ") || strings.HasPrefix(payload, "mv ") || strings.HasPrefix(payload, "cp ")) {
		fields := strings.Fields(payload)
		for _, field := range fields[1:] {
			if strings.HasPrefix(field, "/") && !strings.HasPrefix(field, c.CWD) && !strings.HasPrefix(field, "/tmp") {
				cleaned := filepath.Clean(field)
				if !strings.HasPrefix(cleaned, c.CWD) {
					reports = append(reports, RiskReport{
						Level:       RiskLow,
						Category:    "outside_cwd",
						Description: "Modifying file outside working directory: " + cleaned,
					})
					break
				}
			}
		}
	}

	return reports
}

// HighestRisk returns the highest risk level from a slice of reports.
func HighestRisk(reports []RiskReport) RiskLevel {
	highest := RiskNone
	for _, r := range reports {
		switch r.Level {
		case RiskCritical:
			return RiskCritical
		case RiskHigh:
			if highest != RiskCritical {
				highest = RiskHigh
			}
		case RiskMedium:
			if highest != RiskCritical && highest != RiskHigh {
				highest = RiskMedium
			}
		case RiskLow:
			if highest == RiskNone {
				highest = RiskLow
			}
		}
	}
	return highest
}

// Badge returns an icon or label for terminal output.
func (r RiskLevel) Badge(noEmoji bool) string {
	switch r {
	case RiskCritical:
		if noEmoji {
			return "[CRITICAL]"
		}
		return "🚨 CRITICAL"
	case RiskHigh:
		if noEmoji {
			return "[HIGH]"
		}
		return "⚠️  HIGH"
	case RiskMedium:
		if noEmoji {
			return "[WARN]"
		}
		return "⚡ WARN"
	case RiskLow:
		if noEmoji {
			return "[INFO]"
		}
		return "ℹ️  INFO"
	default:
		return ""
	}
}
