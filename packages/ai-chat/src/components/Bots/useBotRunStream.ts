import { useEffect, useMemo, useState } from 'react';

import { api, hasTransport } from '../../services/api';
import type { HarnessTraceEvent } from '../../services/harnessClient';
import { reduceTraceCached, type TraceEntry } from '../../utils/toolTrace';

import type { BotRun, BotRunDetail, BotSpec, StepCheckpoint } from './DagEditor/types';

export interface BotRunLiveStream {
  text: string;
  thinking: boolean;
  trace: HarnessTraceEvent[];
  startedAt: number;
}

interface RawRunStreamEvent {
  runId: string;
  botId: string;
  nodeId?: string;
  kind: 'reset' | 'delta' | 'thinking' | 'trace';
  text?: string;
  active?: boolean;
  event?: Record<string, unknown>;
}

function toTraceEvent(raw: Record<string, unknown> | undefined): HarnessTraceEvent | null {
  if (!raw || typeof raw !== 'object') return null;
  if (raw.type === 'thinking') {
    if (typeof raw.text !== 'string') return null;
    return {
      type: 'thinking',
      text: raw.text,
      ...(typeof raw.at === 'number' ? { at: raw.at } : {}),
      ...(typeof raw.endedAt === 'number' ? { endedAt: raw.endedAt } : {}),
      ...(typeof raw.textAt === 'number' ? { textAt: raw.textAt } : {}),
    };
  }
  if (raw.type === 'tool') {
    const name = typeof raw.name === 'string' ? raw.name : '';
    const status = raw.status;
    if (!name || (status !== 'start' && status !== 'done' && status !== 'error')) return null;
    const output =
      typeof raw.output === 'string'
        ? raw.output
        : typeof raw.error === 'string'
          ? raw.error
          : undefined;
    return {
      type: 'tool',
      name,
      status,
      ...(typeof raw.id === 'string' ? { id: raw.id } : {}),
      ...(typeof raw.title === 'string' ? { title: raw.title } : {}),
      ...(typeof raw.detail === 'string' ? { detail: raw.detail } : {}),
      ...(typeof raw.input === 'string' ? { input: raw.input } : {}),
      ...(output !== undefined ? { output } : {}),
      ...(typeof raw.at === 'number' ? { at: raw.at } : {}),
      ...(typeof raw.endedAt === 'number' ? { endedAt: raw.endedAt } : {}),
      ...(typeof raw.textAt === 'number' ? { textAt: raw.textAt } : {}),
    };
  }
  return null;
}

function mergeStreamTrace(prev: HarnessTraceEvent[], ev: HarnessTraceEvent): HarnessTraceEvent[] {
  if (ev.type === 'thinking') {
    const last = prev[prev.length - 1];
    if (last?.type === 'thinking' && (last.textAt ?? 0) === (ev.textAt ?? 0)) {
      const next = [...prev];
      next[next.length - 1] = ev;
      return next;
    }
    return [...prev, ev];
  }
  if (ev.type === 'tool' && ev.id && ev.status === 'start') {
    const entryId = ev.id;
    const idx = prev.findIndex((item) => item.type === 'tool' && item.id === entryId);
    if (idx >= 0) {
      const next = [...prev];
      next[idx] = ev;
      return next;
    }
  }
  return [...prev, ev];
}

function safeJson(val: unknown): string | undefined {
  if (val === undefined || val === null) return undefined;
  if (typeof val === 'string') return val.length > 4000 ? `${val.slice(0, 4000)}…` : val;
  try {
    const s = JSON.stringify(val, null, 2);
    return s.length > 4000 ? `${s.slice(0, 4000)}…` : s;
  } catch {
    return String(val);
  }
}

const INTERMEDIATE_NODE_TYPES = new Set([
  'connector_action',
  'transform',
  'router',
  'ledger_op',
  'blackboard_op',
  'emit_event',
  'parallel_map',
  'evaluator_loop',
  'agent',
]);

/**
 * Converts durable StepCheckpoints (preferring persisted checkpoint.trace, and
 * synthesizing step entries for intermediate DAG nodes) into a unified
 * HarnessTraceEvent[] consumed by <AssistantBody>.
 */
export function buildSettledRunTrace(bot: BotSpec, detail?: BotRunDetail): HarnessTraceEvent[] {
  const cps = detail?.checkpoints ?? [];
  if (!cps.length) return [];
  const nodeMap = new Map(bot.playbook.nodes.map((n) => [n.id, n]));
  const lastReplyCp = findLastReplyCheckpoint(cps, nodeMap);
  const out: HarnessTraceEvent[] = [];

  for (const cp of cps) {
    const node = nodeMap.get(cp.nodeId);
    const isFinalReply = lastReplyCp?.nodeId === cp.nodeId;
    const rawTrace = Array.isArray(cp.trace) ? cp.trace : [];
    if (rawTrace.length > 0) {
      for (const item of rawTrace) {
        const ev = toTraceEvent(item);
        if (!ev) continue;
        // Intermediate steps sit before the final reply text so they never slice into it.
        out.push(isFinalReply ? ev : { ...ev, textAt: 0 });
      }
      continue;
    }
    if (!node || isFinalReply || node.type === 'trigger' || cp.status === 'skipped') {
      continue;
    }
    if (!INTERMEDIATE_NODE_TYPES.has(node.type)) continue;
    const name = node.label?.trim() || node.type;
    const callId = `cp_${cp.nodeId}_${cp.attempt}`;
    const startAt = cp.startedAt;
    const endAt = cp.finishedAt ?? startAt + (cp.durationMs || 0);
    const status = cp.status === 'failed' ? 'error' : cp.status === 'running' ? 'start' : 'done';
    const input = safeJson(cp.input);
    const output = cp.status === 'failed' ? cp.error : safeJson(cp.output);
    out.push({
      type: 'tool',
      id: callId,
      name,
      title: name,
      status: 'start',
      ...(input ? { input } : {}),
      at: startAt,
      textAt: 0,
    });
    if (status !== 'start') {
      out.push({
        type: 'tool',
        id: callId,
        name,
        title: name,
        status,
        ...(input ? { input } : {}),
        ...(output ? { output } : {}),
        at: endAt,
        endedAt: endAt,
        textAt: 0,
      });
    }
  }
  return out;
}

function findLastReplyCheckpoint(
  cps: StepCheckpoint[],
  nodeMap: Map<string, BotSpec['playbook']['nodes'][number]>,
): StepCheckpoint | undefined {
  for (let i = cps.length - 1; i >= 0; i--) {
    const cp = cps[i]!;
    if (cp.status !== 'completed') continue;
    const nodeType = nodeMap.get(cp.nodeId)?.type;
    if (nodeType === 'trigger') continue;
    if (cp.output !== undefined && cp.output !== null) return cp;
  }
  return undefined;
}

export function countToolEntries(entries: readonly TraceEntry[]): number {
  let n = 0;
  for (const e of entries) {
    if (e.type === 'tool') n++;
  }
  return n;
}

export function buildTraceEntries(trace: readonly HarnessTraceEvent[]): TraceEntry[] {
  return trace.length ? reduceTraceCached(trace) : [];
}

/**
 * Subscribes to `bots.runStream` when a live host transport is connected and
 * tracks per-run live text, thinking flag, and tool trace for BotChatPanel.
 */
export function useBotRunStream(
  botId: string,
  orderedRuns: readonly BotRun[],
  detailsByRunId: Readonly<Record<string, BotRunDetail>>,
): Record<string, BotRunLiveStream> {
  const [streams, setStreams] = useState<Record<string, BotRunLiveStream>>({});

  useEffect(() => {
    if (!hasTransport() || !botId) return;
    const off = api.on('bots.runStream', (raw) => {
      const ev = raw as RawRunStreamEvent;
      if (!ev || ev.botId !== botId || !ev.runId) return;
      setStreams((prev) => {
        const cur: BotRunLiveStream = prev[ev.runId] ?? {
          text: '',
          thinking: false,
          trace: [],
          startedAt: Date.now(),
        };
        if (ev.kind === 'reset') {
          return {
            ...prev,
            [ev.runId]: {
              text: '',
              thinking: false,
              trace: [],
              startedAt: cur.startedAt,
            },
          };
        }
        if (ev.kind === 'delta') {
          const delta = typeof ev.text === 'string' ? ev.text : '';
          if (!delta) return prev;
          return {
            ...prev,
            [ev.runId]: { ...cur, thinking: false, text: cur.text + delta },
          };
        }
        if (ev.kind === 'thinking') {
          return {
            ...prev,
            [ev.runId]: { ...cur, thinking: Boolean(ev.active) },
          };
        }
        if (ev.kind === 'trace') {
          const parsed = toTraceEvent(ev.event);
          if (!parsed) return prev;
          return {
            ...prev,
            [ev.runId]: {
              ...cur,
              thinking: parsed.type === 'thinking' ? true : cur.thinking,
              trace: mergeStreamTrace(cur.trace, parsed),
            },
          };
        }
        return prev;
      });
    });
    return () => {
      off();
    };
  }, [botId]);

  return useMemo(() => {
    const activeOrUnloaded: Record<string, BotRunLiveStream> = {};
    const statusById = new Map(orderedRuns.map((r) => [r.id, r.status]));
    for (const [runId, st] of Object.entries(streams)) {
      const status = statusById.get(runId);
      const isTerminal =
        status !== undefined &&
        status !== 'queued' &&
        status !== 'running' &&
        status !== 'waiting_approval';
      if (isTerminal && detailsByRunId[runId]) continue;
      activeOrUnloaded[runId] = st;
    }
    return activeOrUnloaded;
  }, [detailsByRunId, orderedRuns, streams]);
}
