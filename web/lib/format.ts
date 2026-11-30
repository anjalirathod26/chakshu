export function formatDuration(ms: number): string {
  if (ms < 0) ms = 0;
  if (ms < 1000) return `${ms}ms`;
  if (ms < 60000) return `${(ms / 1000).toFixed(1)}s`;
  const mins = Math.floor(ms / 60000);
  const secs = Math.round((ms % 60000) / 1000);
  return `${mins}m ${secs}s`;
}

export function formatDurationNs(ns: number): string {
  return formatDuration(Math.round(ns / 1000000));
}

export function formatTokens(count?: number): string {
  if (count === undefined || count === null || count === 0) return '0 tok';
  if (count >= 1_000_000) {
    return `${(count / 1_000_000).toFixed(1)}M tok`;
  }
  if (count >= 1_000) {
    return `${(count / 1_000).toFixed(1)}k tok`;
  }
  return `${count} tok`;
}

export function formatCost(cost?: number): string {
  if (cost === undefined || cost === null || cost === 0) return '$0.00';
  if (cost < 0.0001) return '<$0.0001';
  if (cost < 0.01) return `$${cost.toFixed(4)}`;
  return `$${cost.toFixed(2)}`;
}

export function formatRelativeTime(dateStr?: string): string {
  if (!dateStr) return '';
  const date = new Date(dateStr);
  const now = new Date();
  const diffSec = Math.floor((now.getTime() - date.getTime()) / 1000);

  if (diffSec < 5) return 'just now';
  if (diffSec < 60) return `${diffSec}s ago`;
  const diffMin = Math.floor(diffSec / 60);
  if (diffMin < 60) return `${diffMin}m ago`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h ago`;
  const diffDays = Math.floor(diffHr / 24);
  return `${diffDays}d ago`;
}

export function formatTimeOnly(dateStr?: string): string {
  if (!dateStr) return '';
  const d = new Date(dateStr);
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

export function formatDateTime(dateStr?: string): string {
  if (!dateStr) return '';
  const d = new Date(dateStr);
  return `${d.toLocaleDateString([], { month: 'short', day: 'numeric' })} ${d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })}`;
}

export function collapseHome(path: string): string {
  if (!path) return '';
  // Match standard home paths: /Users/<name>/ or /home/<name>/
  return path.replace(/^\/(?:Users|home)\/[^/]+/, '~');
}

export function getPayloadPreview(
  tool: string,
  kind: string,
  unwrapped: string,
  rawInput: string
): string {
  if (kind === 'message') {
    return unwrapped || rawInput;
  }

  const payload = unwrapped || rawInput;
  if (!payload) return '';

  // Attempt JSON parse
  try {
    const parsed = JSON.parse(payload);
    if (tool === 'run_command' || tool === 'Bash' || tool === 'exec_command') {
      if (typeof parsed === 'string') return parsed;
      if (parsed.CommandLine) return parsed.CommandLine;
      if (parsed.command) return parsed.command;
      if (parsed.cmd) return parsed.cmd;
    }
    if (tool === 'read_file' || tool === 'write_file' || tool === 'edit_file') {
      const p = parsed.Path || parsed.path || parsed.file_path || parsed.filePath;
      if (p) {
        const shortened = collapseHome(String(p));
        if (parsed.StartLine !== undefined && parsed.EndLine !== undefined) {
          return `${shortened} (L${parsed.StartLine}-${parsed.EndLine})`;
        }
        return shortened;
      }
    }
    if (tool === 'search_web') {
      if (parsed.query) return `"${parsed.query}"`;
    }
    if (tool === 'grep_search' || tool === 'file_search') {
      if (parsed.query) return `query: "${parsed.query}"`;
      if (parsed.pattern) return `pattern: "${parsed.pattern}"`;
    }
    if (parsed.toolSummary) {
      return parsed.toolSummary;
    }
  } catch {
    // Not valid JSON, return cleaned string
  }

  return collapseHome(payload.replace(/[\r\n]+/g, ' ').trim());
}

export function getAgentColor(agent: string): { bg: string; text: string; border: string } {
  const norm = (agent || '').toLowerCase();
  if (norm.includes('claude')) {
    return { bg: 'bg-amber-950/40 dark:bg-amber-950/40', text: 'text-amber-400', border: 'border-amber-800/40' };
  }
  if (norm.includes('codex')) {
    return { bg: 'bg-emerald-950/40 dark:bg-emerald-950/40', text: 'text-emerald-400', border: 'border-emerald-800/40' };
  }
  if (norm.includes('gemini')) {
    return { bg: 'bg-blue-950/40 dark:bg-blue-950/40', text: 'text-blue-400', border: 'border-blue-800/40' };
  }
  return { bg: 'bg-slate-800', text: 'text-slate-300', border: 'border-slate-700' };
}

export function formatModelName(model?: string): string {
  if (!model) return '';
  const m = model.toLowerCase();

  if (m.includes('gemini-3.8-flash') || m.includes('3.8-flash')) return 'Gemini 3.8 Flash';
  if (m.includes('gemini-2.5-pro') || m.includes('2.5-pro')) return 'Gemini 2.5 Pro';
  if (m.includes('gemini-2.0-flash') || m.includes('2.0-flash')) return 'Gemini 2.0 Flash';
  if (m.includes('gemini-1.5-pro') || m.includes('1.5-pro')) return 'Gemini 1.5 Pro';
  if (m.includes('gemini-1.5-flash') || m.includes('1.5-flash')) return 'Gemini 1.5 Flash';

  if (m.includes('claude-3-7-sonnet') || m.includes('3-7-sonnet')) return 'Claude 3.7 Sonnet';
  if (m.includes('claude-3-5-sonnet') || m.includes('3-5-sonnet')) return 'Claude 3.5 Sonnet';
  if (m.includes('claude-3-5-haiku') || m.includes('3-5-haiku')) return 'Claude 3.5 Haiku';
  if (m.includes('claude-3-opus') || m.includes('3-opus')) return 'Claude 3 Opus';

  if (m.includes('gpt-4o-mini') || m.includes('4o-mini')) return 'GPT-4o Mini';
  if (m.includes('gpt-4o') || m.includes('4o')) return 'GPT-4o';
  if (m.includes('o3-mini')) return 'o3 Mini';
  if (m.includes('o1-mini')) return 'o1 Mini';
  if (m.includes('o1')) return 'o1';

  // Fallback: strip date suffixes (e.g. -20241022) and replace dashes with spaces
  return model.replace(/-\d{8}$/, '').replace(/[-_]/g, ' ');
}

export function getModelColor(model?: string): { bg: string; text: string; border: string } {
  if (!model) return { bg: 'bg-slate-800', text: 'text-slate-300', border: 'border-slate-700' };
  const m = model.toLowerCase();

  if (m.includes('flash') || m.includes('haiku') || m.includes('mini')) {
    return { bg: 'bg-cyan-950/40', text: 'text-cyan-400', border: 'border-cyan-800/40' };
  }
  if (m.includes('pro') || m.includes('opus')) {
    return { bg: 'bg-purple-950/40', text: 'text-purple-400', border: 'border-purple-800/40' };
  }
  if (m.includes('sonnet') || m.includes('claude')) {
    return { bg: 'bg-amber-950/40', text: 'text-amber-400', border: 'border-amber-800/40' };
  }
  if (m.includes('gpt') || m.includes('codex') || m.includes('o1') || m.includes('o3')) {
    return { bg: 'bg-emerald-950/40', text: 'text-emerald-400', border: 'border-emerald-800/40' };
  }
  return { bg: 'bg-blue-950/40', text: 'text-blue-400', border: 'border-blue-800/40' };
}
