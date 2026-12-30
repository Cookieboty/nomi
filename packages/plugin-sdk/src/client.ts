import type {
  PluginBridgeErrorPayload,
  PluginBridgeEventMessage,
  PluginBridgeHandshakeMessage,
  PluginBridgeHandshakePayload,
  PluginBridgeRequest,
  PluginBridgeResponse,
  PluginChromeTone,
  PluginSurfaceMode,
} from './types';

export class PluginBridgeRpcError extends Error {
  readonly code: string;

  constructor(code: string, message: string) {
    super(message);
    this.name = 'PluginBridgeRpcError';
    this.code = code;
  }
}

export interface ConnectNomiHostOptions {
  /** Override timeout in ms waiting for host handshake (default 10000; 0 disables timeout). */
  handshakeTimeoutMs?: number;
  /** Override per-call RPC timeout in ms (default 30000). */
  callTimeoutMs?: number;
  /** Target window/EventTarget for testing; defaults to globalThis.window. */
  targetWindow?: {
    addEventListener: (type: 'message', listener: (ev: MessageEvent) => void) => void;
    removeEventListener: (type: 'message', listener: (ev: MessageEvent) => void) => void;
  };
}

export interface PluginKVClient {
  get: <T = unknown>(key: string, scope?: string) => Promise<{ found: boolean; value?: T }>;
  set: (key: string, value: unknown, scope?: string) => Promise<void>;
  delete: (key: string, scope?: string) => Promise<void>;
  list: (scope?: string) => Promise<string[]>;
  clear: (opts?: { scope?: string; keepKeys?: string[] }) => Promise<{ ok: boolean }>;
}

export interface PluginUIClient {
  confirm: (message: string, options?: { title?: string; danger?: boolean }) => Promise<boolean>;
  prompt: (
    message: string,
    options?: { title?: string; defaultValue?: string; placeholder?: string },
  ) => Promise<string | null>;
  getTheme: () => Promise<Record<string, string>>;
  openSurface: (params: {
    id: string;
    mode?: PluginSurfaceMode;
    context?: Record<string, unknown>;
    size?: { width?: number; height?: number };
  }) => Promise<{ opened: boolean; mountId?: string }>;
  closeSurface: (params?: { mountId?: string }) => Promise<{ closed: boolean }>;
  setChromeState: (params: {
    id: string;
    label?: string;
    badge?: number | string | null;
    tone?: PluginChromeTone;
    tooltip?: string;
  }) => Promise<{ updated: boolean }>;
  reportIntrinsicHeight: (height: number) => Promise<void>;
}

export interface PluginBusClient {
  emit: (topic: string, payload?: unknown) => Promise<{ delivered: number }>;
  on: <T = unknown>(
    topic: string,
    listener: (payload: T, meta: { sourceMountId?: string }) => void,
  ) => () => void;
}

export interface PluginAuthStartPkceParams {
  slot: string;
  authorizationUrl: string;
  tokenUrl: string;
  clientId?: string;
  scopes?: string[];
  callbackPath?: string;
  extraAuthParams?: Record<string, string>;
  tokenBodyFormat?: 'json' | 'form';
  tokenJsonPath?: string;
  extraTokenBody?: Record<string, unknown>;
}

export interface PluginAuthStatus {
  signedIn: boolean;
  phase: 'idle' | 'pending' | 'signed_in' | 'cancelled' | 'error' | string;
  reason?: string;
  boundHost?: string;
  mask?: string;
  expiresAt?: number;
  canReopen?: boolean;
  canCancel?: boolean;
}

export interface PluginAuthClient {
  startPkce: (
    params: PluginAuthStartPkceParams,
  ) => Promise<{ phase: string; slot: string; startedAt?: number; expiresAt?: number }>;
  reopenPkce: (slot: string) => Promise<{ phase: string; slot: string }>;
  cancelPkce: (slot: string) => Promise<{ phase: string; slot: string }>;
  status: (slot: string) => Promise<PluginAuthStatus>;
  signOut: (params: {
    slot: string;
    revokeUrl?: string;
    revokeMethod?: 'POST' | 'DELETE';
    clearSlotPrefixes?: string[];
    clearAllSecrets?: boolean;
  }) => Promise<{ signedIn: boolean }>;
  openExternal: (url: string) => Promise<{ opened: boolean }>;
}

export interface PluginSecretsClient {
  captureFromEndpoint: (params: {
    url: string;
    method?: 'GET' | 'POST';
    authSlot?: string;
    authHeader?: string;
    headers?: Record<string, string>;
    body?: unknown;
    jsonPath: string;
    targetSlot: string;
    boundHost: string;
    idJsonPath?: string;
    timeoutMs?: number;
  }) => Promise<{
    status: number;
    ok: boolean;
    slot: string;
    boundHost?: string;
    captured: boolean;
    mask?: string;
    recordId?: string;
  }>;
  deleteSlot: (slot: string) => Promise<{ deleted: boolean; slot: string }>;
}

export interface PluginNetRequestParams {
  method?: 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE';
  url: string;
  query?: Record<string, string>;
  headers?: Record<string, string>;
  body?: unknown;
  timeoutMs?: number;
  authSlot?: string;
  authHeader?: string;
  capturePresignedUrl?: { jsonPath?: string };
}

export interface PluginNetResponse<T = unknown> {
  status: number;
  ok: boolean;
  data: T;
  presignedCaptured?: boolean;
}

export interface PluginNetClient {
  request: <T = unknown>(params: PluginNetRequestParams) => Promise<PluginNetResponse<T>>;
  uploadPresigned: (params: {
    uploadUrl: string;
    contentType: string;
    contentBase64: string;
    headers?: Record<string, string>;
  }) => Promise<{ status: number; ok: boolean }>;
}

export interface PluginManagedProviderUpsertParams {
  managedKey: string;
  name: string;
  presetId?: string;
  baseUrl?: string;
  urls: Partial<Record<'chat' | 'responses' | 'messages' | 'gemini', string>>;
  keySlot: string;
  models?: Array<
    | string
    | {
        id: string;
        label?: string;
        enabled?: boolean;
        like?: string;
        ctx?: number;
        vision?: boolean;
        reasoning?: boolean;
        toolCalling?: boolean;
      }
  >;
  balance?: Record<string, unknown>;
  enabled?: boolean;
  requestSetDefault?: boolean;
}

export interface PluginManagedProviderInfo {
  managedKey: string;
  providerId: string;
  name: string;
  confirmedHosts: string[];
  updatedAt: number;
}

export interface PluginProvidersClient {
  upsertManaged: (params: PluginManagedProviderUpsertParams) => Promise<{
    saved: boolean;
    cancelled?: boolean;
    providerId?: string;
  }>;
  removeManaged: (managedKey: string) => Promise<{ removed: boolean }>;
  listManaged: () => Promise<{ providers: PluginManagedProviderInfo[] }>;
  setDefaultModel: (params: { managedKey: string; modelId: string }) => Promise<{
    assigned: boolean;
    cancelled?: boolean;
    targetModel?: string;
  }>;
}

export interface PluginExportedTurn {
  id: string;
  role: 'user' | 'assistant';
  content: string;
  timestamp: number;
  model?: string;
  responseModel?: string;
  runtimeBackend?: string;
  error?: string;
  stopped?: boolean;
}

export interface PluginConversationsExportScope {
  accountId?: string;
  workspaceId?: string;
  workspaceName?: string;
  targetConversationId?: string;
  targetTitle?: string;
}

export interface PluginConversationsClient {
  exportTurns: (params?: {
    sessionId?: string;
    afterMessageId?: string;
    excludeMessageIds?: string[];
    excludeBySession?: Record<string, string[]>;
    scope?: PluginConversationsExportScope;
  }) => Promise<{
    cancelled?: boolean;
    sessionId: string;
    title: string;
    backend: string;
    updatedAt: number;
    turns: PluginExportedTurn[];
  }>;
}

export interface NomiPluginClient {
  /** Snapshot transient UI state (64 KiB of JSON per view). Cleared when the view closes. */
  saveViewState: (state: Record<string, unknown>) => Promise<void>;
  readonly mountId: string;
  readonly init: PluginBridgeHandshakePayload;
  call: <T = unknown>(method: string, params?: Record<string, unknown>) => Promise<T>;
  on: <T = unknown>(event: string, listener: (payload: T) => void) => () => void;
  ping: () => Promise<{ ok: boolean; pluginId: string; mountId: string; bridgeApiVersion: string }>;
  getPluginInfo: () => Promise<{
    id: string;
    version: string;
    tier: string;
    permissions?: string[];
    settings?: Record<string, unknown>;
  }>;
  kv: PluginKVClient;
  ui: PluginUIClient;
  bus: PluginBusClient;
  auth: PluginAuthClient;
  secrets: PluginSecretsClient;
  net: PluginNetClient;
  providers: PluginProvidersClient;
  conversations: PluginConversationsClient;
  dispose: () => void;
}

interface PendingCall {
  resolve: (value: unknown) => void;
  reject: (err: unknown) => void;
  timer: ReturnType<typeof setTimeout> | null;
}

function nextReqId(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `req_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

function isHandshakeMessage(data: unknown): data is PluginBridgeHandshakeMessage {
  if (!data || typeof data !== 'object') return false;
  const d = data as Partial<PluginBridgeHandshakeMessage>;
  return (
    d.type === 'nomi:bridge-handshake' &&
    typeof d.mountId === 'string' &&
    typeof d.nonce === 'string' &&
    !!d.init &&
    typeof d.init === 'object'
  );
}

function isRpcResponse(data: unknown): data is PluginBridgeResponse {
  if (!data || typeof data !== 'object') return false;
  const d = data as Partial<PluginBridgeResponse>;
  return d.jsonrpc === '2.0' && typeof d.id === 'string' && !('method' in d);
}

function isRpcEvent(data: unknown): data is PluginBridgeEventMessage {
  if (!data || typeof data !== 'object') return false;
  const d = data as Partial<PluginBridgeEventMessage>;
  return d.jsonrpc === '2.0' && typeof d.event === 'string';
}

export function applyThemeTokensToRoot(themeVars?: Record<string, string>): void {
  if (!themeVars || typeof document === 'undefined' || !document.documentElement) return;
  const root = document.documentElement;
  const style = root.style;
  for (const [key, val] of Object.entries(themeVars)) {
    if ((key.startsWith('--cd-') || key.startsWith('--wb-')) && typeof val === 'string') {
      style.setProperty(key, val);
    }
  }
  const scheme = themeVars['--cd-color-scheme'];
  if (scheme === 'dark' || scheme === 'light') {
    style.colorScheme = scheme;
    root.dataset.themeScheme = scheme;
  }
}

export function connectNomiHost(options: ConnectNomiHostOptions = {}): Promise<NomiPluginClient> {
  const win =
    options.targetWindow ??
    (typeof window !== 'undefined'
      ? (window as ConnectNomiHostOptions['targetWindow'])
      : undefined);
  if (!win) {
    return Promise.reject(
      new PluginBridgeRpcError('UNAVAILABLE', 'No browser window available for Nomi plugin bridge'),
    );
  }

  const handshakeTimeoutMs = options.handshakeTimeoutMs ?? 10_000;
  const callTimeoutMs = options.callTimeoutMs ?? 30_000;

  return new Promise<NomiPluginClient>((resolve, reject) => {
    let settled = false;
    let timeoutHandle: ReturnType<typeof setTimeout> | null = null;

    const cleanupHandshake = () => {
      win.removeEventListener('message', onWindowMessage);
      if (timeoutHandle !== null) {
        clearTimeout(timeoutHandle);
        timeoutHandle = null;
      }
    };

    const onWindowMessage = (ev: MessageEvent) => {
      if (settled) return;
      if (!isHandshakeMessage(ev.data)) return;
      const port = ev.ports?.[0];
      if (!port) return;

      settled = true;
      cleanupHandshake();

      const { mountId, nonce, init } = ev.data;
      const pending = new Map<string, PendingCall>();
      const listeners = new Map<string, Set<(payload: unknown) => void>>();
      let disposed = false;

      const rejectAll = (err: Error) => {
        for (const [, p] of pending) {
          if (p.timer !== null) clearTimeout(p.timer);
          p.reject(err);
        }
        pending.clear();
      };

      const onPortMessage = (portEv: MessageEvent) => {
        const msg = portEv.data;
        if (isRpcResponse(msg)) {
          const entry = pending.get(msg.id);
          if (!entry) return;
          pending.delete(msg.id);
          if (entry.timer !== null) clearTimeout(entry.timer);
          if (msg.error) {
            const errPayload: PluginBridgeErrorPayload = msg.error;
            entry.reject(
              new PluginBridgeRpcError(
                errPayload.code || 'INTERNAL_ERROR',
                errPayload.message || 'Bridge call failed',
              ),
            );
          } else {
            entry.resolve(msg.result);
          }
          return;
        }
        if (isRpcEvent(msg) && msg.nonce === nonce) {
          const set = listeners.get(msg.event);
          if (set) {
            for (const fn of set) {
              try {
                fn(msg.payload);
              } catch {
                // Isolate listener failures cleanly.
              }
            }
          }
        }
      };

      port.onmessage = onPortMessage;
      port.start?.();

      const call = <T = unknown>(method: string, params?: Record<string, unknown>): Promise<T> => {
        if (disposed) {
          return Promise.reject(
            new PluginBridgeRpcError('DISPOSED', 'Plugin bridge client has been disposed'),
          );
        }
        const id = nextReqId();
        return new Promise<T>((res, rej) => {
          const timer =
            callTimeoutMs > 0
              ? setTimeout(() => {
                  if (!pending.delete(id)) return;
                  rej(
                    new PluginBridgeRpcError(
                      'TIMEOUT',
                      `Bridge call "${method}" timed out after ${callTimeoutMs}ms`,
                    ),
                  );
                }, callTimeoutMs)
              : null;
          pending.set(id, {
            resolve: res as (v: unknown) => void,
            reject: rej,
            timer,
          });
          const req: PluginBridgeRequest = {
            jsonrpc: '2.0',
            id,
            nonce,
            method,
            params,
          };
          port.postMessage(req);
        });
      };

      const on = <T = unknown>(event: string, listener: (payload: T) => void): (() => void) => {
        let set = listeners.get(event);
        if (!set) {
          set = new Set();
          listeners.set(event, set);
        }
        const wrapped = listener as (payload: unknown) => void;
        set.add(wrapped);
        return () => {
          set?.delete(wrapped);
        };
      };

      const dispose = () => {
        if (disposed) return;
        disposed = true;
        rejectAll(new PluginBridgeRpcError('DISPOSED', 'Plugin bridge disposed'));
        listeners.clear();
        port.onmessage = null;
        try {
          port.close();
        } catch {
          // Ignore close errors in mocked ports.
        }
      };

      const client: NomiPluginClient = {
        saveViewState: async (state) => {
          await call('host.saveViewState', state);
        },
        mountId,
        init,
        call,
        on,
        ping: () => call('host.ping'),
        getPluginInfo: () => call('host.pluginInfo'),
        kv: {
          get: <T = unknown>(key: string, scope?: string) =>
            call<{ found: boolean; value?: T }>('kv.get', { key, scope }),
          set: async (key: string, value: unknown, scope?: string) => {
            await call('kv.set', { key, value, scope });
          },
          delete: async (key: string, scope?: string) => {
            await call('kv.delete', { key, scope });
          },
          list: async (scope?: string) => {
            const res = await call<{ keys?: string[] }>('kv.list', { scope });
            return Array.isArray(res?.keys) ? res.keys : [];
          },
          clear: (opts?: { scope?: string; keepKeys?: string[] }) =>
            call<{ ok: boolean }>('kv.clear', opts ?? {}),
        },
        ui: {
          confirm: async (message: string, opts?: { title?: string; danger?: boolean }) => {
            const res = await call<{ confirmed?: boolean }>('ui.confirm', {
              message,
              title: opts?.title,
              danger: opts?.danger,
            });
            return Boolean(res?.confirmed);
          },
          prompt: async (
            message: string,
            opts?: { title?: string; defaultValue?: string; placeholder?: string },
          ) => {
            const res = await call<{ value?: string | null }>('ui.prompt', {
              message,
              title: opts?.title,
              defaultValue: opts?.defaultValue,
              placeholder: opts?.placeholder,
            });
            return res?.value ?? null;
          },
          getTheme: () => call<Record<string, string>>('ui.getTheme'),
          openSurface: (params) =>
            call<{ opened: boolean; mountId?: string }>('ui.openSurface', {
              id: params.id,
              ...(params.mode ? { mode: params.mode } : {}),
              ...(params.context ? { context: params.context } : {}),
              ...(params.size ? { size: params.size } : {}),
            }),
          closeSurface: (params) =>
            call<{ closed: boolean }>(
              'ui.closeSurface',
              params?.mountId ? { mountId: params.mountId } : {},
            ),
          setChromeState: (params) =>
            call<{ updated: boolean }>('ui.setChromeState', {
              id: params.id,
              ...(params.label !== undefined ? { label: params.label } : {}),
              ...(params.badge !== undefined ? { badge: params.badge } : {}),
              ...(params.tone !== undefined ? { tone: params.tone } : {}),
              ...(params.tooltip !== undefined ? { tooltip: params.tooltip } : {}),
            }),
          reportIntrinsicHeight: async (height: number) => {
            await call('ui.reportIntrinsicHeight', { height });
          },
        },
        bus: {
          emit: (topic: string, payload?: unknown) =>
            call<{ delivered: number }>('bus.emit', { topic, payload }),
          on: <T = unknown>(
            topic: string,
            listener: (payload: T, meta: { sourceMountId?: string }) => void,
          ) =>
            on<{ topic?: string; payload?: T; sourceMountId?: string }>('bus.event', (msg) => {
              if (msg && msg.topic === topic) {
                listener(msg.payload as T, { sourceMountId: msg.sourceMountId });
              }
            }),
        },
        auth: {
          startPkce: (params) =>
            call('auth.startPkce', params as unknown as Record<string, unknown>),
          reopenPkce: (slot) => call('auth.reopenPkce', { slot }),
          cancelPkce: (slot) => call('auth.cancelPkce', { slot }),
          status: (slot) => call<PluginAuthStatus>('auth.status', { slot }),
          signOut: (params) => call<{ signedIn: boolean }>('auth.signOut', params),
          openExternal: (url) => call<{ opened: boolean }>('auth.openExternal', { url }),
        },
        secrets: {
          captureFromEndpoint: (params) =>
            call('secrets.captureFromEndpoint', params as unknown as Record<string, unknown>),
          deleteSlot: (slot) =>
            call<{ deleted: boolean; slot: string }>('secrets.deleteSlot', { slot }),
        },
        net: {
          request: <T = unknown>(params: PluginNetRequestParams) =>
            call<PluginNetResponse<T>>('net.request', params as unknown as Record<string, unknown>),
          uploadPresigned: (params) =>
            call<{ status: number; ok: boolean }>('net.uploadPresigned', params),
        },
        providers: {
          upsertManaged: (params) =>
            call('providers.upsertManaged', params as unknown as Record<string, unknown>),
          removeManaged: (managedKey) =>
            call<{ removed: boolean }>('providers.removeManaged', { managedKey }),
          listManaged: () =>
            call<{ providers: PluginManagedProviderInfo[] }>('providers.listManaged'),
          setDefaultModel: (params) =>
            call('providers.setDefaultModel', params as unknown as Record<string, unknown>),
        },
        conversations: {
          exportTurns: (params) =>
            call('conversations.exportTurns', params as unknown as Record<string, unknown>),
        },
        dispose,
      };

      // Notify host that plugin port listeners are mounted.
      void call('host.ready', { apiVersion: '1.0' }).catch(() => undefined);
      resolve(client);
    };

    win.addEventListener('message', onWindowMessage);
    if (handshakeTimeoutMs > 0) {
      timeoutHandle = setTimeout(() => {
        if (settled) return;
        settled = true;
        cleanupHandshake();
        reject(
          new PluginBridgeRpcError(
            'HANDSHAKE_TIMEOUT',
            `Timed out waiting for nomi:bridge-handshake (${handshakeTimeoutMs}ms)`,
          ),
        );
      }, handshakeTimeoutMs);
    }
  });
}

export interface StudioPluginLifecycleHandlers {
  onInit?: (client: NomiPluginClient) => void | Promise<void>;
  onThemeChange?: (themeVars: Record<string, string>, client: NomiPluginClient) => void;
  onLocaleChange?: (locale: string, client: NomiPluginClient) => void;
  onContextChange?: (context: Record<string, unknown>, client: NomiPluginClient) => void;
  onVisibilityChange?: (visible: boolean, client: NomiPluginClient) => void;
  onDocPatch?: (payload: unknown, client: NomiPluginClient) => void;
}

export async function defineStudioPlugin(
  handlers: StudioPluginLifecycleHandlers = {},
  options: ConnectNomiHostOptions = {},
): Promise<NomiPluginClient> {
  const client = await connectNomiHost(options);
  applyThemeTokensToRoot(client.init.themeVars);
  client.on<Record<string, string>>('theme.changed', (vars) => {
    applyThemeTokensToRoot(vars);
    handlers.onThemeChange?.(vars, client);
  });
  client.on<{ locale?: string }>('locale.changed', (payload) => {
    if (typeof payload?.locale === 'string') {
      handlers.onLocaleChange?.(payload.locale, client);
    }
  });
  client.on<Record<string, unknown>>('context.changed', (ctx) => {
    handlers.onContextChange?.(ctx, client);
  });
  client.on<{ visible?: boolean }>('visibility.changed', (payload) => {
    handlers.onVisibilityChange?.(Boolean(payload?.visible), client);
  });
  client.on('studio.docChanged', (payload) => {
    handlers.onDocPatch?.(payload, client);
  });
  await handlers.onInit?.(client);
  return client;
}

export interface WorkbenchPluginLifecycleHandlers extends StudioPluginLifecycleHandlers {
  onAuthStateChange?: (
    payload: PluginAuthStatus & { slot?: string },
    client: NomiPluginClient,
  ) => void;
}

export async function defineWorkbenchPlugin(
  handlers: WorkbenchPluginLifecycleHandlers = {},
  options: ConnectNomiHostOptions = {},
): Promise<NomiPluginClient> {
  const client = await defineStudioPlugin(handlers, options);
  client.on<PluginAuthStatus & { slot?: string }>('auth.stateChanged', (payload) => {
    handlers.onAuthStateChange?.(payload, client);
  });
  return client;
}
