import { createLogger } from '@nomi-ai/ui';
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react';

import { fleetApi, fleetAvailable, type FleetState } from '../../services/fleetClient';

const log = createLogger('fleet');

/** 看板或浮层开着：几秒刷新一次占用 */
export const HOT_POLL_MS = 3000;
/** 只有标题栏指示与侧栏入口：慢一点，省得一直读进程表 */
export const IDLE_POLL_MS = 15000;

/** 模块级外部 store：让 3s/15s 轮询只重绘订阅了快照的叶子控件，不牵连 App 根组件与整棵对话树 */
let fleetSnapshot: FleetState | null = null;
const fleetListeners = new Set<() => void>();
let fleetInflight = false;
let fleetUnsub: (() => void) | null = null;
let fleetHotCount = 0;
let fleetConsumers = 0;
let fleetTimer: ReturnType<typeof setInterval> | null = null;
let fleetVisBound = false;

function emitFleet(next: FleetState | null): void {
  if (fleetSnapshot === next) return;
  fleetSnapshot = next;
  for (const fn of [...fleetListeners]) fn();
}

export function applyFleetState(next: FleetState): void {
  emitFleet(next);
}

export function reloadFleetState(): void {
  if (!fleetAvailable() || fleetInflight) return;
  fleetInflight = true;
  fleetApi
    .state()
    .then(emitFleet)
    .catch((e: unknown) => log.warn('fleet.state failed', e))
    .finally(() => {
      fleetInflight = false;
    });
}

function stopFleetTimer(): void {
  if (fleetTimer !== null) {
    clearInterval(fleetTimer);
    fleetTimer = null;
  }
}

function startFleetTimer(): void {
  stopFleetTimer();
  if (fleetConsumers <= 0 || document.visibilityState !== 'visible') return;
  const ms = fleetHotCount > 0 ? HOT_POLL_MS : IDLE_POLL_MS;
  fleetTimer = setInterval(reloadFleetState, ms);
}

function onFleetVisibility(): void {
  if (document.visibilityState === 'visible') {
    reloadFleetState();
    startFleetTimer();
  } else {
    stopFleetTimer();
  }
}

function subscribeFleet(fn: () => void): () => void {
  fleetListeners.add(fn);
  return () => {
    fleetListeners.delete(fn);
  };
}

export function getFleetSnapshot(): FleetState | null {
  return fleetSnapshot;
}

export function useFleetSnapshot(): FleetState | null {
  return useSyncExternalStore(subscribeFleet, getFleetSnapshot, getFleetSnapshot);
}

/** 驱动轮询生命周期（不触发调用方组件重渲染） */
export function useFleetPolling(active: boolean, hot: boolean): void {
  useEffect(() => {
    if (!active || !fleetAvailable()) return;
    fleetConsumers += 1;
    if (!fleetUnsub) {
      reloadFleetState();
      fleetUnsub = fleetApi.onChange(emitFleet);
    }
    if (!fleetVisBound) {
      fleetVisBound = true;
      document.addEventListener('visibilitychange', onFleetVisibility);
    }
    startFleetTimer();
    return () => {
      fleetConsumers -= 1;
      if (fleetConsumers <= 0) {
        fleetConsumers = 0;
        stopFleetTimer();
        fleetUnsub?.();
        fleetUnsub = null;
        if (fleetVisBound) {
          fleetVisBound = false;
          document.removeEventListener('visibilitychange', onFleetVisibility);
        }
      }
    };
  }, [active]);

  useEffect(() => {
    if (!active || !fleetAvailable() || !hot) return;
    fleetHotCount += 1;
    reloadFleetState();
    startFleetTimer();
    return () => {
      fleetHotCount = Math.max(0, fleetHotCount - 1);
      startFleetTimer();
    };
  }, [active, hot]);
}

/**
 * 看板数据：拉一次，跟着 fleet.changed 更新；窗口可见时按 hot 决定的间隔轮询资源占用，窗口隐藏时不轮询。
 */
export function useFleet(hot: boolean): {
  state: FleetState | null;
  reload: () => void;
  apply: (s: FleetState) => void;
} {
  const [state, setState] = useState<FleetState | null>(null);
  const available = fleetAvailable();
  const inflight = useRef(false);
  const reload = useCallback(() => {
    if (!available || inflight.current) return;
    inflight.current = true;
    fleetApi
      .state()
      .then(setState)
      .catch((e: unknown) => log.warn('fleet.state failed', e))
      .finally(() => {
        inflight.current = false;
      });
  }, [available]);

  useEffect(() => {
    if (!available) return;
    reload();
    return fleetApi.onChange(setState);
  }, [available, reload]);

  useEffect(() => {
    if (!available) return;
    const ms = hot ? HOT_POLL_MS : IDLE_POLL_MS;
    let timer: ReturnType<typeof setInterval> | null = null;
    const start = () => {
      if (timer === null) timer = setInterval(reload, ms);
    };
    const stop = () => {
      if (timer !== null) clearInterval(timer);
      timer = null;
    };
    const onVis = () => {
      if (document.visibilityState === 'visible') {
        reload();
        start();
      } else stop();
    };
    if (hot) reload();
    if (document.visibilityState === 'visible') start();
    document.addEventListener('visibilitychange', onVis);
    return () => {
      stop();
      document.removeEventListener('visibilitychange', onVis);
    };
  }, [available, hot, reload]);

  return { state, reload, apply: setState };
}
