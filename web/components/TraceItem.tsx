'use client';

import React, { useState } from 'react';
import { UICall } from '../lib/types';
import {
  formatDuration,
  formatTokens,
  formatTimeOnly,
  formatModelName,
  getPayloadPreview,
  collapseHome,
} from '../lib/format';
import {
  ChevronDown,
  ChevronUp,
  AlertTriangle,
  CheckCircle2,
  XCircle,
  Clock,
  Copy,
  Check,
  Terminal,
  MessageSquare,
  Sparkles,
  Cpu,
} from 'lucide-react';

interface TraceItemProps {
  call: UICall;
  index: number;
  stepNumber?: number;
  isExpanded: boolean;
  onToggle: () => void;
}

export const TraceItem: React.FC<TraceItemProps> = ({
  call,
  index,
  stepNumber,
  isExpanded,
  onToggle,
}) => {
  const [copiedPayload, setCopiedPayload] = useState(false);
  const [copiedOutput, setCopiedOutput] = useState(false);

  const status = (call.status || '').toLowerCase();
  const isOk = status === 'success' || status === 'ok';
  const isFail = status === 'failed' || status === 'fail';
  const isPending = status === 'pending' || status === '';
  const hasRisk = call.risks && call.risks.length > 0;
  const timeStr = formatTimeOnly(call.timestamp);
  const preview = getPayloadPreview(call.tool, call.kind, call.unwrapped_payload, call.input);

  const copyText = (text: string, type: 'payload' | 'output') => {
    navigator.clipboard.writeText(text);
    if (type === 'payload') {
      setCopiedPayload(true);
      setTimeout(() => setCopiedPayload(false), 1500);
    } else {
      setCopiedOutput(true);
      setTimeout(() => setCopiedOutput(false), 1500);
    }
  };

  return (
    <div className={`trace-item ${isExpanded ? 'expanded' : ''} ${hasRisk ? 'has-risk' : ''}`}>
      {/* Row Header */}
      <div className="trace-header" onClick={onToggle} role="button" tabIndex={0}>
        <div className="trace-header-left">
          <span className="step-badge">#{stepNumber !== undefined ? stepNumber : index + 1}</span>

          {/* Status badge */}
          {isOk && (
            <span className="badge badge-ok">
              <CheckCircle2 size={11} /> {formatDuration(call.duration_ms)}
            </span>
          )}
          {isFail && (
            <span className="badge badge-fail">
              <XCircle size={11} /> {call.exit_code !== undefined ? `exit=${call.exit_code}` : 'fail'}
            </span>
          )}
          {isPending && (
            <span className="badge badge-pending">
              <Clock size={11} /> in flight
            </span>
          )}

          {/* Tool / Kind badge */}
          {call.kind === 'message' ? (
            <span className="badge badge-message">
              <MessageSquare size={10} /> {call.tool}
            </span>
          ) : call.kind === 'skill' ? (
            <span className="badge badge-skill">
              <Sparkles size={10} /> {call.tool}
              {call.underlying_tool && <span className="via-text">via {call.underlying_tool}</span>}
            </span>
          ) : (
            <span className="tool-name">{call.tool}</span>
          )}

          {/* Tokens pill */}
          {(call.tokens !== undefined && call.tokens > 0) ||
           (call.input_tokens !== undefined && call.input_tokens > 0) ? (
            <span className="badge-tokens" title={`Input: ${call.input_tokens ?? 0}, Output: ${call.output_tokens ?? 0}`}>
              ~{formatTokens(call.tokens || ((call.input_tokens || 0) + (call.output_tokens || 0)))}
            </span>
          ) : null}

          {/* Model tag */}
          <span className="badge-model-sm" title={`Model: ${call.model || 'Agent default'}`}>
            <Cpu size={10} style={{ marginRight: 3, verticalAlign: 'middle' }} />
            {call.model ? formatModelName(call.model) : 'Model'}
          </span>

          {/* Risk flag */}
          {hasRisk && (
            <span className="badge badge-risk">
              <AlertTriangle size={10} /> Risk
            </span>
          )}

          {/* Clean command/payload preview */}
          <span className="trace-cmd-summary" title={preview}>
            {preview}
          </span>
        </div>

        <div className="trace-header-right">
          <span className="trace-time">{timeStr}</span>
          {isExpanded ? <ChevronUp size={14} className="text-accent" /> : <ChevronDown size={14} />}
        </div>
      </div>

      {/* Expandable Deep Dive Body */}
      {isExpanded && (
        <div className="trace-body">
          {hasRisk && (
            <div className="risk-banner">
              <div className="risk-banner-title">
                <AlertTriangle size={14} /> SECURITY ANOMALY DETECTED
              </div>
              <div className="risk-banner-content">
                {call.risks?.map((r, i) => (
                  <div key={i} className="risk-line">
                    • {r}
                  </div>
                ))}
              </div>
            </div>
          )}

          {/* Unwrapped Command / Payload */}
          <div className="detail-section">
            <div className="detail-section-header">
              <span>COMMAND / PAYLOAD</span>
              <button
                onClick={(e) => {
                  e.stopPropagation();
                  copyText(call.unwrapped_payload || call.input, 'payload');
                }}
                className="copy-btn-sm"
              >
                {copiedPayload ? <Check size={11} className="text-success" /> : <Copy size={11} />}
                <span>{copiedPayload ? 'Copied' : 'Copy'}</span>
              </button>
            </div>
            <pre className="detail-box">{call.unwrapped_payload || call.input}</pre>
          </div>

          {/* Model info */}
          <div className="detail-section">
            <div className="detail-section-header">
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}>
                <Cpu size={12} className="text-accent" />
                <span>LLM MODEL</span>
              </span>
            </div>
            <div className="detail-box model-text">
              {call.model ? (
                <>
                  <b>{formatModelName(call.model)}</b>
                  <span className="text-dim text-xs" style={{ marginLeft: 8 }}>({call.model})</span>
                </>
              ) : (
                <span className="text-muted">Agent default model</span>
              )}
            </div>
          </div>

          {/* Working Directory */}
          {call.cwd && (
            <div className="detail-section">
              <div className="detail-section-header">
                <span>WORKING DIRECTORY</span>
              </div>
              <div className="detail-box path-text">{collapseHome(call.cwd)}</div>
            </div>
          )}

          {/* Terminal Output */}
          {call.output && (
            <div className="detail-section">
              <div className="detail-section-header">
                <span>TERMINAL OUTPUT</span>
                <button
                  onClick={(e) => {
                    e.stopPropagation();
                    copyText(call.output || '', 'output');
                  }}
                  className="copy-btn-sm"
                >
                  {copiedOutput ? <Check size={11} className="text-success" /> : <Copy size={11} />}
                  <span>{copiedOutput ? 'Copied' : 'Copy'}</span>
                </button>
              </div>
              <pre className="detail-box output-box">{call.output}</pre>
            </div>
          )}

          {/* Raw JSON input */}
          <div className="detail-section">
            <div className="detail-section-header">
              <span>RAW JSON INPUT</span>
            </div>
            <pre className="detail-box raw-box">{call.input}</pre>
          </div>
        </div>
      )}
    </div>
  );
};
