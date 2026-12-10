import { z } from 'zod';

import { Bytes } from '../schemas';

export const PluginTrustTier = z.enum(['safe', 'sandboxed', 'native']);

export const PluginAgentContrib = z.object({
  type: z.enum(['custom', 'acp', 'http']),
  entry: z.string(),
});

export const PluginHookContrib = z.object({
  event: z.string(),
  runtime: z.enum(['declarative', 'wasm', 'process', 'http']),
  entry: z.string(),
});

export const PluginUISlotContrib = z.object({
  slot: z.string(),
  id: z.string(),
  title: z.string(),
  entry: z.string(),
});

export const PluginStudioContrib = z.object({
  studioType: z.string(),
  id: z.string(),
  title: z.record(z.string(), z.string()),
  icon: z.string().optional(),
  entry: z.string(),
  fileExtensions: z.array(z.string()).optional(),
  capabilities: z.array(z.string()).optional(),
});

export const PluginCommandContrib = z.object({
  id: z.string(),
  title: z.record(z.string(), z.string()),
  category: z.string().optional(),
});

export const PluginContributes = z.object({
  themes: z.array(z.string()).optional(),
  styles: z.array(z.string()).optional(),
  backgrounds: z.array(z.string()).optional(),
  layouts: z.array(z.string()).optional(),
  characters: z.array(z.string()).optional(),
  agents: z.array(PluginAgentContrib).optional(),
  skills: z.array(z.string()).optional(),
  mcpServers: z.array(z.string()).optional(),
  hooks: z.array(PluginHookContrib).optional(),
  uiSlots: z.array(PluginUISlotContrib).optional(),
  bots: z.array(z.string()).optional(),
  connectors: z.array(z.string()).optional(),
  studios: z.array(PluginStudioContrib).optional(),
  commands: z.array(PluginCommandContrib).optional(),
});

export const PluginManifest = z.object({
  schemaVersion: z.number().int(),
  id: z.string(),
  version: z.string(),
  bridgeApiVersion: z.string().optional(),
  name: z.record(z.string(), z.string()),
  description: z.record(z.string(), z.string()).optional(),
  author: z.string().optional(),
  minNomiVersion: z.string().optional(),
  permissions: z.array(z.string()).optional(),
  settingsSchema: z.record(z.string(), z.unknown()).optional(),
  contributes: PluginContributes.optional(),
});

export const PluginStyleAsset = z.object({
  path: z.string(),
  code: z.string(),
});

export const PluginResolvedUISlot = z.object({
  slot: z.string(),
  id: z.string(),
  title: z.string(),
  entry: z.string(),
  url: z.string(),
});

export const PluginResolvedStudio = z.object({
  pluginId: z.string().optional(),
  studioType: z.string(),
  id: z.string(),
  title: z.record(z.string(), z.string()),
  iconUrl: z.string().optional(),
  entry: z.string(),
  url: z.string(),
  fileExtensions: z.array(z.string()).optional(),
  capabilities: z.array(z.string()).optional(),
});

export const InstalledPlugin = z.object({
  id: z.string(),
  manifest: PluginManifest,
  enabled: z.boolean(),
  tier: PluginTrustTier,
  settings: z.record(z.string(), z.unknown()).optional(),
  devPath: z.string().optional(),
  installedAt: z.number().int(),
  error: z.string().optional(),
  resolvedStyles: z.array(PluginStyleAsset).optional(),
  resolvedUISlots: z.array(PluginResolvedUISlot).optional(),
  resolvedStudios: z.array(PluginResolvedStudio).optional(),
});

export const PluginIdInput = z.object({
  id: z.string().min(1).max(64),
});

export const PluginInstallDataInput = z.object({
  data: Bytes,
});

export const PluginMountDevInput = z.object({
  dir: z.string().optional(),
});

export const PluginSetEnabledInput = z.object({
  id: z.string().min(1).max(64),
  enabled: z.boolean(),
});

export const PluginSetSettingsInput = z.object({
  id: z.string().min(1).max(64),
  settings: z.record(z.string(), z.unknown()),
});

export const PluginExportBundleInput = z.object({
  id: z.string().min(2).max(64),
  version: z.string().min(1).max(32),
  name: z.record(z.string(), z.string()),
  description: z.record(z.string(), z.string()).optional(),
  author: z.string().max(64).optional(),
  includeCssSnippetIds: z.array(z.string()).optional(),
  includeBackground: z.boolean().optional(),
  includeLayoutPresetIds: z.array(z.string()).optional(),
  includeCustomThemeIds: z.array(z.string()).optional(),
});

export const PluginMarketplaceSource = z.object({
  id: z.string(),
  name: z.string(),
  url: z.string(),
  enabled: z.boolean(),
  allowLoopback: z.boolean(),
  updatedAt: z.number().int(),
});

export const PluginMarketplaceCatalogEntry = z.object({
  id: z.string(),
  version: z.string(),
  name: z.record(z.string(), z.string()),
  description: z.record(z.string(), z.string()).optional(),
  author: z.string().optional(),
  downloadUrl: z.string(),
  sha256: z.string(),
  tags: z.array(z.string()).optional(),
  tier: z.string().optional(),
  sourceId: z.string(),
});

export const PluginInstallMarketplaceInput = z.object({
  sourceId: z.string(),
  downloadUrl: z.string(),
  sha256: z.string(),
});

export const PluginBridgeCallInput = z.object({
  pluginId: z.string().min(1).max(64),
  mountId: z.string().min(1).max(128),
  method: z.string().min(1).max(128),
  params: z.record(z.string(), z.unknown()).optional(),
});

export const PluginBridgeCallOutput = z.object({
  ok: z.boolean(),
  result: z.unknown().optional(),
  errorCode: z.string().optional(),
  errorMessage: z.string().optional(),
});

export const PluginKVGetInput = z.object({
  pluginId: z.string().min(1).max(64),
  scope: z.string().max(128).optional(),
  key: z.string().min(1).max(128),
});

export const PluginKVGetOutput = z.object({
  found: z.boolean(),
  value: z.unknown().optional(),
});

export const PluginKVSetInput = z.object({
  pluginId: z.string().min(1).max(64),
  scope: z.string().max(128).optional(),
  key: z.string().min(1).max(128),
  value: z.unknown(),
});

export const PluginKVDeleteInput = z.object({
  pluginId: z.string().min(1).max(64),
  scope: z.string().max(128).optional(),
  key: z.string().min(1).max(128),
});

export const PluginKVListInput = z.object({
  pluginId: z.string().min(1).max(64),
  scope: z.string().max(128).optional(),
});

export const PluginKVListOutput = z.object({
  keys: z.array(z.string()),
});
