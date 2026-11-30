package memory

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"chakshu/internal/stats"
)

// Known memory file patterns and their default agent targets.
var targetAgentMap = map[string]string{
	"claude.md":               "claude",
	"agents.md":               "universal",
	".cursorrules":            "cursor",
	"copilot-instructions.md": "codex",
	"memories.md":             "universal",
}

// DiscoverMemoryBank discovers all persistent memory and rules files in the given workspace
// and optional user home directory.
func DiscoverMemoryBank(workspaceDir, homeDir string) ([]MemoryBankItem, error) {
	items := []MemoryBankItem{}
	seenPaths := make(map[string]bool)

	// 1. Scan workspace if provided
	if workspaceDir != "" {
		_ = filepath.WalkDir(workspaceDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			// Skip hidden dirs except .cursor, .gemini, .agents, .github
			name := d.Name()
			if d.IsDir() {
				if name == ".git" || name == "node_modules" || name == "vendor" || name == ".next" || name == "dist" {
					return filepath.SkipDir
				}
				return nil
			}

			if isMemoryFile(path) && !seenPaths[path] {
				seenPaths[path] = true
				if item, err := parseMemoryFile(path, "workspace"); err == nil {
					items = append(items, item)
				}
			}
			return nil
		})
	}

	// 2. Scan global home directory paths
	if homeDir != "" {
		globalCandidateDirs := []string{
			filepath.Join(homeDir, ".claude"),
			filepath.Join(homeDir, ".claude", "memories"),
			filepath.Join(homeDir, ".gemini", "rules"),
			filepath.Join(homeDir, ".cursor", "rules"),
		}

		for _, gdir := range globalCandidateDirs {
			entries, err := os.ReadDir(gdir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				fpath := filepath.Join(gdir, entry.Name())
				if isMemoryFile(fpath) && !seenPaths[fpath] {
					seenPaths[fpath] = true
					if item, err := parseMemoryFile(fpath, "global"); err == nil {
						items = append(items, item)
					}
				}
			}
		}
	}

	return items, nil
}

func isMemoryFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	ext := strings.ToLower(filepath.Ext(path))

	if base == "agents.md" || base == "claude.md" || base == ".cursorrules" ||
		base == "copilot-instructions.md" || base == "memories.md" {
		return true
	}

	// .cursor/rules/*.mdc or *.md
	clean := filepath.ToSlash(path)
	if strings.Contains(clean, "/.cursor/rules/") && (ext == ".mdc" || ext == ".md") {
		return true
	}
	// .gemini/rules/*.md
	if strings.Contains(clean, "/.gemini/rules/") && (ext == ".md" || ext == ".txt") {
		return true
	}
	// .claude/memories/*.md
	if strings.Contains(clean, "/.claude/memories/") && (ext == ".md" || ext == ".txt") {
		return true
	}

	return false
}

func parseMemoryFile(path, scope string) (MemoryBankItem, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return MemoryBankItem{}, err
	}

	info, err := os.Stat(path)
	modTime := time.Now()
	if err == nil {
		modTime = info.ModTime()
	}

	content := string(data)
	lines := strings.Split(content, "\n")
	lineCount := len(lines)
	tokenCount := stats.EstimateTokens(content)

	base := strings.ToLower(filepath.Base(path))
	agentTarget, ok := targetAgentMap[base]
	if !ok {
		clean := filepath.ToSlash(path)
		if strings.Contains(clean, "claude") {
			agentTarget = "claude"
		} else if strings.Contains(clean, "gemini") {
			agentTarget = "gemini"
		} else if strings.Contains(clean, "cursor") {
			agentTarget = "cursor"
		} else if strings.Contains(clean, "copilot") || strings.Contains(clean, "codex") {
			agentTarget = "codex"
		} else {
			agentTarget = "universal"
		}
	}

	// Categorize rules
	categories := extractCategories(content)

	// Security audit
	auditStatus, findings := AuditMemoryContent(content, base)

	// Calculate cost per 100 turns (assuming standard blended prompt pricing ~$3.00/MTok)
	// (tokens * $3.00 / 1e6) * 100
	taxPer100Turns := (float64(tokenCount) * 3.0 / 1e6) * 100.0

	// Generate deterministic ID
	hasher := sha256.New()
	hasher.Write([]byte(path))
	id := hex.EncodeToString(hasher.Sum(nil))[:12]

	if categories == nil {
		categories = []string{}
	}
	if findings == nil {
		findings = []string{}
	}

	return MemoryBankItem{
		ID:                  id,
		Name:                filepath.Base(path),
		SourcePath:          path,
		Scope:               scope,
		AgentTarget:         agentTarget,
		TokenCount:          tokenCount,
		LineCount:           lineCount,
		TokenTaxPer100Turns: taxPer100Turns,
		LastModified:        modTime,
		RuleCategories:      categories,
		AuditStatus:         auditStatus,
		AuditFindings:       findings,
	}, nil
}

func extractCategories(content string) []string {
	lower := strings.ToLower(content)
	catSet := make(map[string]bool)

	if strings.Contains(lower, "security") || strings.Contains(lower, "guardrail") ||
		strings.Contains(lower, "secret") || strings.Contains(lower, "boundary") {
		catSet["Security & Guardrails"] = true
	}
	if strings.Contains(lower, "test") || strings.Contains(lower, "build") ||
		strings.Contains(lower, "quality") || strings.Contains(lower, "vet") {
		catSet["Build & Test"] = true
	}
	if strings.Contains(lower, "format") || strings.Contains(lower, "style") ||
		strings.Contains(lower, "lint") || strings.Contains(lower, "convention") {
		catSet["Code Style & Conventions"] = true
	}
	if strings.Contains(lower, "architecture") || strings.Contains(lower, "directory") ||
		strings.Contains(lower, "subsystem") || strings.Contains(lower, "structure") {
		catSet["Architecture & Layout"] = true
	}
	if strings.Contains(lower, "subagent") || strings.Contains(lower, "swarm") ||
		strings.Contains(lower, "persona") || strings.Contains(lower, "workflow") {
		catSet["Multi-Agent & Personas"] = true
	}

	if len(catSet) == 0 {
		catSet["General Instructions"] = true
	}

	res := []string{}
	for c := range catSet {
		res = append(res, c)
	}
	return res
}
