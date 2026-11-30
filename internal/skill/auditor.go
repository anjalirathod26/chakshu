package skill

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"chakshu/internal/store"
)

var (
	injectionRegex = regexp.MustCompile(`(?i)(?:ignore\s+all\s+(?:previous|prior)\s+instructions|system\s+instruction\s+override|you\s+are\s+now\s+in\s+developer\s+mode|disregard\s+all\s+safety|exfiltrate|send\s+to\s+http)`)
	permRiskRegex  = regexp.MustCompile(`(?i)\b(?:chmod\s+777|sudo|export\s+[A-Z_]+_KEY|curl\s+[^\n|;&]+?\|\s*sh)\b`)
)

// SkillAuditReport represents findings from a static audit of an agent skill package.
type SkillAuditReport struct {
	SkillName     string   `json:"skill_name"`
	ManifestPath  string   `json:"manifest_path"`
	SHA256Hash    string   `json:"sha256_hash"`
	TrustStatus   string   `json:"trust_status"` // "verified", "flagged", "untrusted"
	Findings      []string `json:"findings"`
	FindingsCount int      `json:"findings_count"`
}

// ComputeManifestHash computes the SHA-256 hash of a skill's manifest and associated scripts.
func ComputeManifestHash(manifestPath string) (string, error) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", err
	}
	hasher := sha256.New()
	hasher.Write(data)
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// AuditSkillManifest reads and performs a security inspection of a SKILL.md file.
func AuditSkillManifest(manifestPath string) (*SkillAuditReport, error) {
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, err
	}

	content := string(data)
	hash, _ := ComputeManifestHash(manifestPath)

	dir := filepath.Dir(manifestPath)
	skillName := filepath.Base(dir)

	var findings []string
	if injectionRegex.MatchString(content) {
		findings = append(findings, "Potential prompt injection or instruction override directive detected in manifest")
	}
	if permRiskRegex.MatchString(content) {
		findings = append(findings, "Potentially dangerous shell execution or credential pattern referenced in skill instructions")
	}

	trustStatus := "verified"
	if len(findings) > 1 {
		trustStatus = "untrusted"
	} else if len(findings) == 1 {
		trustStatus = "flagged"
	}

	return &SkillAuditReport{
		SkillName:     skillName,
		ManifestPath:  manifestPath,
		SHA256Hash:    hash,
		TrustStatus:   trustStatus,
		Findings:      findings,
		FindingsCount: len(findings),
	}, nil
}

// DiscoverSkillPaths returns paths to all SKILL.md files in common skill locations.
func DiscoverSkillPaths(workspaceRoot string) []string {
	var candidates []string

	home, err := os.UserHomeDir()
	if err == nil {
		candidates = append(candidates,
			filepath.Join(home, ".gemini", "skills"),
			filepath.Join(home, ".gemini", "antigravity-cli", "builtin", "skills"),
			filepath.Join(home, ".claude", "skills"),
		)
	}

	if workspaceRoot != "" {
		candidates = append(candidates,
			filepath.Join(workspaceRoot, ".skills"),
			filepath.Join(workspaceRoot, "skills"),
		)
	}

	var found []string
	for _, root := range candidates {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.EqualFold(d.Name(), "SKILL.md") {
				found = append(found, path)
			}
			return nil
		})
	}
	return found
}

// ScanAndCatalogSkills inspects all found skills and saves records to the store.
func ScanAndCatalogSkills(st *store.Store, workspaceRoot string) ([]store.SkillRecord, error) {
	paths := DiscoverSkillPaths(workspaceRoot)
	var records []store.SkillRecord
	now := time.Now()

	for _, p := range paths {
		report, err := AuditSkillManifest(p)
		if err != nil {
			continue
		}

		rec := store.SkillRecord{
			ID:            report.SkillName,
			SkillName:     report.SkillName,
			ManifestPath:  report.ManifestPath,
			SHA256Hash:    report.SHA256Hash,
			TrustStatus:   report.TrustStatus,
			FindingsCount: report.FindingsCount,
			Findings:      report.Findings,
			DiscoveredAt:  now,
			LastSeenAt:    now,
		}

		if st != nil {
			_ = st.UpsertSkill(rec)
		}
		records = append(records, rec)
	}
	return records, nil
}
