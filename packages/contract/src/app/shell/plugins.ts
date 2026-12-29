import { z } from 'zod';

export const PluginTrustTier = z.enum(['safe', 'sandboxed', 'native']);

export const PluginAgentContrib = z.object({
  type: z.enum(['custom', 'acp', 'acp-cli', 'http', 'role']),
  entry: z.string(),
});

export const PluginHookContrib = z.object({
  event: z.string(),
  runtime: z.enum(['declarative', 'wasm', 'process', 'http']),
  entry: z.string(),
});

export const PluginUISlotSize = z.object({
  width: z.number().int().optional(),
  height: z.number().int().optional(),
});

export const PluginUISlotContrib = z.object({
  slot: z.string(),
  id: z.string(),
  title: z.string(),
  titles: z.record(z.string(), z.string()).optional(),
  entry: z.string().optional(),
  icon: z.string().optional(),
  order: z.number().int().optional(),
  category: z.string().optional(),
  popoverEntry: z.string().optional(),
  modalEntry: z.string().optional(),
  defaultSize: PluginUISlotSize.optional(),
  pinned: z.boolean().optional(),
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
  description: z.record(z.string(), z.string()).optional(),
  category: z.string().optional(),
  argumentHint: z.string().optional(),
  entry: z.string().optional(),
  prompt: z.string().optional(),
});

export const PluginToolContrib = z.object({
  name: z.string(),
  description: z.string(),
  runtime: z.enum(['declarative-http', 'wasm']),
  entry: z.string(),
  readOnly: z.boolean().optional(),
  inputSchema: z.record(z.string(), z.unknown()).optional(),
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
  workflows: z.array(z.string()).optional(),
  connectors: z.array(z.string()).optional(),
  studios: z.array(PluginStudioContrib).optional(),
  studioTemplates: z.array(z.string()).optional(),
  providers: z.array(z.string()).optional(),
  tools: z.array(PluginToolContrib).optional(),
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
  titles: z.record(z.string(), z.string()).optional(),
  entry: z.string().optional(),
  url: z.string().optional(),
  iconUrl: z.string().optional(),
  popoverEntry: z.string().optional(),
  popoverUrl: z.string().optional(),
  modalEntry: z.string().optional(),
  modalUrl: z.string().optional(),
  order: z.number().int().optional(),
  category: z.string().optional(),
  defaultSize: PluginUISlotSize.optional(),
  pinned: z.boolean().optional(),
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
  builtin: z.boolean().optional(),
  id: z.string(),
  manifest: PluginManifest,
  enabled: z.boolean(),
  tier: PluginTrustTier,
  settings: z.record(z.string(), z.unknown()).optional(),
  runtimeRevision: z.string(),
  marketplaceSourceId: z.string().optional(),
  installOrigin: z.enum(['marketplace', 'local-import', 'url-import', 'builtin', 'dev']).optional(),
  requiresMarketplaceInstall: z.boolean().optional(),
  installedAt: z.number().int(),
  grantedPermissions: z.array(z.string()).optional(),
  grantedAt: z.number().int().optional(),
  error: z.string().optional(),
  resolvedStyles: z.array(PluginStyleAsset).optional(),
  resolvedUISlots: z.array(PluginResolvedUISlot).optional(),
  resolvedStudios: z.array(PluginResolvedStudio).optional(),
});

export const PluginIdInput = z.object({
  id: z.string().min(1).max(64),
});

export const PluginGrantInput = z.object({
  id: z.string().min(1).max(64),
  permissions: z.array(z.string().max(128)).max(128),
});

export const PluginSetEnabledInput = z.object({
  id: z.string().min(1).max(64),
  enabled: z.boolean(),
  clearData: z.boolean().optional(),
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
  builtin: z.boolean().optional(),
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
  kind: z
    .enum(['character', 'character-template', 'theme', 'theme-template', 'workbench', 'agent'])
    .optional(),
  previewUrl: z.string().optional(),
  characterMode: z.enum(['rive', 'sprite', 'static']).optional(),
  themeBase: z.enum(['light', 'dark', 'adaptive']).optional(),
  swatch: z.tuple([z.string(), z.string(), z.string(), z.string()]).optional(),
  packageBytes: z.number().int().nonnegative().optional(),
  capabilities: z.array(z.string()).optional(),
  license: z.string().optional(),
  templateFormat: z.enum(['nomiplugin', 'starter-zip']).optional(),
  vendorId: z.string().optional(),
  presetId: z.string().optional(),
});

export const PluginMarketplaceSourceStatus = z.object({
  id: z.string(),
  ok: z.boolean(),
  error: z.string().optional(),
});

export const PluginMarketplaceCatalogOutput = z.object({
  entries: z.array(PluginMarketplaceCatalogEntry),
  sources: z.array(PluginMarketplaceSourceStatus),
});

export const PluginInstallMarketplaceInput = z.object({
  sourceId: z.string().min(1).max(64),
  pluginId: z.string().min(1).max(64),
  version: z.string().max(32).optional(),
});

export const PluginMountOpenInput = z.object({
  pluginId: z.string().min(1).max(64),
  runtimeRevision: z.string().min(1).max(64),
  mountId: z.string().min(1).max(128),
  slot: z.string().min(1).max(64),
  slotId: z.string().min(1).max(128),
  docId: z.string().max(128).optional(),
  projectId: z.string().max(128).optional(),
  sessionId: z.string().max(128).optional(),
  studioType: z.string().max(64).optional(),
});

export const PluginMountCloseInput = z.object({
  mountId: z.string().min(1).max(128),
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

export const PluginCliSharingConfig = z.object({
  globalEnabled: z.boolean(),
  disabledByPlugin: z.record(z.string(), z.array(z.string())),
});

export const PluginSetCliSharingInput = z.object({
  pluginId: z.string().min(1).max(64).optional(),
  cliId: z.string().min(1).max(64).optional(),
  enabled: z.boolean(),
});

export const PluginInstallUrlInput = z.object({
  url: z.string().min(1).max(2048),
  sha256: z.string().max(64).optional(),
});

export const PluginInstallOfferEvent = z.object({
  url: z.string(),
  host: z.string(),
  sha256: z.string().optional(),
});
