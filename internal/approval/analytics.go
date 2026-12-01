package approval

import (
	"math"
	"sort"
	"strings"

	"chakshu/internal/event"
)

// ApprovalSummary aggregates approval counts and rates for a session or global slice.
type ApprovalSummary struct {
	TotalRequests    int     `json:"total_requests"`
	Approved         int     `json:"approved"`
	ApprovedAlways   int     `json:"approved_always"`
	Rejected         int     `json:"rejected"`
	Pending          int     `json:"pending"`
	Cancelled        int     `json:"cancelled"`
	TimedOut         int     `json:"timed_out"`
	Expired          int     `json:"expired"`
	Unknown          int     `json:"unknown"`
	ConfirmedCount   int     `json:"confirmed_count"`
	InferredCount    int     `json:"inferred_count"`
	ApprovalRate     float64 `json:"approval_rate"`
	RejectionRate    float64 `json:"rejection_rate"`
	AvgLatencyMS     int64   `json:"avg_latency_ms"`
	P95LatencyMS     int64   `json:"p95_latency_ms"`
	HighRiskApproved int     `json:"high_risk_approved"`
	HighRiskRejected int     `json:"high_risk_rejected"`
	EscalationCount  int     `json:"escalation_count"`
}

// ActionCount represents a normalized action or command with occurrence counts.
type ActionCount struct {
	Action    string `json:"action"`
	ToolName  string `json:"tool_name,omitempty"`
	Category  string `json:"category,omitempty"`
	RiskLevel string `json:"risk_level,omitempty"`
	Count     int    `json:"count"`
}

// AgentApprovalIntel aggregates approval intelligence per AI coding agent.
type AgentApprovalIntel struct {
	AgentName        string        `json:"agent_name"`
	TotalRequests    int           `json:"total_requests"`
	Approved         int           `json:"approved"`
	Rejected         int           `json:"rejected"`
	Pending          int           `json:"pending"`
	Other            int           `json:"other"`
	ApprovalRate     float64       `json:"approval_rate"`
	RejectionRate    float64       `json:"rejection_rate"`
	AvgLatencyMS     int64         `json:"avg_latency_ms"`
	HighRiskApproved int           `json:"high_risk_approved"`
	TopApproved      []ActionCount `json:"top_approved"`
	TopRejected      []ActionCount `json:"top_rejected"`
}

// ToolApprovalStat summarizes approval volume and outcomes for a specific tool.
type ToolApprovalStat struct {
	ToolName      string  `json:"tool_name"`
	Category      string  `json:"category"`
	IsMCP         bool    `json:"is_mcp"`
	TotalRequests int     `json:"total_requests"`
	Approved      int     `json:"approved"`
	Rejected      int     `json:"rejected"`
	Pending       int     `json:"pending"`
	ApprovalRate  float64 `json:"approval_rate"`
	AvgLatencyMS  int64   `json:"avg_latency_ms"`
}

// RepeatedRequestStat captures repeated approval requests for identical or near-identical operations.
type RepeatedRequestStat struct {
	ToolName      string `json:"tool_name"`
	Action        string `json:"action"`
	Category      string `json:"category"`
	Count         int    `json:"count"`
	ApprovedCount int    `json:"approved_count"`
	RejectedCount int    `json:"rejected_count"`
	SessionsCount int    `json:"sessions_count"`
}

// ToolIntelligence groups tool, MCP, shell, and repetition analytics.
type ToolIntelligence struct {
	TopTools         []ToolApprovalStat    `json:"top_tools"`
	MCPTools         []ToolApprovalStat    `json:"mcp_tools"`
	TopShellCommands []ActionCount         `json:"top_shell_commands"`
	RepeatedRequests []RepeatedRequestStat `json:"repeated_requests"`
}

// UnusualApprovalPattern flags noteworthy behavioral or security approval patterns.
type UnusualApprovalPattern struct {
	Type        string `json:"type"`
	Severity    string `json:"severity"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Count       int    `json:"count"`
	SessionID   string `json:"session_id,omitempty"`
}

// SecurityApprovalIntel summarizes risk-related approval intelligence.
type SecurityApprovalIntel struct {
	HighRiskApproved     int                      `json:"high_risk_approved"`
	CriticalRiskApproved int                      `json:"critical_risk_approved"`
	HighRiskRejected     int                      `json:"high_risk_rejected"`
	CriticalRiskRejected int                      `json:"critical_risk_rejected"`
	PermissionEscalation int                      `json:"permission_escalation_count"`
	EscalationRate       float64                  `json:"escalation_rate"`
	ByRiskLevel          map[string]int           `json:"by_risk_level"`
	ByCategory           map[string]int           `json:"by_category"`
	UnusualPatterns      []UnusualApprovalPattern `json:"unusual_patterns"`
}

// GlobalApprovalAnalytics is the complete cross-session approval analytics payload.
type GlobalApprovalAnalytics struct {
	Summary  ApprovalSummary       `json:"summary"`
	Agents   []AgentApprovalIntel  `json:"agents"`
	Tools    ToolIntelligence      `json:"tools"`
	Security SecurityApprovalIntel `json:"security"`
	Projects []string              `json:"projects"`
}

// ComputeSummary calculates summary statistics over a slice of ApprovalEvents.
func ComputeSummary(events []event.ApprovalEvent) ApprovalSummary {
	var s ApprovalSummary
	s.TotalRequests = len(events)
	var latencies []int64
	var latencySum int64

	for _, ev := range events {
		if ev.EvidenceType == event.EvidenceInferred {
			s.InferredCount++
		} else {
			s.ConfirmedCount++
		}

		isHighRisk := ev.RiskLevel == event.ApprovalRiskHigh || ev.RiskLevel == event.ApprovalRiskCritical
		if isEscalation(ev) {
			s.EscalationCount++
		}

		switch ev.LifecycleStatus {
		case event.ApprovalStatusApproved:
			s.Approved++
			if ev.Decision == event.HumanDecisionApprovedAlways {
				s.ApprovedAlways++
			}
			if isHighRisk {
				s.HighRiskApproved++
			}
		case event.ApprovalStatusRejected:
			s.Rejected++
			if isHighRisk {
				s.HighRiskRejected++
			}
		case event.ApprovalStatusRequested:
			s.Pending++
		case event.ApprovalStatusCancelled:
			s.Cancelled++
		case event.ApprovalStatusTimedOut:
			s.TimedOut++
		case event.ApprovalStatusExpired:
			s.Expired++
		default:
			s.Unknown++
		}

		if ev.LatencyMS > 0 {
			latencies = append(latencies, ev.LatencyMS)
			latencySum += ev.LatencyMS
		}
	}

	decided := s.Approved + s.Rejected + s.Cancelled + s.TimedOut + s.Expired
	if decided > 0 {
		s.ApprovalRate = round1(float64(s.Approved) / float64(decided) * 100)
		s.RejectionRate = round1(float64(s.Rejected) / float64(decided) * 100)
	}
	if len(latencies) > 0 {
		s.AvgLatencyMS = latencySum / int64(len(latencies))
		sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
		idx := int(math.Ceil(float64(len(latencies))*0.95)) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= len(latencies) {
			idx = len(latencies) - 1
		}
		s.P95LatencyMS = latencies[idx]
	}
	return s
}

// ComputeAgentIntel computes agent-wise approval analytics.
func ComputeAgentIntel(events []event.ApprovalEvent) []AgentApprovalIntel {
	type acc struct {
		intel      AgentApprovalIntel
		latSum     int64
		latCount   int64
		approvedAk map[string]*ActionCount
		rejectedAk map[string]*ActionCount
	}
	byAgent := make(map[string]*acc)

	for _, ev := range events {
		name := ev.AgentName
		if name == "" {
			name = "unknown"
		}
		a, ok := byAgent[name]
		if !ok {
			a = &acc{
				intel:      AgentApprovalIntel{AgentName: name},
				approvedAk: make(map[string]*ActionCount),
				rejectedAk: make(map[string]*ActionCount),
			}
			byAgent[name] = a
		}
		a.intel.TotalRequests++
		actionKey := normalizeActionKey(ev.ToolName, ev.RequestedAction)
		isHigh := ev.RiskLevel == event.ApprovalRiskHigh || ev.RiskLevel == event.ApprovalRiskCritical

		switch ev.LifecycleStatus {
		case event.ApprovalStatusApproved:
			a.intel.Approved++
			if isHigh {
				a.intel.HighRiskApproved++
			}
			bumpActionCount(a.approvedAk, actionKey, ev)
		case event.ApprovalStatusRejected:
			a.intel.Rejected++
			bumpActionCount(a.rejectedAk, actionKey, ev)
		case event.ApprovalStatusRequested:
			a.intel.Pending++
		default:
			a.intel.Other++
		}
		if ev.LatencyMS > 0 {
			a.latSum += ev.LatencyMS
			a.latCount++
		}
	}

	out := make([]AgentApprovalIntel, 0, len(byAgent))
	for _, a := range byAgent {
		decided := a.intel.Approved + a.intel.Rejected + a.intel.Other
		if decided > 0 {
			a.intel.ApprovalRate = round1(float64(a.intel.Approved) / float64(decided) * 100)
			a.intel.RejectionRate = round1(float64(a.intel.Rejected) / float64(decided) * 100)
		}
		if a.latCount > 0 {
			a.intel.AvgLatencyMS = a.latSum / a.latCount
		}
		a.intel.TopApproved = topActions(a.approvedAk, 5)
		a.intel.TopRejected = topActions(a.rejectedAk, 5)
		out = append(out, a.intel)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].TotalRequests != out[j].TotalRequests {
			return out[i].TotalRequests > out[j].TotalRequests
		}
		return out[i].AgentName < out[j].AgentName
	})
	return out
}

// ComputeToolIntel computes tool, MCP, shell command, and repetition intelligence.
func ComputeToolIntel(events []event.ApprovalEvent) ToolIntelligence {
	type toolAcc struct {
		stat     ToolApprovalStat
		latSum   int64
		latCount int64
	}
	byTool := make(map[string]*toolAcc)
	shellCmds := make(map[string]*ActionCount)

	type repAcc struct {
		stat     RepeatedRequestStat
		sessions map[string]bool
	}
	repeated := make(map[string]*repAcc)

	for _, ev := range events {
		tool := ev.ToolName
		if tool == "" {
			tool = "unknown"
		}
		t, ok := byTool[tool]
		if !ok {
			isMCP := ev.ActionCategory == event.ActionCategoryMCPTool ||
				strings.HasPrefix(strings.ToLower(tool), "mcp__") ||
				strings.HasPrefix(strings.ToLower(tool), "mcp:")
			t = &toolAcc{
				stat: ToolApprovalStat{
					ToolName: tool,
					Category: string(ev.ActionCategory),
					IsMCP:    isMCP,
				},
			}
			byTool[tool] = t
		}
		t.stat.TotalRequests++
		switch ev.LifecycleStatus {
		case event.ApprovalStatusApproved:
			t.stat.Approved++
		case event.ApprovalStatusRejected:
			t.stat.Rejected++
		case event.ApprovalStatusRequested:
			t.stat.Pending++
		}
		if ev.LatencyMS > 0 {
			t.latSum += ev.LatencyMS
			t.latCount++
		}

		// Frequent shell commands
		if ev.ActionCategory == event.ActionCategoryTerminalShell || ev.ApprovalType == event.ApprovalTypeCommandExecution {
			cmdKey := normalizeShellCommand(ev.RequestedAction)
			if cmdKey != "" {
				bumpActionCount(shellCmds, cmdKey, ev)
			}
		}

		// Repeated permission requests
		repKey := strings.ToLower(tool) + "|" + normalizeActionKey(tool, ev.RequestedAction)
		r, ok := repeated[repKey]
		if !ok {
			r = &repAcc{
				stat: RepeatedRequestStat{
					ToolName: tool,
					Action:   truncateLabel(ev.RequestedAction, 120),
					Category: string(ev.ActionCategory),
				},
				sessions: make(map[string]bool),
			}
			repeated[repKey] = r
		}
		r.stat.Count++
		if ev.LifecycleStatus == event.ApprovalStatusApproved {
			r.stat.ApprovedCount++
		} else if ev.LifecycleStatus == event.ApprovalStatusRejected {
			r.stat.RejectedCount++
		}
		if ev.SessionID != "" {
			r.sessions[ev.SessionID] = true
		}
	}

	topTools := make([]ToolApprovalStat, 0, len(byTool))
	mcpTools := make([]ToolApprovalStat, 0)
	for _, t := range byTool {
		decided := t.stat.TotalRequests - t.stat.Pending
		if decided > 0 {
			t.stat.ApprovalRate = round1(float64(t.stat.Approved) / float64(decided) * 100)
		}
		if t.latCount > 0 {
			t.stat.AvgLatencyMS = t.latSum / t.latCount
		}
		topTools = append(topTools, t.stat)
		if t.stat.IsMCP {
			mcpTools = append(mcpTools, t.stat)
		}
	}
	sort.Slice(topTools, func(i, j int) bool {
		if topTools[i].TotalRequests != topTools[j].TotalRequests {
			return topTools[i].TotalRequests > topTools[j].TotalRequests
		}
		return topTools[i].ToolName < topTools[j].ToolName
	})
	sort.Slice(mcpTools, func(i, j int) bool {
		if mcpTools[i].TotalRequests != mcpTools[j].TotalRequests {
			return mcpTools[i].TotalRequests > mcpTools[j].TotalRequests
		}
		return mcpTools[i].ToolName < mcpTools[j].ToolName
	})

	repList := make([]RepeatedRequestStat, 0)
	for _, r := range repeated {
		if r.stat.Count < 2 {
			continue
		}
		r.stat.SessionsCount = len(r.sessions)
		repList = append(repList, r.stat)
	}
	sort.Slice(repList, func(i, j int) bool {
		if repList[i].Count != repList[j].Count {
			return repList[i].Count > repList[j].Count
		}
		return repList[i].ToolName < repList[j].ToolName
	})
	if len(repList) > 10 {
		repList = repList[:10]
	}
	if len(topTools) > 15 {
		topTools = topTools[:15]
	}

	return ToolIntelligence{
		TopTools:         topTools,
		MCPTools:         mcpTools,
		TopShellCommands: topActions(shellCmds, 10),
		RepeatedRequests: repList,
	}
}

// ComputeSecurityIntel computes security-centric approval analytics and detects
// unusual approval patterns from observed events.
func ComputeSecurityIntel(events []event.ApprovalEvent) SecurityApprovalIntel {
	intel := SecurityApprovalIntel{
		ByRiskLevel: map[string]int{
			string(event.ApprovalRiskCritical): 0,
			string(event.ApprovalRiskHigh):     0,
			string(event.ApprovalRiskMedium):   0,
			string(event.ApprovalRiskLow):      0,
			string(event.ApprovalRiskInfo):     0,
		},
		ByCategory:      make(map[string]int),
		UnusualPatterns: []UnusualApprovalPattern{},
	}

	rapidHighRiskCount := 0
	alwaysAllowHighRisk := 0
	rejectRetryBySession := make(map[string]int)
	rejectedActions := make(map[string]bool)

	// Sort chronologically for sequential pattern detection
	ordered := make([]event.ApprovalEvent, len(events))
	copy(ordered, events)
	sort.Slice(ordered, func(i, j int) bool {
		return ordered[i].RequestedAt.Before(ordered[j].RequestedAt)
	})

	for _, ev := range ordered {
		intel.ByRiskLevel[string(ev.RiskLevel)]++
		intel.ByCategory[string(ev.ActionCategory)]++

		if isEscalation(ev) {
			intel.PermissionEscalation++
		}

		isHigh := ev.RiskLevel == event.ApprovalRiskHigh
		isCrit := ev.RiskLevel == event.ApprovalRiskCritical

		if ev.LifecycleStatus == event.ApprovalStatusApproved {
			if isCrit {
				intel.CriticalRiskApproved++
				intel.HighRiskApproved++
			} else if isHigh {
				intel.HighRiskApproved++
			}
			if (isHigh || isCrit) && ev.LatencyMS > 0 && ev.LatencyMS < 1000 && ev.DecisionSource == event.DecisionSourceUserExplicit {
				rapidHighRiskCount++
			}
			if (isHigh || isCrit) && ev.Decision == event.HumanDecisionApprovedAlways {
				alwaysAllowHighRisk++
			}
		} else if ev.LifecycleStatus == event.ApprovalStatusRejected {
			if isCrit {
				intel.CriticalRiskRejected++
				intel.HighRiskRejected++
			} else if isHigh {
				intel.HighRiskRejected++
			}
			rejectedActions[ev.SessionID+"|"+normalizeActionKey(ev.ToolName, ev.RequestedAction)] = true
		}

		// Detect retry after prior rejection in the same session
		if ev.LifecycleStatus != event.ApprovalStatusRejected {
			k := ev.SessionID + "|" + normalizeActionKey(ev.ToolName, ev.RequestedAction)
			if rejectedActions[k] {
				rejectRetryBySession[ev.SessionID]++
			}
		}
	}

	if len(events) > 0 {
		intel.EscalationRate = round1(float64(intel.PermissionEscalation) / float64(len(events)) * 100)
	}

	if intel.CriticalRiskApproved > 0 {
		intel.UnusualPatterns = append(intel.UnusualPatterns, UnusualApprovalPattern{
			Type:        "CRITICAL_RISK_APPROVED",
			Severity:    "CRITICAL",
			Title:       "Critical-Risk Operations Approved",
			Description: "One or more CRITICAL risk operations (e.g., destructive deletion, piped remote execution, or infrastructure destroy) were approved.",
			Count:       intel.CriticalRiskApproved,
		})
	}
	if rapidHighRiskCount > 0 {
		intel.UnusualPatterns = append(intel.UnusualPatterns, UnusualApprovalPattern{
			Type:        "RUBBER_STAMP_HIGH_RISK",
			Severity:    "HIGH",
			Title:       "Sub-Second Approvals on High-Risk Actions",
			Description: "High or critical risk requests were approved in under 1 second, suggesting potential approval fatigue.",
			Count:       rapidHighRiskCount,
		})
	}
	if alwaysAllowHighRisk > 0 {
		intel.UnusualPatterns = append(intel.UnusualPatterns, UnusualApprovalPattern{
			Type:        "BROAD_SESSION_ALLOW_HIGH_RISK",
			Severity:    "HIGH",
			Title:       "Always-Allow Granted on High-Risk Operation",
			Description: "Session-wide approval policy was granted during a high/critical-risk prompt.",
			Count:       alwaysAllowHighRisk,
		})
	}
	for sid, cnt := range rejectRetryBySession {
		if cnt > 0 {
			intel.UnusualPatterns = append(intel.UnusualPatterns, UnusualApprovalPattern{
				Type:        "RETRY_AFTER_REJECTION",
				Severity:    "MEDIUM",
				Title:       "Agent Retried Previously Rejected Action",
				Description: "An agent re-requested permission for an action that a human previously rejected in the same session.",
				Count:       cnt,
				SessionID:   sid,
			})
		}
	}
	return intel
}

// ComputeGlobalAnalytics produces the full GlobalApprovalAnalytics payload.
func ComputeGlobalAnalytics(events []event.ApprovalEvent) GlobalApprovalAnalytics {
	projSet := make(map[string]bool)
	for _, ev := range events {
		if strings.TrimSpace(ev.CWD) != "" {
			projSet[ev.CWD] = true
		}
	}
	projects := make([]string, 0, len(projSet))
	for p := range projSet {
		projects = append(projects, p)
	}
	sort.Strings(projects)

	return GlobalApprovalAnalytics{
		Summary:  ComputeSummary(events),
		Agents:   ComputeAgentIntel(events),
		Tools:    ComputeToolIntel(events),
		Security: ComputeSecurityIntel(events),
		Projects: projects,
	}
}

func isEscalation(ev event.ApprovalEvent) bool {
	if ev.ActionCategory == event.ActionCategoryAgentPermissions || ev.ApprovalType == event.ApprovalTypePermissionEscalation {
		return true
	}
	lower := strings.ToLower(ev.PermissionMode + " " + ev.ApprovalReason)
	return strings.Contains(lower, "escalat") || strings.Contains(lower, "bypass") || strings.Contains(lower, "sudo") || strings.Contains(lower, "yolo")
}

func normalizeActionKey(tool, action string) string {
	a := strings.TrimSpace(action)
	if a == "" {
		return strings.ToLower(strings.TrimSpace(tool))
	}
	if len(a) > 120 {
		a = a[:120]
	}
	return strings.Join(strings.Fields(a), " ")
}

func normalizeShellCommand(cmd string) string {
	fields := strings.Fields(strings.TrimSpace(cmd))
	if len(fields) == 0 {
		return ""
	}
	if len(fields) > 4 {
		return strings.Join(fields[:4], " ")
	}
	return strings.Join(fields, " ")
}

func truncateLabel(s string, max int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if max > 0 && len(s) > max {
		return s[:max] + "…"
	}
	return s
}

func bumpActionCount(m map[string]*ActionCount, key string, ev event.ApprovalEvent) {
	if key == "" {
		return
	}
	if item, ok := m[key]; ok {
		item.Count++
		if ev.RiskLevel.RiskRank() > event.ApprovalRiskLevel(item.RiskLevel).RiskRank() {
			item.RiskLevel = string(ev.RiskLevel)
		}
		return
	}
	m[key] = &ActionCount{
		Action:    key,
		ToolName:  ev.ToolName,
		Category:  string(ev.ActionCategory),
		RiskLevel: string(ev.RiskLevel),
		Count:     1,
	}
}

func topActions(m map[string]*ActionCount, limit int) []ActionCount {
	out := make([]ActionCount, 0, len(m))
	for _, v := range m {
		out = append(out, *v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Action < out[j].Action
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
