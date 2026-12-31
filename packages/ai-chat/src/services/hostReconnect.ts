import { onGoHostTransportReconnect } from '@nomi-ai/ai-sdk-client';

import { hasTransport } from './api';

const listeners = new Set<() => void>();

/**
 * 订阅宿主 WebSocket 断线重连后再次就绪事件。
 * 独立模块，避免对 `services/api` 做部分 mock 的测试因缺少导出而报错。
 */
export function onHostTransportReconnect(fn: () => void): () => void {
  listeners.add(fn);
  const offGo = hasTransport() ? onGoHostTransportReconnect(fn) : undefined;
  return () => {
    listeners.delete(fn);
    offGo?.();
  };
}

/** 主动触发已注册的宿主重连监听器（断线恢复或切机后刷新模块缓存） */
export function emitHostTransportReconnect(): void {
  for (const fn of [...listeners]) {
    fn();
  }
}

/** 测试辅助：主动触发已注册的宿主重连监听器 */
export function emitHostTransportReconnectForTest(): void {
  emitHostTransportReconnect();
}
