'use client';

import React, { useState } from 'react';
import { SessionMemoryDetail, UICall } from '../lib/types';
import { formatTokens, formatCost, collapseHome } from '../lib/format';
import {
  Brain,
  Cpu,
  Zap,
  AlertTriangle,
  CheckCircle2,
  TrendingUp,
  Flame,
  FileCode,
  ShieldCheck,
  ShieldAlert,
  Compass,
  Layers,
  ArrowRight,
  Info,
} from 'lucide-react';

interface MemoryDetailViewProps {
  memory?: SessionMemoryDetail;
  calls: UICall[];
  agent: string;
  primaryModel?: string;
}

export const MemoryDetailView: React.FC<MemoryDetailViewProps> = ({
  memory,
  calls,
  agent,
  primaryModel,
}) => {
  const [selectedTrajectoryStep, setSelectedTrajectoryStep] = useState<number | null>(null);

  if (!memory || !memory.context_report) {
    return (
      <div className="session-empty-selection" style={{ padding: '40px 20px', textAlign: 'center' }}>
        <Brain size={36} className="text-muted" style={{ opacity: 0.5, marginBottom: 12 }} />
        <div className="empty-title">Memory Metrics Initializing</div>
        <div className="empty-desc">
          Telemetry data for this session is being analyzed. Tool calls will generate context trajectory and working memory metrics automatically.
        </div>
      </div>
    );
  }

  const context_report = memory.context_report;
  const trajectory = memory.trajectory || [];
  const bloat_hotspots = memory.bloat_hotspots || [];
  const persistent_rules = memory.persistent_rules || [];
  const composition = memory.composition || {
    tool_output_tokens: 0,
    tool_output_percent: 0,
    rules_system_tokens: 0,
    rules_system_percent: 0,
    user_prompt_tokens: 0,
    user_prompt_percent: 0,
    agent_output_tokens: 0,
    agent_output_percent: 0,
    total_tokens: 0,
  };

  const saturation = context_report.utilization_percent || 0;
  const isCritical = context_report.status === 'critical' || saturation >= 75;
  const isElevated = context_report.status === 'elevated' || (saturation >= 50 && saturation < 75);

  const saturationColor = isCritical ? 'var(--danger)' : isElevated ? 'var(--warn)' : 'var(--success)';
  const saturationBg = isCritical ? 'var(--danger-subtle)' : isElevated ? 'var(--warn-subtle)' : 'var(--success-subtle)';

  // Calculate maximum trajectory tokens for sparkline height normalization
  const maxTrajectory = Math.max(
    context_report.context_capacity_tokens || 100000,
    ...(trajectory.length > 0 ? trajectory.map((t) => t.cumulative_tokens || 0) : [0])
  );

  return (
    <div className="memory-analytics-view" style={{ display: 'flex', flexDirection: 'column', gap: '20px', padding: '16px 0' }}>
      {/* 1. Context Saturation & Health Banner */}
      <div
        className="memory-card"
        style={{
          background: 'var(--card-bg)',
          border: '1px solid var(--border)',
          borderRadius: '12px',
          padding: '20px',
          boxShadow: '0 2px 8px rgba(0,0,0,0.1)',
        }}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <div
              style={{
                width: 34,
                height: 34,
                borderRadius: 8,
                background: saturationBg,
                color: saturationColor,
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'center',
              }}
            >
              <Brain size={18} />
            </div>
            <div>
              <div style={{ fontSize: 16, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8 }}>
                Working Context Window Saturation
                <span
                  style={{
                    fontSize: 11,
                    padding: '2px 8px',
                    borderRadius: 12,
                    fontWeight: 600,
                    background: saturationBg,
                    color: saturationColor,
                  }}
                >
                  {isCritical ? 'Critical Fatigue' : isElevated ? 'Elevated Pressure' : 'Optimal Capacity'}
                </span>
                {context_report.estimated_tokens ? (
                  <span className="badge-subtle">~Estimated</span>
                ) : (
                  <span className="badge-subtle text-success">API Measured</span>
                )}
              </div>
              <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
                Target Model: <b style={{ color: 'var(--text)' }}>{context_report.model || primaryModel || agent}</b> • Context Window Limit: <b>{formatTokens(context_report.context_capacity_tokens)}</b>
              </div>
            </div>
          </div>

          <div style={{ textAlign: 'right' }}>
            <div style={{ fontSize: 22, fontWeight: 800, color: saturationColor }}>
              {saturation.toFixed(1)}%
            </div>
            <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
              {formatTokens(context_report.current_context_tokens)} used
            </div>
          </div>
        </div>

        {/* Progress Gauge */}
        <div style={{ width: '100%', height: 10, background: 'var(--border)', borderRadius: 6, overflow: 'hidden', position: 'relative', marginBottom: 12 }}>
          <div
            style={{
              width: `${Math.min(100, Math.max(2, saturation))}%`,
              height: '100%',
              background: saturationColor,
              borderRadius: 6,
              transition: 'width 0.4s ease',
            }}
          />
        </div>

        {/* Metrics Grid */}
        <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(160px, 1fr))', gap: 12, marginTop: 14 }}>
          <div style={{ background: 'var(--bg-secondary)', padding: '10px 14px', borderRadius: 8 }}>
            <div style={{ fontSize: 11, color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600 }}>Peak Context</div>
            <div style={{ fontSize: 15, fontWeight: 700, marginTop: 2 }}>{formatTokens(context_report.peak_context_tokens)}</div>
            <div style={{ fontSize: 11, color: 'var(--text-dim)' }}>Highest turn memory</div>
          </div>
          <div style={{ background: 'var(--bg-secondary)', padding: '10px 14px', borderRadius: 8 }}>
            <div style={{ fontSize: 11, color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600 }}>Turns to Exhaustion</div>
            <div style={{ fontSize: 15, fontWeight: 700, marginTop: 2, color: isCritical ? 'var(--danger)' : 'var(--text)' }}>
              {context_report.turns_to_exhaustion >= 0 ? `~${context_report.turns_to_exhaustion} turns` : 'Full Headroom'}
            </div>
            <div style={{ fontSize: 11, color: 'var(--text-dim)' }}>At current consumption rate</div>
          </div>
          <div style={{ background: 'var(--bg-secondary)', padding: '10px 14px', borderRadius: 8 }}>
            <div style={{ fontSize: 11, color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600 }}>Compaction Events</div>
            <div style={{ fontSize: 15, fontWeight: 700, marginTop: 2, color: context_report.compaction_events_count > 0 ? 'var(--accent)' : 'var(--text)' }}>
              {context_report.compaction_events_count} detected
            </div>
            <div style={{ fontSize: 11, color: 'var(--text-dim)' }}>Context sliding window resets</div>
          </div>
          <div style={{ background: 'var(--bg-secondary)', padding: '10px 14px', borderRadius: 8 }}>
            <div style={{ fontSize: 11, color: 'var(--text-muted)', textTransform: 'uppercase', fontWeight: 600 }}>Persistent Rules Tax</div>
            <div style={{ fontSize: 15, fontWeight: 700, marginTop: 2, color: 'var(--warn)' }}>
              {formatCost(memory.total_rule_tax_usd)} <span style={{ fontSize: 11, fontWeight: 500 }}>/ 100 turns</span>
            </div>
            <div style={{ fontSize: 11, color: 'var(--text-dim)' }}>{formatTokens(memory.total_rule_tokens)} persistent tokens</div>
          </div>
        </div>
      </div>

      {/* 2. Trajectory Timeline & Composition Row */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(320px, 1fr))', gap: 20 }}>
        {/* Context Composition Breakdown */}
        <div
          className="memory-card"
          style={{
            background: 'var(--card-bg)',
            border: '1px solid var(--border)',
            borderRadius: '12px',
            padding: '20px',
          }}
        >
          <div style={{ fontSize: 15, fontWeight: 700, marginBottom: 14, display: 'flex', alignItems: 'center', gap: 8 }}>
            <Layers size={16} className="text-accent" />
            Working Memory Composition
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            {/* Tool Payloads */}
            <div>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                <span style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span style={{ width: 10, height: 10, borderRadius: 2, background: 'var(--accent)' }} />
                  Tool Outputs & File Ingestions
                </span>
                <b>{formatTokens(composition.tool_output_tokens)} ({composition.tool_output_percent}%)</b>
              </div>
              <div style={{ height: 6, background: 'var(--border)', borderRadius: 3, overflow: 'hidden' }}>
                <div style={{ width: `${composition.tool_output_percent}%`, height: '100%', background: 'var(--accent)' }} />
              </div>
            </div>

            {/* Persistent Rules */}
            <div>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                <span style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span style={{ width: 10, height: 10, borderRadius: 2, background: 'var(--purple)' }} />
                  Persistent Rules & System Prompt
                </span>
                <b>{formatTokens(composition.rules_system_tokens)} ({composition.rules_system_percent}%)</b>
              </div>
              <div style={{ height: 6, background: 'var(--border)', borderRadius: 3, overflow: 'hidden' }}>
                <div style={{ width: `${composition.rules_system_percent}%`, height: '100%', background: 'var(--purple)' }} />
              </div>
            </div>

            {/* User Prompts */}
            <div>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                <span style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span style={{ width: 10, height: 10, borderRadius: 2, background: 'var(--warn)' }} />
                  User Instructions & Prompts
                </span>
                <b>{formatTokens(composition.user_prompt_tokens)} ({composition.user_prompt_percent}%)</b>
              </div>
              <div style={{ height: 6, background: 'var(--border)', borderRadius: 3, overflow: 'hidden' }}>
                <div style={{ width: `${composition.user_prompt_percent}%`, height: '100%', background: 'var(--warn)' }} />
              </div>
            </div>

            {/* Assistant Output */}
            <div>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4 }}>
                <span style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                  <span style={{ width: 10, height: 10, borderRadius: 2, background: 'var(--success)' }} />
                  Assistant Generation & Responses
                </span>
                <b>{formatTokens(composition.agent_output_tokens)} ({composition.agent_output_percent}%)</b>
              </div>
              <div style={{ height: 6, background: 'var(--border)', borderRadius: 3, overflow: 'hidden' }}>
                <div style={{ width: `${composition.agent_output_percent}%`, height: '100%', background: 'var(--success)' }} />
              </div>
            </div>
          </div>

          <div style={{ marginTop: 16, padding: '10px 12px', background: 'var(--bg-secondary)', borderRadius: 8, fontSize: 12, color: 'var(--text-muted)' }}>
            💡 <b>Insight:</b> Tool outputs and read files typically constitute the largest share of memory expansion. Keep payloads compact to avoid context saturation.
          </div>
        </div>

        {/* Memory Bloat Hotspots (Spikes) */}
        <div
          className="memory-card"
          style={{
            background: 'var(--card-bg)',
            border: '1px solid var(--border)',
            borderRadius: '12px',
            padding: '20px',
          }}
        >
          <div style={{ fontSize: 15, fontWeight: 700, marginBottom: 14, display: 'flex', alignItems: 'center', gap: 8 }}>
            <Flame size={16} className="text-danger" />
            Context Bloat Hotspots (Largest Ingestions)
          </div>

          {bloat_hotspots.length === 0 ? (
            <div style={{ padding: '24px 0', textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
              <CheckCircle2 size={24} style={{ color: 'var(--success)', margin: '0 auto 8px' }} />
              No severe memory injection spikes detected in this session trace.
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {bloat_hotspots.map((h, i) => (
                <div
                  key={i}
                  style={{
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    padding: '8px 12px',
                    background: 'var(--bg-secondary)',
                    borderRadius: 8,
                    border: '1px solid var(--border-subtle)',
                  }}
                >
                  <div>
                    <div style={{ fontSize: 13, fontWeight: 600, display: 'flex', alignItems: 'center', gap: 6 }}>
                      <span className="badge-subtle">Turn #{h.step_index}</span>
                      <code>{h.tool}</code>
                    </div>
                    <div style={{ fontSize: 11, color: 'var(--text-dim)', marginTop: 2 }}>{h.spike_reason || 'High volume payload'}</div>
                  </div>
                  <div style={{ textAlign: 'right' }}>
                    <div style={{ fontSize: 13, fontWeight: 700, color: 'var(--danger)' }}>+{formatTokens(h.turn_tokens)}</div>
                    <div style={{ fontSize: 10, color: 'var(--text-muted)' }}>{formatTokens(h.cumulative_tokens)} cum.</div>
                  </div>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>

      {/* 3. Turn-by-Turn Context Trajectory Sparkline */}
      {trajectory.length > 0 && (
        <div
          className="memory-card"
          style={{
            background: 'var(--card-bg)',
            border: '1px solid var(--border)',
            borderRadius: '12px',
            padding: '20px',
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 14 }}>
            <div style={{ fontSize: 15, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8 }}>
              <TrendingUp size={16} className="text-accent" />
              Context Memory Growth Curve ({trajectory.length} Turns)
            </div>
            <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
              Hover over a turn to inspect token expansion
            </div>
          </div>

          <div
            style={{
              display: 'flex',
              alignItems: 'flex-end',
              height: 120,
              gap: 3,
              padding: '10px 0 0',
              borderBottom: '1px solid var(--border)',
              overflowX: 'auto',
            }}
          >
            {trajectory.map((pt, idx) => {
              const heightPct = Math.min(100, Math.max(8, (pt.cumulative_tokens / maxTrajectory) * 100));
              const isSelected = selectedTrajectoryStep === pt.step_index;
              const barColor = pt.is_spike ? 'var(--danger)' : isSelected ? 'var(--warn)' : 'var(--accent)';

              return (
                <div
                  key={idx}
                  onMouseEnter={() => setSelectedTrajectoryStep(pt.step_index)}
                  onMouseLeave={() => setSelectedTrajectoryStep(null)}
                  style={{
                    flex: '1 0 12px',
                    height: `${heightPct}%`,
                    background: barColor,
                    borderRadius: '3px 3px 0 0',
                    cursor: 'pointer',
                    transition: 'all 0.15s ease',
                    position: 'relative',
                    opacity: selectedTrajectoryStep && !isSelected ? 0.4 : 0.85,
                  }}
                  title={`Turn #${pt.step_index} (${pt.tool}): +${formatTokens(pt.turn_tokens)} tokens (Total: ${formatTokens(pt.cumulative_tokens)})`}
                />
              );
            })}
          </div>

          {/* Selected Step Detail Panel */}
          {selectedTrajectoryStep && (
            <div style={{ marginTop: 12, padding: '8px 12px', background: 'var(--bg-secondary)', borderRadius: 8, fontSize: 12, display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              {(() => {
                const pt = trajectory.find((t) => t.step_index === selectedTrajectoryStep);
                if (!pt) return null;
                return (
                  <>
                    <div>
                      <b>Turn #{pt.step_index}:</b> <code>{pt.tool}</code> • Added: <b style={{ color: pt.is_spike ? 'var(--danger)' : 'var(--accent)' }}>+{formatTokens(pt.turn_tokens)} tokens</b>
                    </div>
                    <div>
                      Cumulative Context: <b>{formatTokens(pt.cumulative_tokens)}</b>
                    </div>
                  </>
                );
              })()}
            </div>
          )}
        </div>
      )}

      {/* 4. Discovered Persistent Knowledge & Rule Memories */}
      <div
        className="memory-card"
        style={{
          background: 'var(--card-bg)',
          border: '1px solid var(--border)',
          borderRadius: '12px',
          padding: '20px',
        }}
      >
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 14 }}>
          <div style={{ fontSize: 15, fontWeight: 700, display: 'flex', alignItems: 'center', gap: 8 }}>
            <FileCode size={16} className="text-purple" />
            Discovered Persistent Memory Bank & Rules ({persistent_rules.length} Sources)
          </div>
          <div style={{ fontSize: 12, color: 'var(--text-muted)' }}>
            Baseline prompt tax: <b style={{ color: 'var(--warn)' }}>{formatCost(memory.total_rule_tax_usd)} / 100 turns</b>
          </div>
        </div>

        {persistent_rules.length === 0 ? (
          <div style={{ padding: '20px 0', textAlign: 'center', color: 'var(--text-muted)', fontSize: 13 }}>
            No persistent memory or rule files found in workspace or global paths.
          </div>
        ) : (
          <div style={{ overflowX: 'auto' }}>
            <table style={{ width: '100%', borderCollapse: 'collapse', fontSize: 13 }}>
              <thead>
                <tr style={{ borderBottom: '1px solid var(--border)', textAlign: 'left', color: 'var(--text-muted)' }}>
                  <th style={{ padding: '8px 12px' }}>Memory File</th>
                  <th style={{ padding: '8px 12px' }}>Scope & Target</th>
                  <th style={{ padding: '8px 12px' }}>Token Weight</th>
                  <th style={{ padding: '8px 12px' }}>Token Tax (100 Turns)</th>
                  <th style={{ padding: '8px 12px' }}>Categories</th>
                  <th style={{ padding: '8px 12px' }}>Audit Status</th>
                </tr>
              </thead>
              <tbody>
                {persistent_rules.map((rule) => {
                  const isFlagged = rule.audit_status === 'flagged';
                  return (
                    <tr key={rule.id} style={{ borderBottom: '1px solid var(--border-subtle)' }}>
                      <td style={{ padding: '10px 12px', fontWeight: 600 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                          <FileCode size={14} className="text-accent" />
                          <span>{rule.name}</span>
                        </div>
                        <div style={{ fontSize: 11, color: 'var(--text-dim)', marginTop: 2 }}>{collapseHome(rule.source_path)}</div>
                      </td>
                      <td style={{ padding: '10px 12px' }}>
                        <span className="badge-subtle" style={{ textTransform: 'capitalize' }}>{rule.scope}</span>{' '}
                        <span className="badge-subtle" style={{ textTransform: 'capitalize' }}>{rule.agent_target}</span>
                      </td>
                      <td style={{ padding: '10px 12px', fontWeight: 700 }}>
                        {formatTokens(rule.token_count)}
                        <span style={{ fontSize: 11, fontWeight: 400, color: 'var(--text-dim)' }}> ({rule.line_count} lines)</span>
                      </td>
                      <td style={{ padding: '10px 12px', color: 'var(--warn)', fontWeight: 600 }}>
                        {formatCost(rule.token_tax_per_100_turns)}
                      </td>
                      <td style={{ padding: '10px 12px' }}>
                        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }}>
                          {(rule.rule_categories || []).map((c, idx) => (
                            <span key={idx} style={{ fontSize: 10, padding: '1px 6px', borderRadius: 4, background: 'var(--bg-secondary)', color: 'var(--text-muted)' }}>
                              {c}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td style={{ padding: '10px 12px' }}>
                        {isFlagged ? (
                          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: 'var(--danger)', fontSize: 12, fontWeight: 600 }}>
                            <ShieldAlert size={14} /> Flagged
                          </span>
                        ) : (
                          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4, color: 'var(--success)', fontSize: 12, fontWeight: 600 }}>
                            <ShieldCheck size={14} /> Clean
                          </span>
                        )}
                        {rule.audit_findings && rule.audit_findings.length > 0 && (
                          <div style={{ fontSize: 11, color: 'var(--danger)', marginTop: 4 }}>
                            {rule.audit_findings[0]}
                          </div>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
};
