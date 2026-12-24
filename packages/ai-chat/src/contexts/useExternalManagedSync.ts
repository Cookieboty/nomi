/**
 * 观察外部（例如手机端 mobilecp）触发的托管会话运行时状态变化与历史落盘通知：
 * - 当外部正在运行某托管会话而本窗口没有本地发起的 activeStream 时，将该会话标记为忙碌并实时投影用户消息与流式草稿；
 * - 外部轮次结束时自动刷新权威消息与 convStore 缓存，避免桌面端误插「这一轮没有完成…重启了」错误卡；
 * - 收到外部 `conversations.changed`（如底座切换提示消息）且不在流式中时自动刷新当前展示会话。
 */
import { useCallback, useEffect, useRef, type Dispatch, type MutableRefObject } from 'react';

import { api, hasTransport } from '../services/api';
import { isCompaction } from '../services/compaction';
import { DISPLAY_MAX_BYTES, DISPLAY_PAGE_LIMIT } from '../services/conversationStore/types';
import {
  createManagedDraftTraceCache,
  isActiveManagedPhase,
  projectManagedDraftMessage,
  type ManagedDraftTraceCache,
  type ManagedRuntimeState,
} from '../services/managedMainChat';
import {
  createManagedBaseMessagesState,
  loadManagedBaseMessagesOnce,
  type ManagedBaseMessagesState,
} from '../services/managedStreamProjector';
import type { ChatMessage } from '../types/chat';
import type { IPCClient } from '../types/ipc';

import { convoKey, type AiChatAction, type ConvoOutcome } from './aiChatState';
import { newReqId, type ActiveStream, type InflightTurn } from './chatTurn';

interface ExternalRun {
  reqId: string;
  attemptId: string;
  generation: number;
  startedAt: number;
  rev: number;
  baseState: ManagedBaseMessagesState;
  latestState?: ManagedRuntimeState;
  traceCache: ManagedDraftTraceCache;
  flushTimer?: ReturnType<typeof setTimeout>;
  pendingState?: ManagedRuntimeState;
  hasEmitted?: boolean;
  controller: AbortController;
}

export interface ExternalManagedSyncOptions {
  ipcClient: IPCClient;
  dispatch: Dispatch<AiChatAction>;
  activeStream: MutableRefObject<Map<string, ActiveStream>>;
  inflight: MutableRefObject<Map<string, InflightTurn>>;
  loadChatHistory: () => Promise<void>;
}

/** 订阅 `conversations.runtimeChanged` 与 `conversations.changed`，同步外部发起的托管会话轮次。 */
export function useExternalManagedSync({
  ipcClient,
  dispatch,
  activeStream,
  inflight,
  loadChatHistory,
}: ExternalManagedSyncOptions): (state: ManagedRuntimeState) => void {
  const externalRuns = useRef(new Map<string, ExternalRun>());
  const loadHistoryRef = useRef(loadChatHistory);
  useEffect(() => {
    loadHistoryRef.current = loadChatHistory;
  }, [loadChatHistory]);

  // The runtime uses mutable maps for event ordering. React Compiler cannot prove these
  // callbacks are pure, while their stable identity is required by the subscription effect.
  /* eslint-disable react-hooks/preserve-manual-memoization */
  const cleanupRun = useCallback(
    (id: string, run: ExternalRun) => {
      if (run.flushTimer !== undefined) {
        clearTimeout(run.flushTimer);
        run.flushTimer = undefined;
      }
      run.pendingState = undefined;
      const key = convoKey(id);
      externalRuns.current.delete(id);
      if (activeStream.current.get(key)?.reqId === run.reqId) {
        activeStream.current.delete(key);
      }
      if (inflight.current.get(key)?.reqId === run.reqId) {
        inflight.current.delete(key);
      }
    },
    [activeStream, inflight],
  );

  const handleRuntimeState = useCallback(
    async (state: ManagedRuntimeState, alive: () => boolean = () => true) => {
      const id = state?.id;
      if (!id || !alive()) return;
      const key = convoKey(id);
      const existingStream = activeStream.current.get(key);
      if (existingStream && !existingStream.external) {
        return;
      }

      if (isActiveManagedPhase(state.phase)) {
        const attemptId = state.token?.attemptId ?? `ext_${state.generation ?? 0}`;
        let run = externalRuns.current.get(id);
        if (!run || run.attemptId !== attemptId) {
          const reqId = newReqId();
          const controller = new AbortController();
          const generation = state.generation ?? 0;
          controller.signal.addEventListener(
            'abort',
            () => {
              void api.conversations.runtimeCancel({ id }).catch(() => undefined);
            },
            { once: true },
          );
          run = {
            reqId,
            attemptId,
            generation,
            startedAt: Date.now(),
            rev: 0,
            baseState: createManagedBaseMessagesState(),
            latestState: state,
            traceCache: createManagedDraftTraceCache(),
            controller,
          };
          externalRuns.current.set(id, run);
          const meta = ipcClient.conversationStore?.()?.get(id);
          const projectId =
            typeof meta?.projectId === 'string' && meta.projectId ? meta.projectId : undefined;
          activeStream.current.set(key, {
            reqId,
            convoId: id,
            ...(projectId ? { projectId } : {}),
            controller,
            external: true,
            getHandoffSnapshot: () => {
              const msgs = run?.baseState.messages ?? [];
              let userIdx = -1;
              for (let i = msgs.length - 1; i >= 0; i--) {
                if (msgs[i]!.role === 'user') {
                  userIdx = i;
                  break;
                }
              }
              const histEnd = userIdx >= 0 ? userIdx : msgs.length;
              const historyContext = msgs
                .slice(0, histEnd)
                .filter((m) => !isCompaction(m) && !m.hidden && m.content.trim())
                .slice(-4)
                .map((m) => `${m.role}: ${m.content.slice(0, 300)}`)
                .join('\n');
              const progressSummary = (run?.latestState?.trace ?? [])
                .filter(
                  (tr) => !['thinking', 'plan', 'plan-removed', 'interject'].includes(tr.kind),
                )
                .slice(-15)
                .map(
                  (tr) => `${tr.tool || tr.summary || tr.kind || 'tool'}(${tr.status || 'start'})`,
                )
                .join(' -> ');
              return {
                partialContent: run?.latestState?.partial ?? '',
                progressSummary,
                historyContext,
              };
            },
          });
          dispatch({ type: 'SET_LOADING', payload: true, convoId: id });
          dispatch({ type: 'SET_STREAMING', payload: true, convoId: id });
          if (ipcClient.currentConversationId?.() === id) {
            dispatch({ type: 'SET_ERROR', payload: undefined });
          }
          void ipcClient
            .conversationStore?.()
            ?.refreshManaged?.(id)
            ?.catch(() => undefined);
        } else {
          run.generation = state.generation ?? run.generation;
          run.latestState = state;
        }

        const rev = ++run.rev;
        const baseMessages = await loadManagedBaseMessagesOnce(
          api,
          id,
          run.baseState,
          (hasEarlier) => ipcClient.conversationStore?.()?.setEarlierHint?.(id, hasEarlier),
          true,
        );
        if (!alive() || externalRuns.current.get(id) !== run || run.rev !== rev) return;

        const draft = projectManagedDraftMessage(state, run.startedAt, run.traceCache);
        run.hasEmitted = true;
        const tailUsers = baseMessages.length
          ? baseMessages.slice(-1).filter((m) => m.role === 'user')
          : [];
        const liveTail = draft ? [...tailUsers, draft] : tailUsers;
        if (liveTail.length) {
          inflight.current.set(key, { reqId: run.reqId, convoId: id, messages: liveTail });
        }
        if (ipcClient.currentConversationId?.() === id) {
          dispatch({
            type: 'SET_MESSAGES',
            payload: draft ? [...baseMessages, draft] : baseMessages,
            convoId: id,
            hasEarlier: ipcClient.hasEarlierChatHistory?.() ?? false,
          });
        }
        return;
      }

      const run = externalRuns.current.get(id);
      if (!run) return;
      cleanupRun(id, run);
      await ipcClient
        .conversationStore?.()
        ?.refreshManaged?.(id)
        ?.catch(() => undefined);
      const outcome: ConvoOutcome =
        state.phase === 'completed' || state.phase === 'idle'
          ? 'done'
          : state.phase === 'canceled'
            ? 'stopped'
            : 'error';
      if (!alive()) return;
      dispatch({ type: 'SET_STREAMING', payload: false, convoId: id });
      dispatch({ type: 'SET_LOADING', payload: false, convoId: id, outcome });

      if (ipcClient.currentConversationId?.() === id) {
        if (state.phase === 'uncertain' || state.phase === 'failed-pre-submit') {
          void loadHistoryRef.current();
          return;
        }
        const res = await api.conversations
          .messages({ id, view: 'display', limit: DISPLAY_PAGE_LIMIT, maxBytes: DISPLAY_MAX_BYTES })
          .catch(() => null);
        if (!alive() || ipcClient.currentConversationId?.() !== id) return;
        if (res && Array.isArray(res.messages)) {
          const hasEarlier = Boolean(res.more || res.truncated);
          ipcClient.conversationStore?.()?.setEarlierHint?.(id, hasEarlier);
          dispatch({
            type: 'SET_MESSAGES',
            payload: res.messages as unknown as ChatMessage[],
            convoId: id,
            hasEarlier,
          });
        } else {
          void loadHistoryRef.current();
        }
      }
    },
    [activeStream, cleanupRun, dispatch, inflight, ipcClient],
  );
  /* eslint-enable react-hooks/preserve-manual-memoization */

  useEffect(() => {
    if (!hasTransport() || typeof api.on !== 'function') return;
    let alive = true;
    const isAlive = () => alive;
    const enqueueRuntimeState = (state: ManagedRuntimeState) => {
      const id = state?.id;
      if (!id || !alive) return;
      const run = externalRuns.current.get(id);
      const attemptId = state.token?.attemptId ?? `ext_${state.generation ?? 0}`;
      if (run && run.attemptId === attemptId && run.hasEmitted && state.phase === 'running') {
        run.latestState = state;
        run.generation = state.generation ?? run.generation;
        run.pendingState = state;
        if (run.flushTimer === undefined) {
          run.flushTimer = setTimeout(() => {
            run.flushTimer = undefined;
            const next = run.pendingState;
            run.pendingState = undefined;
            if (next && alive) {
              void handleRuntimeState(next, isAlive);
            }
          }, 16);
        }
        return;
      }
      if (run?.flushTimer !== undefined) {
        clearTimeout(run.flushTimer);
        run.flushTimer = undefined;
        run.pendingState = undefined;
      }
      void handleRuntimeState(state, isAlive);
    };
    const offRuntime = api.on('conversations.runtimeChanged', (payload) => {
      enqueueRuntimeState(payload as ManagedRuntimeState);
    });

    let reloadTimer: ReturnType<typeof setTimeout> | undefined;
    const offChanged = api.on('conversations.changed', (payload) => {
      if (!alive) return;
      const evt = payload as { source?: string; ids?: string[] } | undefined;
      if (evt?.source === 'desktop-view') return;
      const currentId = ipcClient.currentConversationId?.();
      if (!currentId) return;
      if (Array.isArray(evt?.ids) && evt.ids.length > 0 && !evt.ids.includes(currentId)) return;
      const key = convoKey(currentId);
      if (activeStream.current.has(key) || externalRuns.current.has(currentId)) return;
      if (reloadTimer !== undefined) clearTimeout(reloadTimer);
      reloadTimer = setTimeout(() => {
        reloadTimer = undefined;
        if (!alive) return;
        const liveCurrent = ipcClient.currentConversationId?.();
        if (!liveCurrent) return;
        const liveKey = convoKey(liveCurrent);
        if (activeStream.current.has(liveKey) || externalRuns.current.has(liveCurrent)) return;
        void loadHistoryRef.current();
      }, 50);
    });

    const runsSnapshot = externalRuns.current;
    return () => {
      alive = false;
      if (reloadTimer !== undefined) clearTimeout(reloadTimer);
      offRuntime();
      offChanged();
      for (const [id, run] of runsSnapshot.entries()) {
        cleanupRun(id, run);
      }
    };
  }, [activeStream, cleanupRun, handleRuntimeState, ipcClient]);

  return useCallback(
    (state: ManagedRuntimeState) => {
      void handleRuntimeState(state);
    },
    [handleRuntimeState],
  );
}
