export { initPluginTemplate, packPluginDir } from './cli';
export type {
  MarketplaceCatalogEntry,
  PluginAgentContrib,
  PluginAgentContribType,
  PluginBridgeInitMessage,
  PluginContributes,
  PluginHookContrib,
  PluginHookContribRuntime,
  PluginManifest,
  PluginTrustTier,
  PluginUISlotContrib,
  ValidationIssue,
  ValidationReport,
} from './types';
export { computeTrustTier, isValidRelPath, validateManifest, validatePluginDir } from './validate';
export { buildZipBuffer, collectDirectoryEntries, type ZipEntryInput } from './zip';
