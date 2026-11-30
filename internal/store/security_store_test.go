package store

import (
	"path/filepath"
	"testing"
	"time"

	"chakshu/internal/event"
)

func TestSecurityEventPersistenceAndInventory(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "test_security.db")

	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	// 1. Test SecurityEvent persistence
	now := time.Now()
	evt := event.SecurityEvent{
		SchemaVersion: "1.0",
		EventID:       "evt_101",
		Timestamp:     now,
		Correlation: event.Correlation{
			SessionID: "sess_test_101",
			TraceID:   "trc_999",
		},
		Actor: event.Actor{
			AgentID:   "gemini",
			ModelName: "gemini-3.8-flash",
		},
		Action: event.ActionRecord{
			Tool:       "run_command",
			ActionType: "execute_shell",
			Status:     "success",
		},
		Security: event.SecurityContext{
			RiskScore: 30,
			Severity:  event.SeverityMedium,
			Decision:  event.DecisionDetectedViolation,
		},
		Integrity: event.IntegrityBlock{
			PreviousEventHash: "0000000000000000000000000000000000000000000000000000000000000000",
			EventHash:         "abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890",
		},
	}

	if err := st.SaveSecurityEvent(evt); err != nil {
		t.Fatalf("SaveSecurityEvent failed: %v", err)
	}

	// 2. Query back security events
	events, err := st.ListSecurityEvents("sess_test_101", 10)
	if err != nil {
		t.Fatalf("ListSecurityEvents failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].EventID != "evt_101" {
		t.Errorf("expected EventID 'evt_101', got %s", events[0].EventID)
	}
	if events[0].Security.RiskScore != 30 {
		t.Errorf("expected RiskScore 30, got %d", events[0].Security.RiskScore)
	}

	// 3. Test latest event hash
	latestHash, err := st.GetLatestEventHash()
	if err != nil {
		t.Fatalf("GetLatestEventHash failed: %v", err)
	}
	if latestHash != "abcdef1234567890abcdef1234567890abcdef1234567890abcdef1234567890" {
		t.Errorf("expected latest hash matching event, got %s", latestHash)
	}

	// 4. Test Incidents persistence
	inc := Incident{
		ID:             "inc_001",
		SessionID:      "sess_test_101",
		Title:          "Destructive Command Intercepted",
		Severity:       "CRITICAL",
		Status:         "OPEN",
		ThreatCategory: "DESTRUCTIVE_EXEC",
		Summary:        "Attempted recursive directory deletion",
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if err := st.SaveIncident(inc); err != nil {
		t.Fatalf("SaveIncident failed: %v", err)
	}

	incidents, err := st.ListIncidents(10)
	if err != nil {
		t.Fatalf("ListIncidents failed: %v", err)
	}
	if len(incidents) != 1 || incidents[0].ID != "inc_001" {
		t.Fatalf("expected incident 'inc_001', got %+v", incidents)
	}

	// 5. Test MCP Server Inventory persistence
	mcpRec := MCPServerRecord{
		ID:              "github-mcp",
		ServerName:      "github",
		Command:         "npx -y @modelcontextprotocol/server-github",
		ConfigPath:      "/tmp/claude_config.json",
		TrustStatus:     "flagged",
		EnvSecretsCount: 1,
		Flags:           []string{"Unpinned package execution", "Exposed secret: GITHUB_TOKEN"},
		EnvVars:         map[string]string{"GITHUB_TOKEN": "ghp_••••••••cdef"},
		Args:            []string{"-y", "@modelcontextprotocol/server-github"},
		Recommendations: []string{"Pin package to fixed version"},
		DiscoveredAt:    now,
		LastSeenAt:      now,
	}
	if err := st.UpsertMCPServer(mcpRec); err != nil {
		t.Fatalf("UpsertMCPServer failed: %v", err)
	}

	mcpList, err := st.ListMCPServers()
	if err != nil {
		t.Fatalf("ListMCPServers failed: %v", err)
	}
	if len(mcpList) != 1 || mcpList[0].ID != "github-mcp" {
		t.Fatalf("expected 1 MCP server, got %+v", mcpList)
	}
	if len(mcpList[0].Flags) != 2 || len(mcpList[0].Recommendations) != 1 || mcpList[0].EnvVars["GITHUB_TOKEN"] == "" {
		t.Fatalf("expected populated flags, recs, and env_vars, got %+v", mcpList[0])
	}

	// 6. Test Skill Inventory persistence
	skillRec := SkillRecord{
		ID:            "git-workflow",
		SkillName:     "git-workflow",
		ManifestPath:  "/tmp/SKILL.md",
		SHA256Hash:    "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		TrustStatus:   "verified",
		FindingsCount: 1,
		Findings:      []string{"Potentially dangerous directive"},
		DiscoveredAt:  now,
		LastSeenAt:    now,
	}
	if err := st.UpsertSkill(skillRec); err != nil {
		t.Fatalf("UpsertSkill failed: %v", err)
	}

	skillsList, err := st.ListSkills()
	if err != nil {
		t.Fatalf("ListSkills failed: %v", err)
	}
	if len(skillsList) != 1 || skillsList[0].ID != "git-workflow" {
		t.Fatalf("expected 1 skill, got %+v", skillsList)
	}
	if len(skillsList[0].Findings) != 1 {
		t.Fatalf("expected 1 finding, got %+v", skillsList[0].Findings)
	}
}
