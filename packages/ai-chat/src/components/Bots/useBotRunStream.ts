import { useEffect, useMemo, useRef, useState } from 'react';

import { api, hasTransport } from '../../services/api';
import type { HarnessTraceEvent } from '../../services/harnessClient';
import { onHostTransportReconnect } from '../../services/hostReconnect';
import { reduceTraceCached, type TraceEntry } from '../../utils/toolTrace';

import type { BotRun, BotRunDetail, BotSpec, StepCheckpoint } from './DagEditor/types';

export interface BotRunLiveStream {
  nodeId?: string;
  seq: number;
  hydrated: boolean;
  text: string;
  thinking: boolean | undefined;
  trace: HarnessTraceEvent[];
  startedAt: number;
}

interface RawRunStreamEvent {
  runId: string;
  botId: string;
  nodeId?: string;
  seq?: number;
  kind: 'reset' | 'delta' | 'thinking' | 'trace';
  text?: string;
  fullText?: string;
  offset?: number;
  active?: boolean;
  event?: Record<string, unknown>;
  trace?: Record<string, unknown>[];
}

interface CachedRunStream extends BotRunLiveStream {
  botId: string;
  pendingEvents: RawRunStreamEvent[];
}

function toTraceEvent(raw: Record<string, unknown> | undefined): HarnessTraceEvent | null {
  if (!raw || typeof raw !== 'object') return null;
  if (raw.type === 'interject') {
    if (typeof raw.text !== 'string' || !raw.text.trim()) return null;
    return {
      type: 'interject',
      text: raw.text,
      ...(typeof raw.at === 'number' ? { at: raw.at } : {}),
      ...(typeof raw.textAt === 'number' ? { textAt: raw.textAt } : {}),
    };
  }
  if (raw.type === 'system') {
    if (typeof raw.text !== 'string' || !raw.text.trim()) return null;
    return {
      type: 'system',
      ...(typeof raw.tag === 'string' && raw.tag.trim() ? { tag: raw.tag } : {}),
      text: raw.text,
      ...(typeof raw.detail === 'string' && raw.detail.trim() ? { detail: raw.detail } : {}),
      ...(typeof raw.at === 'number' ? { at: raw.at } : {}),
      ...(typeof raw.textAt === 'number' ? { textAt: raw.textAt } : {}),
    };
  }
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

function parseRawTrace(rawList: unknown): HarnessTraceEvent[] {
  if (!Array.isArray(rawList) || rawList.length === 0) return [];
  const out: HarnessTraceEvent[] = [];
  for (const item of rawList) {
    const ev = toTraceEvent(item as Record<string, unknown>);
    if (ev) out.push(ev);
  }
  return out;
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

function pushSynthesizedCheckpointTrace(
  out: HarnessTraceEvent[],
  node: BotSpec['playbook']['nodes'][number],
  cp: StepCheckpoint,
): void {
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
    pushSynthesizedCheckpointTrace(out, node, cp);
  }
  return out;
}

/**
 * Combines upstream durable checkpoints with the active node's live stream trace
 * (falling back to the running checkpoint's persisted trace when the live buffer
 * has not received events yet).
 */
export function buildLiveRunTrace(
  bot: BotSpec,
  detail?: BotRunDetail,
  liveState?: BotRunLiveStream,
): HarnessTraceEvent[] {
  const cps = detail?.checkpoints ?? [];
  const liveHasTrace = Boolean(liveState?.trace?.length);
  const liveNodeId = liveState?.nodeId;
  if (!cps.length) {
    return liveHasTrace ? [...liveState!.trace] : [];
  }
  const nodeMap = new Map(bot.playbook.nodes.map((n) => [n.id, n]));
  const out: HarnessTraceEvent[] = [];

  for (const cp of cps) {
    if (liveHasTrace && liveNodeId && cp.nodeId === liveNodeId) {
      continue;
    }
    const node = nodeMap.get(cp.nodeId);
    const rawTrace = Array.isArray(cp.trace) ? cp.trace : [];
    if (rawTrace.length > 0) {
      const isCurrentNode =
        Boolean(liveNodeId && cp.nodeId === liveNodeId) || cp.status === 'running';
      for (const item of rawTrace) {
        const ev = toTraceEvent(item);
        if (!ev) continue;
        out.push(isCurrentNode ? ev : { ...ev, textAt: 0 });
      }
      continue;
    }
    if (!node || node.type === 'trigger' || cp.status === 'skipped') {
      continue;
    }
    if (!INTERMEDIATE_NODE_TYPES.has(node.type)) continue;
    pushSynthesizedCheckpointTrace(out, node, cp);
  }

  if (liveHasTrace) {
    for (const ev of liveState!.trace) {
      out.push(ev);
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

function applyStreamEvent(cur: CachedRunStream, ev: RawRunStreamEvent): CachedRunStream {
  const seq = typeof ev.seq === 'number' ? ev.seq : cur.seq;
  if (ev.kind === 'reset') {
    return {
      botId: ev.botId,
      nodeId: ev.nodeId ?? cur.nodeId,
      seq,
      hydrated: true,
      text: '',
      thinking: undefined,
      trace: parseRawTrace(ev.trace),
      startedAt: cur.startedAt,
      pendingEvents: [],
    };
  }
  if (ev.kind === 'delta') {
    const delta = typeof ev.text === 'string' ? ev.text : '';
    if (!delta) return cur;
    const fullText = typeof ev.fullText === 'string' ? ev.fullText : undefined;
    const offset =
      typeof ev.offset === 'number' && ev.offset >= 0 ? Math.floor(ev.offset) : undefined;
    let text = fullText ?? cur.text + delta;
    if (fullText === undefined && offset !== undefined) {
      const currentLength = cur.text.length;
      const end = offset + delta.length;
      if (currentLength < offset) {
        return {
          ...cur,
          nodeId: ev.nodeId ?? cur.nodeId,
          hydrated: false,
          thinking: false,
          pendingEvents: [...cur.pendingEvents, ev].slice(-200),
        };
      }
      if (currentLength >= end) {
        text = cur.text;
      } else if (currentLength > offset) {
        text = cur.text + delta.slice(currentLength - offset);
      }
    }
    return {
      ...cur,
      nodeId: ev.nodeId ?? cur.nodeId,
      seq,
      thinking: false,
      text,
    };
  }
  if (ev.kind === 'thinking') {
    return {
      ...cur,
      nodeId: ev.nodeId ?? cur.nodeId,
      seq,
      thinking: Boolean(ev.active),
    };
  }
  if (ev.kind === 'trace') {
    const parsed = toTraceEvent(ev.event);
    if (!parsed) return cur;
    return {
      ...cur,
      nodeId: ev.nodeId ?? cur.nodeId,
      seq,
      thinking: parsed.type === 'thinking' ? true : cur.thinking,
      trace: mergeStreamTrace(cur.trace, parsed),
    };
  }
  return cur;
}

// Ref-counted module-level subscription & bounded cache so switching Bots or HMR
// does not drop live stream progress while avoiding leaked listeners.
const CACHE_MAX_ENTRIES = 64;
const streamCache = new Map<string, CachedRunStream>();
const streamListeners = new Set<() => void>();
let subscriberCount = 0;
let unsubscribeStream: (() => void) | null = null;
let unsubscribeReconnect: (() => void) | null = null;
let pendingNotifyRaf: number | null = null;

function cacheKey(botId: string, runId: string): string {
  return `${botId}:${runId}`;
}

function pruneCache(): void {
  while (streamCache.size > CACHE_MAX_ENTRIES) {
    const oldest = streamCache.keys().next().value;
    if (oldest === undefined) break;
    streamCache.delete(oldest);
  }
}

function notifyStreamListeners(): void {
  if (pendingNotifyRaf !== null && typeof cancelAnimationFrame === 'function') {
    cancelAnimationFrame(pendingNotifyRaf);
    pendingNotifyRaf = null;
  }
  for (const fn of [...streamListeners]) fn();
}

const IN_VITEST = Boolean(
  (globalThis as { process?: { env?: Record<string, string | undefined> } }).process?.env?.VITEST,
);

function scheduleNotifyStreamListeners(): void {
  if (IN_VITEST || typeof requestAnimationFrame !== 'function') {
    notifyStreamListeners();
    return;
  }
  if (pendingNotifyRaf !== null) return;
  pendingNotifyRaf = requestAnimationFrame(() => {
    pendingNotifyRaf = null;
    for (const fn of [...streamListeners]) fn();
  });
}

function handleRawStreamEvent(raw: unknown): void {
  const ev = raw as RawRunStreamEvent;
  if (!ev || !ev.botId || !ev.runId) return;
  const key = cacheKey(ev.botId, ev.runId);
  const existing = streamCache.get(key);
  const hasSeq = typeof ev.seq === 'number';
  const cur: CachedRunStream = existing ?? {
    botId: ev.botId,
    nodeId: ev.nodeId,
    seq: 0,
    hydrated: false,
    text: '',
    thinking: undefined,
    trace: [],
    startedAt: Date.now(),
    pendingEvents: [],
  };

  if (cur.hydrated && hasSeq && ev.seq! <= cur.seq) {
    return;
  }

  let next: CachedRunStream;
  if (!hasSeq || ev.kind === 'reset' || ev.seq === 1) {
    next = {
      ...applyStreamEvent(cur, ev),
      hydrated: true,
      pendingEvents: [],
    };
  } else if (!cur.hydrated) {
    const applied = applyStreamEvent(cur, ev);
    const pending = [...cur.pendingEvents, ev].slice(-200);
    next = { ...applied, hydrated: false, pendingEvents: pending };
  } else {
    next = applyStreamEvent(cur, ev);
  }

  streamCache.delete(key);
  streamCache.set(key, next);
  pruneCache();
  if (ev.kind === 'reset') {
    notifyStreamListeners();
  } else {
    scheduleNotifyStreamListeners();
  }
}

function handleTransportReconnect(): void {
  if (streamCache.size === 0) return;
  for (const entry of streamCache.values()) {
    entry.hydrated = false;
  }
  notifyStreamListeners();
}

function retainStreamSubscription(onChange: () => void): () => void {
  streamListeners.add(onChange);
  subscriberCount += 1;
  if (subscriberCount === 1 && hasTransport()) {
    unsubscribeStream = api.on('bots.runStream', handleRawStreamEvent);
    unsubscribeReconnect = onHostTransportReconnect(handleTransportReconnect);
  }
  return () => {
    streamListeners.delete(onChange);
    subscriberCount = Math.max(0, subscriberCount - 1);
    if (subscriberCount === 0) {
      if (pendingNotifyRaf !== null && typeof cancelAnimationFrame === 'function') {
        cancelAnimationFrame(pendingNotifyRaf);
        pendingNotifyRaf = null;
      }
      unsubscribeStream?.();
      unsubscribeStream = null;
      unsubscribeReconnect?.();
      unsubscribeReconnect = null;
    }
  };
}

function computeHydratedStream(
  botId: string,
  detail: BotRunDetail,
  cur: CachedRunStream | undefined,
): CachedRunStream | null {
  const live = detail.live;
  if (!live || typeof live.seq !== 'number' || !detail.run.id) return null;
  if (cur && cur.hydrated && live.seq <= cur.seq) {
    return cur;
  }
  let next: CachedRunStream = {
    botId,
    nodeId: live.nodeId,
    seq: live.seq,
    hydrated: true,
    text: typeof live.text === 'string' ? live.text : '',
    thinking: typeof live.thinking === 'boolean' ? live.thinking : undefined,
    trace: parseRawTrace(live.trace),
    startedAt:
      typeof live.startedAt === 'number' && live.startedAt > 0 ? live.startedAt : Date.now(),
    pendingEvents: [],
  };
  if (cur && !cur.hydrated && cur.pendingEvents.length > 0) {
    const replay = cur.pendingEvents
      .filter((ev) => typeof ev.seq === 'number' && ev.seq > live.seq)
      .sort((a, b) => (a.seq ?? 0) - (b.seq ?? 0));
    for (let i = 0; i < replay.length; i++) {
      const ev = replay[i]!;
      const applied = applyStreamEvent(next, ev);
      if (!applied.hydrated) {
        next = {
          ...applied,
          pendingEvents: replay.slice(i).slice(-200),
        };
        break;
      }
      next = applied;
    }
  }
  return next;
}

/**
 * Subscribes to `bots.runStream` via a ref-counted module listener and hydrates
 * mid-run snapshots from `detailsByRunId[runId].live` with seq-ordered replay.
 */
export function useBotRunStream(
  botId: string,
  orderedRuns: readonly BotRun[],
  detailsByRunId: Readonly<Record<string, BotRunDetail>>,
  onNeedRehydrate?: (runId: string) => void,
): Record<string, BotRunLiveStream> {
  const [tick, setTick] = useState(0);
  const rehydrateRequestedRef = useRef<Map<string, string>>(new Map());
  const onNeedRehydrateRef = useRef(onNeedRehydrate);
  useEffect(() => {
    onNeedRehydrateRef.current = onNeedRehydrate;
  }, [onNeedRehydrate]);

  useEffect(() => {
    if (!hasTransport() || !botId) return;
    return retainStreamSubscription(() => setTick((v) => v + 1));
  }, [botId]);

  useEffect(() => {
    if (!botId) return;
    for (const run of orderedRuns) {
      const detail = detailsByRunId[run.id];
      const key = cacheKey(botId, run.id);
      const isTerminal =
        run.status !== 'queued' && run.status !== 'running' && run.status !== 'waiting_approval';
      if (isTerminal) {
        rehydrateRequestedRef.current.delete(run.id);
        if (detail) streamCache.delete(key);
        continue;
      }
      if (detail) {
        const cur = streamCache.get(key);
        const next = computeHydratedStream(botId, detail, cur);
        if (next && next !== cur) {
          streamCache.delete(key);
          streamCache.set(key, next);
          pruneCache();
        }
      }
      const latest = streamCache.get(key);
      if (latest?.hydrated) {
        rehydrateRequestedRef.current.delete(run.id);
      } else if (latest && !latest.hydrated && onNeedRehydrateRef.current) {
        const reqKey = `${latest.seq}:${latest.pendingEvents.length}`;
        if (rehydrateRequestedRef.current.get(run.id) !== reqKey) {
          rehydrateRequestedRef.current.set(run.id, reqKey);
          onNeedRehydrateRef.current(run.id);
        }
      }
    }
  }, [botId, detailsByRunId, orderedRuns, tick]);

  return useMemo(() => {
    void tick;
    const out: Record<string, BotRunLiveStream> = {};
    if (!botId) return out;
    for (const run of orderedRuns) {
      const key = cacheKey(botId, run.id);
      const cached = streamCache.get(key);
      const detail = detailsByRunId[run.id];
      const isTerminal =
        run.status !== 'queued' && run.status !== 'running' && run.status !== 'waiting_approval';
      if (isTerminal && detail) continue;
      const effective =
        !isTerminal && detail ? (computeHydratedStream(botId, detail, cached) ?? cached) : cached;
      if (effective) out[run.id] = effective;
    }
    return out;
  }, [botId, detailsByRunId, orderedRuns, tick]);
}
