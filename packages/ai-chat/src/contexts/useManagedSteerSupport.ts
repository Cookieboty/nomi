/**
 * 托管主对话能不能「插入」（capabilities.steer）：待发列表、输入框占位与 PendingDock 都按它说话。
 *
 * 真源是内核的 conversations.runtimeState：
 * - 会话挂着的托管运行时（ManagedRuntimeProvider）在这个会话上时直接复用它，不额外查询；
 * - 否则按会话存储的托管视图 / 缓存 / 一次 runtimeState 查询补上，并随 conversations.runtimeChanged 刷新；
 * - 非托管会话返回 null（按 Nomi 原生对话处理，插入本来就有）。
 * 能力未知一律按 false（只排队）：宁可诚实标「排队」，也不假标「插入」。
 */
import { useEffect, useMemo, useState } from 'react';

import type { ManagedRuntimeView } from '../components/ManagedRuntimeDock/types';
import { api, hasTransport } from '../services/api';

import { selectIpcClient, useAiChatSelector } from './aiChatStore';
import { useManagedRuntime } from './ManagedRuntimeContext';
import { getManagedViewCache, isRuntimeStateSnapshot } from './managedRuntimeView';

/** 一个会话的托管状态（App 层按待发列表的会话查） */
export interface ManagedSteerSupport {
  /** 托管对话（托管底座 / 可切换） */
  hosted: boolean;
  /** 当前底座支持一轮中插入（capabilities.steer） */
  canSteer: boolean;
  isManagedActive: boolean;
  /** 与 ManagedRuntimeContext 的 view 同形（只用到 capabilities） */
  view?: Pick<ManagedRuntimeView, 'capabilities'> | null;
}

function updateFetchedIfChanged(
  prev: { id: string; canSteer: boolean } | null,
  id: string,
  canSteer: boolean,
): { id: string; canSteer: boolean } {
  if (prev && prev.id === id && prev.canSteer === canSteer) return prev;
  return { id, canSteer };
}

export function useManagedSteerSupport(
  conversationId: string | undefined,
): ManagedSteerSupport | null {
  const ipc = useAiChatSelector(selectIpcClient);
  // 挂在这个会话上的托管运行时：直接复用它的视图（同一份真源，不额外查询）
  const mounted = useManagedRuntime();
  const mountedHere = mounted?.conversationId === conversationId;
  const mountedCanSteer = mountedHere ? mounted?.view?.capabilities?.steer === true : false;
  const mountedActive = mountedHere ? Boolean(mounted?.isManagedActive) : false;
  const mountedView = mountedHere ? (mounted?.view ?? null) : null;
  const store = ipc?.conversationStore?.();
  const [fetched, setFetched] = useState<{ id: string; canSteer: boolean } | null>(null);

  useEffect(() => {
    queueMicrotask(() => setFetched((prev) => (prev === null ? prev : null)));
    if (!conversationId || mountedHere) return;
    if (store?.isManaged?.(conversationId) !== true) return;
    let alive = true;
    const cached = getManagedViewCache()?.get(conversationId);
    if (cached) {
      const next = cached.capabilities?.steer === true;
      queueMicrotask(() =>
        setFetched((prev) => updateFetchedIfChanged(prev, conversationId, next)),
      );
      return;
    }
    const state = api.conversations?.runtimeState;
    if (!hasTransport() || typeof state !== 'function') return;
    void state({ id: conversationId })
      .then((view) => {
        if (alive) {
          const next = view.capabilities?.steer === true;
          setFetched((prev) => updateFetchedIfChanged(prev, conversationId, next));
        }
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [conversationId, mountedHere, store]);

  // 运行中的能力变化（会话切换底座、重新接管）随 runtimeChanged 刷新
  useEffect(() => {
    if (!conversationId || mountedHere) return;
    if (!hasTransport() || typeof api.on !== 'function') return;
    return api.on('conversations.runtimeChanged', (raw: unknown) => {
      if (!isRuntimeStateSnapshot(raw)) return;
      if ((raw as unknown as { id?: string }).id !== conversationId) return;
      const next = raw.capabilities?.steer === true;
      setFetched((prev) => updateFetchedIfChanged(prev, conversationId, next));
    });
  }, [conversationId, mountedHere]);

  const isManagedStore = Boolean(conversationId && store?.isManaged?.(conversationId) === true);
  const live = conversationId && fetched?.id === conversationId ? fetched.canSteer : undefined;
  const cached = !mountedHere && conversationId ? getManagedViewCache()?.get(conversationId) : null;
  const canSteer = mountedHere ? mountedCanSteer : (live ?? cached?.capabilities?.steer === true);

  return useMemo(() => {
    if (!conversationId) return null;
    if (mountedHere && (mountedActive || isManagedStore)) {
      return {
        hosted: true,
        canSteer: mountedCanSteer,
        isManagedActive: mountedActive,
        view: mountedView,
      };
    }
    if (!isManagedStore) return null;
    return {
      hosted: true,
      canSteer,
      isManagedActive: false,
      view: cached ?? null,
    };
  }, [
    conversationId,
    mountedHere,
    mountedCanSteer,
    mountedActive,
    mountedView,
    isManagedStore,
    canSteer,
    cached,
  ]);
}
