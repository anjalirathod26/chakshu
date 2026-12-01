package ui

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"chakshu/internal/approval"
	"chakshu/internal/audit"
	"chakshu/internal/event"
	"chakshu/internal/formatter"
	"chakshu/internal/store"
	"chakshu/internal/watcher"
)

var (
	approvalBackfillMu   sync.Mutex
	approvalBackfillDone = map[*store.Store]bool{}
)

// ensureApprovalsBackfilled automatically backfills approvals from already-tracked
// transcripts once per store when approval_events is empty (e.g. upgraded DBs),
// or immediately when force=true.
func ensureApprovalsBackfilled(st *store.Store, force bool) {
	if !force {
		approvalBackfillMu.Lock()
		done := approvalBackfillDone[st]
		approvalBackfillMu.Unlock()
		if done {
			return
		}
		if cnt, err := st.ApprovalCount(); err == nil && cnt > 0 {
			approvalBackfillMu.Lock()
			approvalBackfillDone[st] = true
			approvalBackfillMu.Unlock()
			return
		}
	}
	approvalBackfillMu.Lock()
	defer approvalBackfillMu.Unlock()
	if !force && approvalBackfillDone[st] {
		return
	}
	watcher.BackfillTrackedApprovals(st)
	approvalBackfillDone[st] = true
}

// UIApprovalListResponse is returned by GET /api/approvals.
type UIApprovalListResponse struct {
	Items   []event.ApprovalEvent    `json:"items"`
	Total   int                      `json:"total"`
	HasMore bool                     `json:"has_more"`
	Summary approval.ApprovalSummary `json:"summary"`
}

// UISessionApprovalsResponse is returned by GET /api/sessions/{sessionId}/approvals.
type UISessionApprovalsResponse struct {
	SessionID string                   `json:"session_id"`
	Summary   approval.ApprovalSummary `json:"summary"`
	Approvals []event.ApprovalEvent    `json:"approvals"`
}

// UIApprovalDetailResponse is returned by GET /api/approvals/{approvalId}.
type UIApprovalDetailResponse struct {
	Approval                event.ApprovalEvent      `json:"approval"`
	ShortSessionID          string                   `json:"short_session_id"`
	RelatedToolCall         *UICall                  `json:"related_tool_call,omitempty"`
	RelatedSecurityFindings []audit.RiskReport       `json:"related_security_findings"`
	RelatedCredentials      []audit.CredentialAccess `json:"related_credentials"`
}

func registerApprovalRoutes(mux *http.ServeMux, st *store.Store) {
	// GET /api/approvals
	mux.HandleFunc("/api/approvals", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		refresh(st)
		ensureApprovalsBackfilled(st, r.URL.Query().Get("scan") == "true")
		filter := parseApprovalFilter(r.URL.Query())
		if filter.Limit <= 0 {
			filter.Limit = 100
		}

		items, total, err := st.ListApprovalEvents(filter)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if items == nil {
			items = []event.ApprovalEvent{}
		}

		// Compute summary across all matching items (unpaginated)
		summaryFilter := filter
		summaryFilter.Limit = 0
		summaryFilter.Offset = 0
		allMatching, _, _ := st.ListApprovalEvents(summaryFilter)
		summary := approval.ComputeSummary(allMatching)

		opts := formatter.DefaultOptions()
		for i := range items {
			items[i] = sanitizeApprovalForUI(items[i], opts)
		}

		hasMore := total > filter.Offset+len(items)
		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		w.Header().Set("X-Has-More", strconv.FormatBool(hasMore))
		writeJSON(w, UIApprovalListResponse{
			Items:   items,
			Total:   total,
			HasMore: hasMore,
			Summary: summary,
		})
	})

	// GET /api/approvals/{approvalId}
	mux.HandleFunc("/api/approvals/{approvalId}", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		refresh(st)
		id := r.PathValue("approvalId")
		if id == "" {
			http.Error(w, "missing approval id", http.StatusBadRequest)
			return
		}
		ev, err := st.GetApprovalEvent(id)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if ev == nil {
			http.Error(w, "approval event not found", http.StatusNotFound)
			return
		}

		now := time.Now()
		opts := formatter.DefaultOptions()
		sanitized := sanitizeApprovalForUI(*ev, opts)

		resp := UIApprovalDetailResponse{
			Approval:                sanitized,
			ShortSessionID:          formatter.ShortSessionID(sanitized.SessionID),
			RelatedSecurityFindings: []audit.RiskReport{},
			RelatedCredentials:      []audit.CredentialAccess{},
		}

		if ev.RelatedToolCallID != "" {
			if tc, err := st.GetToolCallByID(ev.RelatedToolCallID); err == nil && tc != nil {
				uiCall := toUICall(*tc, now, opts)
				// Ensure tool call input/output are safely redacted for approval detail view
				uiCall.Input = approval.RedactText(uiCall.Input, 2000)
				uiCall.UnwrappedPayload = approval.RedactText(uiCall.UnwrappedPayload, 1000)
				uiCall.Output = approval.RedactText(uiCall.Output, 2000)
				resp.RelatedToolCall = &uiCall
				resp.RelatedSecurityFindings = audit.AnalyzeCall(*tc)
				resp.RelatedCredentials = audit.CredentialAccesses(*tc)
			}
		}

		if len(resp.RelatedSecurityFindings) == 0 && ev.RequestedAction != "" {
			resp.RelatedSecurityFindings = audit.AnalyzeCall(event.ToolCall{
				Tool:  ev.ToolName,
				Kind:  "tool",
				Input: ev.RequestedAction,
				CWD:   ev.CWD,
			})
		}
		if resp.RelatedSecurityFindings == nil {
			resp.RelatedSecurityFindings = []audit.RiskReport{}
		}
		if resp.RelatedCredentials == nil {
			resp.RelatedCredentials = []audit.CredentialAccess{}
		}
		for i := range resp.RelatedCredentials {
			resp.RelatedCredentials[i].Snippet = formatter.CollapseHomeWith(resp.RelatedCredentials[i].Snippet, opts.HomeDir)
		}

		writeJSON(w, resp)
	})

	// GET /api/sessions/{sessionId}/approvals
	mux.HandleFunc("/api/sessions/{sessionId}/approvals", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		refresh(st)
		ensureApprovalsBackfilled(st, r.URL.Query().Get("scan") == "true")
		sid := r.PathValue("sessionId")
		if sid == "" {
			http.Error(w, "missing session id", http.StatusBadRequest)
			return
		}
		if decoded, err := url.PathUnescape(sid); err == nil && decoded != "" {
			sid = decoded
		}

		filter := parseApprovalFilter(r.URL.Query())
		filter.SessionID = sid
		if filter.Order == "" {
			filter.Order = "asc"
		}

		items, total, err := st.ListApprovalEvents(filter)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if items == nil {
			items = []event.ApprovalEvent{}
		}

		// Summary always reflects full session approvals
		allSessionApprovals, _ := st.ApprovalsBySession(sid)
		summary := approval.ComputeSummary(allSessionApprovals)

		opts := formatter.DefaultOptions()
		for i := range items {
			items[i] = sanitizeApprovalForUI(items[i], opts)
		}

		w.Header().Set("X-Total-Count", strconv.Itoa(total))
		writeJSON(w, UISessionApprovalsResponse{
			SessionID: sid,
			Summary:   summary,
			Approvals: items,
		})
	})

	// GET /api/analytics/approvals
	mux.HandleFunc("/api/analytics/approvals", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		refresh(st)
		ensureApprovalsBackfilled(st, r.URL.Query().Get("scan") == "true")
		filter := parseApprovalFilter(r.URL.Query())
		filter.Limit = 0
		filter.Offset = 0
		items, _, err := st.ListApprovalEvents(filter)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, approval.ComputeGlobalAnalytics(items))
	})

	// GET /api/analytics/approvals/agents
	mux.HandleFunc("/api/analytics/approvals/agents", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		refresh(st)
		ensureApprovalsBackfilled(st, r.URL.Query().Get("scan") == "true")
		filter := parseApprovalFilter(r.URL.Query())
		filter.Limit = 0
		filter.Offset = 0
		items, _, err := st.ListApprovalEvents(filter)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, map[string]any{
			"agents":  approval.ComputeAgentIntel(items),
			"summary": approval.ComputeSummary(items),
		})
	})

	// GET /api/analytics/approvals/tools
	mux.HandleFunc("/api/analytics/approvals/tools", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		refresh(st)
		ensureApprovalsBackfilled(st, r.URL.Query().Get("scan") == "true")
		filter := parseApprovalFilter(r.URL.Query())
		filter.Limit = 0
		filter.Offset = 0
		items, _, err := st.ListApprovalEvents(filter)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, approval.ComputeToolIntel(items))
	})
}

func parseApprovalFilter(q url.Values) store.ApprovalFilter {
	f := store.ApprovalFilter{
		SessionID:       strings.TrimSpace(q.Get("session")),
		Agent:           strings.TrimSpace(q.Get("agent")),
		ActionCategory:  strings.TrimSpace(q.Get("category")),
		ApprovalType:    strings.TrimSpace(q.Get("approval_type")),
		Decision:        strings.TrimSpace(q.Get("decision")),
		LifecycleStatus: strings.TrimSpace(q.Get("status")),
		RiskLevel:       strings.TrimSpace(q.Get("risk")),
		ToolName:        strings.TrimSpace(q.Get("tool")),
		Project:         strings.TrimSpace(q.Get("project")),
		Search:          strings.TrimSpace(q.Get("q")),
		SortBy:          strings.TrimSpace(q.Get("sort")),
		Order:           strings.TrimSpace(q.Get("order")),
	}
	if l, err := strconv.Atoi(q.Get("limit")); err == nil && l > 0 {
		f.Limit = l
	}
	if o, err := strconv.Atoi(q.Get("offset")); err == nil && o >= 0 {
		f.Offset = o
	}
	if fromStr := strings.TrimSpace(q.Get("from")); fromStr != "" {
		f.From = parseDateParam(fromStr, false)
	}
	if toStr := strings.TrimSpace(q.Get("to")); toStr != "" {
		f.To = parseDateParam(toStr, true)
	}
	return f
}

func parseDateParam(s string, endOfDay bool) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		if endOfDay {
			return t.UTC().Add(24*time.Hour - time.Nanosecond)
		}
		return t.UTC()
	}
	return time.Time{}
}

func sanitizeApprovalForUI(ev event.ApprovalEvent, opts formatter.FormatOptions) event.ApprovalEvent {
	ev.RequestedAction = approval.RedactText(ev.RequestedAction, 500)
	ev.RedactedArguments = approval.RedactJSON(ev.RedactedArguments, 1500)
	ev.ApprovalReason = approval.RedactText(ev.ApprovalReason, 400)
	ev.RawEvidence = approval.RedactText(ev.RawEvidence, 600)
	ev.CWD = formatter.CollapseHomeWith(ev.CWD, opts.HomeDir)
	ev.SourcePath = formatter.CollapseHomeWith(ev.SourcePath, opts.HomeDir)
	if ev.RiskReasons == nil {
		ev.RiskReasons = []string{}
	}
	if ev.Transitions == nil {
		ev.Transitions = []event.LifecycleTransition{}
	}
	return ev
}
