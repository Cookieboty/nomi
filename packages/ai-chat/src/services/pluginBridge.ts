import { createLogger, t } from '@nomi-ai/ui';

import { confirmDialog, promptDialog } from '../components/ConfirmDialog';

import { api, hasTransport } from './api';
import { getInstalledPlugins } from './plugins';
import { getWorkbenchState, subscribeWorkbench } from './workbench';

const log = createLogger('plugin-bridge');

export const BRIDGE_API_VERSION = '1.0';

export interface PluginChromeState {
  label?: string;
  badge?: number | string | null;
  tone?: 'neutral' | 'accent' | 'warning' | 'danger';
  tooltip?: string;
}

export type LocalBridgeHandler = (
  ctx: {
    pluginId: string;
    mountId: string;
    slot: string;
    slotId: string;
    locale: string;
    context?: Record<string, unknown>;
    requestClose?: () => void;
  },
  params: Record<string, unknown>,
) => Promise<unknown> | unknown;

interface MountRecord {
  viewState: AttachPluginBridgeOptions['viewState'];
  runtimeRevision: string;
  mountId: string;
  nonce: string;
  pluginId: string;
  slot: string;
  slotId: string;
  locale: string;
  context?: Record<string, unknown>;
  port: MessagePort;
  disposed: boolean;
  studioType?: string;
  docId?: string;
  openPromise?: Promise<void>;
  onIntrinsicHeight?: (height: number) => void;
  onRequestClose?: () => void;
}

export interface AttachPluginBridgeOptions {
  viewState: { current: Record<string, unknown> | undefined };
  runtimeRevision: string;
  frame: HTMLIFrameElement;
  pluginId: string;
  slot: string;
  slotId: string;
  locale: string;
  settings?: Record<string, unknown>;
  themeVars?: Record<string, string>;
  context?: Record<string, unknown>;
  onIntrinsicHeight?: (height: number) => void;
  onRequestClose?: () => void;
}

export interface AttachedPluginBridge {
  mountId: string;
  postEvent: (event: string, payload?: unknown) => void;
  updateContext?: (ctx?: Record<string, unknown>) => void;
  dispose: () => void;
}

const mounts = new Map<string, MountRecord>();
const localHandlers = new Map<string, LocalBridgeHandler>();
const dialogRateWindow = new Map<string, number[]>();
const CHROME_STORAGE_KEY = 'nomi:plugin-chrome-state-v1';
const KV_CACHE_MAX_KEYS_PER_PLUGIN = 48;
const KV_CACHE_MAX_VALUE_LEN = 196_608;
const pluginKvHotCache = new Map<string, Map<string, unknown>>();
const chromeStateMap = new Map<string, PluginChromeState>();
const chromeListeners = new Set<() => void>();
let chromeHydrated = false;
let chromeVersion = 0;
const DIALOG_RATE_MAX = 3;
const DIALOG_RATE_WINDOW_MS = 10_000;
let seq = 0;
let workbenchSubscribed = false;

function cloneJsonValue<T>(value: T): T {
  if (value === undefined || value === null || typeof value !== 'object') return value;
  try {
    return typeof structuredClone === 'function'
      ? structuredClone(value)
      : (JSON.parse(JSON.stringify(value)) as T);
  } catch {
    return value;
  }
}

function getHotKvMap(pluginId: string): Map<string, unknown> {
  let m = pluginKvHotCache.get(pluginId);
  if (!m) {
    m = new Map<string, unknown>();
    pluginKvHotCache.set(pluginId, m);
  }
  return m;
}

export function setPluginHotKvCache(pluginId: string, key: string, value: unknown): void {
  const k = key.trim();
  if (!pluginId || !k) return;
  try {
    const raw = JSON.stringify(value);
    if (raw !== undefined && raw.length > KV_CACHE_MAX_VALUE_LEN) return;
  } catch {
    return;
  }
  const m = getHotKvMap(pluginId);
  if (m.has(k)) m.delete(k);
  m.set(k, cloneJsonValue(value));
  while (m.size > KV_CACHE_MAX_KEYS_PER_PLUGIN) {
    const oldest = m.keys().next().value;
    if (oldest === undefined) break;
    m.delete(oldest);
  }
}

export function getPluginHotKvCache(
  pluginId: string,
  key: string,
): { hit: boolean; value: unknown } {
  const m = pluginKvHotCache.get(pluginId);
  const k = key.trim();
  if (!m || !m.has(k)) return { hit: false, value: undefined };
  return { hit: true, value: cloneJsonValue(m.get(k)) };
}

export function deletePluginHotKvCache(pluginId: string, key: string): void {
  const m = pluginKvHotCache.get(pluginId);
  if (!m) return;
  m.delete(key.trim());
  if (m.size === 0) pluginKvHotCache.delete(pluginId);
}

export function buildPluginKvSnapshot(pluginId: string): Record<string, unknown> | undefined {
  const m = pluginKvHotCache.get(pluginId);
  if (!m || m.size === 0) return undefined;
  const out: Record<string, unknown> = {};
  for (const [k, v] of m.entries()) {
    out[k] = cloneJsonValue(v);
  }
  return out;
}

export function clearPluginHotKvCache(pluginId?: string): void {
  if (!pluginId) {
    pluginKvHotCache.clear();
  } else {
    pluginKvHotCache.delete(pluginId);
  }
}

function hydrateChromeStateFromStorage(): void {
  if (chromeHydrated) return;
  chromeHydrated = true;
  if (typeof window === 'undefined') return;
  try {
    const raw = window.localStorage.getItem(CHROME_STORAGE_KEY);
    if (!raw) return;
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== 'object') return;
    for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
      if (!v || typeof v !== 'object') continue;
      const item = v as PluginChromeState;
      chromeStateMap.set(k, {
        ...(typeof item.label === 'string' ? { label: item.label.slice(0, 48) } : {}),
        ...(item.badge === null || typeof item.badge === 'number' || typeof item.badge === 'string'
          ? { badge: item.badge }
          : {}),
        ...(item.tone === 'neutral' ||
        item.tone === 'accent' ||
        item.tone === 'warning' ||
        item.tone === 'danger'
          ? { tone: item.tone }
          : {}),
        ...(typeof item.tooltip === 'string' ? { tooltip: item.tooltip.slice(0, 200) } : {}),
      });
    }
  } catch {
    // Ignore storage read errors.
  }
}

function persistChromeStateToStorage(): void {
  if (typeof window === 'undefined') return;
  try {
    if (chromeStateMap.size === 0) {
      window.localStorage.removeItem(CHROME_STORAGE_KEY);
      return;
    }
    const obj: Record<string, PluginChromeState> = {};
    for (const [k, v] of chromeStateMap.entries()) {
      obj[k] = v;
    }
    window.localStorage.setItem(CHROME_STORAGE_KEY, JSON.stringify(obj));
  } catch {
    // Ignore storage quota errors.
  }
}

function chromeKey(pluginId: string, slotId: string): string {
  return `${pluginId}:${slotId}`;
}

function notifyChromeListeners(): void {
  chromeVersion += 1;
  for (const fn of chromeListeners) fn();
}

export function getPluginChromeStateVersion(): number {
  return chromeVersion;
}

export function getPluginChromeState(
  pluginId: string,
  slotId: string,
): PluginChromeState | undefined {
  hydrateChromeStateFromStorage();
  return chromeStateMap.get(chromeKey(pluginId, slotId));
}

export function setPluginChromeState(
  pluginId: string,
  slotId: string,
  patch: PluginChromeState,
): void {
  hydrateChromeStateFromStorage();
  const key = chromeKey(pluginId, slotId);
  const isReset =
    patch.label === '' && patch.badge === null && (!patch.tooltip || patch.tooltip === '');
  if (isReset) {
    chromeStateMap.delete(key);
    persistChromeStateToStorage();
    notifyChromeListeners();
    return;
  }
  const prev = chromeStateMap.get(key) ?? {};
  const next: PluginChromeState = {
    ...prev,
    ...(patch.label !== undefined ? { label: patch.label.slice(0, 48) } : {}),
    ...(patch.badge !== undefined ? { badge: patch.badge } : {}),
    ...(patch.tone !== undefined ? { tone: patch.tone } : {}),
    ...(patch.tooltip !== undefined ? { tooltip: patch.tooltip.slice(0, 200) } : {}),
  };
  chromeStateMap.set(key, next);
  persistChromeStateToStorage();
  notifyChromeListeners();
}

export function clearPluginChromeState(pluginId?: string): void {
  let changed = false;
  if (!pluginId) {
    chromeHydrated = false;
    clearPluginHotKvCache();
    if (chromeStateMap.size > 0) {
      chromeStateMap.clear();
      changed = true;
    }
  } else {
    clearPluginHotKvCache(pluginId);
    const prefix = `${pluginId}:`;
    for (const key of [...chromeStateMap.keys()]) {
      if (key.startsWith(prefix)) {
        chromeStateMap.delete(key);
        changed = true;
      }
    }
  }
  persistChromeStateToStorage();
  if (changed) notifyChromeListeners();
}

export function subscribePluginChromeState(fn: () => void): () => void {
  chromeListeners.add(fn);
  return () => chromeListeners.delete(fn);
}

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
    '--cd-workspace-bg',
    '--cd-color-bg-subtle',
    '--cd-color-surface',
    '--cd-color-surface-raised',
    '--cd-color-surface-sunken',
    '--cd-color-text',
    '--cd-color-text-muted',
    '--cd-color-text-subtle',
    '--cd-color-text-on-accent',
    '--cd-color-text-on-danger',
    '--cd-color-accent',
    '--cd-color-accent-hover',
    '--cd-color-accent-pressed',
    '--cd-color-accent-2',
    '--cd-color-accent-strong',
    '--cd-color-accent-soft',
    '--cd-color-brand',
    '--cd-color-border',
    '--cd-color-border-subtle',
    '--cd-color-border-strong',
    '--cd-color-border-focus',
    '--cd-color-hover',
    '--cd-color-active',
    '--cd-color-selected-bg',
    '--cd-color-selected-text',
    '--cd-color-btn-secondary-bg',
    '--cd-color-btn-secondary-border',
    '--cd-color-btn-secondary-text',
    '--cd-color-input-bg',
    '--cd-color-disabled-bg',
    '--cd-color-disabled-text',
    '--cd-color-success',
    '--cd-color-success-soft',
    '--cd-color-success-border',
    '--cd-color-warning',
    '--cd-color-warning-soft',
    '--cd-color-warning-border',
    '--cd-color-danger',
    '--cd-color-danger-soft',
    '--cd-color-danger-border',
    '--cd-color-danger-fill',
    '--cd-color-danger-fill-hover',
    '--cd-panel-border',
    '--cd-panel-surface',
    '--cd-panel-surface-raised',
    '--cd-panel-surface-sunken',
    '--cd-modal-bg',
    '--cd-settings-card-bg',
    '--cd-highlight-inset',
    '--cd-focus-ring',
    '--cd-input-ring',
    '--cd-radius-xs',
    '--cd-radius-sm',
    '--cd-radius-md',
    '--cd-radius-lg',
    '--cd-radius-xl',
    '--cd-radius-full',
    '--cd-shadow-sm',
    '--cd-shadow-md',
    '--cd-shadow-lg',
    '--cd-font-sans',
    '--cd-font-mono',
    '--cd-font-size-xs',
    '--cd-font-size-sm',
    '--cd-font-size-md',
    '--cd-font-size-lg',
    '--cd-font-size-xl',
    '--cd-font-size-2xl',
    '--cd-control-h-2xs',
    '--cd-control-h-xs',
    '--cd-control-h-sm',
    '--cd-control-h-ms',
    '--cd-control-h-md',
    '--cd-control-h-lg',
    '--wb-glass-blur',
    '--wb-surface-opacity',
    '--wb-radius-scale',
    '--wb-font-sans',
    '--wb-font-mono',
  ];
  const out: Record<string, string> = {};
  for (const key of keys) {
    const val = cs.getPropertyValue(key).trim();
    if (val) out[key] = val;
  }
  const rawScheme = cs.getPropertyValue('color-scheme').trim().toLowerCase();
  const themeName = (document.documentElement.dataset.theme ?? '').toLowerCase();
  const lightThemes = new Set(['light', 'alabaster', 'cream', 'mist', 'crystal']);
  let resolvedScheme: 'dark' | 'light';
  if (rawScheme === 'light' || (rawScheme.includes('light') && !rawScheme.includes('dark'))) {
    resolvedScheme = 'light';
  } else if (rawScheme === 'dark' || (rawScheme.includes('dark') && !rawScheme.includes('light'))) {
    resolvedScheme = 'dark';
  } else {
    resolvedScheme = lightThemes.has(themeName) ? 'light' : 'dark';
  }
  out['--cd-color-scheme'] = resolvedScheme;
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

function isPluginEnabledNow({ pluginId, runtimeRevision }: MountRecord): boolean {
  const list = getInstalledPlugins();
  // Fail-closed：插件列表未就绪或为空时不允许任何 Bridge 调用
  if (list.length === 0) return false;
  const found = list.find((p) => p.id === pluginId);
  if (!found || !found.enabled || found.error || found.runtimeRevision !== runtimeRevision)
    return false;
  return found.tier === 'safe' || (found.grantedAt ?? 0) > 0;
}

export function hasEffectivePluginPermission(pluginId: string, permission: string): boolean {
  const found = getInstalledPlugins().find((p) => p.id === pluginId);
  if (!found || !found.enabled || found.error) return false;
  if (found.tier !== 'safe' && !(found.grantedAt && found.grantedAt > 0)) return false;
  const declared = found.manifest.permissions ?? [];
  const granted = found.grantedPermissions ?? [];
  return declared.includes(permission) && granted.includes(permission);
}

function resolvePluginDisplayName(pluginId: string, locale: string): string {
  const found = getInstalledPlugins().find((p) => p.id === pluginId);
  if (!found) return pluginId;
  const lang = locale.startsWith('zh') ? 'zh' : 'en';
  return found.manifest.name[lang] || found.manifest.name.en || found.manifest.name.zh || pluginId;
}

function checkDialogRateLimit(pluginId: string): void {
  const now = Date.now();
  const prev = dialogRateWindow.get(pluginId) ?? [];
  const recent = prev.filter((ts) => now - ts < DIALOG_RATE_WINDOW_MS);
  if (recent.length >= DIALOG_RATE_MAX) {
    dialogRateWindow.set(pluginId, recent);
    throw Object.assign(new Error('Dialog rate limit exceeded'), { code: 'RATE_LIMITED' });
  }
  recent.push(now);
  dialogRateWindow.set(pluginId, recent);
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
  if (method === 'host.saveViewState') {
    const serialized = JSON.stringify(params);
    if (serialized.length > 65536 || new TextEncoder().encode(serialized).length > 65536) {
      throw Object.assign(new Error('View state exceeds 64 KiB'), { code: 'BAD_INPUT' });
    }
    rec.viewState.current = JSON.parse(serialized);
    return true;
  }
  if (method === 'ui.getTheme') {
    return collectThemeTokens();
  }
  if (method === 'ui.setChromeState') {
    const targetId = typeof params.id === 'string' ? params.id.trim() : '';
    if (!targetId) {
      throw Object.assign(new Error('slot id is required'), { code: 'BAD_INPUT' });
    }
    const plugin = getInstalledPlugins().find((p) => p.id === rec.pluginId);
    const ownsSlot = Boolean(plugin?.resolvedUISlots?.some((s) => s.id === targetId));
    if (!ownsSlot) {
      throw Object.assign(new Error('target uiSlot not owned by plugin'), { code: 'FORBIDDEN' });
    }
    const rawTone = params.tone;
    const tone =
      rawTone === 'neutral' || rawTone === 'accent' || rawTone === 'warning' || rawTone === 'danger'
        ? rawTone
        : undefined;
    const rawBadge = params.badge;
    const badge =
      rawBadge === null || typeof rawBadge === 'number' || typeof rawBadge === 'string'
        ? rawBadge
        : undefined;
    setPluginChromeState(rec.pluginId, targetId, {
      ...(typeof params.label === 'string' ? { label: params.label } : {}),
      ...(badge !== undefined ? { badge } : {}),
      ...(tone !== undefined ? { tone } : {}),
      ...(typeof params.tooltip === 'string' ? { tooltip: params.tooltip } : {}),
    });
    return { updated: true };
  }
  if (method === 'ui.reportIntrinsicHeight') {
    const raw = typeof params.height === 'number' ? params.height : Number.NaN;
    if (!Number.isFinite(raw)) {
      throw Object.assign(new Error('numeric height is required'), { code: 'BAD_INPUT' });
    }
    const clamped = Math.max(48, Math.min(1200, Math.round(raw)));
    rec.onIntrinsicHeight?.(clamped);
    return { height: clamped };
  }
  if (method === 'bus.emit') {
    const topic = typeof params.topic === 'string' ? params.topic.trim() : '';
    if (!topic) {
      throw Object.assign(new Error('bus topic is required'), { code: 'BAD_INPUT' });
    }
    let delivered = 0;
    for (const [, target] of mounts) {
      if (target.disposed || target.pluginId !== rec.pluginId || target.mountId === rec.mountId) {
        continue;
      }
      try {
        target.port.postMessage({
          jsonrpc: '2.0',
          event: 'bus.event',
          nonce: target.nonce,
          payload: { topic, payload: params.payload, sourceMountId: rec.mountId },
        });
        delivered += 1;
      } catch {
        // Ignore closed port errors.
      }
    }
    return { delivered };
  }
  if (method === 'ui.confirm') {
    if (!hasEffectivePluginPermission(rec.pluginId, 'bridge:ui.dialog')) {
      throw Object.assign(new Error('Missing bridge:ui.dialog permission'), {
        code: 'PERMISSION_DENIED',
      });
    }
    checkDialogRateLimit(rec.pluginId);
    const pluginName = resolvePluginDisplayName(rec.pluginId, rec.locale);
    const prefix = t('ui.chat-settings.plugin-dialog-title-prefix', pluginName);
    const message = typeof params.message === 'string' ? params.message : '';
    const rawTitle = typeof params.title === 'string' ? params.title.trim() : '';
    const title = rawTitle ? `[${pluginName}] ${rawTitle}` : prefix;
    const danger = typeof params.danger === 'boolean' ? params.danger : undefined;
    const confirmed = await confirmDialog({ title, message, danger });
    return { confirmed };
  }
  if (method === 'ui.prompt') {
    if (!hasEffectivePluginPermission(rec.pluginId, 'bridge:ui.dialog')) {
      throw Object.assign(new Error('Missing bridge:ui.dialog permission'), {
        code: 'PERMISSION_DENIED',
      });
    }
    checkDialogRateLimit(rec.pluginId);
    const pluginName = resolvePluginDisplayName(rec.pluginId, rec.locale);
    const prefix = t('ui.chat-settings.plugin-dialog-title-prefix', pluginName);
    const message = typeof params.message === 'string' ? params.message : '';
    const rawTitle = typeof params.title === 'string' ? params.title.trim() : '';
    const title = rawTitle ? `[${pluginName}] ${rawTitle}` : prefix;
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
        locale: rec.locale,
        context: rec.context,
        requestClose: rec.onRequestClose,
      },
      params,
    );
  }

  if (
    method === 'kv.get' &&
    typeof params.key === 'string' &&
    params.key.trim() &&
    hasEffectivePluginPermission(rec.pluginId, 'bridge:kv')
  ) {
    const cached = getPluginHotKvCache(rec.pluginId, params.key);
    if (cached.hit) {
      return { found: true, value: cached.value };
    }
  }

  if (!hasTransport()) {
    throw Object.assign(new Error('Host transport unavailable'), { code: 'UNAVAILABLE' });
  }
  if (rec.openPromise) {
    await rec.openPromise;
  }
  if (rec.disposed) {
    throw Object.assign(new Error('Bridge mount disposed'), { code: 'UNAVAILABLE' });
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
  if (method === 'kv.clear' && hasEffectivePluginPermission(rec.pluginId, 'bridge:kv')) {
    const keepSet = new Set(
      Array.isArray(params.keepKeys)
        ? params.keepKeys.filter((k): k is string => typeof k === 'string' && Boolean(k.trim()))
        : [],
    );
    const m = pluginKvHotCache.get(rec.pluginId);
    if (m) {
      if (keepSet.size === 0) {
        clearPluginHotKvCache(rec.pluginId);
      } else {
        for (const k of [...m.keys()]) {
          if (!keepSet.has(k)) m.delete(k);
        }
        if (m.size === 0) pluginKvHotCache.delete(rec.pluginId);
      }
    }
  } else if (
    typeof params.key === 'string' &&
    params.key.trim() &&
    hasEffectivePluginPermission(rec.pluginId, 'bridge:kv')
  ) {
    if (
      method === 'kv.get' &&
      res.result &&
      typeof res.result === 'object' &&
      (res.result as { found?: boolean }).found === true
    ) {
      setPluginHotKvCache(rec.pluginId, params.key, (res.result as { value?: unknown }).value);
    } else if (method === 'kv.set') {
      setPluginHotKvCache(rec.pluginId, params.key, params.value);
    } else if (method === 'kv.delete') {
      deletePluginHotKvCache(rec.pluginId, params.key);
    }
  }
  if (method === 'artifacts.deleteDoc' || method === 'artifacts.deleteImage') {
    if (
      res.result &&
      typeof res.result === 'object' &&
      (res.result as { needsConfirmation?: boolean }).needsConfirmation === true
    ) {
      const info = res.result as {
        confirmToken: string;
        targetKind?: string;
        targetId?: string;
        targetTitle?: string;
      };
      const pluginName = resolvePluginDisplayName(rec.pluginId, rec.locale);
      const kindLabel =
        info.targetKind === 'image' || method === 'artifacts.deleteImage'
          ? t('ui.providers-schedule.image')
          : t('ui.knowledge-local.documents');
      const targetLabel = info.targetTitle || info.targetId || '';
      const confirmed = await confirmDialog({
        danger: true,
        title: t('ui.workbench.plugin-artifact-delete-title'),
        message: t('ui.workbench.plugin-artifact-delete-body', pluginName, kindLabel, targetLabel),
      });
      if (!confirmed) {
        return { deleted: false, cancelled: true };
      }
      const second = await api.plugins.bridgeCall({
        pluginId: rec.pluginId,
        mountId: rec.mountId,
        method,
        params: {
          ...params,
          confirmToken: info.confirmToken,
        },
      });
      if (!second.ok) {
        throw Object.assign(new Error(second.errorMessage || 'Bridge call failed'), {
          code: second.errorCode || 'INTERNAL_ERROR',
        });
      }
      return second.result;
    }
  }
  if (
    method === 'auth.openExternal' &&
    res.result &&
    typeof res.result === 'object' &&
    (res.result as { needsConfirmation?: boolean }).needsConfirmation === true
  ) {
    const info = res.result as {
      confirmToken: string;
      host?: string;
      displayUrl?: string;
    };
    const pluginName = resolvePluginDisplayName(rec.pluginId, rec.locale);
    const confirmed = await confirmDialog({
      title: t('ui.workbench.plugin-open-external-title'),
      message: t(
        'ui.workbench.plugin-open-external-body',
        pluginName,
        info.host || '',
        info.displayUrl || String(params.url ?? ''),
      ),
    });
    if (!confirmed) {
      return { opened: false, cancelled: true };
    }
    const second = await api.plugins.bridgeCall({
      pluginId: rec.pluginId,
      mountId: rec.mountId,
      method,
      params: {
        ...params,
        confirmToken: info.confirmToken,
      },
    });
    if (!second.ok) {
      throw Object.assign(new Error(second.errorMessage || 'Bridge call failed'), {
        code: second.errorCode || 'INTERNAL_ERROR',
      });
    }
    return second.result;
  }
  if (
    method === 'providers.upsertManaged' &&
    res.result &&
    typeof res.result === 'object' &&
    (res.result as { needsConfirmation?: boolean }).needsConfirmation === true
  ) {
    const info = res.result as {
      confirmToken: string;
      providerName?: string;
      hosts?: string[];
      keyMask?: string;
      modelCount?: number;
    };
    const pluginName = resolvePluginDisplayName(rec.pluginId, rec.locale);
    const hostsText = (info.hosts ?? []).join(', ');
    const confirmed = await confirmDialog({
      title: t('ui.workbench.plugin-provider-connect-title'),
      message: t(
        'ui.workbench.plugin-provider-connect-body',
        pluginName,
        info.providerName || rec.pluginId,
        hostsText,
        info.keyMask || '••••••',
        String(info.modelCount ?? 0),
      ),
    });
    if (!confirmed) {
      return { saved: false, cancelled: true };
    }
    const second = await api.plugins.bridgeCall({
      pluginId: rec.pluginId,
      mountId: rec.mountId,
      method,
      params: {
        ...params,
        confirmToken: info.confirmToken,
      },
    });
    if (!second.ok) {
      throw Object.assign(new Error(second.errorMessage || 'Bridge call failed'), {
        code: second.errorCode || 'INTERNAL_ERROR',
      });
    }
    return second.result;
  }
  if (
    method === 'providers.setDefaultModel' &&
    res.result &&
    typeof res.result === 'object' &&
    (res.result as { needsConfirmation?: boolean }).needsConfirmation === true
  ) {
    const info = res.result as {
      confirmToken: string;
      targetModel?: string;
      currentDefaultModel?: string;
    };
    const pluginName = resolvePluginDisplayName(rec.pluginId, rec.locale);
    const currentLabel = info.currentDefaultModel || t('ui.cli-monitor.not-set');
    const confirmed = await confirmDialog({
      title: t('ui.workbench.plugin-provider-default-switch'),
      message: t(
        'ui.workbench.plugin-provider-default-body',
        pluginName,
        currentLabel,
        info.targetModel || '',
      ),
    });
    if (!confirmed) {
      return { assigned: false, cancelled: true };
    }
    const second = await api.plugins.bridgeCall({
      pluginId: rec.pluginId,
      mountId: rec.mountId,
      method,
      params: {
        ...params,
        confirmToken: info.confirmToken,
      },
    });
    if (!second.ok) {
      throw Object.assign(new Error(second.errorMessage || 'Bridge call failed'), {
        code: second.errorCode || 'INTERNAL_ERROR',
      });
    }
    return second.result;
  }
  return res.result;
}

function extractMountBinding(ctx?: Record<string, unknown>): {
  docId?: string;
  projectId?: string;
  sessionId?: string;
  studioType?: string;
} {
  if (!ctx || typeof ctx !== 'object') return {};
  const str = (key: string): string | undefined =>
    typeof ctx[key] === 'string' && ctx[key].trim() ? ctx[key].trim() : undefined;
  return {
    docId: str('docId'),
    projectId: str('projectId'),
    sessionId: str('sessionId'),
    studioType: str('studioType'),
  };
}

function registerHostMount(rec: MountRecord, ctx?: Record<string, unknown>): void {
  const binding = extractMountBinding(ctx);
  rec.docId = binding.docId;
  rec.studioType = binding.studioType;
  if (!hasTransport() || rec.disposed) {
    rec.openPromise = undefined;
    return;
  }
  const promise = api.plugins
    .mountOpen({
      pluginId: rec.pluginId,
      runtimeRevision: rec.runtimeRevision,
      mountId: rec.mountId,
      slot: rec.slot,
      slotId: rec.slotId,
      ...(binding.docId ? { docId: binding.docId } : {}),
      ...(binding.projectId ? { projectId: binding.projectId } : {}),
      ...(binding.sessionId ? { sessionId: binding.sessionId } : {}),
      ...(binding.studioType ? { studioType: binding.studioType } : {}),
    })
    .then(
      () => undefined,
      (err) => {
        log.debug('plugins.mountOpen failed', { mountId: rec.mountId, err: String(err) });
      },
    );
  rec.openPromise = promise;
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
      updateContext: () => undefined,
      dispose: () => undefined,
    };
  }

  const channel = new MessageChannel();
  const rec: MountRecord = {
    viewState: opts.viewState,
    runtimeRevision: opts.runtimeRevision,
    mountId,
    nonce,
    pluginId: opts.pluginId,
    slot: opts.slot,
    slotId: opts.slotId,
    locale: opts.locale,
    context: opts.context,
    port: channel.port1,
    disposed: false,
    onIntrinsicHeight: opts.onIntrinsicHeight,
    onRequestClose: opts.onRequestClose,
  };
  mounts.set(mountId, rec);
  registerHostMount(rec, opts.context);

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
    if (!isPluginEnabledNow(rec)) {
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
          viewState: opts.viewState.current,
          ...(hasEffectivePluginPermission(opts.pluginId, 'bridge:kv')
            ? { kvSnapshot: buildPluginKvSnapshot(opts.pluginId) }
            : {}),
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
    updateContext: (ctx?: Record<string, unknown>) => {
      if (rec.disposed) return;
      registerHostMount(rec, ctx);
    },
    dispose: () => disposeMount(mountId),
  };
}

function disposeMount(mountId: string): void {
  const rec = mounts.get(mountId);
  if (!rec) return;
  mounts.delete(mountId);
  rec.disposed = true;
  rec.openPromise = undefined;
  if (hasTransport()) {
    void api.plugins.mountClose({ mountId }).catch(() => undefined);
  }
  rec.port.onmessage = null;
  try {
    rec.port.close();
  } catch {
    // Ignore close errors.
  }
}

export interface BridgeMountFilterTarget {
  pluginId: string;
  slot: string;
  slotId: string;
  studioType?: string;
  docId?: string;
}

export function broadcastBridgeEvent(
  event: string,
  payload?: unknown,
  filter?: string | ((target: BridgeMountFilterTarget) => boolean),
): void {
  if (getWorkbenchState().safeMode) return;
  for (const [, rec] of mounts) {
    if (rec.disposed) continue;
    if (typeof filter === 'string') {
      if (filter && rec.pluginId !== filter) continue;
    } else if (typeof filter === 'function') {
      if (
        !filter({
          pluginId: rec.pluginId,
          slot: rec.slot,
          slotId: rec.slotId,
          studioType: rec.studioType,
          docId: rec.docId,
        })
      ) {
        continue;
      }
    }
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
  if (pluginId) {
    dialogRateWindow.delete(pluginId);
    clearPluginChromeState(pluginId);
    clearPluginHotKvCache(pluginId);
  } else {
    dialogRateWindow.clear();
    clearPluginChromeState();
    clearPluginHotKvCache();
  }
  for (const [id, rec] of [...mounts.entries()]) {
    if (!pluginId || rec.pluginId === pluginId) {
      disposeMount(id);
    }
  }
}
