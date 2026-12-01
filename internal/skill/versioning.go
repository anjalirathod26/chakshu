package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"chakshu/internal/approval"
)

// ParsedSkillPackage holds extracted metadata, instructions, companion files, and fingerprints for a SKILL.md folder.
type ParsedSkillPackage struct {
	SkillName          string            `json:"skill_name"`
	Description        string            `json:"description"`
	DeclaredVersion    string            `json:"declared_version"`
	Author             string            `json:"author"`
	Tags               []string          `json:"tags"`
	Scope              string            `json:"scope"`
	AgentHint          string            `json:"agent_hint"`
	ManifestPath       string            `json:"manifest_path"`
	ManifestHash       string            `json:"manifest_hash"`
	ContentFingerprint string            `json:"content_fingerprint"`
	CompanionFiles     []string          `json:"companion_files"`
	Instructions       string            `json:"instructions"`
	LineCount          int               `json:"line_count"`
	Metadata           map[string]string `json:"metadata"`
}

// ParseSkillPackage reads SKILL.md and any companion files in its directory to compute a deterministic revision fingerprint.
func ParseSkillPackage(manifestPath string) (*ParsedSkillPackage, error) {
	rawBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}

	rawHash := sha256.Sum256(rawBytes)
	manifestHash := hex.EncodeToString(rawHash[:])

	normalized := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
	frontmatter, body := splitYAMLFrontmatter(normalized)

	skillDir := filepath.Dir(manifestPath)
	skillName := filepath.Base(skillDir)
	if fmName := strings.TrimSpace(frontmatter["name"]); fmName != "" && fmName != "." {
		skillName = fmName
	}

	desc := strings.TrimSpace(frontmatter["description"])
	if desc == "" {
		desc = extractFirstParagraph(body)
	}

	tags := parseFrontmatterList(frontmatter["tags"])

	// Walk companion files in skillDir (excluding SKILL.md itself and VCS/OS clutter)
	var companionRel []string
	companionDigests := make(map[string]string)
	_ = filepath.WalkDir(skillDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == "node_modules" || name == "__pycache__" {
				return filepath.SkipDir
			}
			return nil
		}
		if name == ".DS_Store" || p == manifestPath || strings.EqualFold(name, "SKILL.md") {
			return nil
		}
		rel, relErr := filepath.Rel(skillDir, p)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		data, readErr := os.ReadFile(p)
		if readErr != nil {
			return nil
		}
		normData := strings.ReplaceAll(string(data), "\r\n", "\n")
		sum := sha256.Sum256([]byte(normData))
		companionRel = append(companionRel, relSlash)
		companionDigests[relSlash] = hex.EncodeToString(sum[:])
		return nil
	})
	sort.Strings(companionRel)

	// Composite content fingerprint covers SKILL.md + sorted companion files and their contents
	fpHasher := sha256.New()
	fpHasher.Write([]byte("SKILL.md\x00"))
	fpHasher.Write([]byte(normalized))
	for _, rel := range companionRel {
		fpHasher.Write([]byte("\nFILE:" + rel + "\x00" + companionDigests[rel]))
	}
	contentFingerprint := hex.EncodeToString(fpHasher.Sum(nil))

	scope, agentHint := classifySkillPath(manifestPath)
	lines := strings.Count(normalized, "\n") + 1
	safeInstructions := approval.RedactText(strings.TrimSpace(normalized), 24000)

	meta := make(map[string]string)
	for k, v := range frontmatter {
		if k != "name" && k != "description" && k != "version" && k != "author" && k != "tags" && v != "" {
			meta[k] = v
		}
	}

	return &ParsedSkillPackage{
		SkillName:          skillName,
		Description:        desc,
		DeclaredVersion:    strings.TrimSpace(frontmatter["version"]),
		Author:             strings.TrimSpace(frontmatter["author"]),
		Tags:               tags,
		Scope:              scope,
		AgentHint:          agentHint,
		ManifestPath:       manifestPath,
		ManifestHash:       manifestHash,
		ContentFingerprint: contentFingerprint,
		CompanionFiles:     companionRel,
		Instructions:       safeInstructions,
		LineCount:          lines,
		Metadata:           meta,
	}, nil
}

// ComputeChangeSummary produces a concise human-readable summary comparing two revisions of a skill.
func ComputeChangeSummary(prevInstructions string, prevCompanions []string, nextInstructions string, nextCompanions []string) string {
	prevLines := splitTrimmedLines(prevInstructions)
	nextLines := splitTrimmedLines(nextInstructions)

	prevCounts := make(map[string]int, len(prevLines))
	for _, l := range prevLines {
		prevCounts[l]++
	}
	nextCounts := make(map[string]int, len(nextLines))
	for _, l := range nextLines {
		nextCounts[l]++
	}

	added, removed := 0, 0
	for l, n := range nextCounts {
		if p := prevCounts[l]; n > p {
			added += n - p
		}
	}
	for l, p := range prevCounts {
		if n := nextCounts[l]; p > n {
			removed += p - n
		}
	}

	var parts []string
	if added > 0 || removed > 0 {
		parts = append(parts, fmt.Sprintf("+%d / -%d lines in SKILL.md", added, removed))
	}

	prevSet := make(map[string]bool, len(prevCompanions))
	for _, f := range prevCompanions {
		prevSet[f] = true
	}
	nextSet := make(map[string]bool, len(nextCompanions))
	for _, f := range nextCompanions {
		nextSet[f] = true
	}

	var addedFiles, removedFiles []string
	for _, f := range nextCompanions {
		if !prevSet[f] {
			addedFiles = append(addedFiles, f)
		}
	}
	for _, f := range prevCompanions {
		if !nextSet[f] {
			removedFiles = append(removedFiles, f)
		}
	}
	if len(addedFiles) > 0 {
		parts = append(parts, "added "+strings.Join(addedFiles, ", "))
	}
	if len(removedFiles) > 0 {
		parts = append(parts, "removed "+strings.Join(removedFiles, ", "))
	}
	if len(parts) == 0 {
		return "Companion file or formatting revision updated"
	}
	return strings.Join(parts, "; ")
}

// ShortPathHash returns a deterministic 8-hex digest for disambiguating same-named skills across paths.
func ShortPathHash(p string) string {
	clean := filepath.ToSlash(filepath.Clean(p))
	sum := sha256.Sum256([]byte(clean))
	return hex.EncodeToString(sum[:])[:8]
}

func splitYAMLFrontmatter(content string) (map[string]string, string) {
	fields := make(map[string]string)
	if !strings.HasPrefix(content, "---\n") {
		return fields, content
	}
	rest := content[4:]
	end := strings.Index(rest, "\n---")
	if end == -1 {
		return fields, content
	}
	fmBlock := rest[:end]
	body := strings.TrimPrefix(rest[end+4:], "\n")

	lines := strings.Split(fmBlock, "\n")
	var currentListKey string
	var listItems []string
	flushList := func() {
		if currentListKey != "" && len(listItems) > 0 {
			fields[currentListKey] = strings.Join(listItems, ",")
		}
		currentListKey = ""
		listItems = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") && currentListKey != "" {
			item := strings.Trim(strings.TrimSpace(trimmed[2:]), `"'`)
			if item != "" {
				listItems = append(listItems, item)
			}
			continue
		}
		flushList()
		colon := strings.Index(line, ":")
		if colon <= 0 {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		val := strings.TrimSpace(line[colon+1:])
		if val == "" {
			currentListKey = key
			continue
		}
		val = strings.Trim(val, `"'`)
		fields[key] = val
	}
	flushList()
	return fields, body
}

func parseFrontmatterList(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return []string{}
	}
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	var out []string
	for _, part := range strings.Split(raw, ",") {
		clean := strings.Trim(strings.TrimSpace(part), `"'`)
		if clean != "" {
			out = append(out, clean)
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func extractFirstParagraph(body string) string {
	for _, line := range strings.Split(body, "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "```") || strings.HasPrefix(t, ">") {
			continue
		}
		if len(t) > 220 {
			return t[:217] + "..."
		}
		return t
	}
	return ""
}

func classifySkillPath(manifestPath string) (scope, agentHint string) {
	slash := filepath.ToSlash(manifestPath)
	home, _ := os.UserHomeDir()
	homeSlash := filepath.ToSlash(home)

	scope = "workspace"
	if strings.Contains(slash, "/builtin/skills/") {
		scope = "builtin"
	} else if strings.Contains(slash, "/plugins/") || strings.Contains(slash, "-plugin/") {
		scope = "plugin"
	} else if homeSlash != "" && strings.HasPrefix(slash, homeSlash+"/.") {
		scope = "user"
	}

	switch {
	case strings.Contains(slash, "/.claude/"):
		agentHint = "claude-code"
	case strings.Contains(slash, "/.gemini/") || strings.Contains(slash, "antigravity"):
		agentHint = "gemini"
	case strings.Contains(slash, "/.codex/"):
		agentHint = "codex"
	default:
		agentHint = "universal"
	}
	return scope, agentHint
}

func splitTrimmedLines(s string) []string {
	if s == "" {
		return nil
	}
	raw := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(raw))
	for _, l := range raw {
		out = append(out, strings.TrimRight(l, " \t"))
	}
	return out
}
