import { createLogger } from '@nomi-ai/ui';

import { confirmDialog, promptDialog } from '../components/ConfirmDialog';

import { api, hasTransport } from './api';
import { getInstalledPlugins } from './plugins';
import { getWorkbenchState, subscribeWorkbench } from './workbench';

const log = createLogger('plugin-bridge');

export const BRIDGE_API_VERSION = '1.0';

export type LocalBridgeHandler = (
  ctx: { pluginId: string; mountId: string; slot: string; slotId: string },
  params: Record<string, unknown>,
) => Promise<unknown> | unknown;

interface MountRecord {
  mountId: string;
  nonce: string;
  pluginId: string;
  slot: string;
  slotId: string;
  port: MessagePort;
  disposed: boolean;
}

export interface AttachPluginBridgeOptions {
  frame: HTMLIFrameElement;
  pluginId: string;
  slot: string;
  slotId: string;
  locale: string;
  settings?: Record<string, unknown>;
  themeVars?: Record<string, string>;
  context?: Record<string, unknown>;
}

export interface AttachedPluginBridge {
  mountId: string;
  postEvent: (event: string, payload?: unknown) => void;
  dispose: () => void;
}

const mounts = new Map<string, MountRecord>();
const localHandlers = new Map<string, LocalBridgeHandler>();
let seq = 0;
let workbenchSubscribed = false;

function nextId(prefix: string): string {
  seq += 1;
  const rand =
    typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function'
      ? crypto.randomUUID()
      : `${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
  return `${prefix}_${seq}_${rand}`;
}

export function collectThemeTokens(): Record<string, string> {
  if (typeof window === 'undefined' || typeof document === 'undefined') return {};
  const cs = getComputedStyle(document.documentElement);
  const keys = [
    '--cd-color-bg',
    '--cd-color-surface',
    '--cd-color-surface-raised',
    '--cd-color-text',
    '--cd-color-text-muted',
    '--cd-color-accent',
    '--cd-color-accent-strong',
    '--cd-color-border',
    '--cd-radius-sm',
    '--cd-radius-md',
    '--cd-radius-lg',
  ];
  const out: Record<string, string> = {};
  for (const key of keys) {
    const val = cs.getPropertyValue(key).trim();
    if (val) out[key] = val;
  }
  return out;
}

function ensureWorkbenchWatch(): void {
  if (workbenchSubscribed) return;
  workbenchSubscribed = true;
  subscribeWorkbench(() => {
    if (getWorkbenchState().safeMode) {
      teardownPluginBridges();
    }
  });
}

function isPluginEnabledNow(pluginId: string): boolean {
  const list = getInstalledPlugins();
  if (list.length === 0) return true;
  const found = list.find((p) => p.id === pluginId);
  if (!found) return false;
  return found.enabled && !found.error;
}

export function registerLocalBridgeHandler(
  method: string,
  handler: LocalBridgeHandler,
): () => void {
  localHandlers.set(method, handler);
  return () => {
    if (localHandlers.get(method) === handler) {
      localHandlers.delete(method);
    }
  };
}

function sendError(port: MessagePort, id: string, code: string, message: string): void {
  try {
    port.postMessage({
      jsonrpc: '2.0',
      id,
      error: { code, message },
    });
  } catch {
    // Ignore closed port errors.
  }
}

function sendResult(port: MessagePort, id: string, result: unknown): void {
  try {
    port.postMessage({
      jsonrpc: '2.0',
      id,
      result,
    });
  } catch {
    // Ignore closed port errors.
  }
}

async function handleBridgeRpc(
  rec: MountRecord,
  method: string,
  params: Record<string, unknown>,
): Promise<unknown> {
  if (method === 'host.ready') {
    return { ok: true, mountId: rec.mountId, apiVersion: BRIDGE_API_VERSION };
  }
  if (method === 'ui.getTheme') {
    return collectThemeTokens();
  }
  if (method === 'ui.confirm') {
    const message = typeof params.message === 'string' ? params.message : '';
    const title = typeof params.title === 'string' ? params.title : undefined;
    const danger = typeof params.danger === 'boolean' ? params.danger : undefined;
    const confirmed = await confirmDialog({ title, message, danger });
    return { confirmed };
  }
  if (method === 'ui.prompt') {
    const message = typeof params.message === 'string' ? params.message : '';
    const title =
      typeof params.title === 'string' && params.title ? params.title : message || 'Input';
    const defaultValue = typeof params.defaultValue === 'string' ? params.defaultValue : undefined;
    const placeholder = typeof params.placeholder === 'string' ? params.placeholder : undefined;
    const value = await promptDialog({ title, message, defaultValue, placeholder });
    return { value };
  }

  const localFn = localHandlers.get(method);
  if (localFn) {
    return await localFn(
      {
        pluginId: rec.pluginId,
        mountId: rec.mountId,
        slot: rec.slot,
        slotId: rec.slotId,
      },
      params,
    );
  }

  if (!hasTransport()) {
    throw Object.assign(new Error('Host transport unavailable'), { code: 'UNAVAILABLE' });
  }
  const res = await api.plugins.bridgeCall({
    pluginId: rec.pluginId,
    mountId: rec.mountId,
    method,
    params,
  });
  if (!res.ok) {
    throw Object.assign(new Error(res.errorMessage || 'Bridge call failed'), {
      code: res.errorCode || 'INTERNAL_ERROR',
    });
  }
  return res.result;
}

export function attachPluginBridge(opts: AttachPluginBridgeOptions): AttachedPluginBridge {
  ensureWorkbenchWatch();

  const mountId = nextId('mnt');
  const nonce = nextId('nonce');
  const targetWindow = opts.frame.contentWindow;
  const themeVars = opts.themeVars ?? collectThemeTokens();

  if (!targetWindow || typeof MessageChannel === 'undefined') {
    return {
      mountId,
      postEvent: () => undefined,
      dispose: () => undefined,
    };
  }

  // Legacy init payload preserved for Phase-1 UI slots that do not use @nomi-ai/plugin-sdk/client yet.
  targetWindow.postMessage(
    {
      type: 'nomi:plugin-init',
      slot: opts.slot,
      id: opts.slotId,
      pluginId: opts.pluginId,
      locale: opts.locale,
      themeVars,
      settings: opts.settings ?? {},
    },
    '*',
  );

  const channel = new MessageChannel();
  const rec: MountRecord = {
    mountId,
    nonce,
    pluginId: opts.pluginId,
    slot: opts.slot,
    slotId: opts.slotId,
    port: channel.port1,
    disposed: false,
  };
  mounts.set(mountId, rec);

  channel.port1.onmessage = (ev: MessageEvent) => {
    if (rec.disposed) return;
    const raw = ev.data as Record<string, unknown> | null;
    if (!raw || typeof raw !== 'object') return;
    const id = typeof raw.id === 'string' ? raw.id : '';
    const msgNonce = typeof raw.nonce === 'string' ? raw.nonce : '';
    const method = typeof raw.method === 'string' ? raw.method.trim() : '';
    if (!id || raw.jsonrpc !== '2.0') return;
    if (msgNonce !== rec.nonce) {
      sendError(rec.port, id, 'UNAUTHORIZED', 'Invalid bridge nonce');
      return;
    }
    if (!method) {
      sendError(rec.port, id, 'BAD_INPUT', 'Method is required');
      return;
    }
    if (getWorkbenchState().safeMode) {
      sendError(rec.port, id, 'SAFE_MODE_ACTIVE', 'Plugin bridge disabled in Safe Mode');
      return;
    }
    if (!isPluginEnabledNow(rec.pluginId)) {
      sendError(rec.port, id, 'PLUGIN_INACTIVE', 'Plugin is disabled or inactive');
      return;
    }

    const params =
      raw.params && typeof raw.params === 'object' && !Array.isArray(raw.params)
        ? (raw.params as Record<string, unknown>)
        : {};

    void handleBridgeRpc(rec, method, params).then(
      (result) => {
        if (!rec.disposed) sendResult(rec.port, id, result);
      },
      (err: unknown) => {
        if (rec.disposed) return;
        const code =
          err && typeof err === 'object' && 'code' in err && typeof err.code === 'string'
            ? err.code
            : 'INTERNAL_ERROR';
        const message = err instanceof Error ? err.message : String(err);
        sendError(rec.port, id, code, message);
      },
    );
  };
  channel.port1.start?.();

  try {
    targetWindow.postMessage(
      {
        type: 'nomi:bridge-handshake',
        apiVersion: BRIDGE_API_VERSION,
        mountId,
        nonce,
        init: {
          slot: opts.slot,
          id: opts.slotId,
          pluginId: opts.pluginId,
          locale: opts.locale,
          themeVars,
          settings: opts.settings ?? {},
          context: opts.context,
        },
      },
      '*',
      [channel.port2],
    );
  } catch (err) {
    log.debug('plugin bridge handshake failed', err);
    disposeMount(mountId);
  }

  return {
    mountId,
    postEvent: (event: string, payload?: unknown) => {
      if (rec.disposed || getWorkbenchState().safeMode) return;
      try {
        rec.port.postMessage({
          jsonrpc: '2.0',
          event,
          nonce: rec.nonce,
          payload,
        });
      } catch {
        // Ignore closed port errors.
      }
    },
    dispose: () => disposeMount(mountId),
  };
}

function disposeMount(mountId: string): void {
  const rec = mounts.get(mountId);
  if (!rec) return;
  mounts.delete(mountId);
  rec.disposed = true;
  rec.port.onmessage = null;
  try {
    rec.port.close();
  } catch {
    // Ignore close errors.
  }
}

export function broadcastBridgeEvent(
  event: string,
  payload?: unknown,
  filterPluginId?: string,
): void {
  if (getWorkbenchState().safeMode) return;
  for (const [, rec] of mounts) {
    if (rec.disposed) continue;
    if (filterPluginId && rec.pluginId !== filterPluginId) continue;
    try {
      rec.port.postMessage({
        jsonrpc: '2.0',
        event,
        nonce: rec.nonce,
        payload,
      });
    } catch {
      // Ignore closed port errors.
    }
  }
}

export function teardownPluginBridges(pluginId?: string): void {
  for (const [id, rec] of [...mounts.entries()]) {
    if (!pluginId || rec.pluginId === pluginId) {
      disposeMount(id);
    }
  }
}
