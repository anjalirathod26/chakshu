'use client';

import React, { useEffect, useMemo, useState } from 'react';
import { UICall } from '../lib/types';
import { TraceItem } from './TraceItem';
import { TraceToolbar } from './TraceToolbar';

interface TraceListProps {
  calls: UICall[];
}

export const TraceList: React.FC<TraceListProps> = ({ calls }) => {
  const [expandedSteps, setExpandedSteps] = useState<Record<string, boolean>>({});
  const [hideChatTurns, setHideChatTurns] = useState<boolean>(false);
  const [sortOrder, setSortOrder] = useState<'asc' | 'desc'>('asc');
  const [filterType, setFilterType] = useState<string>('all');
  const [searchQuery, setSearchQuery] = useState<string>('');
  const [page, setPage] = useState(0);
  const [pageSize, setPageSize] = useState(25);

  useEffect(() => {
    setPage(0);
  }, [hideChatTurns, sortOrder, filterType, searchQuery, calls]);

  const toggleStep = (id: string) => {
    setExpandedSteps((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const toggleAll = (expand: boolean) => {
    const next: Record<string, boolean> = {};
    if (expand) {
      calls.forEach((c) => {
        next[c.id] = true;
      });
    }
    setExpandedSteps(next);
  };

  // Pre-calculate counts across the full call set
  const skillsCount = (calls || []).filter((c) => c.kind === 'skill').length;
  const toolsCount = (calls || []).filter((c) => c.kind === 'tool').length;

  const skillCounts: Record<string, number> = {};
  (calls || []).forEach((c) => {
    if (c.kind === 'skill') {
      skillCounts[c.tool] = (skillCounts[c.tool] || 0) + 1;
    }
  });
  const uniqueSkills = Object.keys(skillCounts).sort();

  const toolCounts: Record<string, number> = {};
  (calls || []).forEach((c) => {
    if (c.kind === 'tool') {
      toolCounts[c.tool] = (toolCounts[c.tool] || 0) + 1;
    }
  });
  const uniqueTools = Object.keys(toolCounts).sort();

  // 1. Maintain true chronological step numbers (#1 to #N)
  const indexedCalls = (calls || []).map((call, idx) => ({
    call,
    stepNumber: idx + 1,
  }));

  // 2. Filter chat messages if requested
  let displayed = hideChatTurns
    ? indexedCalls.filter(({ call }) => call.kind !== 'message')
    : indexedCalls;

  // 3. Filter by skill / tool / kind
  if (filterType === 'skills') {
    displayed = displayed.filter(({ call }) => call.kind === 'skill');
  } else if (filterType === 'tools') {
    displayed = displayed.filter(({ call }) => call.kind === 'tool');
  } else if (filterType.startsWith('skill:')) {
    const skillName = filterType.slice(6);
    displayed = displayed.filter(({ call }) => call.kind === 'skill' && call.tool === skillName);
  } else if (filterType.startsWith('tool:')) {
    const toolName = filterType.slice(5);
    displayed = displayed.filter(({ call }) => call.kind === 'tool' && call.tool === toolName);
  }

  // 4. Filter by search query
  if (searchQuery.trim() !== '') {
    const q = searchQuery.toLowerCase();
    displayed = displayed.filter(({ call }) => {
      const toolMatch = (call.tool || '').toLowerCase().includes(q);
      const inputMatch = (call.unwrapped_payload || call.input || '').toLowerCase().includes(q);
      const outputMatch = (call.output || '').toLowerCase().includes(q);
      const modelMatch = (call.model || '').toLowerCase().includes(q);
      return toolMatch || inputMatch || outputMatch || modelMatch;
    });
  }

  // 5. Sort Ascending or Descending
  const orderedCalls = sortOrder === 'asc' ? displayed : [...displayed].reverse();
  const pageCount = Math.max(1, Math.ceil(orderedCalls.length / pageSize));
  const safePage = Math.min(page, pageCount - 1);
  const pageStart = safePage * pageSize;
  const pagedCalls = useMemo(
    () => orderedCalls.slice(pageStart, pageStart + pageSize),
    [orderedCalls, pageStart, pageSize],
  );

  return (
    <div className="trace-list-container">
      {/* Modular Trace Toolbar */}
      <TraceToolbar
        totalCount={calls.length}
        filteredCount={displayed.length}
        sortOrder={sortOrder}
        onSortOrderChange={setSortOrder}
        filterType={filterType}
        onFilterTypeChange={setFilterType}
        searchQuery={searchQuery}
        onSearchQueryChange={setSearchQuery}
        hideChatTurns={hideChatTurns}
        onToggleHideChatTurns={() => setHideChatTurns(!hideChatTurns)}
        onExpandAll={() => toggleAll(true)}
        onCollapseAll={() => toggleAll(false)}
        skillsCount={skillsCount}
        toolsCount={toolsCount}
        uniqueSkills={uniqueSkills}
        skillCounts={skillCounts}
        uniqueTools={uniqueTools}
        toolCounts={toolCounts}
      />

      {/* Trace items */}
      <div className="trace-items-wrapper">
        {orderedCalls.length === 0 ? (
          <div
            className="empty-trace-card"
            style={{
              display: 'flex',
              flexDirection: 'column',
              alignItems: 'center',
              gap: 8,
              padding: 24,
            }}
          >
            <span>No execution steps match the active filters or search.</span>
            {(filterType !== 'all' || searchQuery.trim() !== '') && (
              <button
                onClick={() => {
                  setFilterType('all');
                  setSearchQuery('');
                }}
                className="btn-subtle"
              >
                Reset Filters & Search
              </button>
            )}
          </div>
        ) : (
          pagedCalls.map(({ call, stepNumber }, idx) => (
            <TraceItem
              key={call.id}
              call={call}
              index={pageStart + idx}
              stepNumber={stepNumber}
              isExpanded={!!expandedSteps[call.id]}
              onToggle={() => toggleStep(call.id)}
            />
          ))
        )}
      </div>

      {orderedCalls.length > 0 && (
        <div className="session-trace-pagination" aria-label="Trace pagination">
          <span>{pageStart + 1}–{Math.min(pageStart + pageSize, orderedCalls.length)} of {orderedCalls.length} steps</span>
          <div className="pagination-group">
            <label>
              Per page
              <select value={pageSize} onChange={(event) => setPageSize(Number(event.target.value))} className="page-size-select">
                <option value={25}>25</option>
                <option value={50}>50</option>
                <option value={100}>100</option>
              </select>
            </label>
            <div className="page-buttons">
              <button className="btn-page" onClick={() => setPage((value) => Math.max(0, value - 1))} disabled={safePage === 0}>Previous</button>
              <span className="pagination-text">Page {safePage + 1} / {pageCount}</span>
              <button className="btn-page" onClick={() => setPage((value) => Math.min(pageCount - 1, value + 1))} disabled={safePage >= pageCount - 1}>Next</button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
};
