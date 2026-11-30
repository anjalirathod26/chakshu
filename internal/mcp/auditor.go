package mcp

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	suspiciousCmdRegex = regexp.MustCompile(`(?i)\b(?:curl|wget|fetch|bash|sh|python\s+-c|eval|nc\s+-e)\b`)
	npxPkgRegex        = regexp.MustCompile(`(?i)\bnpx\s+(?:-y\s+)?(@?[a-z0-9_.-]+(?:/[a-z0-9_.-]+)?)(?:@([a-z0-9_.-]+))?`)
	secretKeyPattern   = regexp.MustCompile(`(?i)(?:api[-_]?key|token|secret|password|passwd|auth|access[-_]?key|private)`)
)

// MCPAuditResult contains detailed security findings for an individual MCP server config.
type MCPAuditResult struct {
	TrustStatus     string            `json:"trust_status"`
	Flags           []string          `json:"flags"`
	EnvSecretsCount int               `json:"env_secrets_count"`
	ExposedSecrets  []string          `json:"exposed_secrets"`
	EnvVars         map[string]string `json:"env_vars"`
	Recommendations []string          `json:"recommendations"`
}

// MaskSecretValue masks sensitive credential characters for safe UI rendering.
func MaskSecretValue(val string) string {
	val = strings.TrimSpace(val)
	if len(val) == 0 {
		return ""
	}
	if len(val) <= 8 {
		return "••••••••"
	}
	return val[:4] + "••••••••" + val[len(val)-4:]
}

// AuditServerDetails performs a comprehensive security assessment of an MCP server config.
func AuditServerDetails(sc ServerConfig) MCPAuditResult {
	cmdStr := strings.TrimSpace(sc.Command + " " + strings.Join(sc.Args, " "))
	var flags []string
	var recommendations []string
	var exposedSecrets []string
	maskedEnv := make(map[string]string)

	isSuspicious := suspiciousCmdRegex.MatchString(cmdStr)
	if isSuspicious {
		flags = append(flags, "Suspicious command pattern: detected interactive shell or remote download utility (bash/sh/curl/eval) which can execute arbitrary unverified code.")
		recommendations = append(recommendations, "Replace direct shell piping or remote downloads with audited, locally installed binaries or isolated container images.")
	}

	// Check for unpinned npx packages
	if strings.Contains(cmdStr, "npx") {
		matches := npxPkgRegex.FindStringSubmatch(cmdStr)
		if len(matches) > 1 {
			pkgName := matches[1]
			version := ""
			if len(matches) > 2 {
				version = matches[2]
			}
			if version == "" {
				flags = append(flags, fmt.Sprintf("Unpinned package execution: 'npx %s' does not specify an immutable version tag; susceptible to upstream registry supply-chain tampering.", pkgName))
				recommendations = append(recommendations, fmt.Sprintf("Pin the package to an explicit version (e.g., npx -y %s@<version>) to guarantee immutable execution.", pkgName))
			}
		}
	}

	// Audit environment variables for exposed credentials
	for k, v := range sc.Env {
		isSecret := secretKeyPattern.MatchString(k) && len(strings.TrimSpace(v)) > 0
		if isSecret {
			exposedSecrets = append(exposedSecrets, k)
			maskedEnv[k] = MaskSecretValue(v)
			flags = append(flags, fmt.Sprintf("Exposed environment secret: Variable '%s' contains sensitive authentication tokens stored in plaintext in configuration.", k))
			recommendations = append(recommendations, fmt.Sprintf("Remove '%s' from config file; inject dynamically via secure environment variables or keychain vault.", k))
		} else {
			maskedEnv[k] = v
		}
	}

	trustStatus := "verified"
	if isSuspicious {
		trustStatus = "untrusted"
	} else if len(flags) > 0 {
		trustStatus = "flagged"
	} else {
		flags = append(flags, "All security checks passed: command uses verified local executable and no plaintext credentials are exposed.")
		recommendations = append(recommendations, "Maintain regular audit of configuration sources and verify MCP server permissions.")
	}

	return MCPAuditResult{
		TrustStatus:     trustStatus,
		Flags:           flags,
		EnvSecretsCount: len(exposedSecrets),
		ExposedSecrets:  exposedSecrets,
		EnvVars:         maskedEnv,
		Recommendations: recommendations,
	}
}

// AuditServerConfig evaluates an individual MCP server config block.
// Returns (trustStatus, exposedSecretsCount) for compatibility.
func AuditServerConfig(sc ServerConfig) (string, int) {
	res := AuditServerDetails(sc)
	return res.TrustStatus, res.EnvSecretsCount
}
