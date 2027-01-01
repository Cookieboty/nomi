import { beforeEach, describe, expect, it, vi } from 'vitest';

import { accountClient, resetAccountClientForTests } from '../src/services/accountClient';

vi.mock('../src/services/api', () => ({
  hasTransport: vi.fn(() => false),
  api: {},
}));

describe('accountClient', () => {
  beforeEach(() => {
    resetAccountClientForTests();
  });

  it('reports unavailable and falls back gracefully without contract transport', async () => {
    expect(accountClient.available()).toBe(false);
    const st = await accountClient.startLogin('github');
    expect(st.status).toBe('signed_out');
    expect(st.user).toBeNull();
    expect(await accountClient.listDevices()).toEqual([]);
    expect(await accountClient.revokeDevice('dev_1')).toBe(false);
  });
});
