import { t } from '@nomi-ai/ui';

import type { BotRun, BotRunDetail, StepCheckpoint } from './types';

export type RunStatusTone = 'success' | 'danger' | 'warning' | 'accent' | 'neutral';

export interface SettledToolTraceItem {
  id: string;
  name: string;
  status: string;
  input?: string;
  output?: string;
  error?: string;
}

const TRIGGER_KIND_KEYS: Record<string, string> = {
  manual: 'ui.bots.trigger-kind-manual',
  schedule: 'ui.bots.trigger-kind-schedule',
  filewatch: 'ui.bots.trigger-kind-filewatch',
  webhook: 'ui.bots.trigger-kind-webhook',
  github: 'ui.bots.trigger-kind-github',
  email: 'ui.bots.trigger-kind-email',
  blackboard: 'ui.bots.trigger-kind-blackboard',
  bot_event: 'ui.bots.trigger-kind-bot-event',
};

const READABLE_OUTPUT_KEYS = ['reply', 'summary', 'text', 'content', 'message', 'result'] as const;

export function formatDurationMs(ms: number | undefined | null): string {
  if (ms == null || !Number.isFinite(ms) || ms < 0) return '—';
  if (ms < 1000) return `${Math.round(ms)}ms`;
  if (ms < 60_000) return `${(ms / 1000).toFixed(1).replace(/\.0$/, '')}s`;
  const totalSec = Math.round(ms / 1000);
  const m = Math.floor(totalSec / 60);
  const s = totalSec % 60;
  return `${m}m ${s}s`;
}

export function runStatusTone(status: string): RunStatusTone {
  if (status === 'completed') return 'success';
  if (status === 'failed' || status === 'dead_lettered' || status === 'cancelled') return 'danger';
  if (status === 'waiting_approval') return 'warning';
  if (status === 'running' || status === 'queued') return 'accent';
  return 'neutral';
}

export function formatRunStatus(status: string): string {
  switch (status) {
    case 'completed':
      return String(t('ui.foundation.done'));
    case 'running':
      return String(t('ui.knowledge-local.running'));
    case 'queued':
      return String(t('ui.mascot-theme.queued'));
    case 'failed':
    case 'dead_lettered':
      return String(t('ui.bots.run-status-failed'));
    case 'waiting_approval':
      return String(t('ui.bots.run-status-waiting'));
    case 'cancelled':
      return String(t('ui.foundation.cancelled'));
    case 'skipped':
      return String(t('ui.bots.run-status-skipped'));
    default:
      return status;
  }
}

export function formatTriggerKind(kind: string | undefined): string {
  if (!kind) return '';
  const key = TRIGGER_KIND_KEYS[kind];
  return key ? String(t(key)) : kind;
}

export function computeRunDurationMs(
  run: BotRun,
  checkpoints?: readonly StepCheckpoint[],
): number | null {
  if (checkpoints && checkpoints.length > 0) {
    const sum = checkpoints.reduce((acc, cp) => acc + (cp.durationMs > 0 ? cp.durationMs : 0), 0);
    if (sum > 0) return sum;
  }
  if (typeof run.activeDurationMs === 'number' && run.activeDurationMs > 0) {
    return run.activeDurationMs;
  }
  if (
    typeof run.finishedAt === 'number' &&
    typeof run.startedAt === 'number' &&
    run.finishedAt >= run.startedAt
  ) {
    return run.finishedAt - run.startedAt;
  }
  if (checkpoints && checkpoints.length > 0) {
    return checkpoints.reduce((acc, cp) => acc + (cp.durationMs || 0), 0);
  }
  return null;
}

export function resolveActiveRunStartedAt(run: BotRun, detail?: BotRunDetail): number {
  if (run.status === 'queued') {
    return run.startedAt;
  }
  const detailAnchor = detail?.run.activeStartedAt;
  if (typeof detailAnchor === 'number' && detailAnchor > 0) {
    return detailAnchor;
  }
  const cps = detail?.checkpoints ?? [];
  if (cps.length > 0) {
    let runningStart = 0;
    let priorMs = 0;
    for (const cp of cps) {
      if (cp.durationMs > 0) priorMs += cp.durationMs;
      if (cp.status === 'running' && cp.startedAt > 0) {
        if (runningStart === 0 || cp.startedAt < runningStart) {
          runningStart = cp.startedAt;
        }
      }
    }
    if (runningStart > 0) {
      return runningStart - priorMs;
    }
  }
  if (typeof run.activeStartedAt === 'number' && run.activeStartedAt > 0) {
    return run.activeStartedAt;
  }
  return run.startedAt;
}

export function extractTriggerSummary(payload: unknown): string {
  if (typeof payload === 'string') {
    const clean = payload.replace(/\s+/g, ' ').trim();
    return clean.length > 80 ? `${clean.slice(0, 80)}…` : clean;
  }
  if (payload && typeof payload === 'object' && !Array.isArray(payload)) {
    const rec = payload as Record<string, unknown>;
    for (const key of ['message', 'text', 'title', 'event']) {
      const val = rec[key];
      if (typeof val === 'string' && val.trim()) {
        const clean = val.replace(/\s+/g, ' ').trim();
        return clean.length > 80 ? `${clean.slice(0, 80)}…` : clean;
      }
    }
  }
  return '';
}

export function extractReadableOutput(output: unknown): {
  prose: string | null;
  hasStructuredExtra: boolean;
} {
  if (typeof output === 'string') {
    return { prose: output, hasStructuredExtra: false };
  }
  if (output && typeof output === 'object' && !Array.isArray(output)) {
    const rec = output as Record<string, unknown>;
    const keys = Object.keys(rec);
    for (const key of READABLE_OUTPUT_KEYS) {
      const val = rec[key];
      if (typeof val === 'string' && val.trim()) {
        return { prose: val, hasStructuredExtra: keys.length > 1 };
      }
    }
  }
  return { prose: null, hasStructuredExtra: false };
}

export function extractStructuredInputEntries(
  input: unknown,
): Array<{ key: string; value: string }> | null {
  if (!input || typeof input !== 'object' || Array.isArray(input)) return null;
  const rec = input as Record<string, unknown>;
  const rawEntries = Object.entries(rec);
  if (rawEntries.length === 0 || rawEntries.length > 8) return null;
  const out: Array<{ key: string; value: string }> = [];
  for (const [key, val] of rawEntries) {
    if (val == null) continue;
    if (typeof val === 'string') {
      if (!val.trim()) continue;
      out.push({ key, value: val });
    } else if (typeof val === 'number' || typeof val === 'boolean') {
      out.push({ key, value: String(val) });
    } else {
      return null;
    }
  }
  return out.length > 0 ? out : null;
}

export function summarizeCheckpointPreview(cp: StepCheckpoint): string {
  if (cp.error) return cp.error.replace(/\s+/g, ' ').trim();
  const { prose } = extractReadableOutput(cp.output);
  if (prose) return prose.replace(/\s+/g, ' ').trim();
  return '';
}

export function extractSettledToolTrace(trace: StepCheckpoint['trace']): SettledToolTraceItem[] {
  if (!Array.isArray(trace) || trace.length === 0) return [];
  const items: SettledToolTraceItem[] = [];
  const byId = new Map<string, SettledToolTraceItem>();
  for (let i = 0; i < trace.length; i += 1) {
    const ev = trace[i];
    if (!ev || ev.type !== 'tool') continue;
    const rawId = typeof ev.id === 'string' && ev.id.trim() ? ev.id.trim() : `tool-${i}`;
    const name = typeof ev.name === 'string' && ev.name.trim() ? ev.name.trim() : 'tool';
    const status = typeof ev.status === 'string' && ev.status.trim() ? ev.status.trim() : 'done';
    const input = typeof ev.input === 'string' ? ev.input : undefined;
    const output = typeof ev.output === 'string' ? ev.output : undefined;
    const error = typeof ev.error === 'string' ? ev.error : undefined;

    const existing = byId.get(rawId);
    if (existing) {
      existing.name = name || existing.name;
      existing.status = status;
      if (input !== undefined) existing.input = input;
      if (output !== undefined) existing.output = output;
      if (error !== undefined) existing.error = error;
    } else {
      const item: SettledToolTraceItem = {
        id: rawId,
        name,
        status,
        ...(input !== undefined ? { input } : {}),
        ...(output !== undefined ? { output } : {}),
        ...(error !== undefined ? { error } : {}),
      };
      byId.set(rawId, item);
      items.push(item);
    }
  }
  return items;
}

export function estimateTextTokens(text: string): number {
  if (!text) return 0;
  let cjk = 0;
  let other = 0;
  for (const ch of text) {
    const code = ch.codePointAt(0) ?? 0;
    if (
      (code >= 0x2e80 && code <= 0x9fff) ||
      (code >= 0xac00 && code <= 0xd7af) ||
      (code >= 0xf900 && code <= 0xfaff) ||
      (code >= 0xfe30 && code <= 0xfe4f) ||
      (code >= 0xff00 && code <= 0xffef)
    ) {
      cjk += 1;
    } else {
      other += 1;
    }
  }
  return Math.ceil(cjk + other / 4);
}

function estimateValueTokens(value: unknown): number {
  if (value == null) return 0;
  if (typeof value === 'string') return estimateTextTokens(value);
  try {
    return estimateTextTokens(JSON.stringify(value));
  } catch {
    return 0;
  }
}

export function resolveCheckpointTokens(cp: StepCheckpoint): {
  tokens: number;
  estimated: boolean;
} {
  if ((cp.tokensUsed ?? 0) > 0) {
    return { tokens: cp.tokensUsed, estimated: false };
  }
  let est = estimateValueTokens(cp.input) + estimateValueTokens(cp.output);
  if (Array.isArray(cp.trace)) {
    for (const ev of cp.trace) {
      if (!ev) continue;
      if (typeof ev.input === 'string') est += estimateTextTokens(ev.input);
      if (typeof ev.output === 'string') est += estimateTextTokens(ev.output);
      if (typeof ev.text === 'string') est += estimateTextTokens(ev.text);
      if (typeof ev.error === 'string') est += estimateTextTokens(ev.error);
    }
  }
  return est > 0 ? { tokens: est, estimated: true } : { tokens: 0, estimated: false };
}

export function resolveRunTokens(
  run: BotRun,
  checkpoints?: readonly StepCheckpoint[],
): { tokens: number; estimated: boolean } {
  if ((run.usage?.totalTokens ?? 0) > 0) {
    return { tokens: run.usage.totalTokens, estimated: false };
  }
  if (checkpoints && checkpoints.length > 0) {
    const exactSum = checkpoints.reduce((acc, cp) => acc + (cp.tokensUsed || 0), 0);
    if (exactSum > 0) {
      return { tokens: exactSum, estimated: false };
    }
    let est = estimateValueTokens(run.triggerPayload);
    for (const cp of checkpoints) {
      est += resolveCheckpointTokens(cp).tokens;
    }
    if (est > 0) {
      return { tokens: est, estimated: true };
    }
  }
  return { tokens: 0, estimated: false };
}
