/**
 * 可选账号契约（account.*）。
 * 全部过程标注为 local-only：跨机切换远程主机时永远在本机执行，绝不向远端转发本机账号操作或凭据。
 * 见 docs/design/nomi-web-and-account-auth.md §5.2。
 */

import { z } from 'zod';

import type { EventMap, ProcedureMap } from '../../contract';

const v = z.void();
const CHAT_AND_SETTINGS = ['chat', 'settings'] as const;

export const AccountProviderSchema = z.enum(['github', 'google']);

export const AccountStatusSchema = z.enum(['signed_out', 'signing_in', 'signed_in']);

export const AccountIdentityView = z.looseObject({
  provider: AccountProviderSchema,
  email: z.string(),
  username: z.string().nullable().optional(),
  avatarUrl: z.string().nullable().optional(),
  createdAt: z.number().optional(),
});

export const AccountUserProfile = z.looseObject({
  id: z.string(),
  email: z.string(),
  displayName: z.string(),
  avatarUrl: z.string().nullable().optional(),
  providers: z.array(AccountProviderSchema),
  identities: z.array(AccountIdentityView).optional(),
});

export const AccountState = z.looseObject({
  status: AccountStatusSchema,
  online: z.boolean(),
  authBaseUrl: z.string(),
  deviceId: z.string().optional(),
  user: AccountUserProfile.nullable(),
  pendingProvider: AccountProviderSchema.optional(),
  lastError: z.string().optional(),
  updatedAt: z.number().optional(),
});

export const AccountStartLoginInput = z.object({
  provider: AccountProviderSchema.optional(),
});

export const AccountDeviceView = z.looseObject({
  id: z.string(),
  kind: z.string(),
  name: z.string(),
  platform: z.string(),
  appVersion: z.string().nullable().optional(),
  country: z.string().nullable().optional(),
  lastSeenAt: z.number(),
  createdAt: z.number().optional(),
  current: z.boolean().optional(),
});

export const AccountListDevicesOutput = z.looseObject({
  devices: z.array(AccountDeviceView),
});

export const AccountRevokeDeviceInput = z.object({
  deviceId: z.string().min(1).max(128),
});

export const AccountRevokeDeviceOutput = z.looseObject({
  revoked: z.boolean(),
  deviceId: z.string(),
});

export const accountProcedures = {
  'account.state': {
    kind: 'query',
    input: v,
    output: AccountState,
    surfaces: CHAT_AND_SETTINGS,
  },
  'account.startLogin': {
    kind: 'mutation',
    input: AccountStartLoginInput,
    output: AccountState,
    surfaces: CHAT_AND_SETTINGS,
  },
  'account.cancelLogin': {
    kind: 'mutation',
    input: v,
    output: AccountState,
    surfaces: CHAT_AND_SETTINGS,
  },
  'account.signOut': {
    kind: 'mutation',
    input: v,
    output: AccountState,
    surfaces: CHAT_AND_SETTINGS,
  },
  'account.refreshProfile': {
    kind: 'mutation',
    input: v,
    output: AccountState,
    surfaces: CHAT_AND_SETTINGS,
  },
  'account.listDevices': {
    kind: 'query',
    input: v,
    output: AccountListDevicesOutput,
    surfaces: CHAT_AND_SETTINGS,
  },
  'account.revokeDevice': {
    kind: 'mutation',
    input: AccountRevokeDeviceInput,
    output: AccountRevokeDeviceOutput,
    surfaces: CHAT_AND_SETTINGS,
  },
  'account.openWebAccount': {
    kind: 'mutation',
    input: v,
    output: v,
    surfaces: CHAT_AND_SETTINGS,
  },
} as const satisfies ProcedureMap;

export const accountEvents = {
  'account.changed': AccountState,
} as const satisfies EventMap;

export const accountEventSurfaces = {
  'account.changed': ['chat', 'settings'],
} as const;
