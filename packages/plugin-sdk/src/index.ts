export { initPluginTemplate, packPluginDir } from './cli';
export type {
  MarketplaceCatalogEntry,
  PluginAgentContrib,
  PluginAgentContribType,
  PluginBridgeErrorPayload,
  PluginBridgeEventMessage,
  PluginBridgeHandshakeMessage,
  PluginBridgeHandshakePayload,
  PluginBridgeInitMessage,
  PluginBridgePermission,
  PluginBridgeRequest,
  PluginBridgeResponse,
  PluginCommandContrib,
  PluginContributes,
  PluginHookContrib,
  PluginHookContribRuntime,
  PluginManifest,
  PluginStudioCapability,
  PluginStudioContrib,
  PluginTrustTier,
  PluginUISlotContrib,
  ValidationIssue,
  ValidationReport,
} from './types';
export { computeTrustTier, isValidRelPath, validateManifest, validatePluginDir } from './validate';
export { buildZipBuffer, collectDirectoryEntries, type ZipEntryInput } from './zip';
