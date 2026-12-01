package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestLegacySkillInventoryMigrationAndEvaluationTables(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "legacy_eval.db")

	// Simulate an older database with minimal skill_inventory columns
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	_, err = rawDB.Exec(`
		CREATE TABLE skill_inventory (
			id TEXT PRIMARY KEY,
			skill_name TEXT,
			manifest_path TEXT,
			sha256_hash TEXT,
			trust_status TEXT,
			findings_count INTEGER,
			discovered_at TEXT,
			last_seen_at TEXT
		);
		INSERT INTO skill_inventory VALUES ('legacy-skill', 'legacy-skill', '/tmp/SKILL.md', 'h1', 'verified', 0, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
	`)
	if err != nil {
		t.Fatalf("seed legacy table: %v", err)
	}
	_ = rawDB.Close()

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open migrated DB failed: %v", err)
	}
	defer st.Close()

	skills, err := st.ListSkills()
	if err != nil || len(skills) != 1 || skills[0].ID != "legacy-skill" {
		t.Fatalf("expected migrated legacy-skill, got %+v (err=%v)", skills, err)
	}

	// Verify skill_versions persistence and idempotency
	v1, created, err := st.RecordSkillVersion(SkillVersionRecord{
		SkillID:            "legacy-skill",
		SkillName:          "legacy-skill",
		ManifestPath:       "/tmp/SKILL.md",
		ManifestHash:       "h1",
		ContentFingerprint: "fp_one",
		TrustStatus:        "verified",
	})
	if err != nil || !created || v1.RevisionNumber != 1 {
		t.Fatalf("expected created r1, got created=%v rev=%d err=%v", created, v1.RevisionNumber, err)
	}

	v1Dup, createdDup, err := st.RecordSkillVersion(SkillVersionRecord{
		SkillID:            "legacy-skill",
		SkillName:          "legacy-skill",
		ManifestPath:       "/tmp/SKILL.md",
		ManifestHash:       "h1",
		ContentFingerprint: "fp_one",
		TrustStatus:        "verified",
	})
	if err != nil || createdDup || v1Dup.ID != v1.ID {
		t.Fatalf("expected idempotent duplicate fingerprint, got created=%v id=%s err=%v", createdDup, v1Dup.ID, err)
	}
}
