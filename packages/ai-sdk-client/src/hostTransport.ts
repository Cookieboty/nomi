/**
 * 视图窗口的契约传输（docs/development/contract.md）。
 *
 * 对话窗口（ai-chat，surface `chat`）与桌面角色窗口（renderer，surface `mascot`）各有一个
 * `services/api.ts`，在 `createAppClient()` 之前调一次 {@link installGoHostTransport}：
 * Go 宿主（`apps/desktop-go`，Wails）把回环 WebSocket 地址与本次启动的一次性 token 放在页面地址片段里
 * （`resolveHostTransport`，只认 127.0.0.1），读到就装上共享传输。浏览器预览、测试里没有，返回 false，
 * 视图据此退回本地状态。
 */

import {
  createWebSocketClientTransport,
  type Surface,
  type WebSocketClientStatus,
  type WebSocketClientTransport,
} from '@nomi-ai/contract';
import { resolveHostTransport } from '@nomi-ai/contract/app';

import { installSharedTransport } from './sharedTransport';

/** 视图窗口的界面（测试界面不由视图传） */
export type ViewSurface = Exclude<Surface, 'test'>;

let currentSurface: ViewSurface | null = null;
let currentTransport: WebSocketClientTransport | null = null;
let everOpened = false;
let disconnectedAfterOpen = false;
const reconnectListeners = new Set<() => void>();

function handleTransportStatus(status: WebSocketClientStatus): void {
  if (status === 'open') {
    if (everOpened && disconnectedAfterOpen) {
      disconnectedAfterOpen = false;
      for (const fn of reconnectListeners) {
        try {
          fn();
        } catch {
          /* listener failure must not break transport status loop */
        }
      }
    }
    everOpened = true;
    return;
  }
  if (everOpened && (status === 'reconnecting' || status === 'closed')) {
    disconnectedAfterOpen = true;
  }
}

/**
 * 订阅宿主 WebSocket 断线重连后再次就绪事件（C13）。
 * 首次建连不触发；仅在经历断开并恢复 open 后触发。
 */
export function onGoHostTransportReconnect(fn: () => void): () => void {
  reconnectListeners.add(fn);
  return () => {
    reconnectListeners.delete(fn);
  };
}

/**
 * 页面地址片段里有宿主给的回环 WebSocket 配置时，经 WebSocket 装上共享传输并返回 true；
 * 不在 Nomi 窗口里（或无 window）时返回 false。
 */
export function installGoHostTransport(surface: ViewSurface): boolean {
  const win =
    typeof globalThis !== 'undefined' ? (globalThis as { window?: Window }).window : undefined;
  if (!win) return false;
  const config = resolveHostTransport(win.location.hash);
  if (!config) return false;
  currentSurface = surface;
  currentTransport = createWebSocketClientTransport({
    ...config,
    surface,
    initialReconnectAttempts: 4,
    onStatus: handleTransportStatus,
  });
  installSharedTransport(currentTransport);
  return true;
}

/**
 * 若当前已安装的宿主 WebSocket 已彻底关闭（例如首次连接全部重试失败后用户点「重试」），
 * 按地址片段配置重新建一条共享传输；不在 Go 宿主环境时返回 false。
 */
export function ensureGoHostTransport(surface?: ViewSurface): boolean {
  const win =
    typeof globalThis !== 'undefined' ? (globalThis as { window?: Window }).window : undefined;
  if (!win) return false;
  const config = resolveHostTransport(win.location.hash);
  if (!config) return false;
  const targetSurface = surface ?? currentSurface;
  if (!targetSurface) return false;
  if (!currentTransport || currentTransport.status === 'closed') {
    if (everOpened) disconnectedAfterOpen = true;
    currentSurface = targetSurface;
    currentTransport = createWebSocketClientTransport({
      ...config,
      surface: targetSurface,
      initialReconnectAttempts: 4,
      onStatus: handleTransportStatus,
    });
    installSharedTransport(currentTransport);
  }
  return true;
}

/** 确保宿主 WebSocket 处于可用状态并短暂等待连接建立/重连完成 */
export async function waitGoHostTransportOpen(timeoutMs = 3000): Promise<boolean> {
  if (!ensureGoHostTransport()) return false;
  if (!currentTransport) return false;
  if (currentTransport.status === 'open') return true;
  if (typeof currentTransport.waitOpen === 'function') {
    return currentTransport.waitOpen(timeoutMs);
  }
  return false;
}
