export type PluginTrustTier = 'safe' | 'sandboxed' | 'native';

export type PluginAgentContribType = 'custom' | 'acp' | 'http';
export type PluginHookContribRuntime = 'declarative' | 'wasm' | 'process' | 'http';

export interface PluginAgentContrib {
  type: PluginAgentContribType;
  entry: string;
}

export interface PluginHookContrib {
  event: string;
  runtime: PluginHookContribRuntime;
  entry: string;
}

export interface PluginUISlotContrib {
  slot: string;
  id: string;
  title: string;
  entry: string;
}

export interface PluginContributes {
  themes?: string[];
  styles?: string[];
  backgrounds?: string[];
  layouts?: string[];
  characters?: string[];
  agents?: PluginAgentContrib[];
  skills?: string[];
  mcpServers?: string[];
  hooks?: PluginHookContrib[];
  uiSlots?: PluginUISlotContrib[];
}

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
  contributes?: PluginContributes;
}

export interface PluginBridgeInitMessage {
  type: 'nomi:plugin-init';
  slot: string;
  id: string;
  pluginId: string;
  locale: string;
  themeVars: Record<string, string>;
  settings: Record<string, unknown>;
}

export interface MarketplaceCatalogEntry {
  id: string;
  version: string;
  name: Record<string, string>;
  description?: Record<string, string>;
  author?: string;
  downloadUrl: string;
  sha256: string;
  tags?: string[];
  tier?: PluginTrustTier;
}

export interface ValidationIssue {
  level: 'error' | 'warning';
  message: string;
}

export interface ValidationReport {
  valid: boolean;
  tier: PluginTrustTier;
  manifest?: PluginManifest;
  issues: ValidationIssue[];
}
