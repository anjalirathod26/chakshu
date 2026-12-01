export interface UICall {
  id: string;
  agent: string;
  model?: string;
  session_id: string;
  short_session_id: string;
  tool: string;
  kind: string;
  underlying_tool?: string;
  status: string;
  exit_code?: number;
  duration_ms: number;
  timestamp: string;
  cwd: string;
  input: string;
  unwrapped_payload: string;
  output?: string;
  risks?: string[];
  risk_level?: string;
  credential_accesses?: CredentialAccess[];
  tokens?: number;
  input_tokens?: number;
  output_tokens?: number;
}

export interface AgentStats {
  Name: string;
  TotalCalls: number;
  SuccessCalls: number;
  FailedCalls: number;
  TotalDuration: number;
}

export interface ModelStat {
  model: string;
  agent: string;
  total_calls: number;
  call_percentage: number;
  input_tokens: number;
  output_tokens: number;
  total_tokens: number;
  duration_ms: number;
  estimated_cost: number;
}

export interface Summary {
  TotalCalls: number;
  CompletedCalls: number;
  PendingCalls: number;
  StaleCalls: number;
  SuccessCalls: number;
  FailedCalls: number;
  FailureRate: number;
  TotalDuration: number; // nanoseconds in Go
  AvgDuration: number;   // nanoseconds in Go
  Agents: Record<string, AgentStats>;
  Models?: Record<string, ModelStat>;
  KindCounts: Record<string, number>;
  ToolCounts: Record<string, number>;
  RisksDetected: number;
  CriticalRisks: number;
  HighRisks: number;
  MediumRisks: number;
  LowRisks: number;
  FirstCall: string;
  LastCall: string;
}

export interface SessionSummary {
  session_id: string;
  short_session_id: string;
  agent: string;
  primary_model?: string;
  models?: string[];
  title?: string;
  start_time: string;
  end_time: string;
  wall_duration_ms: number;
  active_duration_ms: number;
  total_calls: number;
  message_count?: number;
  completed_calls: number;
  failed_calls: number;
  pending_calls: number;
  success_rate: number;
  risks_count: number;
  cwd: string;
  last_tool: string;
  status: 'active' | 'completed' | 'failed' | 'risk' | string;
  is_active?: boolean;
  input_tokens?: number;
  output_tokens?: number;
  total_tokens?: number;
  tokens_estimated?: boolean;
  estimated_cost?: number;
}

export interface ToolStat {
  tool: string;
  count: number;
  failures: number;
  duration_ms: number;
  avg_ms: number;
  input_tokens?: number;
  output_tokens?: number;
  total_tokens?: number;
}

export interface SessionDetail {
  summary: SessionSummary;
  models?: ModelStat[];
  tools: ToolStat[];
  calls: UICall[];
  files: string[];
  risks: string[];
  credential_accesses?: CredentialAccess[];
  memory?: SessionMemoryDetail;
  approvals_summary?: ApprovalSummary;
  approvals_count?: number;
}

export interface CredentialAccess {
  variable: string;
  tool: string;
  kind: string;
  call_id?: string;
  timestamp: string;
  status: string;
  access_type: string;
  redacted_value: string;
  snippet: string;
  type?: string;
}

export interface UIMeta {
  total_events: number;
  server_time: string;
  active_window_sec: number;
  daemon_running: boolean;
}

export interface CallsFilterParams {
  limit?: number;
  offset?: number;
  session?: string;
  agent?: string;
  model?: string;
  status?: string;
  kind?: string;
  messages?: boolean;
  q?: string;
  order?: 'asc' | 'desc';
}

export interface CallsResult {
  calls: UICall[];
  total: number;
  hasMore: boolean;
}

export interface MCPServerRecord {
  id: string;
  server_name: string;
  command: string;
  config_path: string;
  trust_status: 'verified' | 'flagged' | 'untrusted';
  env_secrets_count: number;
  flags?: string[];
  env_vars?: Record<string, string>;
  args?: string[];
  recommendations?: string[];
  discovered_at: string;
  last_seen_at: string;
}

export interface SkillRecord {
  id: string;
  skill_name: string;
  manifest_path: string;
  sha256_hash: string;
  trust_status: 'verified' | 'flagged' | 'untrusted';
  findings_count: number;
  findings?: string[];
  discovered_at: string;
  last_seen_at: string;
}

export interface Incident {
  id: string;
  session_id: string;
  title: string;
  severity: 'CRITICAL' | 'HIGH' | 'MEDIUM' | 'LOW';
  status: 'OPEN' | 'INVESTIGATING' | 'MITIGATED' | 'RESOLVED';
  threat_category: string;
  summary: string;
  target_resource?: string;
  agent?: string;
  model?: string;
  tool?: string;
  cwd?: string;
  lineage?: string[];
  payload_preview?: string;
  created_at: string;
  updated_at: string;
}

export interface AgentProcess {
  pid: number;
  agent: string;
  name: string;
  command: string;
  rss_mb?: number;
  vsz_mb?: number;
  memory_percent?: number;
  memory_status?: 'normal' | 'elevated' | 'leak_warning' | string;
}

export interface ContextSaturationReport {
  model: string;
  context_capacity_tokens: number;
  current_context_tokens: number;
  peak_context_tokens: number;
  utilization_percent: number;
  status: 'optimal' | 'elevated' | 'critical' | string;
  turns_to_exhaustion: number;
  compaction_events_count: number;
  estimated_tokens: boolean;
}

export interface MemoryTrajectoryPoint {
  step_index: number;
  call_id: string;
  timestamp: string;
  tool: string;
  turn_tokens: number;
  cumulative_tokens: number;
  is_spike: boolean;
  spike_reason?: string;
}

export interface MemoryComposition {
  tool_output_tokens: number;
  tool_output_percent: number;
  rules_system_tokens: number;
  rules_system_percent: number;
  user_prompt_tokens: number;
  user_prompt_percent: number;
  agent_output_tokens: number;
  agent_output_percent: number;
  total_tokens: number;
}

export interface MemoryBankItem {
  id: string;
  name: string;
  source_path: string;
  scope: 'workspace' | 'global' | string;
  agent_target: string;
  token_count: number;
  line_count: number;
  token_tax_per_100_turns: number;
  last_modified: string;
  rule_categories?: string[];
  audit_status: 'verified' | 'flagged' | string;
  audit_findings?: string[];
}

export interface SessionMemoryDetail {
  session_id: string;
  context_report: ContextSaturationReport;
  trajectory?: MemoryTrajectoryPoint[];
  composition?: MemoryComposition;
  bloat_hotspots?: MemoryTrajectoryPoint[];
  persistent_rules?: MemoryBankItem[];
  total_rule_tokens: number;
  total_rule_tax_usd: number;
}

export interface GlobalMemoryOverview {
  persistent_memory_bank: MemoryBankItem[];
  total_memory_files: number;
  total_memory_tokens: number;
  total_memory_tax_usd: number;
  flagged_memory_files: number;
  active_processes_count: number;
  total_process_rss_mb: number;
}

export interface PluginCapabilities {
  skills: string[];
  rules: string[];
  mcp_servers: string[];
  hooks: string[];
}

export interface PluginRecord {
  id: string;
  plugin_name: string;
  display_name: string;
  version: string;
  author: string;
  description: string;
  agent: string;
  manifest_path: string;
  install_path: string;
  enabled: boolean;
  trust_status: 'verified' | 'flagged' | 'untrusted';
  skills_count: number;
  mcp_servers_count: number;
  rules_count: number;
  hooks_count: number;
  capabilities: string; // JSON string of PluginCapabilities
  findings_count: number;
  findings?: string[];
  sha256_hash: string;
  discovered_at: string;
  last_seen_at: string;
}

export type ApprovalRiskLevel = 'INFO' | 'LOW' | 'MEDIUM' | 'HIGH' | 'CRITICAL' | string;
export type ApprovalLifecycleStatus =
  | 'REQUESTED'
  | 'APPROVED'
  | 'REJECTED'
  | 'CANCELLED'
  | 'TIMED_OUT'
  | 'EXPIRED'
  | 'UNKNOWN'
  | string;
export type HumanDecision =
  | 'APPROVED'
  | 'APPROVED_ALWAYS'
  | 'REJECTED'
  | 'CANCELLED'
  | 'TIMED_OUT'
  | 'EXPIRED'
  | 'PENDING'
  | 'UNKNOWN'
  | string;

export interface LifecycleTransition {
  from_status?: string;
  to_status: string;
  timestamp: string;
  source?: string;
  note?: string;
}

export interface ApprovalEvent {
  id: string;
  session_id: string;
  agent_name: string;
  model_name?: string;
  approval_type: string;
  action_category: string;
  tool_name: string;
  requested_action: string;
  redacted_arguments?: string;
  target_resource?: string;
  permission_mode?: string;
  risk_level: ApprovalRiskLevel;
  risk_reasons?: string[];
  approval_reason?: string;
  policy_reference?: string;
  lifecycle_status: ApprovalLifecycleStatus;
  decision: HumanDecision;
  decision_source: string;
  requested_at: string;
  decided_at?: string;
  executed_at?: string;
  latency_ms?: number;
  execution_status: string;
  related_event_id?: string;
  related_tool_call_id?: string;
  request_id?: string;
  evidence_source: string;
  evidence_type: 'CONFIRMED' | 'INFERRED' | string;
  raw_evidence?: string;
  cwd?: string;
  source_path?: string;
  transitions?: LifecycleTransition[];
  metadata?: Record<string, any>;
}

export interface ApprovalSummary {
  total_requests: number;
  approved: number;
  approved_always: number;
  rejected: number;
  pending: number;
  cancelled: number;
  timed_out: number;
  expired: number;
  unknown: number;
  confirmed_count: number;
  inferred_count: number;
  approval_rate: number;
  rejection_rate: number;
  avg_latency_ms: number;
  p95_latency_ms: number;
  high_risk_approved: number;
  high_risk_rejected: number;
  escalation_count: number;
}

export interface ApprovalListResponse {
  items: ApprovalEvent[];
  total: number;
  has_more: boolean;
  summary: ApprovalSummary;
}

export interface SessionApprovalsResponse {
  session_id: string;
  summary: ApprovalSummary;
  approvals: ApprovalEvent[];
}

export interface RiskReport {
  level: string;
  category: string;
  description: string;
}

export interface ApprovalDetailResponse {
  approval: ApprovalEvent;
  short_session_id: string;
  related_tool_call?: UICall;
  related_security_findings: RiskReport[];
  related_credentials: CredentialAccess[];
}

export interface ActionCount {
  action: string;
  tool_name?: string;
  category?: string;
  risk_level?: string;
  count: number;
}

export interface AgentApprovalIntel {
  agent_name: string;
  total_requests: number;
  approved: number;
  rejected: number;
  pending: number;
  other: number;
  approval_rate: number;
  rejection_rate: number;
  avg_latency_ms: number;
  high_risk_approved: number;
  top_approved: ActionCount[];
  top_rejected: ActionCount[];
}

export interface ToolApprovalStat {
  tool_name: string;
  category: string;
  is_mcp: boolean;
  total_requests: number;
  approved: number;
  rejected: number;
  pending: number;
  approval_rate: number;
  avg_latency_ms: number;
}

export interface RepeatedRequestStat {
  tool_name: string;
  action: string;
  category: string;
  count: number;
  approved_count: number;
  rejected_count: number;
  sessions_count: number;
}

export interface ToolIntelligence {
  top_tools: ToolApprovalStat[];
  mcp_tools: ToolApprovalStat[];
  top_shell_commands: ActionCount[];
  repeated_requests: RepeatedRequestStat[];
}

export interface UnusualApprovalPattern {
  type: string;
  severity: string;
  title: string;
  description: string;
  count: number;
  session_id?: string;
}

export interface SecurityApprovalIntel {
  high_risk_approved: number;
  critical_risk_approved: number;
  high_risk_rejected: number;
  critical_risk_rejected: number;
  permission_escalation_count: number;
  escalation_rate: number;
  by_risk_level: Record<string, number>;
  by_category: Record<string, number>;
  unusual_patterns: UnusualApprovalPattern[];
}

export interface GlobalApprovalAnalytics {
  summary: ApprovalSummary;
  agents: AgentApprovalIntel[];
  tools: ToolIntelligence;
  security: SecurityApprovalIntel;
  projects: string[];
}

export interface ApprovalFilterParams {
  session?: string;
  agent?: string;
  category?: string;
  decision?: string;
  status?: string;
  risk?: string;
  tool?: string;
  project?: string;
  from?: string;
  to?: string;
  q?: string;
  sort?: string;
  order?: 'asc' | 'desc';
  limit?: number;
  offset?: number;
}
