/**
 * 跨机中继 / 远程桌面切换的契约路由策略（Fail-Closed 白名单）。
 * 见 docs/design/remote-desktop-relay.md §4.2。
 */

import type { ProcedureDef, ProcedureMap, RemotePolicy, RemoteScope } from '../contract';

const LOCAL_ONLY_NAMESPACES = new Set([
  'account',
  'appIcon',
  'avatar',
  'character',
  'chatBg',
  'chatWindow',
  'island',
  'locale',
  'mascot',
  'mobileCp',
  'nav',
  'onboarding',
  'persona',
  'remotePeers',
  'startup',
  'theme',
  'tts',
  'updates',
  'voice',
  'window',
]);

const REMOTE_DENIED_NAMESPACES = new Set(['browserWindow', 'desktop', 'diagnostics', 'screen']);

const HOST_ROUTABLE_NAMESPACES = new Set([
  'agents',
  'ai',
  'blackboards',
  'bots',
  'chatAssets',
  'cli',
  'cliAccount',
  'cliUpdate',
  'computer',
  'connections',
  'connectors',
  'conversations',
  'customAgents',
  'delegate',
  'ext',
  'extAgents',
  'fleet',
  'gateway',
  'harness',
  'history',
  'hooks',
  'hub',
  'kb',
  'local',
  'mem',
  'plugins',
  'project',
  'providerLink',
  'providers',
  'quality',
  'sched',
  'sideTerminal',
  'studio',
  'swarm',
  'tasks',
  'usage',
  'workbench',
  'workspace',
]);

/** 过程级覆写为 remote-denied（原生弹窗、打开外部程序、本地隐私/监听设置等）。 */
const REMOTE_DENIED_PROCEDURES = new Set([
  'harness.pickDir',
  'harness.pickDirs',
  'harness.openTerminal',
  'harness.workspaceReveal',
  'harness.workspaceDragOut',
  'harness.workspaceDragUrl',
  'harness.workspaceClipboardFiles',
  'harness.previewExternal',
  'gateway.resetToken',
  'gateway.terminalState',
  'gateway.terminalSet',
  'gateway.confirmPrivateHost',
  'gateway.privacyAddAllow',
  'gateway.privacyRemoveAllow',
  'gateway.privacySetAction',
  'chatAssets.reveal',
  'kb.open',
  'mem.openPersona',
  'mem.export',
  'hub.export',
  'quality.exportCsv',
  'conversations.import',
  'conversations.exportFile',
  'conversations.exportArchive',
  'conversations.importArchive',
  'plugins.exportBundle',
  'plugins.importLocal',
  'workbench.pickMedia',
  'cliAccount.openUrl',
  'history.open',
  'computer.openGuide',
]);

const PROVIDERS_WRITE_PROCEDURES = new Set([
  'gateway.upsertProvider',
  'gateway.removeProvider',
  'gateway.setProviderEnabled',
  'gateway.reorderProviders',
  'gateway.importDiscovered',
  'gateway.privacyAddSecret',
  'gateway.privacyRemoveSecret',
  'providers.setActive',
]);

const WORKSPACE_READ_PROCEDURES = new Set([
  'harness.workspaceList',
  'harness.workspaceRead',
  'harness.previewOpen',
  'harness.previewListDirectory',
]);

/** 本机专属事件前缀：远端会话不转发，切到远端时本机亦不向窗口投递。 */
export const LOCAL_ONLY_EVENT_PREFIXES: readonly string[] = Object.freeze(
  [...LOCAL_ONLY_NAMESPACES, ...REMOTE_DENIED_NAMESPACES].sort().map((ns) => `${ns}.`),
);

export function resolveRemotePolicy(name: string, def: ProcedureDef): RemotePolicy {
  if (def.remotePolicy) return def.remotePolicy;
  if (REMOTE_DENIED_PROCEDURES.has(name)) return 'remote-denied';
  const ns = name.split('.')[0] ?? '';
  if (LOCAL_ONLY_NAMESPACES.has(ns)) return 'local-only';
  if (REMOTE_DENIED_NAMESPACES.has(ns)) return 'remote-denied';
  if (HOST_ROUTABLE_NAMESPACES.has(ns)) return 'host-routable';
  return 'remote-denied';
}

export function resolveRemoteScope(
  name: string,
  def: ProcedureDef,
  policy: RemotePolicy,
): RemoteScope | undefined {
  if (policy !== 'host-routable') return undefined;
  if (def.remoteScope) return def.remoteScope;
  const ns = name.split('.')[0] ?? '';
  if (ns === 'sideTerminal') return 'terminal';
  if (ns === 'delegate') return 'delegate';
  if (ns === 'providerLink' || PROVIDERS_WRITE_PROCEDURES.has(name)) return 'providers.write';
  if (WORKSPACE_READ_PROCEDURES.has(name)) return 'workspace.read';
  return 'control';
}

/** 为应用契约里的每个过程补齐显式 remotePolicy 与 remoteScope。 */
export function withRemotePolicies<P extends ProcedureMap>(
  procedures: P,
): { [K in keyof P]: P[K] & { remotePolicy: RemotePolicy; remoteScope?: RemoteScope } } {
  const out: Record<string, ProcedureDef> = {};
  for (const [name, def] of Object.entries(procedures)) {
    const remotePolicy = resolveRemotePolicy(name, def);
    const remoteScope = resolveRemoteScope(name, def, remotePolicy);
    out[name] = remoteScope ? { ...def, remotePolicy, remoteScope } : { ...def, remotePolicy };
  }
  return out as {
    [K in keyof P]: P[K] & { remotePolicy: RemotePolicy; remoteScope?: RemoteScope };
  };
}
