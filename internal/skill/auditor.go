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

// DiscoverSkillPaths returns paths to all SKILL.md files in common global and workspace skill locations.
func DiscoverSkillPaths(workspaceRoot string) []string {
	var candidates []string

	home, err := os.UserHomeDir()
	if err == nil {
		candidates = append(candidates,
			filepath.Join(home, ".gemini", "skills"),
			filepath.Join(home, ".gemini", "antigravity-cli", "builtin", "skills"),
			filepath.Join(home, ".claude", "skills"),
			filepath.Join(home, ".codex", "skills"),
			filepath.Join(home, ".agents", "skills"),
		)
	}

	if workspaceRoot != "" {
		candidates = append(candidates,
			filepath.Join(workspaceRoot, ".agents", "skills"),
			filepath.Join(workspaceRoot, ".skills"),
			filepath.Join(workspaceRoot, "skills"),
			filepath.Join(workspaceRoot, ".claude", "skills"),
			filepath.Join(workspaceRoot, ".gemini", "skills"),
			filepath.Join(workspaceRoot, ".codex", "skills"),
		)
	}

	return DiscoverSkillPathsInRoots(candidates)
}

// DiscoverSkillPathsInRoots walks explicit candidate roots and returns deduplicated SKILL.md paths.
func DiscoverSkillPathsInRoots(roots []string) []string {
	seen := make(map[string]bool)
	var found []string
	for _, root := range roots {
		if root == "" {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.EqualFold(d.Name(), "SKILL.md") {
				clean := filepath.Clean(path)
				if !seen[clean] {
					seen[clean] = true
					found = append(found, clean)
				}
			}
			return nil
		})
	}
	return found
}

// ScanAndCatalogSkills inspects all found skills across global and workspace locations and saves records + revisions to the store.
func ScanAndCatalogSkills(st *store.Store, workspaceRoot string) ([]store.SkillRecord, error) {
	return catalogSkillManifests(st, DiscoverSkillPaths(workspaceRoot))
}

// ScanAndCatalogSkillsInRoots inspects skills solely within the given roots and records inventory + version history.
func ScanAndCatalogSkillsInRoots(st *store.Store, roots []string) ([]store.SkillRecord, error) {
	return catalogSkillManifests(st, DiscoverSkillPathsInRoots(roots))
}

func catalogSkillManifests(st *store.Store, paths []string) ([]store.SkillRecord, error) {
	var records []store.SkillRecord
	now := time.Now()
	claimedIDs := make(map[string]string) // skillID -> manifestPath in current scan

	for _, p := range paths {
		report, err := AuditSkillManifest(p)
		if err != nil {
			continue
		}
		pkg, err := ParseSkillPackage(p)
		if err != nil {
			continue
		}

		skillID := resolveSkillID(st, pkg.SkillName, p, claimedIDs)
		claimedIDs[skillID] = p

		discoveredAt := now
		changeSummary := ""
		var versionCount int
		var latestVersionID string

		if st != nil {
			if existingSkill, _ := st.GetSkillByManifestPath(p); existingSkill != nil && !existingSkill.DiscoveredAt.IsZero() {
				discoveredAt = existingSkill.DiscoveredAt
			}
			priorVersions, _ := st.ListSkillVersions(skillID)
			if len(priorVersions) > 0 {
				latest := priorVersions[0]
				if latest.ContentFingerprint != pkg.ContentFingerprint {
					changeSummary = ComputeChangeSummary(latest.Instructions, latest.CompanionFiles, pkg.Instructions, pkg.CompanionFiles)
				}
			}
			verRec, _, verErr := st.RecordSkillVersion(store.SkillVersionRecord{
				SkillID:            skillID,
				SkillName:          pkg.SkillName,
				DeclaredVersion:    pkg.DeclaredVersion,
				ManifestPath:       p,
				ManifestHash:       pkg.ManifestHash,
				ContentFingerprint: pkg.ContentFingerprint,
				Description:        pkg.Description,
				Author:             pkg.Author,
				Scope:              pkg.Scope,
				AgentHint:          pkg.AgentHint,
				Tags:               pkg.Tags,
				CompanionFiles:     pkg.CompanionFiles,
				Instructions:       pkg.Instructions,
				LineCount:          pkg.LineCount,
				ChangeSummary:      changeSummary,
				TrustStatus:        report.TrustStatus,
				Findings:           report.Findings,
				Metadata:           pkg.Metadata,
				DiscoveredAt:       now,
				LastSeenAt:         now,
			})
			if verErr == nil {
				latestVersionID = verRec.ID
			}
			allVers, _ := st.ListSkillVersions(skillID)
			versionCount = len(allVers)
		}

		rec := store.SkillRecord{
			ID:                 skillID,
			SkillName:          pkg.SkillName,
			ManifestPath:       report.ManifestPath,
			SHA256Hash:         report.SHA256Hash,
			ContentFingerprint: pkg.ContentFingerprint,
			Description:        pkg.Description,
			DeclaredVersion:    pkg.DeclaredVersion,
			Scope:              pkg.Scope,
			AgentHint:          pkg.AgentHint,
			Tags:               pkg.Tags,
			CompanionFiles:     pkg.CompanionFiles,
			LatestVersionID:    latestVersionID,
			VersionCount:       versionCount,
			TrustStatus:        report.TrustStatus,
			FindingsCount:      report.FindingsCount,
			Findings:           report.Findings,
			DiscoveredAt:       discoveredAt,
			LastSeenAt:         now,
		}

		if st != nil {
			_ = st.UpsertSkill(rec)
		}
		records = append(records, rec)
	}
	return records, nil
}

func resolveSkillID(st *store.Store, skillName, manifestPath string, claimed map[string]string) string {
	cleanPath := filepath.Clean(manifestPath)
	if st != nil {
		if byPath, _ := st.GetSkillByManifestPath(cleanPath); byPath != nil && byPath.ID != "" {
			return byPath.ID
		}
		if byID, _ := st.GetSkillByIDOrName(skillName); byID != nil && byID.ID == skillName && filepath.Clean(byID.ManifestPath) != cleanPath {
			return skillName + "-" + ShortPathHash(cleanPath)
		}
	}
	if prevPath, exists := claimed[skillName]; exists && filepath.Clean(prevPath) != cleanPath {
		return skillName + "-" + ShortPathHash(cleanPath)
	}
	return skillName
}
