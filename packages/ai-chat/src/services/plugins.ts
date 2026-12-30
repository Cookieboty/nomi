import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport, type AppClient } from './api';
import { onHostTransportReconnect } from './hostReconnect';
import { teardownPluginBridges } from './pluginBridge';

const log = createLogger('plugins');

export type InstalledPlugin = Awaited<ReturnType<AppClient['plugins']['list']>>[number];
export type PluginManifest = InstalledPlugin['manifest'];
export type PluginTrustTier = InstalledPlugin['tier'];
export type PluginStudioContrib = NonNullable<
  NonNullable<PluginManifest['contributes']>['studios']
>[number];
export type PluginCommandContrib = NonNullable<
  NonNullable<PluginManifest['contributes']>['commands']
>[number];
export type PluginStyleAsset = NonNullable<InstalledPlugin['resolvedStyles']>[number];
export type PluginResolvedUISlot = NonNullable<InstalledPlugin['resolvedUISlots']>[number];
export type PluginResolvedStudio = NonNullable<InstalledPlugin['resolvedStudios']>[number];

export interface ActivePluginUISlot extends PluginResolvedUISlot {
  pluginId: string;
  runtimeRevision: string;
  settings?: Record<string, unknown>;
}

export interface ActivePluginStudio extends PluginResolvedStudio {
  pluginId: string;
  runtimeRevision: string;
  settings?: Record<string, unknown>;
}

export type PluginExportBundleInput = Parameters<AppClient['plugins']['exportBundle']>[0];
export type PluginMarketplaceSource = Awaited<
  ReturnType<AppClient['plugins']['marketplaceSources']>
>[number];
export type PluginMarketplaceCatalogResult = Awaited<
  ReturnType<AppClient['plugins']['marketplaceCatalog']>
>;
export type PluginMarketplaceCatalogEntry = PluginMarketplaceCatalogResult['entries'][number];
export type PluginMarketplaceSourceStatus = PluginMarketplaceCatalogResult['sources'][number];

let plugins: InstalledPlugin[] = [];
let loadSeq = 0;
const listeners = new Set<() => void>();

let marketCatalog: PluginMarketplaceCatalogResult = { entries: [], sources: [] };
let marketCatalogLoaded = false;
let marketCatalogLoading = false;
let marketCatalogPromise: Promise<PluginMarketplaceCatalogResult> | null = null;
const marketCatalogListeners = new Set<() => void>();

function normalizeCatalog(res: unknown): PluginMarketplaceCatalogResult {
  const obj =
    res && typeof res === 'object' ? (res as Partial<PluginMarketplaceCatalogResult>) : {};
  return {
    entries: Array.isArray(obj.entries) ? obj.entries : [],
    sources: Array.isArray(obj.sources) ? obj.sources : [],
  };
}

function emitMarketCatalog(): void {
  for (const fn of marketCatalogListeners) fn();
}

export function getMarketplaceCatalog(): PluginMarketplaceCatalogResult {
  return marketCatalog;
}

export function isMarketplaceCatalogLoaded(): boolean {
  return marketCatalogLoaded;
}

export function isMarketplaceCatalogLoading(): boolean {
  return marketCatalogLoading;
}

export function subscribeMarketplaceCatalog(fn: () => void): () => void {
  marketCatalogListeners.add(fn);
  return () => marketCatalogListeners.delete(fn);
}

export function resetMarketplaceCatalogForTests(): void {
  marketCatalog = { entries: [], sources: [] };
  marketCatalogLoaded = false;
  marketCatalogLoading = false;
  marketCatalogPromise = null;
}

export function ensureMarketplaceCatalog(
  forceRefresh = false,
): Promise<PluginMarketplaceCatalogResult> {
  if (!hasTransport()) return Promise.resolve(marketCatalog);
  if (!forceRefresh && marketCatalogLoaded && marketCatalog.entries.length > 0) {
    return Promise.resolve(marketCatalog);
  }
  if (!forceRefresh && marketCatalogPromise) return marketCatalogPromise;
  marketCatalogLoading = true;
  emitMarketCatalog();
  const req = (
    forceRefresh
      ? api.plugins.refreshMarketplaceCatalog().catch(() => api.plugins.marketplaceCatalog())
      : api.plugins.marketplaceCatalog()
  )
    .then((res) => {
      marketCatalog = normalizeCatalog(res);
      marketCatalogLoaded = true;
      return marketCatalog;
    })
    .catch((err) => {
      log.debug('marketplace catalog fetch unavailable', err);
      marketCatalogLoaded = true;
      return marketCatalog;
    })
    .finally(() => {
      marketCatalogLoading = false;
      marketCatalogPromise = null;
      emitMarketCatalog();
    });
  marketCatalogPromise = req;
  return req;
}

function emit(next: InstalledPlugin[]): void {
  const prev = plugins;
  plugins = next;
  const active = new Map(next.filter((p) => p.enabled && !p.error).map((p) => [p.id, p]));
  for (const old of prev) {
    const current = active.get(old.id);
    if (!current || current.runtimeRevision !== old.runtimeRevision) {
      teardownPluginBridges(old.id);
    }
  }
  for (const fn of listeners) fn();
}

export function getInstalledPlugins(): InstalledPlugin[] {
  return plugins;
}

export function withPluginRevision(url: string, runtimeRevision?: string): string {
  const rev = runtimeRevision?.trim();
  const trimmed = url.trim();
  if (!rev || !/^plugin:\/\//i.test(trimmed)) {
    return url;
  }
  const hashIdx = trimmed.indexOf('#');
  const base = hashIdx >= 0 ? trimmed.slice(0, hashIdx) : trimmed;
  const hash = hashIdx >= 0 ? trimmed.slice(hashIdx) : '';
  const sep = base.includes('?') ? '&' : '?';
  return `${base}${sep}rev=${encodeURIComponent(rev)}${hash}`;
}

export function resolvePluginSlotTitle(
  slot: Pick<PluginResolvedUISlot, 'id' | 'title' | 'titles'>,
  locale: string,
): string {
  const lang = locale.toLowerCase().startsWith('zh') ? 'zh' : 'en';
  const map = slot.titles;
  if (map) {
    const exact = map[lang]?.trim();
    if (exact) return exact;
    const alt = map[lang === 'zh' ? 'en' : 'zh']?.trim();
    if (alt) return alt;
    const first = Object.values(map).find((v) => v?.trim());
    if (first?.trim()) return first.trim();
  }
  return slot.title?.trim() || slot.id;
}

export function getPluginSlots(slotName: string): ActivePluginUISlot[] {
  const out: ActivePluginUISlot[] = [];
  for (const p of plugins) {
    if (!p.enabled || p.error || !p.resolvedUISlots?.length) continue;
    for (const s of p.resolvedUISlots) {
      if (s.slot === slotName) {
        out.push({
          ...s,
          pluginId: p.id,
          runtimeRevision: p.runtimeRevision,
          settings: p.settings,
        });
      }
    }
  }
  out.sort((a, b) => {
    const pa = a.pinned ? 0 : 1;
    const pb = b.pinned ? 0 : 1;
    if (pa !== pb) return pa - pb;
    const oa = a.order ?? 100;
    const ob = b.order ?? 100;
    if (oa !== ob) return oa - ob;
    return `${a.pluginId}:${a.id}`.localeCompare(`${b.pluginId}:${b.id}`);
  });
  return out;
}

export function getPluginStudios(studioType?: string): ActivePluginStudio[] {
  const out: ActivePluginStudio[] = [];
  for (const p of plugins) {
    if (!p.enabled || p.error || !p.resolvedStudios?.length) continue;
    for (const s of p.resolvedStudios) {
      if (!studioType || s.studioType === studioType) {
        out.push({
          ...s,
          pluginId: p.id,
          runtimeRevision: p.runtimeRevision,
          settings: p.settings,
        });
      }
    }
  }
  return out;
}

export async function bridgeCallPlugin(
  pluginId: string,
  mountId: string,
  method: string,
  params?: Record<string, unknown>,
) {
  if (!hasTransport()) {
    return { ok: false, errorCode: 'UNAVAILABLE', errorMessage: 'Host transport unavailable' };
  }
  return await api.plugins.bridgeCall({ pluginId, mountId, method, params });
}

export function subscribePlugins(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export async function refreshPlugins(): Promise<InstalledPlugin[]> {
  if (!hasTransport()) return plugins;
  const seq = ++loadSeq;
  const list = await api.plugins.list();
  if (seq === loadSeq) {
    emit(Array.isArray(list) ? list : []);
  }
  return plugins;
}

export function initPlugins(): () => void {
  if (!hasTransport()) return () => undefined;
  void refreshPlugins().catch((err) => log.debug('plugins.list unavailable', err));
  void ensureMarketplaceCatalog(false);
  const offChanged = api.on('plugins.changed', (list) => {
    loadSeq += 1;
    emit(list);
  });
  const offCatalog = api.on('plugins.marketplaceCatalogChanged', (cat) => {
    marketCatalog = normalizeCatalog(cat);
    marketCatalogLoaded = true;
    emitMarketCatalog();
  });
  const offReconnect = onHostTransportReconnect(() => {
    void refreshPlugins().catch((err) => log.debug('plugins.list reconnect refresh failed', err));
    void ensureMarketplaceCatalog(false);
  });
  return () => {
    offChanged();
    offCatalog();
    offReconnect();
  };
}

export async function grantPlugin(
  id: string,
  permissions: string[],
): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.grant({ id, permissions });
  await refreshPlugins();
  return p;
}

export async function reloadPlugin(id: string): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.reload({ id });
  await refreshPlugins();
  return p;
}

export const OPTIONAL_WRITE_PERMISSIONS = new Set([
  'bridge:artifacts.write',
  'bridge:studio.write',
]);

export const CREDENTIAL_OR_DATA_PERMISSIONS = new Set([
  'bridge:auth.oauth',
  'bridge:providers.connect',
  'bridge:net.fetch',
  'bridge:kv',
]);

export function hasOptionalWritePermissions(p: InstalledPlugin): boolean {
  return (p.manifest.permissions ?? []).some((perm) => OPTIONAL_WRITE_PERMISSIONS.has(perm));
}

export function isPluginReadOnlyGrant(p: InstalledPlugin): boolean {
  if (!p.grantedAt || p.grantedAt <= 0) return false;
  const declaredWrite = (p.manifest.permissions ?? []).filter((perm) =>
    OPTIONAL_WRITE_PERMISSIONS.has(perm),
  );
  if (declaredWrite.length === 0) return false;
  const granted = new Set(p.grantedPermissions ?? []);
  return declaredWrite.every((perm) => !granted.has(perm));
}

export function needsPluginPermissionGrant(p: InstalledPlugin): boolean {
  if (p.tier === 'safe') return false;
  if (!p.grantedAt || p.grantedAt <= 0) return true;
  const granted = new Set(p.grantedPermissions ?? []);
  return (p.manifest.permissions ?? []).some(
    (perm) => !granted.has(perm) && !OPTIONAL_WRITE_PERMISSIONS.has(perm),
  );
}

export function pluginHasCredentialOrData(p: InstalledPlugin): boolean {
  return (p.manifest.permissions ?? []).some((perm) => CREDENTIAL_OR_DATA_PERMISSIONS.has(perm));
}

export async function clearPluginData(id: string): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const res = await api.plugins.setEnabled({ id, enabled: false, clearData: true });
  teardownPluginBridges(id);
  await refreshPlugins();
  return res;
}

export async function setPluginEnabled(id: string, enabled: boolean): Promise<void> {
  if (!hasTransport()) return;
  await api.plugins.setEnabled({ id, enabled });
  await refreshPlugins();
}

export async function setPluginSettings(
  id: string,
  settings: Record<string, unknown>,
): Promise<void> {
  if (!hasTransport()) return;
  await api.plugins.setSettings({ id, settings });
  await refreshPlugins();
}

export async function uninstallPlugin(id: string): Promise<void> {
  if (!hasTransport()) return;
  await api.plugins.uninstall({ id });
  await refreshPlugins();
}

export async function exportPluginBundle(input: PluginExportBundleInput): Promise<string | null> {
  if (!hasTransport()) return null;
  return await api.plugins.exportBundle(input);
}

export async function listMarketplaceSources(): Promise<PluginMarketplaceSource[]> {
  if (!hasTransport()) return [];
  const res = await api.plugins.marketplaceSources();
  return Array.isArray(res) ? res : [];
}

export async function saveMarketplaceSource(
  source: PluginMarketplaceSource,
): Promise<PluginMarketplaceSource | null> {
  if (!hasTransport()) return null;
  return await api.plugins.saveMarketplaceSource(source);
}

export async function deleteMarketplaceSource(id: string): Promise<void> {
  if (!hasTransport()) return;
  await api.plugins.deleteMarketplaceSource({ id });
}

export async function fetchMarketplaceCatalog(): Promise<PluginMarketplaceCatalogResult> {
  if (!hasTransport()) return { entries: [], sources: [] };
  return await ensureMarketplaceCatalog(false);
}

export async function refreshMarketplaceCatalog(): Promise<PluginMarketplaceCatalogResult> {
  if (!hasTransport()) return { entries: [], sources: [] };
  return await ensureMarketplaceCatalog(true);
}

export async function installFromMarketplace(
  sourceId: string,
  pluginId: string,
  version?: string,
): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.installFromMarketplace({
    sourceId,
    pluginId,
    ...(version ? { version } : {}),
  });
  await refreshPlugins();
  return p;
}

export async function importLocalPlugin(): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.importLocal();
  if (p) await refreshPlugins();
  return p;
}

export async function installPluginFromUrl(
  url: string,
  sha256?: string,
): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.installFromUrl({
    url,
    ...(sha256 ? { sha256 } : {}),
  });
  await refreshPlugins();
  return p;
}

export function subscribePluginInstallOffer(
  fn: (offer: { url: string; host: string; sha256?: string }) => void,
): () => void {
  if (!hasTransport()) return () => undefined;
  return api.on('plugins.installOffer', fn);
}

export interface PluginCliSharingConfig {
  globalEnabled: boolean;
  disabledByPlugin: Record<string, string[]>;
}

const sharingListeners = new Set<() => void>();
let sharingCache: PluginCliSharingConfig = { globalEnabled: true, disabledByPlugin: {} };
let sharingLoaded = false;

export function getCachedPluginCliSharing(): PluginCliSharingConfig {
  return sharingCache;
}

export function subscribePluginCliSharing(fn: () => void): () => void {
  sharingListeners.add(fn);
  return () => {
    sharingListeners.delete(fn);
  };
}

function setSharingCache(next: PluginCliSharingConfig): void {
  sharingCache = {
    globalEnabled: next.globalEnabled,
    disabledByPlugin: next.disabledByPlugin ?? {},
  };
  sharingLoaded = true;
  for (const fn of sharingListeners) fn();
}

export async function ensurePluginCliSharing(): Promise<PluginCliSharingConfig> {
  if (!hasTransport() || sharingLoaded) return sharingCache;
  try {
    const res = await api.plugins.getCliSharing();
    setSharingCache(res);
  } catch {
    sharingLoaded = true;
  }
  return sharingCache;
}

export async function setPluginCliSharing(input: {
  pluginId?: string;
  cliId?: string;
  enabled: boolean;
}): Promise<PluginCliSharingConfig> {
  if (!hasTransport()) return sharingCache;
  const res = await api.plugins.setCliSharing(input);
  setSharingCache(res);
  return sharingCache;
}
