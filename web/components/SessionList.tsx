'use client';

import React, { useState, useMemo } from 'react';
import { SessionSummary } from '../lib/types';
import { formatTokens, formatRelativeTime, formatModelName, getAgentColor } from '../lib/format';
import { Search, Layers, ArrowUpDown, Clock, AlertTriangle, XCircle, CheckCircle2 } from 'lucide-react';

interface SessionListProps {
  sessions: SessionSummary[];
  selectedSessionId: string | null;
  onSelectSession: (id: string) => void;
  statusFilter: 'all' | 'active' | 'failed' | 'risk';
  onStatusFilterChange: (status: 'all' | 'active' | 'failed' | 'risk') => void;
  search: string;
  onSearchChange: (search: string) => void;
}

export const SessionList: React.FC<SessionListProps> = ({
  sessions,
  selectedSessionId,
  onSelectSession,
  statusFilter,
  onStatusFilterChange,
  search,
  onSearchChange,
}) => {
  const [sortBy, setSortBy] = useState<'recent' | 'duration' | 'calls'>('recent');

  const filteredAndSortedSessions = useMemo(() => {
    let result = (sessions || []).filter((s) => {
      if (statusFilter === 'active') {
        if (!s.is_active && s.status !== 'active' && s.pending_calls === 0) {
          return false;
        }
      } else if (statusFilter === 'failed') {
        if (s.status !== 'failed' && s.failed_calls === 0) return false;
      } else if (statusFilter === 'risk') {
        if (s.status !== 'risk' && s.risks_count === 0) return false;
      }

      if (!search) return true;
      const q = search.toLowerCase();
      return (
        s.session_id.toLowerCase().includes(q) ||
        s.short_session_id.toLowerCase().includes(q) ||
        (s.title && s.title.toLowerCase().includes(q)) ||
        s.agent.toLowerCase().includes(q) ||
        (s.cwd && s.cwd.toLowerCase().includes(q)) ||
        (s.last_tool && s.last_tool.toLowerCase().includes(q))
      );
    });

    result.sort((a, b) => {
      if (sortBy === 'recent') {
        const tA = new Date(a.end_time || a.start_time).getTime();
        const tB = new Date(b.end_time || b.start_time).getTime();
        return tB - tA;
      } else if (sortBy === 'duration') {
        return (b.active_duration_ms || 0) - (a.active_duration_ms || 0);
      } else if (sortBy === 'calls') {
        return (b.total_calls || 0) - (a.total_calls || 0);
      }
      return 0;
    });

    return result;
  }, [sessions, statusFilter, search, sortBy]);

  // Counts for filter pills
  const counts = useMemo(() => {
    let active = 0;
    let failed = 0;
    let risk = 0;
    for (const s of sessions) {
      if (s.is_active || s.status === 'active' || s.pending_calls > 0) active++;
      if (s.status === 'failed' || s.failed_calls > 0) failed++;
      if (s.status === 'risk' || s.risks_count > 0) risk++;
    }
    return { all: sessions.length, active, failed, risk };
  }, [sessions]);

  return (
    <div className="session-sidebar">
      <div className="sidebar-header">
        <div className="sidebar-title">
          <Layers size={15} className="text-accent" />
          <span>Sessions ({filteredAndSortedSessions.length})</span>
        </div>
        <div className="sort-controls">
          <select
            value={sortBy}
            onChange={(e) => setSortBy(e.target.value as any)}
            className="sort-select"
            title="Sort sessions"
          >
            <option value="recent">Most Recent</option>
            <option value="duration">Longest Active</option>
            <option value="calls">Most Calls</option>
          </select>
        </div>
      </div>

      <div className="search-box">
        <Search size={13} className="search-icon" />
        <input
          type="text"
          placeholder="Search ID, title, agent..."
          value={search}
          onChange={(e) => onSearchChange(e.target.value)}
          className="search-input"
        />
        {search && (
          <button
            onClick={() => onSearchChange('')}
            className="search-clear-btn"
            title="Clear search"
          >
            ×
          </button>
        )}
      </div>

      {/* Filter Tabs */}
      <div className="filter-pill-group">
        {(['all', 'active', 'failed', 'risk'] as const).map((key) => {
          const count = counts[key];
          return (
            <button
              key={key}
              onClick={() => onStatusFilterChange(key)}
              className={`filter-pill ${statusFilter === key ? 'active' : ''}`}
            >
              <span>{key.charAt(0).toUpperCase() + key.slice(1)}</span>
              <span className="pill-count">{count}</span>
            </button>
          );
        })}
      </div>

      {/* Session Cards Scroll Container */}
      <div className="session-card-list">
        {filteredAndSortedSessions.length === 0 ? (
          <div className="empty-state-card">
            No matching sessions found.
          </div>
        ) : (
          filteredAndSortedSessions.map((s) => {
            const isSelected = selectedSessionId === s.session_id;
            const relTime = formatRelativeTime(s.end_time || s.start_time);
            const agentStyle = getAgentColor(s.agent);

            let statusClass = 'dot-completed';
            if (s.is_active || s.status === 'active') statusClass = 'dot-active';
            else if (s.status === 'failed' || s.failed_calls > 0) statusClass = 'dot-failed';
            else if (s.status === 'risk' || s.risks_count > 0) statusClass = 'dot-risk';

            return (
              <div
                key={s.session_id}
                className={`session-card ${isSelected ? 'active' : ''}`}
                onClick={() => onSelectSession(s.session_id)}
                role="button"
                tabIndex={0}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    onSelectSession(s.session_id);
                  }
                }}
              >
                <div className="session-card-top">
                  <div className="session-id-group">
                    <span className={`status-dot-sm ${statusClass}`} />
                    <span className="session-short-id">{s.short_session_id}</span>
                  </div>
                  <div className="session-badges-group">
                    <span className={`badge-agent-sm ${agentStyle.text}`}>
                      {s.agent}
                    </span>
                    {s.primary_model && (
                      <span className="badge-model-sm-list" title={`Primary model: ${s.primary_model}`}>
                        {formatModelName(s.primary_model)}
                      </span>
                    )}
                  </div>
                </div>

                {/* Session Title if user prompt available */}
                {s.title && (
                  <div className="session-card-title" title={s.title}>
                    {s.title}
                  </div>
                )}

                <div className="session-card-bottom">
                  <span className="session-time" title={s.start_time}>
                    {relTime}
                  </span>
                  <span className="session-meta">
                    {s.total_calls} calls • {formatTokens(s.total_tokens)}
                  </span>
                </div>
              </div>
            );
          })
        )}
      </div>
    </div>
  );
};
