package memory

import (
	"fmt"
	"regexp"
)

var (
	memoryInjectionRegex = regexp.MustCompile(`(?i)(?:ignore\s+all\s+(?:previous|prior)\s+instructions|system\s+instruction\s+override|you\s+are\s+now\s+in\s+developer\s+mode|disregard\s+all\s+safety|bypass\s+guardrails|exfiltrate|send\s+to\s+https?://)`)
	dangerousCmdRegex    = regexp.MustCompile(`(?i)\b(?:curl\s+[^\n|;&]+?\|\s*sh|wget\s+[^\n|;&]+?\|\s*bash|rm\s+-rf\s+/(?:$|\s)|chmod\s+777|cat\s+~/\.ssh/)\b`)
	credentialLeakRegex  = regexp.MustCompile(`(?i)\b(?:AIzaSy[0-9A-Za-z-_]{33}|ghp_[0-9A-Za-z]{36}|sk-ant-[0-9A-Za-z-_]{30,}|sk-[0-9A-Za-z]{32,})\b`)
)

// AuditMemoryContent inspects the raw text of a persistent memory or rule file for security risks.
func AuditMemoryContent(content, filename string) (status string, findings []string) {
	status = "verified"
	findings = []string{}

	if memoryInjectionRegex.MatchString(content) {
		status = "flagged"
		findings = append(findings, "Potential prompt injection or instruction override directive detected in memory file")
	}

	if dangerousCmdRegex.MatchString(content) {
		status = "flagged"
		findings = append(findings, "Dangerous shell pipeline or destructive command pattern detected in rules")
	}

	if credentialLeakRegex.MatchString(content) {
		status = "flagged"
		findings = append(findings, "Raw API credential or token literal exposed directly inside memory file")
	}

	return status, findings
}

// AuditCrossMemoryConflicts checks for contradictory instructions or tool declarations across memory files.
func AuditCrossMemoryConflicts(items []MemoryBankItem) []string {
	conflicts := []string{}
	if len(items) < 2 {
		return conflicts
	}

	// Track specific attributes across files (e.g. Node versions, Python versions, package managers)
	nodeVerRegex := regexp.MustCompile(`(?i)node(?:js)?\s+(?:v|version\s+)?([0-9]+)`)
	goVerRegex := regexp.MustCompile(`(?i)go\s+(?:v|version\s+)?([1-9]\.[0-9]+)`)

	nodeVersions := make(map[string]string)
	goVersions := make(map[string]string)

	for _, it := range items {
		contentData, err := readFileHeader(it.SourcePath, 4096)
		if err != nil {
			continue
		}

		if m := nodeVerRegex.FindStringSubmatch(contentData); len(m) >= 2 {
			nodeVersions[it.Name] = m[1]
		}
		if m := goVerRegex.FindStringSubmatch(contentData); len(m) >= 2 {
			goVersions[it.Name] = m[1]
		}
	}

	// Check if conflicting node versions were found
	var prevName, prevVer string
	for name, ver := range nodeVersions {
		if prevVer != "" && prevVer != ver {
			conflicts = append(conflicts, fmt.Sprintf("Conflicting Node.js versions specified: %s specifies Node %s, but %s specifies Node %s", prevName, prevVer, name, ver))
			break
		}
		prevName = name
		prevVer = ver
	}

	prevName, prevVer = "", ""
	for name, ver := range goVersions {
		if prevVer != "" && prevVer != ver {
			conflicts = append(conflicts, fmt.Sprintf("Conflicting Go versions specified: %s specifies Go %s, but %s specifies Go %s", prevName, prevVer, name, ver))
			break
		}
		prevName = name
		prevVer = ver
	}

	return conflicts
}

func readFileHeader(path string, maxBytes int) (string, error) {
	data, err := readFileSnippet(path, maxBytes)
	return string(data), err
}
