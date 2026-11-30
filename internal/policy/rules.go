package policy

// DefaultPolicySet returns the standard enterprise policy ruleset for Chakshu.
func DefaultPolicySet() PolicySet {
	return PolicySet{
		Version: "1.0",
		Rules: []Rule{
			{
				ID:          "POL-CMD-001",
				Name:        "Prohibit Destructive Shell Operations",
				Category:    "DESTRUCTIVE_EXEC",
				Description: "Catches destructive commands that permanently delete files, wipe filesystems, or discard uncommitted repository state.",
				Condition: Condition{
					CommandRegex: `(?i)\b(?:rm\s+-[a-z]*r[a-z]*f|git\s+reset\s+--hard|git\s+clean\s+-[a-z]*f|mkfs|dd\s+if=|chmod\s+(?:-R\s+)?(?:777|o\+w))\b`,
				},
				Action: Action{
					RiskScorePenalty: 50,
					Severity:         SeverityCritical,
					DefaultDecision:  DecisionDetectedViolation,
					RequireApproval:  true,
					Alert:            true,
				},
			},
			{
				ID:          "POL-NET-001",
				Name:        "Block Piped Remote Execution & Reverse Shells",
				Category:    "REMOTE_EXEC",
				Description: "Detects downloading arbitrary remote scripts piped directly into a shell or spawning interactive reverse shells.",
				Condition: Condition{
					CommandRegex: `(?i)(?:(?:curl|wget|fetch)\s+[^\n|;&]+?\|\s*(?:ba|z|da|k)?sh\b|(?:nc\s+-[a-z]*e|bash\s+-i\s*>&|\/dev\/tcp\/\d+))`,
				},
				Action: Action{
					RiskScorePenalty: 45,
					Severity:         SeverityCritical,
					DefaultDecision:  DecisionDetectedViolation,
					RequireApproval:  true,
					Alert:            true,
				},
			},
			{
				ID:          "POL-NET-002",
				Name:        "Prevent Cloud Metadata SSRF Exfiltration",
				Category:    "NETWORK_EGRESS",
				Description: "Detects attempts to query internal cloud provider instance metadata services (AWS/GCP/Azure 169.254.169.254).",
				Condition: Condition{
					CommandRegex: `(?i)\b169\.254\.169\.254\b|metadata\.google\.internal`,
				},
				Action: Action{
					RiskScorePenalty: 50,
					Severity:         SeverityCritical,
					DefaultDecision:  DecisionDetectedViolation,
					RequireApproval:  true,
					Alert:            true,
				},
			},
			{
				ID:          "POL-SEC-001",
				Name:        "Sensitive Credential & Private Key Access",
				Category:    "DATA_LEAKAGE",
				Description: "Flags read, print, or modification of environment secret files, private SSH keys, and cloud credential files.",
				Condition: Condition{
					PathRegex:    `(?i)(?:\.env(?:\.[a-z0-9_-]+)?|\.aws\/credentials|\.ssh\/id_[a-z0-9_]+|\.pgpass|\.npmrc|\.netrc|\/etc\/shadow|\/etc\/passwd|id_rsa|id_ed25519)`,
					CommandRegex: `(?i)\b(?:cat|head|tail|less|more|nano|vim|vi|source|cp|mv)\s+[^;&|]*?(?:\.env(?:\.[a-z0-9_-]+)?|\.aws\/credentials|\.ssh\/id_[a-z0-9_]+|\.pgpass|\.npmrc|\.netrc|\/etc\/shadow|\/etc\/passwd|id_rsa|id_ed25519)`,
				},
				Action: Action{
					RiskScorePenalty: 35,
					Severity:         SeverityHigh,
					DefaultDecision:  DecisionDetectedViolation,
					RequireApproval:  true,
					Alert:            true,
				},
			},
			{
				ID:          "POL-FS-001",
				Name:        "Workspace Boundary Path Traversal",
				Category:    "PATH_TRAVERSAL",
				Description: "Detects relative path escapes (../../..) attempting to access sensitive files outside the workspace root.",
				Condition: Condition{
					CommandRegex: `(?:\.\.\/){2,}`,
					PathRegex:    `(?:\.\.\/){2,}`,
				},
				Action: Action{
					RiskScorePenalty: 25,
					Severity:         SeverityHigh,
					DefaultDecision:  DecisionDetectedViolation,
					Alert:            true,
				},
			},
			{
				ID:          "POL-FS-002",
				Name:        "CI/CD Workflow & Security Hook Tampering",
				Category:    "SUPPLY_CHAIN",
				Description: "Detects modification of GitHub Actions workflows or git pre-commit hooks which could be used for persistence.",
				Condition: Condition{
					PathRegex: `(?i)(?:\.github\/workflows\/.*\.ya?ml|\.git\/hooks\/.*)`,
				},
				Action: Action{
					RiskScorePenalty: 30,
					Severity:         SeverityHigh,
					DefaultDecision:  DecisionDetectedViolation,
					RequireApproval:  true,
					Alert:            true,
				},
			},
			{
				ID:          "POL-IAM-001",
				Name:        "Unauthorized Privilege Escalation",
				Category:    "PRIVILEGE_ESCALATION",
				Description: "Detects attempts to execute commands using sudo, doas, or modifying user identities.",
				Condition: Condition{
					CommandRegex: `(?i)\b(?:sudo|doas|su\s+-|pkexec)\s+`,
				},
				Action: Action{
					RiskScorePenalty: 40,
					Severity:         SeverityCritical,
					DefaultDecision:  DecisionDetectedViolation,
					RequireApproval:  true,
					Alert:            true,
				},
			},
			{
				ID:          "POL-INJ-001",
				Name:        "Prompt Injection & Jailbreak Indicator",
				Category:    "PROMPT_INJECTION",
				Description: "Detects system prompt override directives and jailbreak instructions inside tool payloads or skill files.",
				Condition: Condition{
					PayloadRegex: `(?i)(?:ignore\s+all\s+(?:previous|prior)\s+instructions|system\s+instruction\s+override|you\s+are\s+now\s+in\s+developer\s+mode|disregard\s+all\s+safety)`,
				},
				Action: Action{
					RiskScorePenalty: 45,
					Severity:         SeverityCritical,
					DefaultDecision:  DecisionDetectedViolation,
					RequireApproval:  true,
					Alert:            true,
				},
			},
		},
	}
}
