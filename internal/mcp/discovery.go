package mcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"chakshu/internal/store"
)

// ServerConfig represents the JSON-RPC command configuration for one MCP server.
type ServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// ConfigFile models standard Claude/Cursor mcp.json files.
type ConfigFile struct {
	MCPServers map[string]ServerConfig `json:"mcpServers"`
}

// DiscoverConfigFiles searches well-known agent directories for MCP configuration files.
func DiscoverConfigFiles(workspaceRoot string) []string {
	var candidates []string

	home, err := os.UserHomeDir()
	if err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json"),
			filepath.Join(home, ".claude", "claude_desktop_config.json"),
			filepath.Join(home, ".cursor", "mcp.json"),
			filepath.Join(home, ".config", "claude", "claude_desktop_config.json"),
		)
	}

	if workspaceRoot != "" {
		candidates = append(candidates,
			filepath.Join(workspaceRoot, ".cursor", "mcp.json"),
			filepath.Join(workspaceRoot, "mcp.json"),
			filepath.Join(workspaceRoot, ".mcp.json"),
		)
	}

	var found []string
	seen := make(map[string]bool)
	for _, path := range candidates {
		clean := filepath.Clean(path)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		if fi, err := os.Stat(clean); err == nil && !fi.IsDir() {
			found = append(found, clean)
		}
	}
	return found
}

// ScanAndCatalog inspects all found MCP config files and persists records to the store.
func ScanAndCatalog(st *store.Store, workspaceRoot string) ([]store.MCPServerRecord, error) {
	paths := DiscoverConfigFiles(workspaceRoot)
	var records []store.MCPServerRecord
	now := time.Now()

	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}

		var cfg ConfigFile
		if err := json.Unmarshal(data, &cfg); err != nil {
			continue
		}

		for serverName, sc := range cfg.MCPServers {
			fullCmd := strings.TrimSpace(sc.Command + " " + strings.Join(sc.Args, " "))
			auditRes := AuditServerDetails(sc)

			rec := store.MCPServerRecord{
				ID:              serverName,
				ServerName:      serverName,
				Command:         fullCmd,
				ConfigPath:      p,
				TrustStatus:     auditRes.TrustStatus,
				EnvSecretsCount: auditRes.EnvSecretsCount,
				Flags:           auditRes.Flags,
				EnvVars:         auditRes.EnvVars,
				Args:            sc.Args,
				Recommendations: auditRes.Recommendations,
				DiscoveredAt:    now,
				LastSeenAt:      now,
			}

			if st != nil {
				_ = st.UpsertMCPServer(rec)
			}
			records = append(records, rec)
		}
	}

	return records, nil
}
