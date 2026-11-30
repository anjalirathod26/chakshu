'use client';

import React from 'react';
import {
  ArrowUp,
  ArrowDown,
  Eye,
  EyeOff,
  Sparkles,
  Wrench,
  Search,
  Maximize2,
  Minimize2,
  X,
  Filter,
} from 'lucide-react';

interface TraceToolbarProps {
  totalCount: number;
  filteredCount: number;
  sortOrder: 'asc' | 'desc';
  onSortOrderChange: (order: 'asc' | 'desc') => void;
  filterType: string;
  onFilterTypeChange: (filter: string) => void;
  searchQuery: string;
  onSearchQueryChange: (query: string) => void;
  hideChatTurns: boolean;
  onToggleHideChatTurns: () => void;
  onExpandAll: () => void;
  onCollapseAll: () => void;
  skillsCount: number;
  toolsCount: number;
  uniqueSkills: string[];
  skillCounts: Record<string, number>;
  uniqueTools: string[];
  toolCounts: Record<string, number>;
}

export const TraceToolbar: React.FC<TraceToolbarProps> = ({
  totalCount,
  filteredCount,
  sortOrder,
  onSortOrderChange,
  filterType,
  onFilterTypeChange,
  searchQuery,
  onSearchQueryChange,
  hideChatTurns,
  onToggleHideChatTurns,
  onExpandAll,
  onCollapseAll,
  skillsCount,
  toolsCount,
  uniqueSkills,
  skillCounts,
  uniqueTools,
  toolCounts,
}) => {
  const isFiltered = filterType !== 'all' || searchQuery.trim() !== '' || hideChatTurns;

  const filterLabel =
    filterType === 'skills'
      ? 'Skills'
      : filterType === 'tools'
      ? 'Tools'
      : filterType.startsWith('skill:')
      ? `Skill: ${filterType.slice(6)}`
      : filterType.startsWith('tool:')
      ? `Tool: ${filterType.slice(5)}`
      : '';

  const clearAllFilters = () => {
    onFilterTypeChange('all');
    onSearchQueryChange('');
  };

  return (
    <div className="trace-toolbar-container">
      {/* Row 1: Header Title & View Layout Actions */}
      <div className="trace-toolbar-top">
        <div className="trace-title-group">
          <div className="trace-title-row">
            <span>Execution Trace</span>
            <span className="trace-count-pill" title={`${filteredCount} steps currently displayed`}>
              {isFiltered ? `${filteredCount} of ${totalCount}` : totalCount}
            </span>
          </div>
          <span className="trace-list-subtitle">
            Click any step to inspect payload & terminal output
            {filterLabel ? ` • Filtered to ${filterLabel}` : ''}
            {searchQuery ? ` • Search: "${searchQuery}"` : ''}
            {sortOrder === 'desc' ? ' • Newest first' : ' • Oldest first'}
          </span>
        </div>

        {/* View Mode Actions (Sort & Expand/Collapse) */}
        <div className="trace-toolbar-actions">
          {/* Asc / Desc Sort Segmented Control */}
          <div className="btn-group-subtle" role="group" aria-label="Sort order">
            <button
              onClick={() => onSortOrderChange('asc')}
              className={`btn-subtle-opt ${sortOrder === 'asc' ? 'active' : ''}`}
              title="Ascending order (Oldest first: #1 → #N)"
            >
              <ArrowUp size={11} />
              <span>Asc</span>
            </button>
            <button
              onClick={() => onSortOrderChange('desc')}
              className={`btn-subtle-opt ${sortOrder === 'desc' ? 'active' : ''}`}
              title="Descending order (Newest first: #N → #1)"
            >
              <ArrowDown size={11} />
              <span>Desc</span>
            </button>
          </div>

          {/* Expand / Collapse All Segmented Control */}
          <div className="btn-group-subtle" role="group" aria-label="Expand or collapse steps">
            <button
              onClick={onExpandAll}
              className="btn-subtle-opt"
              title="Expand all execution steps"
            >
              <Maximize2 size={11} />
              <span>Expand All</span>
            </button>
            <button
              onClick={onCollapseAll}
              className="btn-subtle-opt"
              title="Collapse all execution steps"
            >
              <Minimize2 size={11} />
              <span>Collapse All</span>
            </button>
          </div>
        </div>
      </div>

      {/* Row 2: Dedicated Filter & Search Bar */}
      <div className="trace-filter-bar">
        <div className="trace-filter-left">
          {/* Quick Step Search Box */}
          <div className="trace-search-box">
            <Search size={12} className="text-muted" />
            <input
              type="text"
              placeholder="Search command, tool, output..."
              value={searchQuery}
              onChange={(e) => onSearchQueryChange(e.target.value)}
              className="trace-search-input"
            />
            {searchQuery && (
              <button
                onClick={() => onSearchQueryChange('')}
                className="trace-search-clear"
                title="Clear search"
              >
                ×
              </button>
            )}
          </div>

          {/* Category Filter Pills: All / Skills / Tools */}
          <div className="trace-filter-pills" role="group" aria-label="Step type filter">
            <button
              onClick={() => onFilterTypeChange('all')}
              className={`trace-filter-pill ${filterType === 'all' ? 'active' : ''}`}
              title="Show all execution steps"
            >
              <span>All ({totalCount})</span>
            </button>
            <button
              onClick={() =>
                onFilterTypeChange(filterType === 'skills' || filterType.startsWith('skill:') ? 'all' : 'skills')
              }
              className={`trace-filter-pill ${
                filterType === 'skills' || filterType.startsWith('skill:') ? 'active' : ''
              }`}
              title={`Filter to skills only (${skillsCount} skills)`}
            >
              <Sparkles size={11} className={skillsCount > 0 ? 'text-accent' : ''} />
              <span>Skills ({skillsCount})</span>
            </button>
            <button
              onClick={() =>
                onFilterTypeChange(filterType === 'tools' || filterType.startsWith('tool:') ? 'all' : 'tools')
              }
              className={`trace-filter-pill ${
                filterType === 'tools' || filterType.startsWith('tool:') ? 'active' : ''
              }`}
              title={`Filter to direct tool calls only (${toolsCount} tools)`}
            >
              <Wrench size={11} />
              <span>Tools ({toolsCount})</span>
            </button>
          </div>

          {/* Granular Specific Skill Dropdown if multiple skills exist */}
          {uniqueSkills.length > 0 && (
            <select
              value={filterType.startsWith('skill:') ? filterType : ''}
              onChange={(e) => {
                if (e.target.value) {
                  onFilterTypeChange(e.target.value);
                }
              }}
              className="select-filter-subtle"
              title="Filter to a specific skill"
            >
              <option value="">Specific Skill...</option>
              {uniqueSkills.map((s) => (
                <option key={s} value={`skill:${s}`}>
                  ✨ {s} ({skillCounts[s]})
                </option>
              ))}
            </select>
          )}

          {/* Granular Specific Tool Dropdown if multiple tools exist */}
          {uniqueTools.length > 1 && (
            <select
              value={filterType.startsWith('tool:') ? filterType : ''}
              onChange={(e) => {
                if (e.target.value) {
                  onFilterTypeChange(e.target.value);
                }
              }}
              className="select-filter-subtle"
              title="Filter to a specific tool"
            >
              <option value="">Specific Tool...</option>
              {uniqueTools.map((t) => (
                <option key={t} value={`tool:${t}`}>
                  🔧 {t} ({toolCounts[t]})
                </option>
              ))}
            </select>
          )}

          {/* Active Filter Reset Pill */}
          {(filterType !== 'all' || searchQuery.trim() !== '') && (
            <button
              onClick={clearAllFilters}
              className="btn-clear-trace-filter"
              title="Clear active filters and search"
            >
              <X size={11} />
              <span>Clear Filter</span>
            </button>
          )}
        </div>

        {/* Right side: Hide Chat Turns toggle */}
        <div className="trace-filter-right">
          <button
            onClick={onToggleHideChatTurns}
            className={`btn-subtle ${hideChatTurns ? 'active' : ''}`}
            title={hideChatTurns ? 'Show chat turns' : 'Hide user prompt and assistant messages'}
          >
            {hideChatTurns ? <Eye size={12} /> : <EyeOff size={12} />}
            <span>{hideChatTurns ? 'Chat Hidden' : 'Hide Chat'}</span>
          </button>
        </div>
      </div>
    </div>
  );
};
