/**
 * 可选账号客户端（契约 `account.*`，全部 local-only）。
 *
 * - 始终作用于本机内核，跨机切换到远程主机时绝不向远端转发本机账号操作或凭据；
 * - 无契约传输（浏览器预览 / 测试替身缺失 `account`）时优雅退回未登录态，不影响任何功能。
 */
import { useEffect, useSyncExternalStore } from 'react';

import { api, hasTransport } from './api';

export type AccountProvider = 'github' | 'google';
export type AccountStatus = 'signed_out' | 'signing_in' | 'signed_in';

export interface AccountIdentityView {
  provider: AccountProvider;
  email: string;
  username?: string | null;
  avatarUrl?: string | null;
  createdAt?: number;
}

export interface AccountUserProfile {
  id: string;
  email: string;
  displayName: string;
  avatarUrl?: string | null;
  providers: AccountProvider[];
  identities?: AccountIdentityView[];
}

export interface AccountState {
  status: AccountStatus;
  online: boolean;
  authBaseUrl: string;
  deviceId?: string;
  user: AccountUserProfile | null;
  pendingProvider?: AccountProvider;
  lastError?: string;
  updatedAt?: number;
}

export interface AccountDeviceView {
  id: string;
  kind: string;
  name: string;
  platform: string;
  appVersion?: string | null;
  country?: string | null;
  lastSeenAt: number;
  createdAt?: number;
  current?: boolean;
}

const DEFAULT_STATE: AccountState = {
  status: 'signed_out',
  online: true,
  authBaseUrl: 'https://withnomi.app',
  user: null,
};

let snapshot: AccountState = DEFAULT_STATE;
let started = false;
let unsubEvent: (() => void) | null = null;
const listeners = new Set<() => void>();

function notify(next: AccountState): void {
  snapshot = next;
  for (const fn of listeners) fn();
}

function isAccountApiAvailable(): boolean {
  return hasTransport() && Boolean(api?.account?.state) && typeof api?.on === 'function';
}

function ensureStarted(): void {
  if (started || !isAccountApiAvailable()) return;
  started = true;
  try {
    unsubEvent = api.on('account.changed', (next) => {
      if (next && typeof next === 'object') {
        notify(next as AccountState);
      }
    });
    void api.account
      .state()
      .then((st) => {
        if (st && typeof st === 'object') notify(st as AccountState);
      })
      .catch(() => {
        // Keep safe signed_out default when unavailable.
      });
  } catch {
    started = false;
  }
}

function subscribe(cb: () => void): () => void {
  ensureStarted();
  listeners.add(cb);
  return () => {
    listeners.delete(cb);
  };
}

export function useAccountState(): AccountState {
  useEffect(() => {
    ensureStarted();
  }, []);
  return useSyncExternalStore(
    subscribe,
    () => snapshot,
    () => DEFAULT_STATE,
  );
}

export const accountClient = {
  available: isAccountApiAvailable,
  async startLogin(provider?: AccountProvider): Promise<AccountState> {
    if (!isAccountApiAvailable()) return DEFAULT_STATE;
    const st = (await api.account.startLogin(provider ? { provider } : {})) as AccountState;
    notify(st);
    return st;
  },
  async cancelLogin(): Promise<AccountState> {
    if (!isAccountApiAvailable()) return DEFAULT_STATE;
    const st = (await api.account.cancelLogin()) as AccountState;
    notify(st);
    return st;
  },
  async signOut(): Promise<AccountState> {
    if (!isAccountApiAvailable()) return DEFAULT_STATE;
    const st = (await api.account.signOut()) as AccountState;
    notify(st);
    return st;
  },
  async refreshProfile(): Promise<AccountState> {
    if (!isAccountApiAvailable()) return DEFAULT_STATE;
    const st = (await api.account.refreshProfile()) as AccountState;
    notify(st);
    return st;
  },
  async listDevices(): Promise<AccountDeviceView[]> {
    if (!isAccountApiAvailable()) return [];
    const out = (await api.account.listDevices()) as { devices?: AccountDeviceView[] };
    return out?.devices ?? [];
  },
  async revokeDevice(deviceId: string): Promise<boolean> {
    if (!isAccountApiAvailable()) return false;
    const out = (await api.account.revokeDevice({ deviceId })) as { revoked?: boolean };
    return Boolean(out?.revoked);
  },
  async openWebAccount(): Promise<void> {
    if (!isAccountApiAvailable()) return;
    await api.account.openWebAccount();
  },
};

export function resetAccountClientForTests(): void {
  if (unsubEvent) {
    unsubEvent();
    unsubEvent = null;
  }
  started = false;
  snapshot = DEFAULT_STATE;
  listeners.clear();
}
