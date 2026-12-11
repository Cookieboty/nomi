// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { cleanComputerName } from '../src/services/computerName';

/** 把内核的 mobileCp.state 换成测试给的那一份（只关心 hostname） */
const mockState = (impl: () => Promise<{ hostname?: string }>) =>
  vi.doMock('../src/services/mobileCpClient', () => ({
    mobileCpClient: { state: impl },
  }));

describe('cleanComputerName', () => {
  it('去掉 macOS 的 .local 后缀，Windows 的电脑名原样保留', () => {
    expect(cleanComputerName('MacBook-cookie.local')).toBe('MacBook-cookie');
    expect(cleanComputerName('studio.localdomain')).toBe('studio');
    expect(cleanComputerName('DESKTOP-8A3F2Q')).toBe('DESKTOP-8A3F2Q');
    expect(cleanComputerName(' studio ')).toBe('studio');
  });

  it('空值不当作电脑名', () => {
    expect(cleanComputerName('')).toBe('');
    expect(cleanComputerName('   ')).toBe('');
    expect(cleanComputerName(undefined)).toBe('');
    expect(cleanComputerName(null)).toBe('');
  });
});

describe('loadComputerName', () => {
  beforeEach(() => {
    vi.resetModules();
    vi.doUnmock('../src/services/mobileCpClient');
  });

  afterEach(() => {
    vi.doUnmock('../src/services/mobileCpClient');
  });

  it('取到内核给的电脑名并通知订阅者；第二次走缓存', async () => {
    const state = vi.fn(async () => ({ hostname: 'studio-mac.local' }));
    mockState(state);
    const mod = await import('../src/services/computerName');
    const seen = vi.fn();
    mod.subscribeComputerName(seen);

    await expect(mod.loadComputerName()).resolves.toBe('studio-mac');
    expect(seen).toHaveBeenCalledTimes(1);
    expect(mod.getComputerName()).toBe('studio-mac');

    await expect(mod.loadComputerName()).resolves.toBe('studio-mac');
    expect(state).toHaveBeenCalledTimes(1);
  });

  it('取不到时是空串，不反复重试', async () => {
    const state = vi.fn(async () => {
      throw new Error('内核还没起来');
    });
    mockState(state);
    const mod = await import('../src/services/computerName');

    await expect(mod.loadComputerName()).resolves.toBe('');
    await expect(mod.loadComputerName()).resolves.toBe('');
    expect(mod.getComputerName()).toBe('');
    expect(state).toHaveBeenCalledTimes(1);
  });

  it('并发调用共用同一个请求', async () => {
    const state = vi.fn(async () => ({ hostname: 'mac' }));
    mockState(state);
    const mod = await import('../src/services/computerName');

    const [a, b] = await Promise.all([mod.loadComputerName(), mod.loadComputerName()]);
    expect(a).toBe('mac');
    expect(b).toBe('mac');
    expect(state).toHaveBeenCalledTimes(1);
  });
});
