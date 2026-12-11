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
  settings?: Record<string, unknown>;
}

export interface ActivePluginStudio extends PluginResolvedStudio {
  pluginId: string;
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

function emit(next: InstalledPlugin[]): void {
  const prev = plugins;
  plugins = next;
  const activeIds = new Set(next.filter((p) => p.enabled && !p.error).map((p) => p.id));
  for (const old of prev) {
    if (!activeIds.has(old.id)) {
      teardownPluginBridges(old.id);
    }
  }
  for (const fn of listeners) fn();
}

export function getInstalledPlugins(): InstalledPlugin[] {
  return plugins;
}

export function getPluginSlots(slotName: string): ActivePluginUISlot[] {
  const out: ActivePluginUISlot[] = [];
  for (const p of plugins) {
    if (!p.enabled || p.error || !p.resolvedUISlots?.length) continue;
    for (const s of p.resolvedUISlots) {
      if (s.slot === slotName) {
        out.push({ ...s, pluginId: p.id, settings: p.settings });
      }
    }
  }
  return out;
}

export function getPluginStudios(studioType?: string): ActivePluginStudio[] {
  const out: ActivePluginStudio[] = [];
  for (const p of plugins) {
    if (!p.enabled || p.error || !p.resolvedStudios?.length) continue;
    for (const s of p.resolvedStudios) {
      if (!studioType || s.studioType === studioType) {
        out.push({ ...s, pluginId: p.id, settings: p.settings });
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
    emit(list);
  }
  return plugins;
}

export function initPlugins(): () => void {
  if (!hasTransport()) return () => undefined;
  void refreshPlugins().catch((err) => log.debug('plugins.list unavailable', err));
  const offChanged = api.on('plugins.changed', (list) => {
    loadSeq += 1;
    emit(list);
  });
  const offReconnect = onHostTransportReconnect(() => {
    void refreshPlugins().catch((err) => log.debug('plugins.list reconnect refresh failed', err));
  });
  return () => {
    offChanged();
    offReconnect();
  };
}

export async function installPluginFile(): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.installFile();
  await refreshPlugins();
  return p;
}

export async function installPluginData(data: Uint8Array): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.installData({ data });
  await refreshPlugins();
  return p;
}

export async function mountDevPlugin(): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = await api.plugins.mountDev({});
  await refreshPlugins();
  return p;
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
  return await api.plugins.marketplaceSources();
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
  return await api.plugins.marketplaceCatalog();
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
