import { t } from '@nomi-ai/ui';
import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from 'react';

import { confirmDialog } from '../components/ConfirmDialog';
import type {
  ManagedRuntimeView,
  ManagedSwitchInput,
} from '../components/ManagedRuntimeDock/types';
import { useNomiProject } from '../hooks/useNomiProject';
import { api, hasTransport } from '../services/api';
import { getManagedDefaultRuntime, saveManagedDefaultRuntime } from '../services/chatPrefs';
import { CONVERSATIONS_CHANGED_EVENT, type ConversationStore } from '../services/conversationStore';
import {
  buildManagedRuntimeInitFromPref,
  cancelManagedDefaultApply,
} from '../services/managedDefaultRuntime';
import {
  formatManagedRuntimeError,
  isAutoAbandonableState,
  isStaleRuntimeError,
} from '../services/managedMainChat';
import { isInteractiveOnly } from '../utils/cliCaps';

import { selectIpcClient, selectMessageCount, useAiChatSelector } from './aiChatStore';
import {
  adoptWithFallback,
  applyRuntimeState,
  fetchManagedView,
  getManagedViewCache,
  IDLE_PHASES,
  isRuntimeStateSnapshot,
  readCachedView,
  rememberManagedState,
  setManagedViewCache,
  updateCachedRuntimeState,
} from './managedRuntimeView';

export interface ManagedRuntimeContextValue {
  conversationId?: string;
  view: ManagedRuntimeView | null;
  activeBackend: string;
  isManagedActive: boolean;
  isCliBackend: boolean;
  idle: boolean;
  hasMessages: boolean;
  pendingProjectBackend: string | null;
  refresh: () => Promise<void>;
  selectBackend: (
    backend: string,
    init?: Partial<Omit<ManagedSwitchInput, 'backend'>>,
  ) => Promise<boolean>;
  updateConfig: (patch: Partial<Omit<ManagedSwitchInput, 'backend'>>) => Promise<boolean>;
  bindProjectAndAdopt: (projectId: string) => Promise<boolean>;
  clearPendingProject: () => void;
  clearError: () => void;
  resolve: (decision?: 'new-native' | 'rollback-switch' | 'abandon') => Promise<void>;
  approve: (approvalId: string, allow: boolean, optionId?: string) => Promise<void>;
}

const ManagedRuntimeContext = createContext<ManagedRuntimeContextValue | null>(null);

export const ManagedRuntimeProvider: React.FC<{
  conversationId?: string;
  hidden?: boolean;
  children: React.ReactNode;
}> = ({ conversationId, hidden, children }) => {
  const ipc = useAiChatSelector(selectIpcClient);
  const messageCount = useAiChatSelector(selectMessageCount);
  const ipcStore = ipc?.conversationStore?.() as ConversationStore | undefined;
  const seqRef = useRef(0);
  const mountedRef = useRef(true);
  const activeConvIdRef = useRef(conversationId);
  activeConvIdRef.current = conversationId;
  const activeHiddenRef = useRef(hidden);
  activeHiddenRef.current = hidden;
  const sessionEpochRef = useRef(0);
  const opSeqByConvRef = useRef(new Map<string, number>());
  const currentViewKey = `${hidden ? '1' : '0'}:${conversationId ?? ''}`;
  const [viewKey, setViewKey] = useState(currentViewKey);
  const [view, setView] = useState<ManagedRuntimeView | null>(() =>
    readCachedView(conversationId, hidden, ipcStore),
  );
  if (viewKey !== currentViewKey) {
    sessionEpochRef.current += 1;
    seqRef.current += 1;
    setViewKey(currentViewKey);
    setView(readCachedView(conversationId, hidden, ipcStore));
  }
  const viewRef = useRef<ManagedRuntimeView | null>(null);
  viewRef.current = view;
  const [pendingProjectBackend, setPendingProjectBackend] = useState<string | null>(null);
  const isCurrentConvo = !conversationId || conversationId === ipc?.currentConversationId?.();
  const hasMessages =
    conversationId && ipcStore && typeof ipcStore.hasMessages === 'function'
      ? ipcStore.hasMessages(conversationId) || (isCurrentConvo && messageCount > 0)
      : messageCount > 0;
  const nomiProject = useNomiProject(conversationId);
  const ipcStoreRef = useRef<ConversationStore | undefined>(ipcStore);
  ipcStoreRef.current = ipcStore;
  const convSigRef = useRef<{ id?: string; projectId?: string; managed?: boolean }>({});

  const syncConvSig = useCallback((id?: string) => {
    const st = ipcStoreRef.current;
    convSigRef.current = {
      id,
      projectId: id && st ? st.get(id)?.projectId : undefined,
      managed: id && st && typeof st.isManaged === 'function' ? st.isManaged(id) : undefined,
    };
  }, []);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    setPendingProjectBackend(null);
  }, [conversationId, hidden]);

  const refresh = useCallback(async () => {
    const reqId = ++seqRef.current;
    const epoch = sessionEpochRef.current;
    if (
      hidden ||
      conversationId !== activeConvIdRef.current ||
      hidden !== activeHiddenRef.current ||
      !hasTransport() ||
      typeof api.conversations?.runtimeCapabilities !== 'function'
    ) {
      if (mountedRef.current && epoch === sessionEpochRef.current) setView(null);
      return;
    }
    try {
      if (conversationId) {
        await ipcStoreRef.current?.flush?.();
        if (!mountedRef.current || reqId !== seqRef.current || epoch !== sessionEpochRef.current) {
          return;
        }
      }
      const st = ipcStoreRef.current;
      let knownManaged: boolean | undefined;
      if (conversationId && typeof st?.isManaged === 'function') {
        const val = st.isManaged(conversationId);
        // 仅真实 ConversationStore（含 list 方法，维护权威 managed 集合）或明确已托管为 true 时跳过 state() 查重
        if (val || typeof st.list === 'function') {
          knownManaged = val;
        }
      }
      const next = await fetchManagedView(conversationId, knownManaged);
      if (!mountedRef.current || reqId !== seqRef.current || epoch !== sessionEpochRef.current) {
        return;
      }
      if (conversationId) {
        setManagedViewCache(conversationId, next);
      }
      syncConvSig(conversationId);
      setView(next);
    } catch {
      if (!mountedRef.current || reqId !== seqRef.current || epoch !== sessionEpochRef.current) {
        return;
      }
      setView(null);
    }
  }, [conversationId, hidden, syncConvSig]);

  useEffect(() => {
    if (hidden || !hasTransport() || typeof api.conversations?.runtimeCapabilities !== 'function') {
      seqRef.current += 1;
      setView(null);
      return;
    }
    syncConvSig(conversationId);
    void refresh();
    let pendingRuntimeRaf = 0;
    let pendingRuntimeState: Parameters<typeof applyRuntimeState>[1] | null = null;
    const flushPendingRuntime = () => {
      pendingRuntimeRaf = 0;
      const next = pendingRuntimeState;
      pendingRuntimeState = null;
      if (!next || activeConvIdRef.current !== conversationId) return;
      if (viewRef.current) {
        setView((prev) => applyRuntimeState(prev, next, conversationId));
        return;
      }
      void refresh();
    };
    const offRuntime =
      typeof api.on === 'function'
        ? api.on('conversations.runtimeChanged', (state) => {
            if (
              !conversationId ||
              state.id !== conversationId ||
              activeConvIdRef.current !== conversationId
            ) {
              return;
            }
            const phase = state.phase;
            const immediate = phase !== 'running' && phase !== 'streaming' && phase !== 'starting';
            if (immediate || typeof requestAnimationFrame !== 'function') {
              if (pendingRuntimeRaf) {
                cancelAnimationFrame(pendingRuntimeRaf);
                pendingRuntimeRaf = 0;
              }
              pendingRuntimeState = null;
              if (viewRef.current) {
                setView((prev) => applyRuntimeState(prev, state, conversationId));
                return;
              }
              void refresh();
              return;
            }
            pendingRuntimeState = state;
            if (!pendingRuntimeRaf) {
              pendingRuntimeRaf = requestAnimationFrame(flushPendingRuntime);
            }
          })
        : () => undefined;
    const offLauncher =
      typeof api.on === 'function'
        ? api.on('cli.launcherChanged', () => {
            void refresh();
          })
        : () => undefined;
    const onConvChanged = () => {
      if (!viewRef.current) {
        void refresh();
        return;
      }
      const st = ipcStoreRef.current;
      if (!conversationId || !st) {
        void refresh();
        return;
      }
      const nextProjectId = st.get(conversationId)?.projectId;
      const nextManaged =
        typeof st.isManaged === 'function' ? st.isManaged(conversationId) : undefined;
      const prev = convSigRef.current;
      if (
        prev.id === conversationId &&
        prev.projectId === nextProjectId &&
        prev.managed === nextManaged
      ) {
        return;
      }
      convSigRef.current = { id: conversationId, projectId: nextProjectId, managed: nextManaged };
      void refresh();
    };
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, onConvChanged);
    return () => {
      if (pendingRuntimeRaf) {
        cancelAnimationFrame(pendingRuntimeRaf);
        pendingRuntimeRaf = 0;
      }
      pendingRuntimeState = null;
      offRuntime();
      offLauncher();
      window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, onConvChanged);
    };
  }, [conversationId, hidden, refresh, syncConvSig]);

  const activeBackend = view?.managed && view.backend ? view.backend : 'api';
  const isManagedActive = Boolean(view?.managed && view.backend);
  const isCliBackend = Boolean(view?.managed && view.backend && view.backend !== 'api');
  const autoAbandonable = Boolean(view?.managed && isAutoAbandonableState(view));
  const idle = Boolean(
    view &&
    !view.pendingSwitch &&
    (!view.managed || (!view.busy && IDLE_PHASES.has(view.phase)) || autoAbandonable),
  );

  const act = useCallback(
    async (
      fn: (isCurrent: () => boolean) => Promise<unknown>,
      targetConversationId?: string,
    ): Promise<boolean> => {
      const startedConvId = targetConversationId ?? conversationId;
      const startedEpoch = sessionEpochRef.current;
      const startedHidden = hidden;
      const opKey = startedConvId ?? '__draft__';
      const opSeq = (opSeqByConvRef.current.get(opKey) ?? 0) + 1;
      opSeqByConvRef.current.set(opKey, opSeq);

      const isCurrentSession = () => {
        if (!mountedRef.current) return false;
        if (startedConvId) {
          return !activeHiddenRef.current && activeConvIdRef.current === startedConvId;
        }
        return (
          sessionEpochRef.current === startedEpoch && activeHiddenRef.current === startedHidden
        );
      };
      const isLatestOp = () => opSeqByConvRef.current.get(opKey) === opSeq;

      try {
        const res = await fn(
          () => isLatestOp() && isCurrentSession() && sessionEpochRef.current === startedEpoch,
        );
        if (isRuntimeStateSnapshot(res)) {
          const targetId = res.id || startedConvId;
          if (!isLatestOp()) return true;
          if (isCurrentSession() && viewRef.current) {
            syncConvSig(targetId);
            setView((cur) => applyRuntimeState(cur, res, targetId));
          } else if (targetId) {
            updateCachedRuntimeState(targetId, res);
          }
          return true;
        }
        if (isCurrentSession()) {
          await refresh();
        } else if (startedConvId) {
          getManagedViewCache()?.delete(startedConvId);
        }
        return true;
      } catch (error) {
        if (isCurrentSession() && isLatestOp()) {
          setView((cur) => (cur ? { ...cur, error: formatManagedRuntimeError(error) } : cur));
        }
        return false;
      }
    },
    [conversationId, hidden, refresh, syncConvSig],
  );

  const ensurePersistedTarget = useCallback(async (): Promise<string | undefined> => {
    const store = ipc?.conversationStore?.() as ConversationStore | undefined;
    const targetId =
      conversationId && (!store || store.isNomi(conversationId))
        ? conversationId
        : ipc?.ensureConversationId?.();
    if (!targetId) return undefined;
    await store?.flush?.();
    return targetId;
  }, [conversationId, ipc]);

  const selectBackend = useCallback(
    async (
      backend: string,
      init?: Partial<Omit<ManagedSwitchInput, 'backend'>>,
    ): Promise<boolean> => {
      if (!view) return false;
      if (backend === activeBackend || (!view.managed && backend === 'api')) {
        if (backend === 'api') {
          saveManagedDefaultRuntime({ backend: 'api' });
        }
        setPendingProjectBackend(null);
        return true;
      }
      if (!idle) return false;
      if (hasMessages && (isInteractiveOnly(activeBackend) || isInteractiveOnly(backend))) {
        return false;
      }
      const choice = view.choices.find((c) => c.id === backend);
      if (choice?.requiresProject && choice.status === 'no-project') {
        if (!view.managed) {
          setPendingProjectBackend(backend);
        }
        return false;
      }
      if (!choice?.available) return false;
      setPendingProjectBackend(null);
      const startedConvId = conversationId;
      cancelManagedDefaultApply(startedConvId);
      const targetId = await ensurePersistedTarget();
      if (!targetId) return false;
      cancelManagedDefaultApply(targetId);
      if (startedConvId && activeConvIdRef.current !== startedConvId) return false;
      const store = ipc?.conversationStore?.() as ConversationStore | undefined;
      const fallbackInit =
        init === undefined && backend !== 'api'
          ? buildManagedRuntimeInitFromPref(
              getManagedDefaultRuntime()?.perBackend?.[backend],
              choice,
              { includePermissionMode: false },
            )
          : undefined;
      const effectiveInit = init ?? fallbackInit;
      const initPayload: Partial<Omit<ManagedSwitchInput, 'backend'>> = {
        ...(effectiveInit?.source ? { source: effectiveInit.source } : {}),
        ...(effectiveInit?.model ? { model: effectiveInit.model } : {}),
        ...(effectiveInit?.accountId ? { accountId: effectiveInit.accountId } : {}),
        ...(effectiveInit?.effort ? { effort: effectiveInit.effort } : {}),
        ...(effectiveInit?.permissionMode && effectiveInit.permissionMode !== 'bypass'
          ? { permissionMode: effectiveInit.permissionMode }
          : {}),
      };
      if (!view.managed) {
        return act(() => adoptWithFallback(targetId, backend, initPayload, store), targetId);
      }
      const hasInitExtras = Object.keys(initPayload).length > 0;
      return act(async () => {
        let expectedGeneration = view.generation;
        if (autoAbandonable && typeof api.conversations.runtimeResolve === 'function') {
          const cleared = await api.conversations.runtimeResolve({
            id: targetId,
            decision: 'abandon',
            confirm: true,
            expectedGeneration,
          });
          expectedGeneration = cleared.generation;
        }
        let state;
        try {
          state = await api.conversations.runtimeSwitch({
            id: targetId,
            backend,
            confirm: true,
            expectedGeneration,
            ...initPayload,
          });
        } catch (err) {
          if (!hasInitExtras) throw err;
          state = await api.conversations.runtimeSwitch({
            id: targetId,
            backend,
            confirm: true,
            expectedGeneration,
          });
        }
        rememberManagedState(state);
        await store?.refreshManaged?.(targetId);
        return state;
      }, targetId);
    },
    [
      view,
      activeBackend,
      idle,
      hasMessages,
      autoAbandonable,
      ensurePersistedTarget,
      conversationId,
      ipc,
      act,
    ],
  );

  const updateConfig = useCallback(
    async (patch: Partial<Omit<ManagedSwitchInput, 'backend'>>): Promise<boolean> => {
      if (!view?.managed || !view.backend || !conversationId || !idle) return false;
      const capturedConvId = conversationId;
      let confirmUnsafe = patch.confirmUnsafe === true;
      if (patch.permissionMode === 'bypass' && !confirmUnsafe) {
        const ok = await confirmDialog({
          message: t('ui.chat-settings.managed-bypass-confirm'),
          danger: true,
        });
        if (!ok || activeConvIdRef.current !== capturedConvId) return false;
        confirmUnsafe = true;
      }
      return act(async (isCurrent) => {
        let expectedGeneration = view.generation;
        if (autoAbandonable && typeof api.conversations.runtimeResolve === 'function') {
          const cleared = await api.conversations.runtimeResolve({
            id: capturedConvId,
            decision: 'abandon',
            confirm: true,
            expectedGeneration,
          });
          expectedGeneration = cleared.generation;
        }
        const input = {
          id: capturedConvId,
          backend: view.backend,
          confirm: true as const,
          confirmUnsafe,
          expectedGeneration,
          ...(patch.source ? { source: patch.source } : {}),
          ...(patch.model ? { model: patch.model } : {}),
          ...(patch.accountId ? { accountId: patch.accountId } : {}),
          ...(patch.permissionMode ? { permissionMode: patch.permissionMode } : {}),
          ...(patch.effort ? { effort: patch.effort } : {}),
          ...(patch.longContext ? { longContext: patch.longContext } : {}),
          ...(patch.contextLimit !== undefined ? { contextLimit: patch.contextLimit } : {}),
        };
        let state;
        try {
          state = await api.conversations.runtimeSwitch(input);
        } catch (error) {
          if (!isStaleRuntimeError(error) || !isCurrent()) throw error;
          const latest = await api.conversations.runtimeState({ id: capturedConvId });
          if (!isCurrent() || latest.id !== capturedConvId) throw error;
          setView((cur) => applyRuntimeState(cur, latest, capturedConvId));
          // 仅重放同一来源的模型选择，避免覆盖其他窗口的切换或重复执行权限变更。
          if (
            !patch.model ||
            Object.keys(patch).some((key) => key !== 'model' && key !== 'effort') ||
            latest.generation <= expectedGeneration ||
            latest.backend !== view.backend ||
            latest.source !== view.source ||
            latest.accountId !== view.accountId ||
            latest.model !== view.model ||
            latest.pendingSwitch ||
            !IDLE_PHASES.has(latest.phase)
          )
            throw error;
          state = await api.conversations.runtimeSwitch({
            ...input,
            expectedGeneration: latest.generation,
          });
        }
        rememberManagedState(state);
        return state;
      }, capturedConvId);
    },
    [view, conversationId, idle, autoAbandonable, act],
  );

  const bindProjectAndAdopt = useCallback(
    async (projectId: string): Promise<boolean> => {
      if (view?.managed) return false;
      const capturedConvId = conversationId;
      const targetBackend = pendingProjectBackend;
      cancelManagedDefaultApply(capturedConvId);
      nomiProject.set(projectId);
      const store = ipc?.conversationStore?.() as ConversationStore | undefined;
      await store?.flush?.();
      if (capturedConvId && activeConvIdRef.current !== capturedConvId) return false;
      await refresh();
      if (capturedConvId && activeConvIdRef.current !== capturedConvId) return false;
      if (!targetBackend) return false;
      const targetId =
        capturedConvId && (!store || store.isNomi(capturedConvId))
          ? capturedConvId
          : ipc?.currentConversationId?.() || ipc?.ensureConversationId?.();
      if (!targetId) return false;
      await store?.flush?.();
      if (capturedConvId && activeConvIdRef.current !== capturedConvId) return false;
      const targetChoice = view?.choices.find((c) => c.id === targetBackend);
      const initPayload = buildManagedRuntimeInitFromPref(
        getManagedDefaultRuntime()?.perBackend?.[targetBackend],
        targetChoice,
        { includePermissionMode: false },
      );
      const ok = await act(
        () => adoptWithFallback(targetId, targetBackend, initPayload, store),
        targetId,
      );
      if (
        ok &&
        mountedRef.current &&
        (!capturedConvId || activeConvIdRef.current === capturedConvId)
      ) {
        setPendingProjectBackend(null);
      }
      return ok;
    },
    [
      view?.managed,
      view?.choices,
      pendingProjectBackend,
      nomiProject,
      ipc,
      refresh,
      conversationId,
      act,
    ],
  );

  const clearPendingProject = useCallback(() => setPendingProjectBackend(null), []);
  const clearError = useCallback(() => {
    setView((cur) => (cur ? { ...cur, error: undefined } : cur));
  }, []);

  const resolve = useCallback(
    async (decision: 'new-native' | 'rollback-switch' | 'abandon' = 'new-native') => {
      if (!conversationId || !view) return;
      const capturedConvId = conversationId;
      await act(
        () =>
          api.conversations.runtimeResolve({
            id: capturedConvId,
            decision,
            confirm: true,
            expectedGeneration: view.generation,
          }),
        capturedConvId,
      );
    },
    [conversationId, view, act],
  );

  const approve = useCallback(
    async (approvalId: string, allow: boolean, optionId?: string) => {
      if (!conversationId || !view?.token) return;
      const capturedConvId = conversationId;
      const token = view.token;
      await act(
        () =>
          api.conversations.runtimeApprove({
            id: capturedConvId,
            token,
            approvalId,
            allow,
            ...(optionId ? { optionId } : {}),
          }),
        capturedConvId,
      );
    },
    [conversationId, view?.token, act],
  );

  const value = useMemo<ManagedRuntimeContextValue>(
    () => ({
      conversationId,
      view,
      activeBackend,
      isManagedActive,
      isCliBackend,
      idle,
      hasMessages,
      pendingProjectBackend,
      refresh,
      selectBackend,
      updateConfig,
      bindProjectAndAdopt,
      clearPendingProject,
      clearError,
      resolve,
      approve,
    }),
    [
      conversationId,
      view,
      activeBackend,
      isManagedActive,
      isCliBackend,
      idle,
      hasMessages,
      pendingProjectBackend,
      refresh,
      selectBackend,
      updateConfig,
      bindProjectAndAdopt,
      clearPendingProject,
      clearError,
      resolve,
      approve,
    ],
  );

  return <ManagedRuntimeContext.Provider value={value}>{children}</ManagedRuntimeContext.Provider>;
};

export function useManagedRuntime(): ManagedRuntimeContextValue | null {
  return useContext(ManagedRuntimeContext);
}
