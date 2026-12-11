import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport } from './api';
import { teardownPluginBridges } from './pluginBridge';

const log = createLogger('plugins');

export type PluginTrustTier = 'safe' | 'sandboxed' | 'native';

export interface PluginStudioContrib {
  studioType: string;
  id: string;
  title: Record<string, string>;
  icon?: string;
  entry: string;
  fileExtensions?: string[];
  capabilities?: string[];
}

export interface PluginCommandContrib {
  id: string;
  title: Record<string, string>;
  category?: string;
}

export interface PluginManifest {
  schemaVersion: number;
  id: string;
  version: string;
  bridgeApiVersion?: string;
  name: Record<string, string>;
  description?: Record<string, string>;
  author?: string;
  minNomiVersion?: string;
  permissions?: string[];
  settingsSchema?: Record<string, unknown>;
  contributes?: {
    themes?: string[];
    styles?: string[];
    backgrounds?: string[];
    layouts?: string[];
    characters?: string[];
    agents?: Array<{ type: 'custom' | 'acp' | 'http'; entry: string }>;
    skills?: string[];
    mcpServers?: string[];
    hooks?: Array<{
      event: string;
      runtime: 'declarative' | 'wasm' | 'process' | 'http';
      entry: string;
    }>;
    uiSlots?: Array<{ slot: string; id: string; title: string; entry: string }>;
    bots?: string[];
    connectors?: string[];
    studios?: PluginStudioContrib[];
    commands?: PluginCommandContrib[];
  };
}

export interface PluginStyleAsset {
  path: string;
  code: string;
}

export interface PluginResolvedUISlot {
  slot: string;
  id: string;
  title: string;
  entry: string;
  url: string;
}

export interface PluginResolvedStudio {
  pluginId?: string;
  studioType: string;
  id: string;
  title: Record<string, string>;
  iconUrl?: string;
  entry: string;
  url: string;
  fileExtensions?: string[];
  capabilities?: string[];
}

export interface InstalledPlugin {
  id: string;
  manifest: PluginManifest;
  enabled: boolean;
  tier: PluginTrustTier;
  settings?: Record<string, unknown>;
  devPath?: string;
  installedAt: number;
  grantedPermissions?: string[];
  grantedAt?: number;
  error?: string;
  resolvedStyles?: PluginStyleAsset[];
  resolvedUISlots?: PluginResolvedUISlot[];
  resolvedStudios?: PluginResolvedStudio[];
}

export interface ActivePluginUISlot extends PluginResolvedUISlot {
  pluginId: string;
  settings?: Record<string, unknown>;
}

export interface ActivePluginStudio extends PluginResolvedStudio {
  pluginId: string;
  settings?: Record<string, unknown>;
}

export interface PluginExportBundleInput {
  id: string;
  version: string;
  name: Record<string, string>;
  description?: Record<string, string>;
  author?: string;
  includeCssSnippetIds?: string[];
  includeBackground?: boolean;
  includeLayoutPresetIds?: string[];
  includeCustomThemeIds?: string[];
}

export interface PluginMarketplaceSource {
  id: string;
  name: string;
  url: string;
  enabled: boolean;
  allowLoopback: boolean;
  updatedAt: number;
}

export interface PluginMarketplaceSourceStatus {
  id: string;
  ok: boolean;
  error?: string;
}

export interface PluginMarketplaceCatalogResult {
  entries: PluginMarketplaceCatalogEntry[];
  sources: PluginMarketplaceSourceStatus[];
}

export interface PluginMarketplaceCatalogEntry {
  id: string;
  version: string;
  name: Record<string, string>;
  description?: Record<string, string>;
  author?: string;
  downloadUrl: string;
  sha256: string;
  tags?: string[];
  tier?: string;
  sourceId: string;
}

let plugins: InstalledPlugin[] = [];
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

export function initPlugins(): () => void {
  if (!hasTransport()) return () => undefined;
  void api.plugins
    .list()
    .then((list) => emit(list as InstalledPlugin[]))
    .catch((err) => log.debug('plugins.list unavailable', err));
  return api.on('plugins.changed', (list) => {
    emit(list as InstalledPlugin[]);
  });
}

export async function refreshPlugins(): Promise<InstalledPlugin[]> {
  if (!hasTransport()) return plugins;
  const list = (await api.plugins.list()) as InstalledPlugin[];
  emit(list);
  return list;
}

export async function installPluginFile(): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.installFile()) as InstalledPlugin | null;
  await refreshPlugins();
  return p;
}

export async function installPluginData(data: Uint8Array): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.installData({ data })) as InstalledPlugin;
  await refreshPlugins();
  return p;
}

export async function mountDevPlugin(): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.mountDev({})) as InstalledPlugin | null;
  await refreshPlugins();
  return p;
}

export async function grantPlugin(
  id: string,
  permissions: string[],
): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.grant({ id, permissions })) as InstalledPlugin;
  await refreshPlugins();
  return p;
}

export async function reloadPlugin(id: string): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.reload({ id })) as InstalledPlugin;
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
  return (await api.plugins.exportBundle(input)) as string | null;
}

export async function listMarketplaceSources(): Promise<PluginMarketplaceSource[]> {
  if (!hasTransport()) return [];
  return (await api.plugins.marketplaceSources()) as PluginMarketplaceSource[];
}

export async function saveMarketplaceSource(
  source: PluginMarketplaceSource,
): Promise<PluginMarketplaceSource | null> {
  if (!hasTransport()) return null;
  return (await api.plugins.saveMarketplaceSource(source)) as PluginMarketplaceSource;
}

export async function deleteMarketplaceSource(id: string): Promise<void> {
  if (!hasTransport()) return;
  await api.plugins.deleteMarketplaceSource({ id });
}

export async function fetchMarketplaceCatalog(): Promise<PluginMarketplaceCatalogResult> {
  if (!hasTransport()) return { entries: [], sources: [] };
  const raw = await api.plugins.marketplaceCatalog();
  if (Array.isArray(raw)) {
    return { entries: raw as PluginMarketplaceCatalogEntry[], sources: [] };
  }
  return raw as PluginMarketplaceCatalogResult;
}

export async function installFromMarketplace(
  sourceId: string,
  pluginId: string,
  version?: string,
): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.installFromMarketplace({
    sourceId,
    pluginId,
    ...(version ? { version } : {}),
  })) as InstalledPlugin;
  await refreshPlugins();
  return p;
}
