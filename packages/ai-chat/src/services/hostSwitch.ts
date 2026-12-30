/**
 * 主机切换编排（严格四步时序，防止本机/远端状态串台）：
 * 1. 调用 `remotePeers.setActiveHost({ peerId })` 让本机 Go 内核完成 HostMux 切换与退订；
 * 2. 清理模块级主机作用域内存缓存（会话快照、项目、UserMenu 自动刷新记忆、重连监听器）；
 * 3. 重新准备会话存储：**仅本机模式传入 `window.localStorage`**，严禁把本机旧历史迁移到远端！
 *    远端暂时离线时使用空只读快照兜底，确保顶部离线状态条与左下角切回本机始终可用；
 * 4. 更新 `hostMountKey`（`peerId:epoch`）让 `<HostSwitchRoot>` 重挂载整棵内容树。
 */
import { createLogger } from '@nomi-ai/ui';
import { useSyncExternalStore } from 'react';

import { resetUserMenuAutoRefreshMemo } from '../components/UserMenu/useUnifiedSubscriptions';

import { api, hasTransport } from './api';
import {
  prepareConversationStore,
  resetPreparedConversationStore,
  setPreparedFallbackConversationStore,
} from './conversationBoot';
import { emitHostTransportReconnect } from './hostReconnect';
import { __resetProjectsForTest } from './projects';
import {
  getRemotePeersState,
  remotePeersClient,
  subscribeRemotePeers,
  type RemotePeerStatus,
} from './remotePeersClient';

const log = createLogger('hostSwitch');

export interface HostMountState {
  hostId: string;
  epoch: number;
  mountKey: string;
  switching: boolean;
  offlineFallback: boolean;
}

let mountState: HostMountState = {
  hostId: 'local',
  epoch: 1,
  mountKey: 'local:1',
  switching: false,
  offlineFallback: false,
};

let switchSeq = 0;
let lastObservedPeerStatus: RemotePeerStatus | undefined;
let autoRefreshHooked = false;
const listeners = new Set<() => void>();

function emit(): void {
  for (const fn of listeners) fn();
}

export function getHostMountState(): HostMountState {
  return mountState;
}

export function subscribeHostMount(fn: () => void): () => void {
  listeners.add(fn);
  ensureAutoRefreshOnOnline();
  return () => {
    listeners.delete(fn);
  };
}

export function useHostMountState(): HostMountState {
  return useSyncExternalStore(
    subscribeHostMount,
    () => mountState,
    () => mountState,
  );
}

function clearHostScopedCaches(): void {
  resetPreparedConversationStore();
  __resetProjectsForTest([]);
  resetUserMenuAutoRefreshMemo();
  emitHostTransportReconnect();
}

function ensureAutoRefreshOnOnline(): void {
  if (autoRefreshHooked) return;
  autoRefreshHooked = true;
  subscribeRemotePeers(() => {
    const st = getRemotePeersState();
    if (st.activeHostId === 'local') {
      lastObservedPeerStatus = undefined;
      return;
    }
    const peer = st.peers.find((p) => p.id === st.activeHostId);
    const cur = peer?.status;
    // If we entered a remote host while offline and it just came online, re-prepare cleanly.
    if (
      mountState.offlineFallback &&
      mountState.hostId === st.activeHostId &&
      lastObservedPeerStatus !== 'online' &&
      cur === 'online'
    ) {
      void switchActiveHost(st.activeHostId);
    }
    lastObservedPeerStatus = cur;
  });
}

export async function switchActiveHost(peerId: string): Promise<boolean> {
  const target = (peerId || 'local').trim() || 'local';
  const seq = ++switchSeq;
  mountState = { ...mountState, switching: true };
  emit();
  try {
    let epoch = mountState.epoch + 1;
    if (hasTransport() && remotePeersClient.available()) {
      const res = await remotePeersClient.setActiveHost(target);
      epoch = res.epoch || epoch;
    }
    if (seq !== switchSeq) return false;

    clearHostScopedCaches();

    let offlineFallback = false;
    if (hasTransport()) {
      // CRITICAL: Never pass localStorage when switching to a remote host so local
      // legacy conversations are never migrated onto another computer/server.
      const storage =
        target === 'local' && typeof window !== 'undefined' ? window.localStorage : undefined;
      const boot = await prepareConversationStore({
        api,
        ...(storage ? { storage } : {}),
        stateTries: target === 'local' ? 3 : 1,
        stateTimeoutMs: target === 'local' ? 15000 : 4000,
      }).catch((error: unknown) => ({ ok: false as const, error }));
      if (seq !== switchSeq) return false;
      if (!boot.ok) {
        if (target !== 'local') {
          log.warn('remote host unavailable during switch, mounting read-only fallback', {
            peerId: target,
          });
          setPreparedFallbackConversationStore(api);
          offlineFallback = true;
        } else {
          log.warn('local host prepareConversationStore failed after switch', boot.error);
        }
      }
    }

    mountState = {
      hostId: target,
      epoch,
      mountKey: `${target}:${epoch}`,
      switching: false,
      offlineFallback,
    };
    emit();
    return true;
  } catch (error) {
    log.warn('switchActiveHost failed', error);
    if (seq === switchSeq) {
      mountState = { ...mountState, switching: false };
      emit();
    }
    return false;
  }
}

/** 测试辅助 */
export function __resetHostMountForTest(): void {
  switchSeq = 0;
  lastObservedPeerStatus = undefined;
  mountState = {
    hostId: 'local',
    epoch: 1,
    mountKey: 'local:1',
    switching: false,
    offlineFallback: false,
  };
  listeners.clear();
}
