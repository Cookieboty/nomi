/**
 * 远程电脑 / 无头服务器客户端（契约 `remotePeers.*`，全部 local-only）。
 *
 * - 始终作用于电脑 A 本机内核，远端离线或断开时仍可切换回本机或管理连接；
 * - 无契约传输（浏览器预览 / 测试替身缺失 `remotePeers`）时优雅退回本机默认态。
 */
import { useEffect, useSyncExternalStore } from 'react';

import { api, hasTransport } from './api';

export type RemoteScope =
  'control' | 'workspace.read' | 'terminal' | 'providers.write' | 'delegate';
export type RemotePeerStatus = 'disconnected' | 'connecting' | 'online' | 'conflict';
export type RemotePeerPath = '' | 'lan' | 'tunnel' | 'relay' | 'ssh-tunnel';

export interface RemotePeerView {
  id: string;
  name: string;
  hostname?: string;
  relayMailbox?: string;
  relayUrl?: string;
  hasRelayAccess?: boolean;
  lanAddresses?: string[];
  lanPort?: number;
  advertisedHost?: string;
  advertisedPort?: number;
  tlsPin?: string;
  scopes?: RemoteScope[];
  staticLink?: boolean;
  status: RemotePeerStatus;
  path: RemotePeerPath;
  lastError?: string;
  lastSeenAt?: number;
  retryAfterMs?: number;
  contractVersion?: { major: number; minor: number };
}

export interface RemotePeersState {
  activeHostId: string;
  epoch: number;
  localHostname?: string;
  relayConfigured: boolean;
  relayUrl?: string;
  peers: RemotePeerView[];
}

export interface RemoteSshConfigHost {
  alias: string;
  hostName: string;
  user?: string;
  port?: number;
  identityFile?: string;
}

export interface RemoteDirEntry {
  name: string;
  path: string;
  isDir: boolean;
}

export interface RemoteListDirsOutput {
  ok: boolean;
  path: string;
  parent?: string;
  entries: RemoteDirEntry[];
  error?: string;
}

const DEFAULT_STATE: RemotePeersState = {
  activeHostId: 'local',
  epoch: 1,
  relayConfigured: false,
  peers: [],
};

let snapshot: RemotePeersState = DEFAULT_STATE;
let started = false;
const listeners = new Set<() => void>();

function notify(next: RemotePeersState): void {
  snapshot = {
    ...next,
    activeHostId: next.activeHostId || 'local',
    peers: Array.isArray(next.peers) ? next.peers : [],
  };
  for (const fn of listeners) fn();
}

function hasRemoteApi(): boolean {
  return hasTransport() && Boolean(api?.remotePeers?.state);
}

function ensureStarted(): void {
  if (started || !hasRemoteApi()) return;
  started = true;
  const offChanged = api.on('remotePeers.changed', (st) => {
    notify(st as RemotePeersState);
  });
  const offActive = api.on('remotePeers.activeHostChanged', (ev) => {
    notify({ ...snapshot, activeHostId: ev.activeHostId || 'local', epoch: ev.epoch });
  });
  import.meta.hot?.dispose(() => {
    offChanged();
    offActive();
    started = false;
  });
  void api.remotePeers
    .state()
    .then((st) => notify(st as RemotePeersState))
    .catch(() => undefined);
}

export function getRemotePeersState(): RemotePeersState {
  ensureStarted();
  return snapshot;
}

export function isRemoteActiveHost(): boolean {
  return snapshot.activeHostId !== '' && snapshot.activeHostId !== 'local';
}

export function getActiveRemotePeer(): RemotePeerView | undefined {
  if (!isRemoteActiveHost()) return undefined;
  return snapshot.peers.find((p) => p.id === snapshot.activeHostId);
}

export function subscribeRemotePeers(fn: () => void): () => void {
  ensureStarted();
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

export function useRemotePeersState(): RemotePeersState {
  const st = useSyncExternalStore(
    subscribeRemotePeers,
    () => snapshot,
    () => DEFAULT_STATE,
  );
  useEffect(() => {
    ensureStarted();
  }, []);
  return st;
}

export const remotePeersClient = {
  available: hasRemoteApi,
  state: async (): Promise<RemotePeersState> => {
    if (!hasRemoteApi()) return DEFAULT_STATE;
    const st = (await api.remotePeers.state()) as RemotePeersState;
    notify(st);
    return st;
  },
  setActiveHost: async (peerId: string) => {
    const res = await api.remotePeers.setActiveHost({ peerId });
    notify(res.state as RemotePeersState);
    return res;
  },
  listSshHosts: async (): Promise<RemoteSshConfigHost[]> => {
    if (!hasRemoteApi()) return [];
    return (await api.remotePeers.listSshHosts()) as RemoteSshConfigHost[];
  },
  createStaticLink: async (input: {
    name?: string;
    scopes?: RemoteScope[];
    relayUrl?: string;
    relayAccessSecret?: string;
  }) => {
    const res = await api.remotePeers.createStaticLink(input);
    void remotePeersClient.state().catch(() => undefined);
    return res as { peer: RemotePeerView; link: string };
  },
  importStaticLink: async (input: { link: string; name?: string }) => {
    const peer = (await api.remotePeers.importStaticLink(input)) as RemotePeerView;
    void remotePeersClient.state().catch(() => undefined);
    return peer;
  },
  pairViaSsh: (input: {
    host: string;
    user?: string;
    port?: number;
    configAlias?: string;
    keyPath?: string;
    name?: string;
    syncRelay?: boolean;
    scopes?: RemoteScope[];
  }) => api.remotePeers.pairViaSsh(input),
  pairViaPayload: async (input: { url: string; name?: string }) => {
    const peer = (await api.remotePeers.pairViaPayload(input)) as RemotePeerView;
    void remotePeersClient.state().catch(() => undefined);
    return peer;
  },
  pairViaShortCode: async (input: { code: string; name?: string }) => {
    const peer = (await api.remotePeers.pairViaShortCode(input)) as RemotePeerView;
    void remotePeersClient.state().catch(() => undefined);
    return peer;
  },
  cancelPairing: () => api.remotePeers.cancelPairing(),
  renamePeer: async (id: string, name: string) => {
    const st = (await api.remotePeers.renamePeer({ id, name })) as RemotePeersState;
    notify(st);
    return st;
  },
  removePeer: async (id: string, revokeRemote = false) => {
    const st = (await api.remotePeers.removePeer({ id, revokeRemote })) as RemotePeersState;
    notify(st);
    return st;
  },
  reconnect: async (id: string) => {
    const st = (await api.remotePeers.reconnect({ id })) as RemotePeersState;
    notify(st);
    return st;
  },
  listRemoteDirs: async (input: {
    peerId?: string;
    path?: string;
  }): Promise<RemoteListDirsOutput> => {
    if (!hasRemoteApi()) {
      return { ok: false, path: '', entries: [], error: 'remote api unavailable' };
    }
    return (await api.remotePeers.listRemoteDirs(input)) as RemoteListDirsOutput;
  },
};

/** 测试辅助 */
export function __setRemotePeersStateForTest(next: RemotePeersState): void {
  started = true;
  notify(next);
}

export function __resetRemotePeersForTest(): void {
  started = false;
  snapshot = DEFAULT_STATE;
  listeners.clear();
}
