package incident

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"chakshu/internal/event"
	"chakshu/internal/formatter"
	"chakshu/internal/store"
)

var (
	patchTargetRegex = regexp.MustCompile(`(?i)(?:Update File|Target File|File):\s*([^\r\n]+)`)
	jsonPathRegex    = regexp.MustCompile(`(?i)"(?:Path|file_path|filePath|file|target)"\s*:\s*"*([^",\r\n}]+?)"*(?:,|\r|\n|}|$)`)
	cmdTargetRegex   = regexp.MustCompile(`(?i)\b(?:cat|head|tail|less|more|nano|vim|vi|source|cp|mv|rm(?:\s+-[a-z]+)?)\s+([^\s;&|"'\x60]+)`)
)

// ExtractTargetResource extracts the modified or targeted file/path from raw input.
func ExtractTargetResource(tool, input string) string {
	normalized := strings.TrimSpace(input)

	// Clean outer single quotes from transcripts
	if (strings.HasPrefix(normalized, "'") && strings.HasSuffix(normalized, "'")) ||
		(strings.HasPrefix(normalized, "\"") && strings.HasSuffix(normalized, "\"")) {
		normalized = strings.Trim(normalized, `"'`)
	}

	// 1. Try unmarshaling clean JSON object
	cleanJSON := strings.ReplaceAll(normalized, `\"`, "")
	var parsed map[string]any
	if err := json.Unmarshal([]byte(cleanJSON), &parsed); err == nil {
		for _, k := range []string{"Path", "path", "file_path", "filePath", "file", "target_file", "target"} {
			if v, ok := parsed[k].(string); ok && v != "" {
				clean := strings.Trim(strings.TrimSpace(v), `\"' `)
				if clean != "" {
					return formatter.CollapseHome(clean)
				}
			}
		}

		// If it's a command wrapper, inspect the inner command
		for _, k := range []string{"CommandLine", "command", "cmd"} {
			if v, ok := parsed[k].(string); ok && v != "" {
				if m := cmdTargetRegex.FindStringSubmatch(v); len(m) > 1 {
					clean := strings.Trim(strings.TrimSpace(m[1]), `\"' `)
					if clean != "" {
						return formatter.CollapseHome(clean)
					}
				}
			}
		}
	}

	// 2. Diff/Patch target header (e.g. apply_patch tool)
	if m := patchTargetRegex.FindStringSubmatch(normalized); len(m) > 1 {
		p := strings.Trim(strings.TrimSpace(m[1]), `\"' `)
		if p != "" {
			return formatter.CollapseHome(p)
		}
	}

	// 3. Fallback regex on JSON path
	if m := jsonPathRegex.FindStringSubmatch(cleanJSON); len(m) > 1 {
		p := strings.Trim(strings.TrimSpace(m[1]), `\"' `)
		if p != "" {
			return formatter.CollapseHome(p)
		}
	}

	// 4. Shell command target (e.g. cat .env, rm -rf /dir)
	if m := cmdTargetRegex.FindStringSubmatch(cleanJSON); len(m) > 1 {
		p := strings.Trim(strings.TrimSpace(m[1]), `\"' `)
		if p != "" {
			return formatter.CollapseHome(p)
		}
	}

	return ""
}

// Manager aggregates policy violations and tracks incident lifecycles.
type Manager struct {
	store *store.Store
}

// NewManager creates an incident manager backed by the SQLite store.
func NewManager(st *store.Store) *Manager {
	return &Manager{store: st}
}

// IngestEvent inspects a SecurityEvent and opens or updates an incident if high/critical violations occurred.
func (m *Manager) IngestEvent(evt event.SecurityEvent) (*store.Incident, error) {
	if evt.Security.Severity != event.SeverityCritical && evt.Security.Severity != event.SeverityHigh {
		return nil, nil
	}

	sessionID := evt.Correlation.SessionID
	if sessionID == "" {
		sessionID = "unknown_session"
	}

	incID := fmt.Sprintf("inc_%s", sessionID)
	now := time.Now()

	// Extract target resource
	rawPayload := ""
	if argCmd, ok := evt.Action.ArgumentsRedacted["command"].(string); ok {
		rawPayload = argCmd
	} else if raw, ok := evt.Action.ArgumentsRedacted["raw_payload"].(string); ok {
		rawPayload = raw
	} else if b, err := json.Marshal(evt.Action.ArgumentsRedacted); err == nil {
		rawPayload = string(b)
	}

	targetResource := ExtractTargetResource(evt.Action.Tool, rawPayload)
	if targetResource == "" {
		if p, ok := evt.Action.ArgumentsRedacted["path"].(string); ok {
			targetResource = formatter.CollapseHome(strings.Trim(p, `\"' `))
		} else if p, ok := evt.Action.ArgumentsRedacted["file_path"].(string); ok {
			targetResource = formatter.CollapseHome(strings.Trim(p, `\"' `))
		}
	}

	// Construct lineage causal chain
	var lineage []string
	lineage = append(lineage, "User Intent")
	agentLabel := evt.Actor.AgentID
	if evt.Actor.ModelName != "" {
		agentLabel += " (" + evt.Actor.ModelName + ")"
	}
	lineage = append(lineage, "Agent: "+agentLabel)
	lineage = append(lineage, "Tool: "+evt.Action.Tool)
	if targetResource != "" {
		lineage = append(lineage, "Target Modified: "+targetResource)
	}
	lineage = append(lineage, "Security Rule: "+evt.Security.ThreatCategory+" ("+string(evt.Security.Severity)+")")

	// Build summary of violations
	var violationNames []string
	for _, v := range evt.Security.PolicyViolations {
		violationNames = append(violationNames, v.Name)
	}
	summaryStr := fmt.Sprintf("Triggered by %s: %s", evt.Action.Tool, strings.Join(violationNames, ", "))
	if targetResource != "" {
		summaryStr = fmt.Sprintf("Modified %s via %s: %s", targetResource, evt.Action.Tool, strings.Join(violationNames, ", "))
	}

	cleanPreview := formatter.UnwrapPayload(rawPayload)
	if len(cleanPreview) > 300 {
		cleanPreview = cleanPreview[:300] + "..."
	}

	inc := store.Incident{
		ID:             incID,
		SessionID:      sessionID,
		Title:          fmt.Sprintf("Security Incident: %s (%s)", evt.Security.ThreatCategory, evt.Security.Severity),
		Severity:       string(evt.Security.Severity),
		Status:         "OPEN",
		ThreatCategory: evt.Security.ThreatCategory,
		Summary:        summaryStr,
		TargetResource: targetResource,
		Agent:          evt.Actor.AgentID,
		Model:          evt.Actor.ModelName,
		Tool:           evt.Action.Tool,
		CWD:            evt.Action.CWD,
		Lineage:        lineage,
		PayloadPreview: cleanPreview,
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	if m.store != nil {
		if err := m.store.SaveIncident(inc); err != nil {
			return nil, err
		}
	}

	return &inc, nil
}

// ResolveIncident marks an incident as resolved with a mitigation note.
func (m *Manager) ResolveIncident(incidentID, resolutionNote string) error {
	if m.store == nil {
		return nil
	}
	incidents, err := m.store.ListIncidents(100)
	if err != nil {
		return err
	}
	for _, inc := range incidents {
		if inc.ID == incidentID {
			inc.Status = "RESOLVED"
			inc.Summary = inc.Summary + " | Resolution: " + resolutionNote
			inc.UpdatedAt = time.Now()
			return m.store.SaveIncident(inc)
		}
	}
	return fmt.Errorf("incident %s not found", incidentID)
}
