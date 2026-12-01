package approval

import (
	"path/filepath"
	"regexp"
	"strings"

	"chakshu/internal/audit"
	"chakshu/internal/event"
)

// RiskRule defines a configurable pattern-based rule for risk classification.
type RiskRule struct {
	ID          string
	Category    event.ActionCategory
	Type        event.ApprovalType
	Level       event.ApprovalRiskLevel
	Description string
	Pattern     *regexp.Regexp
}

// RiskClassifier evaluates an approval event's inherent risk independently of
// any human approval decision.
type RiskClassifier struct {
	Rules []RiskRule
}

var (
	rxCriticalDestructive = regexp.MustCompile(`(?i)\b(?:rm\s+-[a-z]*r[a-z]*f\s+(?:/|~|\$HOME|\*|\.\.)|mkfs(?:\.[a-z0-9]+)?|dd\s+if=|wipefs|shred\b|:\(\)\s*\{\s*:\|:\s*&\s*\};:)`)
	rxPipeRemoteShell     = regexp.MustCompile(`(?i)(?:curl|wget|fetch)\s+[^\n|;&]+?\|\s*(?:sudo\s+)?(?:ba|z|da|k)?sh\b`)
	rxReverseShell        = regexp.MustCompile(`(?i)(?:nc\s+-[a-z]*e|bash\s+-i\s*>&|/dev/tcp/\d+)`)
	rxInfraDestroy        = regexp.MustCompile(`(?i)\b(?:terraform\s+destroy|pulumi\s+destroy|kubectl\s+delete\s+(?:namespace|ns|cluster|node|deployment|statefulset|pvc|pv)|helm\s+uninstall|aws\s+(?:s3\s+rb|ec2\s+terminate-instances|rds\s+delete-db|iam\s+delete)|gcloud\s+projects\s+delete|az\s+group\s+delete)\b`)
	rxSQLDestructive      = regexp.MustCompile(`(?i)\b(?:DROP\s+(?:DATABASE|TABLE|SCHEMA)|TRUNCATE\s+TABLE|DELETE\s+FROM\s+\w+\s*(?:;|$)|ALTER\s+TABLE\s+\w+\s+DROP)\b`)
	rxGitForceDanger      = regexp.MustCompile(`(?i)\bgit\s+(?:push\s+[^\n]*(?:--force|-f\b|--force-with-lease)|reset\s+--hard|clean\s+-[a-z]*f|branch\s+-D|rebase\s+--onto)\b`)
	rxSudoElevated        = regexp.MustCompile(`(?i)(?:^|[;&|]\s*)(?:sudo|su\s+-|doas|pkexec)\b`)
	rxDestructiveFS       = regexp.MustCompile(`(?i)\b(?:rm\s+-[a-z]*r[a-z]*f|rm\s+-[a-z]*f|chmod\s+(?:-R\s+)?(?:777|a\+rwx|o\+w)|chown\s+-R)\b`)
	rxSensitiveFiles      = regexp.MustCompile(`(?i)(?:\.env(?:\.[a-z0-9_-]+)?|\.aws/credentials|\.ssh/(?:id_[a-z0-9_]+|authorized_keys|config)|\.pgpass|\.npmrc|\.netrc|/etc/shadow|/etc/passwd|/etc/sudoers|id_rsa|id_ed25519|kubeconfig|\.kube/config)`)
	rxInfraModify         = regexp.MustCompile(`(?i)\b(?:terraform\s+(?:apply|plan|import|state)|kubectl\s+(?:apply|patch|scale|rollout|exec|edit|delete)|helm\s+(?:install|upgrade)|docker\s+(?:rm|rmi|system\s+prune|run\s+[^\n]*--privileged)|ansible-playbook)\b`)
	rxDatabaseModify      = regexp.MustCompile(`(?i)\b(?:psql|mysql|mongosh|sqlite3|prisma\s+migrate|alembic\s+upgrade|flyway|liquibase|goose\s+up|UPDATE\s+\w+\s+SET|DELETE\s+FROM|INSERT\s+INTO)\b`)
	rxGitOperation        = regexp.MustCompile(`(?i)\bgit\s+(?:commit|push|merge|rebase|cherry-pick|tag|checkout|switch|branch|reset|revert|stash\s+drop)\b`)
	rxNetworkAccess       = regexp.MustCompile(`(?i)\b(?:curl|wget|http|https://|http://|ssh|scp|rsync|sftp|nc|ncat|nmap|dig|nslookup|npm\s+publish|pip\s+install|brew\s+install|apt(?:-get)?\s+install)\b`)
	rxScriptExec          = regexp.MustCompile(`(?i)\b(?:bash|sh|zsh|python3?|node|ruby|perl|pwsh|powershell)\s+\S+\.(?:sh|py|js|ts|rb|pl|ps1)\b`)
	rxPathEscape          = regexp.MustCompile(`(?:\.\./){2,}`)
	rxSystemPaths         = regexp.MustCompile(`(?:/etc/|/usr/local/bin|/usr/bin|/sbin/|/var/root|/System/)`)
)

// DefaultRiskClassifier returns Chakshu's default configurable risk ruleset.
func DefaultRiskClassifier() *RiskClassifier {
	return &RiskClassifier{
		Rules: []RiskRule{
			{ID: "RISK-CRIT-DESTRUCT", Category: event.ActionCategoryTerminalShell, Type: event.ApprovalTypeCommandExecution, Level: event.ApprovalRiskCritical, Description: "Catastrophic recursive deletion or disk wipe command", Pattern: rxCriticalDestructive},
			{ID: "RISK-CRIT-RCE", Category: event.ActionCategoryNetwork, Type: event.ApprovalTypeNetworkAccess, Level: event.ApprovalRiskCritical, Description: "Piping remote script directly into shell interpreter", Pattern: rxPipeRemoteShell},
			{ID: "RISK-CRIT-REVSHELL", Category: event.ActionCategoryNetwork, Type: event.ApprovalTypeNetworkAccess, Level: event.ApprovalRiskCritical, Description: "Reverse shell execution pattern", Pattern: rxReverseShell},
			{ID: "RISK-CRIT-INFRA", Category: event.ActionCategoryInfrastructureDB, Type: event.ApprovalTypeInfrastructure, Level: event.ApprovalRiskCritical, Description: "Destructive cloud or Kubernetes infrastructure operation", Pattern: rxInfraDestroy},
			{ID: "RISK-CRIT-SQL", Category: event.ActionCategoryInfrastructureDB, Type: event.ApprovalTypeDatabase, Level: event.ApprovalRiskCritical, Description: "Destructive database schema or bulk deletion operation", Pattern: rxSQLDestructive},
			{ID: "RISK-HIGH-GIT", Category: event.ActionCategoryGit, Type: event.ApprovalTypeGitOperation, Level: event.ApprovalRiskHigh, Description: "Force push, hard reset, or destructive Git history operation", Pattern: rxGitForceDanger},
			{ID: "RISK-HIGH-SUDO", Category: event.ActionCategoryAgentPermissions, Type: event.ApprovalTypePermissionEscalation, Level: event.ApprovalRiskHigh, Description: "Privilege escalation via sudo/su/doas", Pattern: rxSudoElevated},
			{ID: "RISK-HIGH-FS-DEL", Category: event.ActionCategoryFilesystem, Type: event.ApprovalTypeFileOperation, Level: event.ApprovalRiskHigh, Description: "Destructive file deletion or permissive chmod operation", Pattern: rxDestructiveFS},
			{ID: "RISK-HIGH-SENSITIVE", Category: event.ActionCategoryFilesystem, Type: event.ApprovalTypeFileOperation, Level: event.ApprovalRiskHigh, Description: "Access or modification of sensitive credentials/system file", Pattern: rxSensitiveFiles},
			{ID: "RISK-HIGH-INFRA-MOD", Category: event.ActionCategoryInfrastructureDB, Type: event.ApprovalTypeInfrastructure, Level: event.ApprovalRiskHigh, Description: "Infrastructure or container orchestration state mutation", Pattern: rxInfraModify},
			{ID: "RISK-MED-DB", Category: event.ActionCategoryInfrastructureDB, Type: event.ApprovalTypeDatabase, Level: event.ApprovalRiskMedium, Description: "Database migration or write query execution", Pattern: rxDatabaseModify},
			{ID: "RISK-MED-GIT", Category: event.ActionCategoryGit, Type: event.ApprovalTypeGitOperation, Level: event.ApprovalRiskMedium, Description: "Git repository state modification", Pattern: rxGitOperation},
			{ID: "RISK-MED-NET", Category: event.ActionCategoryNetwork, Type: event.ApprovalTypeNetworkAccess, Level: event.ApprovalRiskMedium, Description: "Outbound network access, download, or remote connection", Pattern: rxNetworkAccess},
			{ID: "RISK-MED-SCRIPT", Category: event.ActionCategoryTerminalShell, Type: event.ApprovalTypeCommandExecution, Level: event.ApprovalRiskMedium, Description: "Local script execution", Pattern: rxScriptExec},
			{ID: "RISK-MED-TRAVERSAL", Category: event.ActionCategoryFilesystem, Type: event.ApprovalTypeFileOperation, Level: event.ApprovalRiskMedium, Description: "Parent directory traversal escaping working directory", Pattern: rxPathEscape},
			{ID: "RISK-MED-SYSPATH", Category: event.ActionCategoryFilesystem, Type: event.ApprovalTypeFileOperation, Level: event.ApprovalRiskMedium, Description: "Operation targets privileged system directory", Pattern: rxSystemPaths},
		},
	}
}

// Classify populates ActionCategory, ApprovalType, RiskLevel, RiskReasons, and
// TargetResource on an ApprovalEvent. RiskLevel is evaluated strictly on the
// requested action and context, independent of the human decision.
func (rc *RiskClassifier) Classify(a *event.ApprovalEvent) {
	if a == nil {
		return
	}
	combined := strings.TrimSpace(a.RequestedAction + " " + a.RedactedArguments + " " + a.TargetResource)
	toolLower := strings.ToLower(a.ToolName)

	// 1. Infer ActionCategory and ApprovalType from tool name + payload when not already specific.
	inferredCat, inferredType := classifyActionDomain(toolLower, combined, a.PermissionMode, a.ApprovalReason)
	if a.ActionCategory == "" || a.ActionCategory == event.ActionCategoryUnknown {
		a.ActionCategory = inferredCat
	}
	if a.ApprovalType == "" || a.ApprovalType == event.ApprovalTypeUnknown {
		a.ApprovalType = inferredType
	}

	// 2. Evaluate risk rules independently of decision.
	highest := event.ApprovalRiskInfo
	reasons := make([]string, 0, 4)
	seenReason := make(map[string]bool)
	addReason := func(lvl event.ApprovalRiskLevel, reason string) {
		if lvl.RiskRank() > highest.RiskRank() {
			highest = lvl
		}
		if reason != "" && !seenReason[reason] {
			seenReason[reason] = true
			reasons = append(reasons, reason)
		}
	}

	// Base risk by category
	switch a.ActionCategory {
	case event.ActionCategoryTerminalShell:
		addReason(event.ApprovalRiskLow, "Shell command execution requires approval")
	case event.ActionCategoryFilesystem:
		addReason(event.ApprovalRiskLow, "Filesystem modification or workspace access")
	case event.ActionCategoryGit:
		addReason(event.ApprovalRiskMedium, "Git repository modification")
	case event.ActionCategoryMCPTool:
		addReason(event.ApprovalRiskMedium, "External MCP tool invocation")
	case event.ActionCategoryNetwork:
		addReason(event.ApprovalRiskMedium, "External network access")
	case event.ActionCategoryInfrastructureDB:
		addReason(event.ApprovalRiskHigh, "Infrastructure or database operation")
	case event.ActionCategoryAgentPermissions:
		addReason(event.ApprovalRiskHigh, "Agent permission or sandbox escalation")
	}

	// Permission escalation checks
	modeLower := strings.ToLower(a.PermissionMode)
	reasonLower := strings.ToLower(a.ApprovalReason)
	if strings.Contains(modeLower, "bypass") ||
		strings.Contains(modeLower, "yolo") ||
		strings.Contains(modeLower, "escalat") ||
		strings.Contains(modeLower, "unsandbox") ||
		strings.Contains(modeLower, "danger") ||
		strings.Contains(reasonLower, "bypass") ||
		strings.Contains(reasonLower, "escalat") ||
		strings.Contains(reasonLower, "outside sandbox") ||
		strings.Contains(strings.ToLower(a.RedactedArguments), `"bypasssandbox":true`) ||
		strings.Contains(strings.ToLower(a.RedactedArguments), `"bypasssandbox":"true"`) ||
		strings.Contains(strings.ToLower(a.RedactedArguments), `"require_escalated"`) ||
		strings.Contains(strings.ToLower(a.RedactedArguments), `"with_escalated_permissions":true`) {
		addReason(event.ApprovalRiskHigh, "Sandbox bypass or elevated permission escalation requested")
	}

	// Outside-CWD access check
	if a.CWD != "" && a.TargetResource != "" && strings.HasPrefix(a.TargetResource, "/") {
		cleanTarget := filepath.Clean(a.TargetResource)
		cleanCWD := filepath.Clean(a.CWD)
		if !strings.HasPrefix(cleanTarget, cleanCWD) && !strings.HasPrefix(cleanTarget, "/tmp") {
			addReason(event.ApprovalRiskMedium, "Targets resource outside agent working directory")
		}
	}

	// Pattern rules
	for _, rule := range rc.Rules {
		if rule.Pattern != nil && rule.Pattern.MatchString(combined) {
			addReason(rule.Level, rule.Description)
			// Upgrade generic categories/types when a more specific rule matches
			if a.ActionCategory == event.ActionCategoryUnknown || a.ActionCategory == event.ActionCategoryTerminalShell {
				if rule.Category != event.ActionCategoryTerminalShell {
					a.ActionCategory = rule.Category
					a.ApprovalType = rule.Type
				}
			}
		}
	}

	// Integrate existing Chakshu audit rules for consistency
	if a.ToolName != "" && a.RequestedAction != "" {
		tc := event.ToolCall{
			Tool:  a.ToolName,
			Kind:  "tool",
			Input: a.RequestedAction,
			CWD:   a.CWD,
		}
		for _, rep := range audit.AnalyzeCall(tc) {
			addReason(mapAuditRisk(rep.Level), rep.Description)
		}
	}

	// Preserve any explicit higher risk already attached by a specific agent
	if a.RiskLevel.RiskRank() > highest.RiskRank() {
		highest = a.RiskLevel
	}
	a.RiskLevel = highest
	if len(reasons) > 0 {
		a.RiskReasons = reasons
	}
}

func mapAuditRisk(l audit.RiskLevel) event.ApprovalRiskLevel {
	switch l {
	case audit.RiskCritical:
		return event.ApprovalRiskCritical
	case audit.RiskHigh:
		return event.ApprovalRiskHigh
	case audit.RiskMedium:
		return event.ApprovalRiskMedium
	case audit.RiskLow:
		return event.ApprovalRiskLow
	default:
		return event.ApprovalRiskInfo
	}
}

func classifyActionDomain(toolLower, combined, permMode, reason string) (event.ActionCategory, event.ApprovalType) {
	// MCP tools
	if strings.HasPrefix(toolLower, "mcp__") || strings.Contains(toolLower, "mcp_") || strings.HasPrefix(toolLower, "mcp:") {
		return event.ActionCategoryMCPTool, event.ApprovalTypeMCPTool
	}
	// Agent permissions / subagent / plan
	if strings.Contains(toolLower, "subagent") || strings.Contains(toolLower, "delegate") || toolLower == "task" || toolLower == "agent" {
		return event.ActionCategoryAgentPermissions, event.ApprovalTypeSubagentDelegation
	}
	if strings.Contains(toolLower, "plan") || strings.Contains(toolLower, "permission") {
		if strings.Contains(toolLower, "plan") {
			return event.ActionCategoryAgentPermissions, event.ApprovalTypePlanApproval
		}
		return event.ActionCategoryAgentPermissions, event.ApprovalTypePermissionEscalation
	}
	modeLower := strings.ToLower(permMode + " " + reason)
	if strings.Contains(modeLower, "bypass") || strings.Contains(modeLower, "escalat") || strings.Contains(modeLower, "sandbox") {
		if toolLower == "" || toolLower == "permission_mode" {
			return event.ActionCategoryAgentPermissions, event.ApprovalTypePermissionEscalation
		}
	}

	// Payload-specific overrides before generic shell/file fallback
	if rxInfraDestroy.MatchString(combined) || rxInfraModify.MatchString(combined) {
		return event.ActionCategoryInfrastructureDB, event.ApprovalTypeInfrastructure
	}
	if rxSQLDestructive.MatchString(combined) || rxDatabaseModify.MatchString(combined) {
		return event.ActionCategoryInfrastructureDB, event.ApprovalTypeDatabase
	}
	if rxGitForceDanger.MatchString(combined) || rxGitOperation.MatchString(combined) {
		return event.ActionCategoryGit, event.ApprovalTypeGitOperation
	}
	if rxPipeRemoteShell.MatchString(combined) || rxReverseShell.MatchString(combined) || rxNetworkAccess.MatchString(combined) {
		return event.ActionCategoryNetwork, event.ApprovalTypeNetworkAccess
	}

	// Tool-name classification
	switch {
	case toolLower == "bash" || toolLower == "sh" || toolLower == "shell" ||
		toolLower == "run_command" || toolLower == "exec_command" || toolLower == "exec" ||
		toolLower == "terminal" || toolLower == "run_shell_command":
		return event.ActionCategoryTerminalShell, event.ApprovalTypeCommandExecution

	case toolLower == "write_file" || toolLower == "edit_file" || toolLower == "write" ||
		toolLower == "edit" || toolLower == "multiedit" || toolLower == "apply_patch" ||
		toolLower == "delete_file" || toolLower == "read_file" || toolLower == "replace" ||
		toolLower == "write_to_file" || toolLower == "replace_file_content" ||
		toolLower == "notebookedit" || strings.Contains(toolLower, "file") || strings.Contains(toolLower, "patch"):
		return event.ActionCategoryFilesystem, event.ApprovalTypeFileOperation

	case strings.Contains(toolLower, "web") || strings.Contains(toolLower, "fetch") ||
		strings.Contains(toolLower, "http") || strings.Contains(toolLower, "browser"):
		return event.ActionCategoryNetwork, event.ApprovalTypeNetworkAccess

	case strings.Contains(toolLower, "sql") || strings.Contains(toolLower, "db") ||
		strings.Contains(toolLower, "kube") || strings.Contains(toolLower, "terraform"):
		return event.ActionCategoryInfrastructureDB, event.ApprovalTypeInfrastructure
	}

	if toolLower != "" {
		return event.ActionCategoryMCPTool, event.ApprovalTypeToolConfirmation
	}
	return event.ActionCategoryUnknown, event.ApprovalTypeUnknown
}
