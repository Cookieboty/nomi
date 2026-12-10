export type PluginTrustTier = 'safe' | 'sandboxed' | 'native';

export type PluginAgentContribType = 'custom' | 'acp' | 'http';
export type PluginHookContribRuntime = 'declarative' | 'wasm' | 'process' | 'http';

export type PluginStudioCapability =
  'multiPage' | 'pinComment' | 'revisions' | 'handoffIn' | 'handoffOut' | 'export';

export type PluginBridgePermission =
  | 'bridge:kv'
  | 'bridge:studio.read'
  | 'bridge:studio.write'
  | 'bridge:studio.export'
  | 'bridge:chat.attach'
  | 'bridge:chat.send'
  | 'bridge:bots.trigger';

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

export interface PluginStudioContrib {
  studioType: string;
  id: string;
  title: Record<string, string>;
  icon?: string;
  entry: string;
  fileExtensions?: string[];
  capabilities?: PluginStudioCapability[];
}

export interface PluginCommandContrib {
  id: string;
  title: Record<string, string>;
  category?: string;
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
  bots?: string[];
  connectors?: string[];
  studios?: PluginStudioContrib[];
  commands?: PluginCommandContrib[];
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

export interface PluginBridgeHandshakePayload {
  slot: string;
  id: string;
  pluginId: string;
  locale: string;
  themeVars: Record<string, string>;
  settings: Record<string, unknown>;
  context?: Record<string, unknown>;
}

export interface PluginBridgeHandshakeMessage {
  type: 'nomi:bridge-handshake';
  apiVersion: string;
  mountId: string;
  nonce: string;
  init: PluginBridgeHandshakePayload;
}

export interface PluginBridgeRequest {
  jsonrpc: '2.0';
  id: string;
  nonce: string;
  method: string;
  params?: Record<string, unknown>;
}

export interface PluginBridgeErrorPayload {
  code: string;
  message: string;
}

export interface PluginBridgeResponse {
  jsonrpc: '2.0';
  id: string;
  result?: unknown;
  error?: PluginBridgeErrorPayload;
}

export interface PluginBridgeEventMessage {
  jsonrpc: '2.0';
  event: string;
  nonce: string;
  payload?: unknown;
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
