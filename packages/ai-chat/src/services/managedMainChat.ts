import { SDKError, SDKErrorCodes, type AppClient } from '@nomi-ai/ai-sdk-client';
import { t } from '@nomi-ai/ui';

import type { ChatMessage } from '../types/chat';
import { streamUiUpdateIntervalMs } from '../utils/streamPolicy';
import { normalizePlanEntries } from '../utils/toolTrace';

import { DISPLAY_MAX_BYTES, DISPLAY_PAGE_LIMIT } from './conversationStore/types';
import { toWireModelOverride, type CustomAgentModelOverride } from './customAgents';
import { stripInlineTextForPathAttachments } from './fileAttachments';
import type { HarnessTraceEvent } from './harnessClient';
import {
  createManagedBaseMessagesState,
  loadManagedBaseMessagesOnce,
  resetManagedBaseMessages,
} from './managedStreamProjector';
import type { ArtifactRef } from './studio';

type Port = Pick<AppClient, 'conversations' | 'on'>;
export type ManagedRuntimeState = Awaited<ReturnType<Port['conversations']['runtimeState']>>;
export type ManagedSendOptions = {
  artifactRefs?: ArtifactRef[];
  images?: string[];
  messageId?: string;
  turnId?: string;
  /** System prompt extras for managed API turns (persona hooks + custom agents). */
  systemExtra?: string;
  /** Optional custom agent ID resolved and rendered by the Go runtime. */
  customAgentId?: string;
  /** Variable bindings expanded into customAgent system prompt. */
  customAgentVars?: Record<string, string>;
  /** Per-turn custom-agent model routing; does not persist a session model switch. */
  modelOverride?: CustomAgentModelOverride;
  retry?: { messageId: string; turnId: string };
  onWindowMeta?: (meta: { hasEarlier: boolean }) => void;
};

export function createManagedMessageId(): string {
  return `m_${Date.now().toString(36)}_${Math.random().toString(36).slice(2)}`;
}

const RUNTIME_BUDGET_RE =
  /conversationruntime:\s+.+?\s+is\s+(\d+)\s+serialized UTF-8 bytes,\s+budget is\s+(\d+)/i;

function errorCodeOf(err: unknown): string {
  if (err && typeof err === 'object' && 'code' in err && typeof err.code === 'string') {
    return err.code;
  }
  return '';
}

function formatByteCount(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 1024) return `${Math.max(0, Math.round(bytes))} B`;
  if (bytes < 1024 * 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

function isRequestTooLargeError(err: unknown): boolean {
  const code = errorCodeOf(err);
  const msg = err instanceof Error ? err.message : String(err);
  return (
    code === 'RUNTIME_REQUEST_TOO_LARGE' ||
    msg.includes('RUNTIME_REQUEST_TOO_LARGE') ||
    RUNTIME_BUDGET_RE.test(msg)
  );
}

function isRuntimeUnresolvedError(err: unknown): boolean {
  const code = errorCodeOf(err);
  const msg = err instanceof Error ? err.message : String(err);
  return (
    code === 'RUNTIME_UNRESOLVED' ||
    msg.includes('RUNTIME_UNRESOLVED') ||
    msg.includes('binding state unknown')
  );
}

function isAbortLikeError(err: unknown): boolean {
  return err instanceof Error && err.name === 'AbortError';
}

function isRuntimeBusyError(err: unknown): boolean {
  const code = errorCodeOf(err);
  const msg = err instanceof Error ? err.message : String(err);
  return code === 'RUNTIME_BUSY' || msg.includes('RUNTIME_BUSY');
}

function isRuntimeUnavailableError(err: unknown): boolean {
  const code = errorCodeOf(err);
  const msg = err instanceof Error ? err.message : String(err);
  return code === 'RUNTIME_UNAVAILABLE' || msg.includes('RUNTIME_UNAVAILABLE');
}

export function isStaleRuntimeError(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err);
  return (
    errorCodeOf(err) === 'RUNTIME_STALE' ||
    msg.includes('RUNTIME_STALE') ||
    msg.includes('does not own the active attempt') ||
    msg.includes('stale native binding')
  );
}

export function formatManagedRuntimeError(err: unknown): string {
  const code = errorCodeOf(err);
  const msg = err instanceof Error ? err.message : String(err);
  if (code === 'RUNTIME_BUSY' || msg.includes('RUNTIME_BUSY')) {
    return t('ui.chat-settings.managed-error-busy');
  }
  if (isStaleRuntimeError(err)) {
    return t('ui.chat-settings.managed-error-stale');
  }
  if (code === 'RUNTIME_UNAVAILABLE' || msg.includes('RUNTIME_UNAVAILABLE')) {
    return t('ui.chat-settings.managed-error-unavailable');
  }
  if (isRuntimeUnresolvedError(err)) {
    return t('ui.chat-settings.managed-error-unresolved');
  }
  if (isRequestTooLargeError(err)) {
    const m = RUNTIME_BUDGET_RE.exec(msg);
    if (m) {
      const need = Number(m[1]);
      const limit = Number(m[2]);
      if (Number.isFinite(need) && Number.isFinite(limit) && limit > 0) {
        return t(
          'ui.chat-settings.managed-error-request-too-large',
          formatByteCount(need),
          formatByteCount(limit),
        );
      }
    }
    return t('ui.chat-settings.managed-error-request-too-large-generic');
  }
  return msg;
}

export function wrapManagedSendError(err: unknown): Error {
  if (isAbortLikeError(err)) {
    return err as Error;
  }
  if (isRequestTooLargeError(err)) {
    return new SDKError(SDKErrorCodes.E_REQUEST_TOO_LARGE, formatManagedRuntimeError(err), {
      retryable: false,
      hint: 'dismiss',
      cause: err,
    });
  }
  if (isRuntimeUnresolvedError(err)) {
    return new SDKError(
      SDKErrorCodes.E_RUNTIME_UNRESOLVED,
      t('ui.chat-settings.managed-error-unresolved'),
      { retryable: false, hint: 'dismiss', cause: err },
    );
  }
  if (isStaleRuntimeError(err)) {
    return new SDKError(SDKErrorCodes.E_RUNTIME_STALE, t('ui.chat-settings.managed-error-stale'), {
      retryable: false,
      hint: 'dismiss',
      cause: err,
    });
  }
  if (isRuntimeBusyError(err)) {
    return new SDKError(SDKErrorCodes.E_RUNTIME_BUSY, t('ui.chat-settings.managed-error-busy'), {
      retryable: false,
      hint: 'dismiss',
      cause: err,
    });
  }
  if (isRuntimeUnavailableError(err)) {
    return new SDKError(
      SDKErrorCodes.E_RUNTIME_UNAVAILABLE,
      t('ui.chat-settings.managed-error-unavailable'),
      { retryable: false, hint: 'dismiss', cause: err },
    );
  }
  return err instanceof Error ? err : new Error(String(err));
}

export function isAutoAbandonableState(
  state:
    | {
        phase?: string;
        recovery?: string;
        pendingSwitch?: unknown;
      }
    | null
    | undefined,
): boolean {
  if (!state || state.pendingSwitch) return false;
  return (
    (state.phase === 'uncertain' && state.recovery !== 'unknown') ||
    (state.phase === 'canceled' && state.recovery === 'unknown')
  );
}

export interface ManagedDraftTraceCache {
  attemptKey: string;
  byKey: Map<string, { sig: string; event: HarnessTraceEvent }>;
  lastArray?: HarnessTraceEvent[];
}

export function createManagedDraftTraceCache(): ManagedDraftTraceCache {
  return { attemptKey: '', byKey: new Map() };
}

function buildDraftTrace(
  state: ManagedRuntimeState,
  traceCache?: ManagedDraftTraceCache,
): HarnessTraceEvent[] | undefined {
  const attemptKey = state.token?.attemptId ?? '';
  if (traceCache && traceCache.attemptKey !== attemptKey) {
    traceCache.attemptKey = attemptKey;
    traceCache.byKey.clear();
    traceCache.lastArray = undefined;
  }
  const prevMap = traceCache?.byKey;
  const nextMap = traceCache ? new Map<string, { sig: string; event: HarnessTraceEvent }>() : null;
  const pushCached = (
    out: HarnessTraceEvent[],
    key: string,
    sig: string,
    create: () => HarnessTraceEvent,
  ) => {
    const hit = prevMap?.get(key);
    const ev = hit && hit.sig === sig ? hit.event : create();
    if (nextMap) nextMap.set(key, { sig, event: ev });
    out.push(ev);
  };

  const out: HarnessTraceEvent[] = [];
  const hasTraceThinking = (state.trace ?? []).some((tr) => tr.kind === 'thinking');
  if (state.thinking && !hasTraceThinking) {
    pushCached(out, 'stream-thinking', `t:${state.thinking}`, () => ({
      type: 'thinking',
      text: state.thinking!,
    }));
  }
  const traceList = state.trace ?? [];
  for (let idx = 0; idx < traceList.length; idx++) {
    const tr = traceList[idx]!;
    if (tr.kind === 'agent') continue;
    if (tr.kind === 'plan-removed') {
      const targetId = tr.detail?.trim() || 'default';
      for (let i = out.length - 1; i >= 0; i--) {
        const cur = out[i]!;
        if (cur.type === 'plan' && (cur.planId || 'default') === targetId) {
          out.splice(i, 1);
        }
      }
      continue;
    }
    if (tr.kind === 'thinking') {
      const text = tr.detail || tr.summary;
      if (text) {
        const sig = `th:${tr.at ?? ''}:${tr.endedAt ?? ''}:${tr.textAt ?? ''}:${text}`;
        pushCached(out, `th:${idx}:${tr.id ?? ''}`, sig, () => ({
          type: 'thinking',
          text,
          ...(tr.at ? { at: tr.at } : {}),
          ...(tr.endedAt ? { endedAt: tr.endedAt } : {}),
          ...(tr.textAt !== undefined ? { textAt: tr.textAt } : {}),
        }));
      }
      continue;
    }
    if (tr.kind === 'interject') {
      const text = tr.summary || tr.detail;
      if (text) {
        const sig = `ij:${tr.at ?? ''}:${tr.textAt ?? ''}:${text}`;
        pushCached(out, `ij:${idx}:${tr.id ?? ''}`, sig, () => ({
          type: 'interject',
          text,
          ...(tr.at ? { at: tr.at } : {}),
          ...(tr.textAt !== undefined ? { textAt: tr.textAt } : {}),
        }));
      }
      continue;
    }
    if (tr.kind === 'system') {
      const text = tr.summary || tr.detail;
      if (text) {
        const tag = tr.tool || undefined;
        const detail = tr.detail && tr.detail !== text ? tr.detail : undefined;
        const sig = `sys:${tag ?? ''}:${tr.at ?? ''}:${tr.textAt ?? ''}:${text}:${detail ?? ''}`;
        pushCached(out, `sys:${idx}:${tr.id ?? ''}`, sig, () => ({
          type: 'system',
          ...(tag ? { tag } : {}),
          text,
          ...(detail ? { detail } : {}),
          ...(tr.at ? { at: tr.at } : {}),
          ...(tr.textAt !== undefined ? { textAt: tr.textAt } : {}),
        }));
      }
      continue;
    }
    if (tr.kind === 'plan') {
      if (!tr.detail) continue;
      const key = `pl:${idx}:${tr.id ?? ''}`;
      const sig = `pl:${tr.at ?? ''}:${tr.textAt ?? ''}:${tr.detail}`;
      const hit = prevMap?.get(key);
      if (hit && hit.sig === sig) {
        if (nextMap) nextMap.set(key, hit);
        out.push(hit.event);
        continue;
      }
      let parsed: Record<string, unknown> | null = null;
      try {
        const v = JSON.parse(tr.detail) as unknown;
        if (v && typeof v === 'object' && !Array.isArray(v)) {
          parsed = v as Record<string, unknown>;
        }
      } catch {
        continue;
      }
      if (!parsed) continue;
      const entries = normalizePlanEntries(parsed.entries);
      const planId = typeof parsed.planId === 'string' ? parsed.planId.trim() : '';
      const markdown = typeof parsed.markdown === 'string' ? parsed.markdown.trim() : '';
      const uri = typeof parsed.uri === 'string' ? parsed.uri.trim() : '';
      if (!entries.length && !markdown && !uri) continue;
      const ev: HarnessTraceEvent = {
        type: 'plan',
        entries,
        ...(planId ? { planId } : {}),
        ...(markdown ? { markdown } : {}),
        ...(uri ? { uri } : {}),
        ...(tr.at ? { at: tr.at } : {}),
        ...(tr.textAt !== undefined ? { textAt: tr.textAt } : {}),
      };
      if (nextMap) nextMap.set(key, { sig, event: ev });
      out.push(ev);
      continue;
    }
    const status =
      tr.status === 'completed' || tr.status === 'done'
        ? 'done'
        : tr.status === 'error' || tr.status === 'failed' || tr.status === 'denied'
          ? 'error'
          : 'start';
    const name = tr.tool || tr.summary || tr.kind || 'tool';
    const sig = `tl:${tr.id ?? ''}:${name}:${status}:${tr.summary ?? ''}:${tr.at ?? ''}:${tr.endedAt ?? ''}:${tr.textAt ?? ''}:${tr.detail ?? ''}:${tr.output ?? ''}`;
    pushCached(out, `tl:${idx}:${tr.id ?? ''}`, sig, () => ({
      type: 'tool',
      id: tr.id,
      name,
      status,
      ...(tr.summary && tr.summary !== name ? { title: tr.summary } : {}),
      ...(tr.detail ? { input: tr.detail } : {}),
      ...(tr.output ? { output: tr.output } : {}),
      ...(tr.at ? { at: tr.at } : {}),
      ...(tr.endedAt ? { endedAt: tr.endedAt } : {}),
      ...(tr.textAt !== undefined ? { textAt: tr.textAt } : {}),
    }));
  }
  if (!out.length) {
    if (traceCache) {
      traceCache.byKey.clear();
      traceCache.lastArray = undefined;
    }
    return undefined;
  }
  if (traceCache && nextMap) {
    traceCache.byKey = nextMap;
    const prevArr = traceCache.lastArray;
    if (prevArr && prevArr.length === out.length && out.every((ev, i) => ev === prevArr[i])) {
      return prevArr;
    }
    traceCache.lastArray = out;
  }
  return out;
}

export function isActiveManagedPhase(phase: string | undefined): boolean {
  return phase === 'preparing' || phase === 'running' || phase === 'canceling';
}

export function projectManagedDraftMessage(
  state: ManagedRuntimeState,
  startedAt: number,
  traceCache?: ManagedDraftTraceCache,
): ChatMessage | null {
  const isStreamingPhase = state.phase === 'running' || state.phase === 'canceling';
  const draftTrace = buildDraftTrace(state, traceCache);
  const hasDraft =
    isStreamingPhase &&
    Boolean(state.partial || state.thinking || state.thinkingActive || draftTrace?.length);
  if (!hasDraft) return null;
  return {
    id: `draft_${state.token?.attemptId || 'external'}`,
    role: 'assistant',
    content: state.partial || '',
    timestamp: startedAt,
    ...(state.backend ? { runtimeBackend: state.backend } : {}),
    ...(state.model && state.model !== 'cli-default' && state.model !== 'chat-route'
      ? { modelId: state.model }
      : {}),
    ...(draftTrace?.length ? { trace: draftTrace } : {}),
    thinking: Boolean(state.thinkingActive),
  };
}

const ADMISSION_TIMEOUT_MS = 120_000;
const OBSERVATION_PROBE_INTERVAL_MS = 120_000;
const PROBE_TIMEOUT_MS = 15_000;

/** Reads only authoritative projection. Never upserts user/assistant view copies. */
export async function sendManagedConversation(
  api: Port,
  id: string,
  text: string,
  onUpdate: (messages: ChatMessage[]) => void,
  signal?: AbortSignal,
  options?: ManagedSendOptions,
): Promise<void> {
  let initial = await api.conversations.runtimeState({ id });
  if (isAutoAbandonableState(initial) && typeof api.conversations.runtimeResolve === 'function') {
    initial = await api.conversations.runtimeResolve({
      id,
      decision: 'abandon',
      confirm: true,
      expectedGeneration: initial.generation,
    });
  }
  if (signal?.aborted) throw new DOMException('Aborted', 'AbortError');
  const messageId = options?.retry?.messageId ?? options?.messageId ?? createManagedMessageId();
  const turnId = options?.retry?.turnId ?? options?.turnId ?? `turn_${messageId}`;
  let token: Awaited<ReturnType<Port['conversations']['runtimeSend']>> | undefined;
  let events: ManagedRuntimeState[] = [];
  let revision = 0;
  const baseState = createManagedBaseMessagesState();
  let draftStartedAt = 0;
  let settled = false;
  let terminalSeen = false;
  let probing = false;
  let admissionTimer: ReturnType<typeof setTimeout> | undefined;
  let idleTimer: ReturnType<typeof setTimeout> | undefined;
  let probeTimer: ReturnType<typeof setTimeout> | undefined;
  let streamFlushTimer: ReturnType<typeof setTimeout> | undefined;
  let pendingStreamState: ManagedRuntimeState | null = null;
  let hasEmittedDraft = false;
  const traceCache = createManagedDraftTraceCache();
  let resolve!: () => void;
  let reject!: (error: unknown) => void;
  const done = new Promise<void>((ok, fail) => {
    resolve = ok;
    reject = fail;
  });
  // Attach a rejection handler before an IPC response can race a fast event.
  void done.catch(() => undefined);
  const failTimeout = (): void => {
    if (!settled) {
      reject(new Error(t('ui.chat-settings.managed-observation-timeout')));
    }
  };
  const isMatchingAttempt = (state: ManagedRuntimeState): boolean =>
    Boolean(
      token &&
      state.id === id &&
      state.token?.attemptId === token.attemptId &&
      state.token.generation === token.generation &&
      state.token.conversationId === id,
    );
  const clearTimers = (): void => {
    if (admissionTimer !== undefined) {
      clearTimeout(admissionTimer);
      admissionTimer = undefined;
    }
    if (idleTimer !== undefined) {
      clearTimeout(idleTimer);
      idleTimer = undefined;
    }
    if (probeTimer !== undefined) {
      clearTimeout(probeTimer);
      probeTimer = undefined;
    }
    if (streamFlushTimer !== undefined) {
      clearTimeout(streamFlushTimer);
      streamFlushTimer = undefined;
    }
    pendingStreamState = null;
  };
  const armIdleProbe = (): void => {
    if (idleTimer !== undefined) {
      clearTimeout(idleTimer);
      idleTimer = undefined;
    }
    if (!settled && token) {
      idleTimer = setTimeout(() => {
        idleTimer = undefined;
        void probeRuntime();
      }, OBSERVATION_PROBE_INTERVAL_MS);
    }
  };
  const accept = async (state: ManagedRuntimeState): Promise<void> => {
    if (state.id !== id) return;
    if (!token) {
      events.push(state);
      return;
    }
    if (!isMatchingAttempt(state) || settled) return;
    const terminal = ['completed', 'canceled', 'uncertain', 'failed-pre-submit'].includes(
      state.phase,
    );
    if (terminalSeen && !terminal) return;
    terminalSeen ||= terminal;
    const own = ++revision;
    const isStreamingPhase = state.phase === 'running' || state.phase === 'canceling';
    let messages: ChatMessage[];
    if (isStreamingPhase) {
      messages = await loadManagedBaseMessagesOnce(api, id, baseState, (hasEarlier) =>
        options?.onWindowMeta?.({ hasEarlier }),
      );
      if (own !== revision || settled) return;
    } else {
      resetManagedBaseMessages(baseState);
      const result = await api.conversations.messages({
        id,
        view: 'display',
        limit: DISPLAY_PAGE_LIMIT,
        maxBytes: DISPLAY_MAX_BYTES,
      });
      if (own !== revision || settled) return;
      options?.onWindowMeta?.({ hasEarlier: Boolean(result.more || result.truncated) });
      messages = result.messages as unknown as ChatMessage[];
    }
    const draft = projectManagedDraftMessage(state, draftStartedAt || Date.now(), traceCache);
    if (draft && !draftStartedAt) {
      draftStartedAt = draft.timestamp;
    }
    onUpdate(draft ? [...messages, draft] : messages);
    hasEmittedDraft = true;
    if (state.phase === 'completed' || state.phase === 'canceled') {
      settled = true;
      resolve();
    } else if (state.phase === 'uncertain' || state.phase === 'failed-pre-submit') {
      settled = true;
      const detail = state.detail || state.phase;
      if (isAutoAbandonableState(state) && typeof api.conversations.runtimeResolve === 'function') {
        await api.conversations
          .runtimeResolve({
            id,
            decision: 'abandon',
            confirm: true,
            expectedGeneration: state.generation,
          })
          .catch(() => undefined);
      }
      reject(wrapManagedSendError(new Error(detail)));
    }
  };
  const update = (state: ManagedRuntimeState): void => {
    if (state.id !== id) return;
    if (!token) {
      void accept(state).catch(reject);
      return;
    }
    if (!isMatchingAttempt(state) || settled) return;
    const terminal = ['completed', 'canceled', 'uncertain', 'failed-pre-submit'].includes(
      state.phase,
    );
    if (!terminal) {
      armIdleProbe();
    }
    if (terminal || state.phase === 'canceling' || !hasEmittedDraft) {
      if (streamFlushTimer !== undefined) {
        clearTimeout(streamFlushTimer);
        streamFlushTimer = undefined;
      }
      pendingStreamState = null;
      void accept(state).catch(reject);
      return;
    }
    pendingStreamState = state;
    if (streamFlushTimer === undefined) {
      streamFlushTimer = setTimeout(
        () => {
          streamFlushTimer = undefined;
          const next = pendingStreamState;
          pendingStreamState = null;
          if (next && !settled) {
            void accept(next).catch(reject);
          }
        },
        Math.max(16, streamUiUpdateIntervalMs(state.partial?.length ?? 0)),
      );
    }
  };
  async function probeRuntime(): Promise<void> {
    if (settled || !token || probing) return;
    probing = true;
    try {
      const state = await Promise.race([
        api.conversations.runtimeState({ id }),
        new Promise<never>((_, fail) => {
          probeTimer = setTimeout(
            () => fail(new Error(t('ui.chat-settings.managed-observation-timeout'))),
            PROBE_TIMEOUT_MS,
          );
        }),
      ]);
      if (settled) return;
      if (!isMatchingAttempt(state)) {
        failTimeout();
        return;
      }
      if (['completed', 'canceled', 'uncertain', 'failed-pre-submit'].includes(state.phase)) {
        update(state);
        return;
      }
      if (state.phase === 'running') {
        armIdleProbe();
        update(state);
        return;
      }
      failTimeout();
    } catch {
      failTimeout();
    } finally {
      if (probeTimer !== undefined) {
        clearTimeout(probeTimer);
        probeTimer = undefined;
      }
      probing = false;
    }
  }
  const off = api.on('conversations.runtimeChanged', update);
  let cancelTask: Promise<ManagedRuntimeState | undefined> | undefined;
  const cancel = (): void => {
    const beforeGeneration = token ? Math.max(0, token.generation - 1) : initial.generation;
    cancelTask = api.conversations.runtimeCancel({ id, turnId, beforeGeneration }).then(
      (st) => {
        update(st);
        return st;
      },
      async (cerr) => {
        if (signal?.aborted && (isRuntimeUnresolvedError(cerr) || isStaleRuntimeError(cerr))) {
          const st = await api.conversations.runtimeState({ id }).catch(() => undefined);
          if (st && token) update(st);
          return st;
        }
        reject(cerr);
        return undefined;
      },
    );
  };
  signal?.addEventListener('abort', cancel, { once: true });
  admissionTimer = setTimeout(() => {
    if (!token) failTimeout();
  }, ADMISSION_TIMEOUT_MS);
  try {
    const isCliBackend = Boolean(initial.backend && initial.backend !== 'api');
    if (isCliBackend && options?.artifactRefs?.length)
      throw new Error(t('ui.media.artifact-api-only'));
    const wireText =
      !options?.retry && isCliBackend ? stripInlineTextForPathAttachments(text) : text;
    const wireModelOverride = toWireModelOverride(options?.modelOverride);
    try {
      token = await Promise.race([
        api.conversations.runtimeSend({
          id,
          messageId,
          turnId,
          text: wireText,
          ...(options?.artifactRefs?.length ? { artifactRefs: options.artifactRefs } : {}),
          expectedGeneration: initial.generation,
          ...(options?.systemExtra?.trim() ? { systemExtra: options.systemExtra } : {}),
          ...(options?.customAgentId?.trim() ? { customAgentId: options.customAgentId } : {}),
          ...(options?.customAgentVars ? { customAgentVars: options.customAgentVars } : {}),
          ...(wireModelOverride ? { modelOverride: wireModelOverride } : {}),
          ...(options?.images?.length ? { images: options.images } : {}),
          ...(options?.retry ? { retry: true } : {}),
        }),
        done.then((): never => {
          throw new Error(t('ui.chat-settings.managed-observation-timeout'));
        }),
      ]);
    } catch (sendErr) {
      if (signal?.aborted && (isStaleRuntimeError(sendErr) || isRuntimeUnresolvedError(sendErr))) {
        if (admissionTimer !== undefined) {
          clearTimeout(admissionTimer);
          admissionTimer = undefined;
        }
        const finalState =
          (cancelTask ? await cancelTask : undefined) ??
          (await api.conversations.runtimeState({ id }).catch(() => undefined));
        resetManagedBaseMessages(baseState);
        const result = await api.conversations
          .messages({
            id,
            view: 'display',
            limit: DISPLAY_PAGE_LIMIT,
            maxBytes: DISPLAY_MAX_BYTES,
          })
          .catch(() => undefined);
        if (result) {
          options?.onWindowMeta?.({ hasEarlier: Boolean(result.more || result.truncated) });
          onUpdate(result.messages as unknown as ChatMessage[]);
        }
        if (
          !finalState ||
          finalState.phase === 'canceled' ||
          finalState.phase === 'idle' ||
          finalState.phase === 'completed'
        ) {
          settled = true;
          return;
        }
        if (finalState.phase === 'uncertain' || finalState.phase === 'failed-pre-submit') {
          settled = true;
          const detail = finalState.detail || finalState.phase;
          if (
            isAutoAbandonableState(finalState) &&
            typeof api.conversations.runtimeResolve === 'function'
          ) {
            await api.conversations
              .runtimeResolve({
                id,
                decision: 'abandon',
                confirm: true,
                expectedGeneration: finalState.generation,
              })
              .catch(() => undefined);
          }
          throw wrapManagedSendError(new Error(detail));
        }
      }
      throw sendErr;
    }
    if (admissionTimer !== undefined) {
      clearTimeout(admissionTimer);
      admissionTimer = undefined;
    }
    armIdleProbe();
    const buffered = events;
    events = [];
    for (const event of buffered) update(event);
    if (signal?.aborted) cancel();
    // A slow reconciliation query must not hide an already observed terminal event.
    void api.conversations.runtimeState({ id }).then(update, reject);
    await done;
  } catch (err) {
    throw wrapManagedSendError(err);
  } finally {
    settled = true;
    clearTimers();
    signal?.removeEventListener('abort', cancel);
    off();
  }
}

export async function rewindManagedConversation(
  api: Port,
  id: string,
  messageId: string,
  onWindowMeta?: (meta: { hasEarlier: boolean }) => void,
): Promise<ChatMessage[]> {
  let initial = await api.conversations.runtimeState({ id });
  if (isAutoAbandonableState(initial) && typeof api.conversations.runtimeResolve === 'function') {
    initial = await api.conversations.runtimeResolve({
      id,
      decision: 'abandon',
      confirm: true,
      expectedGeneration: initial.generation,
    });
  }
  await api.conversations.runtimeRewind({
    id,
    messageId,
    expectedGeneration: initial.generation,
  });
  const result = await api.conversations.messages({
    id,
    view: 'display',
    limit: DISPLAY_PAGE_LIMIT,
    maxBytes: DISPLAY_MAX_BYTES,
  });
  onWindowMeta?.({ hasEarlier: Boolean(result.more || result.truncated) });
  return result.messages as unknown as ChatMessage[];
}

/**
 * 运行中插入（Enter /「插入」）：交给这一轮（conversations.runtimeSteer）。成功才算交付；
 * 这一轮已结束 / 代次变了 / 底座不支持时返回 false，调用方照常排队（绝不假装插进去了）。
 */
export async function steerManagedConversation(
  api: Pick<AppClient, 'conversations'>,
  id: string,
  text: string,
  token: { conversationId: string; attemptId: string; generation: number },
  mode?: 'steer' | 'queue',
): Promise<boolean> {
  try {
    const out = await api.conversations.runtimeSteer({
      id,
      token,
      text,
      ...(mode ? { mode } : {}),
    });
    return out.accepted === true;
  } catch {
    return false;
  }
}

export async function switchManagedRuntime(
  api: Pick<AppClient, 'conversations'>,
  input: Parameters<Port['conversations']['runtimeSwitch']>[0],
): Promise<ManagedRuntimeState> {
  return api.conversations.runtimeSwitch(input);
}

export async function resolveManagedRuntime(
  api: Pick<AppClient, 'conversations'>,
  input: Parameters<Port['conversations']['runtimeResolve']>[0],
): Promise<ManagedRuntimeState> {
  return api.conversations.runtimeResolve(input);
}

export async function updateManagedConversationMeta(
  api: Pick<AppClient, 'conversations'>,
  id: string,
  patch: {
    name?: string;
    autoTitle?: boolean;
    pinnedAt?: number | null;
    archivedAt?: number | null;
    /** 未读时间；null = 标为已读（清掉） */
    unreadAt?: number | null;
    reasoningEffort?: string | null;
    longContext?: { model: string; on: boolean; tokens?: number } | null;
  },
): Promise<void> {
  await api.conversations.runtimeUpdateMeta({ id, ...patch });
}
