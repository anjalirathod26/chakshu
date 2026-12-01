package approval

import (
	"encoding/json"
	"regexp"
	"strings"

	"chakshu/internal/audit"
)

var (
	redactURLCreds   = regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9+.-]*://[^:\s/]+):([^@\s/]+)@`)
	redactAuthHeader = regexp.MustCompile(`(?i)(Authorization|Proxy-Authorization)\s*[:=]\s*(Bearer|Basic|Token)\s+([^\s\r\n"']+)`)
	redactBearer     = regexp.MustCompile(`(?i)\b(Bearer\s+)([A-Za-z0-9._~+/=-]{8,})`)
	redactEnvAssign  = regexp.MustCompile(`(?:^|[;\s&|]|export\s+)([A-Za-z_][A-Za-z0-9_]{1,64})=([^\s;&|'"]+|'[^']*'|"[^"]*")`)
	redactCLIFlag    = regexp.MustCompile(`(?i)(--?[a-z0-9_-]*(?:token|api[-_]?key|secret|password|passwd|auth|access[-_]?token|private[-_]?key)[a-z0-9_-]*)(?:=|\s+)([^\s;&|'"]+|'[^']*'|"[^"]*")`)
	redactJSONSecret = regexp.MustCompile(`(?i)("[^"]*(?:token|api[_-]?key|secret|password|passwd|authorization|private[_-]?key|credential)[^"]*"\s*:\s*)"([^"]*)"`)

	redactGHP       = regexp.MustCompile(`\bghp_[A-Za-z0-9]{20,}\b`)
	redactGHPat     = regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{30,}\b`)
	redactAnthropic = regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`)
	redactOpenAI    = regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}\b`)
	redactGemini    = regexp.MustCompile(`\bAIza[0-9A-Za-z\-_]{35}\b`)
	redactAWS       = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	redactStripe    = regexp.MustCompile(`\bsk_live_[A-Za-z0-9]{20,}\b`)
	redactSlack     = regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`)
	redactJWT       = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)
	redactPEM       = regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`)
	redactPEMHeader = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)
	redactSSHKey    = regexp.MustCompile(`(?i)(\.ssh/id_[a-z0-9_]+)`)
)

func isSecretKeyName(name string) bool {
	upper := strings.ToUpper(name)
	for _, kw := range []string{
		"TOKEN", "API_KEY", "APIKEY", "SECRET", "PASSWORD", "PASSWD",
		"AUTHORIZATION", "CREDENTIAL", "PRIVATE_KEY", "ACCESS_KEY", "SIGNING_KEY",
	} {
		if strings.Contains(upper, kw) {
			return true
		}
	}
	return false
}

// RedactText semantically masks credentials, API tokens, passwords, and sensitive
// key material in arbitrary command lines, arguments, or raw transcript snippets.
func RedactText(input string, maxLen int) string {
	if input == "" {
		return ""
	}
	s := input
	s = redactPEM.ReplaceAllString(s, "[SECRET:private_key]")
	s = redactPEMHeader.ReplaceAllString(s, "[SECRET:private_key]")
	s = redactURLCreds.ReplaceAllString(s, "$1:[AUTH:url_credentials]@")
	s = redactAuthHeader.ReplaceAllString(s, "$1: $2 [AUTH:bearer_token]")
	s = redactBearer.ReplaceAllString(s, "$1[AUTH:bearer_token]")
	s = redactJSONSecret.ReplaceAllStringFunc(s, func(m string) string {
		parts := redactJSONSecret.FindStringSubmatch(m)
		if len(parts) != 3 {
			return m
		}
		key := strings.Trim(strings.SplitN(parts[1], ":", 2)[0], `" `)
		return parts[1] + `"` + audit.RedactValue(key, parts[2]) + `"`
	})
	s = redactEnvAssign.ReplaceAllStringFunc(s, func(m string) string {
		idx := strings.IndexByte(m, '=')
		if idx <= 0 {
			return m
		}
		lhs := m[:idx]
		rhs := m[idx+1:]
		fields := strings.Fields(lhs)
		if len(fields) == 0 {
			return m
		}
		varName := fields[len(fields)-1]
		if !isSecretKeyName(varName) {
			return m
		}
		return lhs + "=" + audit.RedactValue(varName, rhs)
	})
	s = redactCLIFlag.ReplaceAllStringFunc(s, func(m string) string {
		parts := redactCLIFlag.FindStringSubmatch(m)
		if len(parts) != 3 {
			return m
		}
		flag := strings.TrimLeft(parts[1], "-")
		return parts[1] + "=" + audit.RedactValue(flag, parts[2])
	})
	s = redactGHP.ReplaceAllString(s, "[SECRET:github_token]")
	s = redactGHPat.ReplaceAllString(s, "[SECRET:github_pat]")
	s = redactAnthropic.ReplaceAllString(s, "[SECRET:anthropic_key]")
	s = redactOpenAI.ReplaceAllString(s, "[SECRET:openai_api_key]")
	s = redactGemini.ReplaceAllString(s, "[SECRET:gemini_api_key]")
	s = redactAWS.ReplaceAllString(s, "[SECRET:aws_key]")
	s = redactStripe.ReplaceAllString(s, "[SECRET:stripe_key]")
	s = redactSlack.ReplaceAllString(s, "[SECRET:slack_token]")
	s = redactJWT.ReplaceAllString(s, "[SECRET:jwt]")
	s = strings.ReplaceAll(s, ".aws/credentials", ".aws/[AUTH:credentials]")
	s = redactSSHKey.ReplaceAllString(s, ".ssh/[SECRET:ssh_key]")

	if maxLen > 0 && len(s) > maxLen {
		return s[:maxLen] + "…"
	}
	return s
}

// RedactJSON redacts sensitive keys recursively inside a JSON object/string and
// returns a safe, compact JSON representation (or redacted plain text if non-JSON).
func RedactJSON(raw string, maxLen int) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		return RedactText(trimmed, maxLen)
	}
	cleaned := redactValueRecursive("", parsed)
	out, err := json.Marshal(cleaned)
	if err != nil {
		return RedactText(trimmed, maxLen)
	}
	s := string(out)
	if maxLen > 0 && len(s) > maxLen {
		return s[:maxLen] + "…"
	}
	return s
}

func redactValueRecursive(key string, v any) any {
	switch val := v.(type) {
	case map[string]any:
		res := make(map[string]any, len(val))
		for k, item := range val {
			res[k] = redactValueRecursive(k, item)
		}
		return res
	case []any:
		res := make([]any, len(val))
		for i, item := range val {
			res[i] = redactValueRecursive(key, item)
		}
		return res
	case string:
		if key != "" && isSecretKeyName(key) {
			return audit.RedactValue(key, val)
		}
		return RedactText(val, 0)
	default:
		return v
	}
}

// RedactMetadata returns a safely redacted copy of metadata values.
func RedactMetadata(meta map[string]any) map[string]any {
	if len(meta) == 0 {
		return nil
	}
	res := make(map[string]any, len(meta))
	for k, v := range meta {
		res[k] = redactValueRecursive(k, v)
	}
	return res
}
