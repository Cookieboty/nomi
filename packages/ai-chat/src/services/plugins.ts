import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport } from './api';

const log = createLogger('plugins');

export type PluginTrustTier = 'safe' | 'sandboxed' | 'native';

export interface PluginManifest {
  schemaVersion: number;
  id: string;
  version: string;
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

export interface InstalledPlugin {
  id: string;
  manifest: PluginManifest;
  enabled: boolean;
  tier: PluginTrustTier;
  settings?: Record<string, unknown>;
  devPath?: string;
  installedAt: number;
  error?: string;
  resolvedStyles?: PluginStyleAsset[];
  resolvedUISlots?: PluginResolvedUISlot[];
}

export interface ActivePluginUISlot extends PluginResolvedUISlot {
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
  plugins = next;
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

export async function mountDevPlugin(dir?: string): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.mountDev(dir ? { dir } : {})) as InstalledPlugin | null;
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

export async function fetchMarketplaceCatalog(): Promise<PluginMarketplaceCatalogEntry[]> {
  if (!hasTransport()) return [];
  return (await api.plugins.marketplaceCatalog()) as PluginMarketplaceCatalogEntry[];
}

export async function installFromMarketplace(
  sourceId: string,
  downloadUrl: string,
  sha256: string,
): Promise<InstalledPlugin | null> {
  if (!hasTransport()) return null;
  const p = (await api.plugins.installFromMarketplace({
    sourceId,
    downloadUrl,
    sha256,
  })) as InstalledPlugin;
  await refreshPlugins();
  return p;
}
