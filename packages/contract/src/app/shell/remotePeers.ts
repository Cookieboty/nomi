/**
 * 远程电脑 / 无头服务器切换契约（remotePeers.*）。
 * 全部过程标注为 local-only：永远在本机执行，保证远端离线时仍可切回本机或管理连接。
 * 见 docs/design/remote-desktop-relay.md §4.3。
 */

import { z } from 'zod';

import type { EventMap, ProcedureMap } from '../../contract';

const v = z.void();
const CHAT_AND_SETTINGS = ['chat', 'settings'] as const;

export const RemoteScopeSchema = z.enum([
  'control',
  'workspace.read',
  'terminal',
  'providers.write',
  'delegate',
]);

export const RemotePeerStatusSchema = z.enum(['disconnected', 'connecting', 'online', 'conflict']);

export const RemotePeerPathSchema = z.enum(['', 'lan', 'tunnel', 'relay', 'ssh-tunnel']);

export const RemotePeerView = z.looseObject({
  id: z.string(),
  name: z.string(),
  hostname: z.string().optional(),
  relayMailbox: z.string().optional(),
  relayUrl: z.string().optional(),
  hasRelayAccess: z.boolean().optional(),
  lanAddresses: z.array(z.string()).optional(),
  lanPort: z.number().optional(),
  advertisedHost: z.string().optional(),
  advertisedPort: z.number().optional(),
  tlsPin: z.string().optional(),
  scopes: z.array(RemoteScopeSchema).optional(),
  staticLink: z.boolean().optional(),
  status: RemotePeerStatusSchema,
  path: RemotePeerPathSchema,
  lastError: z.string().optional(),
  lastSeenAt: z.number().optional(),
  retryAfterMs: z.number().optional(),
  contractVersion: z.object({ major: z.number(), minor: z.number() }).optional(),
});

export const RemotePeersState = z.looseObject({
  activeHostId: z.string(),
  epoch: z.number(),
  localHostname: z.string().optional(),
  relayConfigured: z.boolean(),
  relayUrl: z.string().optional(),
  peers: z.array(RemotePeerView),
});

export const RemoteSetActiveHostInput = z.object({
  peerId: z.string().min(1).max(128),
});

export const RemoteSetActiveHostOutput = z.looseObject({
  activeHostId: z.string(),
  epoch: z.number(),
  state: RemotePeersState,
});

export const RemoteSshConfigHost = z.looseObject({
  alias: z.string(),
  hostName: z.string(),
  user: z.string().optional(),
  port: z.number().optional(),
  identityFile: z.string().optional(),
});

export const RemoteCreateStaticLinkInput = z.object({
  name: z.string().max(64).optional(),
  scopes: z.array(RemoteScopeSchema).optional(),
  relayUrl: z.string().max(512).optional(),
  relayAccessSecret: z
    .string()
    .max(110)
    .regex(/^[A-Za-z0-9._~-]*$/)
    .optional(),
});

export const RemoteCreateStaticLinkOutput = z.looseObject({
  peer: RemotePeerView,
  /** 仅此次返回的固定连接串口令（nomi-link://v1#...），不进 State、不进事件、不写日志 */
  link: z.string(),
});

export const RemoteImportStaticLinkInput = z.object({
  link: z.string().min(1).max(4096),
  name: z.string().max(64).optional(),
});

export const RemotePairViaSshInput = z.object({
  host: z.string().min(1).max(255),
  user: z.string().max(128).optional(),
  port: z.number().int().min(1).max(65535).optional(),
  configAlias: z.string().max(255).optional(),
  keyPath: z.string().max(1024).optional(),
  name: z.string().max(64).optional(),
  syncRelay: z.boolean().optional(),
  scopes: z.array(RemoteScopeSchema).optional(),
});

export const RemotePairProgressChunk = z.looseObject({
  stage: z.string(),
  message: z.string(),
});

export const RemotePairViaPayloadInput = z.object({
  url: z.string().min(1).max(4096),
  name: z.string().max(64).optional(),
});

export const RemotePairViaShortCodeInput = z.object({
  code: z.string().min(4).max(32),
  name: z.string().max(64).optional(),
});

export const RemoteRenamePeerInput = z.object({
  id: z.string().min(1).max(128),
  name: z.string().min(1).max(64),
});

export const RemoteRemovePeerInput = z.object({
  id: z.string().min(1).max(128),
  revokeRemote: z.boolean().optional(),
});

export const RemotePeerIdInput = z.object({
  id: z.string().min(1).max(128),
});

export const RemoteListDirsInput = z.object({
  peerId: z.string().max(128).optional(),
  path: z.string().max(1024).optional(),
});

export const RemoteDirEntry = z.looseObject({
  name: z.string(),
  path: z.string(),
  isDir: z.boolean(),
});

export const RemoteListDirsOutput = z.looseObject({
  ok: z.boolean(),
  path: z.string(),
  parent: z.string().optional(),
  entries: z.array(RemoteDirEntry),
  error: z.string().optional(),
});

export const RemoteActiveHostChangedEvent = z.looseObject({
  activeHostId: z.string(),
  epoch: z.number(),
});

export const remotePeersProcedures = {
  'remotePeers.state': {
    kind: 'query',
    input: v,
    output: RemotePeersState,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.setActiveHost': {
    kind: 'mutation',
    input: RemoteSetActiveHostInput,
    output: RemoteSetActiveHostOutput,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.listSshHosts': {
    kind: 'query',
    input: v,
    output: z.array(RemoteSshConfigHost),
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.createStaticLink': {
    kind: 'mutation',
    input: RemoteCreateStaticLinkInput,
    output: RemoteCreateStaticLinkOutput,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.importStaticLink': {
    kind: 'mutation',
    input: RemoteImportStaticLinkInput,
    output: RemotePeerView,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.pairViaSsh': {
    kind: 'stream',
    input: RemotePairViaSshInput,
    chunk: RemotePairProgressChunk,
    output: RemotePeerView,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.pairViaPayload': {
    kind: 'mutation',
    input: RemotePairViaPayloadInput,
    output: RemotePeerView,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.pairViaShortCode': {
    kind: 'mutation',
    input: RemotePairViaShortCodeInput,
    output: RemotePeerView,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.cancelPairing': {
    kind: 'mutation',
    input: v,
    output: v,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.renamePeer': {
    kind: 'mutation',
    input: RemoteRenamePeerInput,
    output: RemotePeersState,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.removePeer': {
    kind: 'mutation',
    input: RemoteRemovePeerInput,
    output: RemotePeersState,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.reconnect': {
    kind: 'mutation',
    input: RemotePeerIdInput,
    output: RemotePeersState,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
  'remotePeers.listRemoteDirs': {
    kind: 'query',
    input: RemoteListDirsInput,
    output: RemoteListDirsOutput,
    surfaces: CHAT_AND_SETTINGS,
    remotePolicy: 'local-only',
  },
} as const satisfies ProcedureMap;

export const remotePeersEvents = {
  'remotePeers.changed': RemotePeersState,
  'remotePeers.activeHostChanged': RemoteActiveHostChangedEvent,
} as const satisfies EventMap;

export const remotePeersEventSurfaces = {
  'remotePeers.changed': ['chat', 'settings'],
  'remotePeers.activeHostChanged': ['chat', 'settings'],
} as const;
