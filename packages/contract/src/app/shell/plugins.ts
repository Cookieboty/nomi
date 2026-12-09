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
});

export const PluginManifest = z.object({
  schemaVersion: z.number().int(),
  id: z.string(),
  version: z.string(),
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
