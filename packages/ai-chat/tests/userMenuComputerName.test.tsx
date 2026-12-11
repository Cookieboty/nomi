// @vitest-environment happy-dom
/**
 * 侧栏底部（footer 形态的用户入口）显示这台电脑的名字，不再写死「本地」。
 * 名字来自内核 `mobileCp.state.hostname`（见 services/computerName）；取不到才回退。
 */
import { cleanup, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { UserMenu } from '../src/components/UserMenu';
import { resetActiveCliAccountsMemo } from '../src/hooks/useActiveCliAccounts';
import { resetTodayUsageMemo } from '../src/hooks/useTodayUsage';
import { resetToolQuotaMemo } from '../src/hooks/useToolQuota';
import { resetComputerNameCache } from '../src/services/computerName';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

describe('底部用户入口的电脑名', () => {
  beforeEach(() => {
    resetComputerNameCache();
    resetActiveCliAccountsMemo();
    resetTodayUsageMemo();
    resetToolQuotaMemo();
  });

  afterEach(() => {
    cleanup();
    resetFakeApi();
    resetComputerNameCache();
  });

  it('显示内核给的电脑名（去掉 .local），不再显示「本地」', async () => {
    installFakeApi((name) => (name === 'mobileCp.state' ? { hostname: 'studio-mac.local' } : null));
    const r = render(<UserMenu variant="footer" placement="top" />);

    const toggle = r.getByTestId('user-menu-toggle');
    await waitFor(() => expect(toggle.textContent).toContain('studio-mac'));
    expect(toggle.textContent).not.toContain('本地');
  });

  it('内核没有电脑名（旧内核 / 取不到）时回退到「本地」', async () => {
    installFakeApi((name) =>
      name === 'mobileCp.state' ? Promise.reject(new Error('旧内核')) : null,
    );
    const r = render(<UserMenu variant="footer" placement="top" />);

    const toggle = r.getByTestId('user-menu-toggle');
    await waitFor(() => expect(toggle.textContent).toContain('本地'));
  });
});
