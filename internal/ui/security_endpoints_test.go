package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/store"
)

func TestSecurityAPIs(t *testing.T) {
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	handler := Handler(st)

	// 1. Test /api/mcp
	mcpRec := store.MCPServerRecord{
		ID:              "srv_git",
		ServerName:      "github",
		Command:         "npx -y @mcp/server-github",
		ConfigPath:      "/tmp/mcp.json",
		TrustStatus:     "flagged",
		EnvSecretsCount: 1,
		Flags:           []string{"Unpinned package execution", "Exposed secret: GITHUB_TOKEN"},
		EnvVars:         map[string]string{"GITHUB_TOKEN": "ghp_••••••••cdef"},
		Args:            []string{"-y", "@mcp/server-github"},
		Recommendations: []string{"Pin package to fixed version"},
	}
	_ = st.UpsertMCPServer(mcpRec)

	req := httptest.NewRequest("GET", "/api/mcp", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
	var servers []store.MCPServerRecord
	if err := json.Unmarshal(w.Body.Bytes(), &servers); err != nil {
		t.Fatalf("unmarshal /api/mcp response failed: %v", err)
	}
	if len(servers) != 1 || servers[0].ID != "srv_git" {
		t.Fatalf("expected srv_git, got %+v", servers)
	}
	if len(servers[0].Flags) != 2 || len(servers[0].Recommendations) != 1 || servers[0].EnvVars["GITHUB_TOKEN"] == "" {
		t.Fatalf("expected populated flags and env vars in /api/mcp, got %+v", servers[0])
	}

	// 2. Test /api/skills
	skillRec := store.SkillRecord{
		ID:            "test_skill",
		SkillName:     "test_skill",
		ManifestPath:  "/tmp/SKILL.md",
		SHA256Hash:    "abc123",
		TrustStatus:   "verified",
		FindingsCount: 1,
		Findings:      []string{"Detected directive"},
	}
	_ = st.UpsertSkill(skillRec)

	req = httptest.NewRequest("GET", "/api/skills", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
	var skills []store.SkillRecord
	if err := json.Unmarshal(w.Body.Bytes(), &skills); err != nil {
		t.Fatalf("unmarshal /api/skills response failed: %v", err)
	}
	if len(skills) != 1 || skills[0].ID != "test_skill" {
		t.Fatalf("expected test_skill, got %+v", skills)
	}
	if len(skills[0].Findings) != 1 || skills[0].Findings[0] != "Detected directive" {
		t.Fatalf("expected findings in /api/skills, got %+v", skills[0].Findings)
	}

	// 3. Test /api/incidents
	inc := store.Incident{
		ID:        "inc_test",
		SessionID: "sess_101",
		Title:     "Destructive Command",
		Severity:  "CRITICAL",
		Status:    "OPEN",
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	_ = st.SaveIncident(inc)

	req = httptest.NewRequest("GET", "/api/incidents", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
	var incidents []store.Incident
	if err := json.Unmarshal(w.Body.Bytes(), &incidents); err != nil {
		t.Fatalf("unmarshal /api/incidents response failed: %v", err)
	}
	if len(incidents) != 1 || incidents[0].ID != "inc_test" {
		t.Fatalf("expected inc_test, got %+v", incidents)
	}

	// 4. Test /api/security/events
	secEvt := event.SecurityEvent{
		EventID:   "evt_sec_1",
		Timestamp: time.Now(),
		Correlation: event.Correlation{
			SessionID: "sess_101",
		},
		Actor: event.Actor{
			AgentID: "codex",
		},
		Action: event.ActionRecord{
			Tool: "run_command",
		},
		Security: event.SecurityContext{
			Severity: event.SeverityInfo,
		},
		Integrity: event.IntegrityBlock{
			PreviousEventHash: "0000000000000000000000000000000000000000000000000000000000000000",
			EventHash:         "abcdef",
		},
	}
	_ = st.SaveSecurityEvent(secEvt)

	req = httptest.NewRequest("GET", "/api/security/events?session=sess_101", nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", w.Code)
	}
}
