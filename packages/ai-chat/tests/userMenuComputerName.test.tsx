// @vitest-environment happy-dom
/**
 * 侧栏底部（footer 形态的用户入口）显示这台电脑的名字，不再写死「本地」。
 * 名字来自内核 `mobileCp.state.hostname`（见 services/computerName）；取不到才回退。
 */
import { cleanup, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { UserMenu, userAvatarInitial } from '../src/components/UserMenu';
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
    expect(r.getByTestId('user-avatar-initial').textContent).toBe('S');
    expect(toggle.querySelector('.tabler-icon-user')).toBeNull();
  });

  it('内核没有电脑名（旧内核 / 取不到）时回退到「本地」', async () => {
    installFakeApi((name) =>
      name === 'mobileCp.state' ? Promise.reject(new Error('旧内核')) : null,
    );
    const r = render(<UserMenu variant="footer" placement="top" />);

    const toggle = r.getByTestId('user-menu-toggle');
    await waitFor(() => expect(toggle.textContent).toContain('本地'));
    expect(r.getByTestId('user-avatar-initial').textContent).toBe('本');
    expect(toggle.querySelector('.tabler-icon-user')).toBeNull();
  });

  it('顶栏 icon 形态同样渲染首字母圆形头像而不是线条小人', async () => {
    installFakeApi((name) => (name === 'mobileCp.state' ? { hostname: 'Cookiboty.local' } : null));
    const r = render(<UserMenu variant="icon" placement="bottom" />);

    const toggle = r.getByTestId('user-menu-toggle');
    await waitFor(() => expect(r.getByTestId('user-avatar-initial').textContent).toBe('C'));
    expect(toggle.querySelector('.tabler-icon-user')).toBeNull();
  });

  it('userAvatarInitial 兼容英文大写、中文汉字、前导符号与空串兜底', () => {
    expect(userAvatarInitial('Cookiboty')).toBe('C');
    expect(userAvatarInitial('studio-mac')).toBe('S');
    expect(userAvatarInitial('  _alex')).toBe('A');
    expect(userAvatarInitial('胡歌的Mac')).toBe('胡');
    expect(userAvatarInitial('本地')).toBe('本');
    expect(userAvatarInitial('9号机')).toBe('9');
    expect(userAvatarInitial('')).toBe('U');
    expect(userAvatarInitial('---')).toBe('U');
  });
});
