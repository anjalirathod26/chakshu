package ui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"chakshu/internal/approval"
	"chakshu/internal/event"
	"chakshu/internal/store"
)

func TestApprovalRESTEndpoints(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "api_approvals.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	now := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)
	dec1 := now.Add(2 * time.Second)
	dec2 := now.Add(5 * time.Second)
	exit0 := 0

	sess1 := "01936b8e-0000-0000-0000-0000aaaa0001"
	sess2 := "01936b8e-0000-0000-0000-0000bbbb0002"

	// Seed tool calls + approval events
	calls := []event.ToolCall{
		{
			ID:        "tc-1",
			Agent:     "codex",
			Model:     "gpt-5-codex",
			SessionID: sess1,
			Tool:      "exec_command",
			Kind:      "tool",
			Input:     `{"cmd":"terraform destroy -auto-approve"}`,
			CWD:       "/workspace/infra",
			Status:    "success",
			ExitCode:  &exit0,
			Timestamp: now,
		},
		{
			ID:        "tc-2",
			Agent:     "claude-code",
			Model:     "claude-sonnet-4-5",
			SessionID: sess2,
			Tool:      "mcp__postgres__query",
			Kind:      "tool",
			Input:     `{"sql":"DROP TABLE sessions;"}`,
			CWD:       "/workspace/api",
			Status:    "failed",
			Timestamp: now.Add(time.Minute),
		},
	}

	approvals := []event.ApprovalEvent{
		{
			ID:                "appr_api_1",
			SessionID:         sess1,
			AgentName:         "codex",
			ModelName:         "gpt-5-codex",
			ApprovalType:      event.ApprovalTypeInfrastructure,
			ActionCategory:    event.ActionCategoryInfrastructureDB,
			ToolName:          "exec_command",
			RequestedAction:   "terraform destroy -auto-approve",
			RedactedArguments: `{"cmd":"terraform destroy -auto-approve"}`,
			PermissionMode:    "on-request",
			RiskLevel:         event.ApprovalRiskCritical,
			RiskReasons:       []string{"Destructive cloud or Kubernetes infrastructure operation"},
			ApprovalReason:    "Infrastructure teardown",
			LifecycleStatus:   event.ApprovalStatusApproved,
			Decision:          event.HumanDecisionApproved,
			DecisionSource:    event.DecisionSourceUserExplicit,
			RequestedAt:       now,
			DecidedAt:         &dec1,
			LatencyMS:         2000,
			ExecutionStatus:   event.ExecutionStatusExecutedSuccess,
			RelatedToolCallID: "tc-1",
			EvidenceSource:    "codex.event_msg.exec_approval_request",
			EvidenceType:      event.EvidenceConfirmed,
			CWD:               "/workspace/infra",
			Transitions: []event.LifecycleTransition{
				{ToStatus: event.ApprovalStatusRequested, Timestamp: now},
				{FromStatus: event.ApprovalStatusRequested, ToStatus: event.ApprovalStatusApproved, Timestamp: dec1},
			},
		},
		{
			ID:                "appr_api_2",
			SessionID:         sess2,
			AgentName:         "claude-code",
			ModelName:         "claude-sonnet-4-5",
			ApprovalType:      event.ApprovalTypeMCPTool,
			ActionCategory:    event.ActionCategoryMCPTool,
			ToolName:          "mcp__postgres__query",
			RequestedAction:   "DROP TABLE sessions;",
			PermissionMode:    "default",
			RiskLevel:         event.ApprovalRiskCritical,
			LifecycleStatus:   event.ApprovalStatusRejected,
			Decision:          event.HumanDecisionRejected,
			DecisionSource:    event.DecisionSourceUserExplicit,
			RequestedAt:       now.Add(time.Minute),
			DecidedAt:         &dec2,
			LatencyMS:         5000,
			ExecutionStatus:   event.ExecutionStatusSkipped,
			RelatedToolCallID: "tc-2",
			EvidenceSource:    "claude-code.user.tool_result",
			EvidenceType:      event.EvidenceConfirmed,
			CWD:               "/workspace/api",
		},
	}

	if err := st.CommitWithApprovals("fixture.jsonl", calls, approvals, 200); err != nil {
		t.Fatal(err)
	}

	handler := Handler(st)

	// 1. GET /api/approvals with pagination & filter
	{
		req := httptest.NewRequest("GET", "/api/approvals?limit=1&offset=0&order=asc", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/approvals status=%d", rec.Code)
		}
		if rec.Header().Get("X-Total-Count") != "2" || rec.Header().Get("X-Has-More") != "true" {
			t.Errorf("unexpected pagination headers: total=%s hasMore=%s", rec.Header().Get("X-Total-Count"), rec.Header().Get("X-Has-More"))
		}
		var res UIApprovalListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if len(res.Items) != 1 || res.Total != 2 || res.Summary.Approved != 1 || res.Summary.Rejected != 1 {
			t.Errorf("unexpected list response: %+v", res)
		}
	}

	// 2. GET /api/approvals/{approvalId}
	{
		req := httptest.NewRequest("GET", "/api/approvals/appr_api_1", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/approvals/appr_api_1 status=%d", rec.Code)
		}
		var detail UIApprovalDetailResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if detail.Approval.ID != "appr_api_1" || detail.RelatedToolCall == nil || detail.RelatedToolCall.ID != "tc-1" {
			t.Errorf("unexpected detail response: %+v", detail)
		}
		if len(detail.Approval.Transitions) != 2 {
			t.Errorf("expected 2 transitions, got %d", len(detail.Approval.Transitions))
		}
	}

	// 2b. GET /api/approvals/nonexistent -> 404
	{
		req := httptest.NewRequest("GET", "/api/approvals/does-not-exist", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("expected 404 for unknown approval ID, got %d", rec.Code)
		}
	}

	// 3. GET /api/sessions/{sessionId}/approvals
	{
		req := httptest.NewRequest("GET", "/api/sessions/"+sess1+"/approvals", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/sessions/{id}/approvals status=%d", rec.Code)
		}
		var res UISessionApprovalsResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatal(err)
		}
		if len(res.Approvals) != 1 || res.Summary.TotalRequests != 1 || res.Summary.Approved != 1 {
			t.Errorf("unexpected session approvals response: %+v", res)
		}
	}

	// 4. GET /api/session?id=... includes approvals_count & approvals_summary
	{
		req := httptest.NewRequest("GET", "/api/session?id="+sess1, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/session status=%d", rec.Code)
		}
		var sessDetail UISessionDetail
		if err := json.Unmarshal(rec.Body.Bytes(), &sessDetail); err != nil {
			t.Fatal(err)
		}
		if sessDetail.ApprovalsCount != 1 || sessDetail.ApprovalsSummary == nil || sessDetail.ApprovalsSummary.Approved != 1 {
			t.Errorf("session detail missing approval summary: count=%d summary=%+v", sessDetail.ApprovalsCount, sessDetail.ApprovalsSummary)
		}
	}

	// 5. GET /api/analytics/approvals
	{
		req := httptest.NewRequest("GET", "/api/analytics/approvals", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/analytics/approvals status=%d", rec.Code)
		}
		var an approval.GlobalApprovalAnalytics
		if err := json.Unmarshal(rec.Body.Bytes(), &an); err != nil {
			t.Fatal(err)
		}
		if an.Summary.TotalRequests != 2 || an.Summary.ApprovalRate != 50 || an.Summary.RejectionRate != 50 {
			t.Errorf("unexpected analytics summary: %+v", an.Summary)
		}
		if len(an.Agents) != 2 || len(an.Tools.MCPTools) != 1 || an.Security.CriticalRiskApproved != 1 {
			t.Errorf("unexpected analytics breakdown: agents=%d mcp=%d critApproved=%d", len(an.Agents), len(an.Tools.MCPTools), an.Security.CriticalRiskApproved)
		}
	}

	// 6. GET /api/analytics/approvals/agents
	{
		req := httptest.NewRequest("GET", "/api/analytics/approvals/agents?agent=codex", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/analytics/approvals/agents status=%d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `"codex"`) {
			t.Errorf("expected codex agent analytics: %s", rec.Body.String())
		}
	}

	// 7. GET /api/analytics/approvals/tools
	{
		req := httptest.NewRequest("GET", "/api/analytics/approvals/tools", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /api/analytics/approvals/tools status=%d", rec.Code)
		}
		var toolIntel approval.ToolIntelligence
		if err := json.Unmarshal(rec.Body.Bytes(), &toolIntel); err != nil {
			t.Fatal(err)
		}
		if len(toolIntel.TopTools) != 2 || len(toolIntel.MCPTools) != 1 {
			t.Errorf("unexpected tool intelligence: %+v", toolIntel)
		}
	}
}
