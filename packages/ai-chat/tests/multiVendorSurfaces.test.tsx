// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const listMock = vi.fn();

vi.mock('../src/services/api', () => ({
  hasTransport: () => true,
  hostAssetUrl: (u: string) => u,
  api: {
    plugins: {
      list: () => listMock(),
      mountOpen: vi.fn().mockResolvedValue(undefined),
      mountClose: vi.fn().mockResolvedValue(undefined),
      bridgeCall: vi.fn().mockResolvedValue({ ok: true, result: {} }),
    },
    on: () => () => undefined,
  },
}));

vi.mock('@nomi-ai/ui', async () => {
  const actual = await vi.importActual<Record<string, unknown>>('@nomi-ai/ui');
  return {
    ...actual,
    useLocale: () => 'zh',
    t: (key: string) => key,
    Icon: () => <span data-testid="mock-icon" />,
  };
});

import { PluginChromePillHost } from '../src/components/PluginSlots/PluginChromePillHost';
import { PluginSidebarSections } from '../src/components/PluginSlots/PluginSidebarSections';
import {
  buildPluginKvSnapshot,
  clearPluginChromeState,
  clearPluginHotKvCache,
  getPluginHotKvCache,
  setPluginChromeState,
  setPluginHotKvCache,
} from '../src/services/pluginBridge';
import {
  getPluginSlots,
  refreshPlugins,
  resolvePluginSlotTitle,
  type InstalledPlugin,
} from '../src/services/plugins';

function makeVendorPlugin(opts: {
  id: string;
  zhName: string;
  enName: string;
  pillOrder: number;
  pagePinned?: boolean;
  pageOrder?: number;
  withSidebar?: boolean;
}): InstalledPlugin {
  return {
    id: opts.id,
    enabled: true,
    error: '',
    runtimeRevision: 'rev-1',
    tier: 'sandboxed',
    grantedAt: 1,
    grantedPermissions: ['bridge:kv', 'bridge:auth.oauth'],
    manifest: {
      schemaVersion: 1,
      id: opts.id,
      version: '1.0.0',
      name: { zh: opts.zhName, en: opts.enName },
      permissions: ['bridge:kv', 'bridge:auth.oauth'],
    },
    resolvedUISlots: [
      {
        slot: 'titlebar.pill',
        id: 'workspace-pill',
        title: opts.zhName,
        titles: { zh: opts.zhName, en: opts.enName },
        popoverEntry: 'ui/index.html',
        popoverUrl: `plugin://${opts.id}/ui/index.html`,
        order: opts.pillOrder,
        defaultSize: { width: 340, height: 420 },
      },
      {
        slot: 'workbench.page',
        id: 'billing-hub',
        title: `${opts.zhName} 账单`,
        titles: { zh: `${opts.zhName} 账单`, en: `${opts.enName} Billing` },
        entry: 'ui/index.html',
        url: `plugin://${opts.id}/ui/index.html`,
        pinned: opts.pagePinned,
        order: opts.pageOrder,
      },
      ...(opts.withSidebar
        ? [
            {
              slot: 'sidebar.section',
              id: 'team-sessions-nav',
              title: '团队会话',
              titles: { zh: '团队会话', en: 'Team Sessions' },
              entry: 'ui/index.html',
              url: `plugin://${opts.id}/ui/index.html`,
              defaultSize: { height: 220 },
              order: 20,
            },
          ]
        : []),
    ],
  } as unknown as InstalledPlugin;
}

describe('multi-vendor custom panel surfaces', () => {
  beforeEach(() => {
    window.localStorage.clear();
    clearPluginChromeState();
    listMock.mockReset();
  });

  afterEach(() => {
    cleanup();
  });

  it('resolves localized slot titles and sorts pinned/order deterministically', async () => {
    expect(
      resolvePluginSlotTitle(
        { id: 'billing-hub', title: 'Fallback', titles: { zh: '订阅账单', en: 'Billing' } },
        'zh-CN',
      ),
    ).toBe('订阅账单');
    expect(
      resolvePluginSlotTitle(
        { id: 'billing-hub', title: 'Fallback', titles: { zh: '订阅账单', en: 'Billing' } },
        'en-US',
      ),
    ).toBe('Billing');
    expect(resolvePluginSlotTitle({ id: 'billing-hub', title: 'Only Fallback' }, 'fr')).toBe(
      'Only Fallback',
    );

    listMock.mockResolvedValue([
      makeVendorPlugin({
        id: 'vendor.acme-cloud',
        zhName: 'Acme Cloud',
        enName: 'Acme Cloud',
        pillOrder: 20,
        pagePinned: false,
        pageOrder: 5,
      }),
      makeVendorPlugin({
        id: 'vendor.routerone',
        zhName: 'RouterOne',
        enName: 'RouterOne',
        pillOrder: 10,
        pagePinned: true,
        pageOrder: 30,
      }),
    ]);
    await refreshPlugins();

    const pages = getPluginSlots('workbench.page');
    expect(pages.map((p) => p.pluginId)).toEqual(['vendor.routerone', 'vendor.acme-cloud']);

    const pills = getPluginSlots('titlebar.pill');
    expect(pills.map((p) => p.pluginId)).toEqual(['vendor.routerone', 'vendor.acme-cloud']);
  });

  it('renders single pill for one vendor and aggregated smart-follow pill for two vendors', async () => {
    listMock.mockResolvedValue([
      makeVendorPlugin({
        id: 'vendor.routerone',
        zhName: 'RouterOne',
        enName: 'RouterOne',
        pillOrder: 10,
      }),
    ]);
    await refreshPlugins();

    const single = render(<PluginChromePillHost slot="titlebar.pill" />);
    expect(
      single.getByTestId('plugin-slot-titlebar.pill').getAttribute('data-aggregated'),
    ).toBeNull();
    expect(single.getByTestId('plugin-pill-vendor.routerone-workspace-pill')).toBeTruthy();
    single.unmount();

    listMock.mockResolvedValue([
      makeVendorPlugin({
        id: 'vendor.routerone',
        zhName: 'RouterOne',
        enName: 'RouterOne',
        pillOrder: 10,
      }),
      makeVendorPlugin({
        id: 'vendor.acme-cloud',
        zhName: 'Acme Cloud',
        enName: 'Acme Cloud',
        pillOrder: 20,
      }),
    ]);
    await refreshPlugins();
    setPluginChromeState('vendor.routerone', 'workspace-pill', { label: '$12.50', badge: 2 });
    setPluginChromeState('vendor.acme-cloud', 'workspace-pill', { label: '$88.00', badge: 1 });

    const { rerender } = render(
      <PluginChromePillHost slot="titlebar.pill" activeProviderHint="routerone" />,
    );
    const wrap = screen.getByTestId('plugin-slot-titlebar.pill');
    expect(wrap.getAttribute('data-aggregated')).toBe('true');
    const hub = screen.getByTestId('plugin-pill-hub-titlebar.pill');
    expect(hub.textContent).toContain('$12.50');
    // 聚合徽标应合计 2 + 1 = 3
    expect(hub.textContent).toContain('3');

    // 切换当前模型归属供应商时自动跟随
    rerender(<PluginChromePillHost slot="titlebar.pill" activeProviderHint="acme-cloud" />);
    expect(screen.getByTestId('plugin-pill-hub-titlebar.pill').textContent).toContain('$88.00');

    // 点击打开聚合浮窗并切换另一个供应商 tab
    fireEvent.click(screen.getByTestId('plugin-pill-hub-titlebar.pill'));
    expect(screen.getByTestId('plugin-pill-switcher')).toBeTruthy();
    expect(screen.getByTestId('plugin-pill-popover-vendor.acme-cloud-workspace-pill')).toBeTruthy();
    fireEvent.click(screen.getByTestId('plugin-pill-switch-vendor.routerone-workspace-pill'));
    expect(screen.getByTestId('plugin-pill-popover-vendor.routerone-workspace-pill')).toBeTruthy();
  });

  it('mounts zero iframe when sidebar section is collapsed and mounts when expanded', async () => {
    window.localStorage.setItem(
      'nomi:sidebar-plugin-collapsed',
      JSON.stringify({ 'vendor.routerone:team-sessions-nav': true }),
    );
    listMock.mockResolvedValue([
      makeVendorPlugin({
        id: 'vendor.routerone',
        zhName: 'RouterOne',
        enName: 'RouterOne',
        pillOrder: 10,
        withSidebar: true,
      }),
    ]);
    await refreshPlugins();

    const { container } = render(<PluginSidebarSections context={{ projectId: 'p1' }} />);
    expect(container.querySelectorAll('iframe').length).toBe(0);

    fireEvent.click(screen.getByTestId('plugin-sidebar-toggle-vendor.routerone-team-sessions-nav'));
    expect(container.querySelectorAll('iframe').length).toBe(1);
    // 再次收起时保持 iframe 保活（隐藏不销毁），再次展开 0ms 瞬开
    fireEvent.click(screen.getByTestId('plugin-sidebar-toggle-vendor.routerone-team-sessions-nav'));
    expect(container.querySelectorAll('iframe').length).toBe(1);
  });

  it('keeps popover iframe alive across close/reopen and supports host hot KV cache snapshot', async () => {
    listMock.mockResolvedValue([
      makeVendorPlugin({
        id: 'vendor.routerone',
        zhName: 'RouterOne',
        enName: 'RouterOne',
        pillOrder: 10,
      }),
    ]);
    await refreshPlugins();

    // L1 热 KV 缓存与握手快照
    clearPluginHotKvCache();
    setPluginHotKvCache('vendor.routerone', 'provider_cache_v1', {
      signedIn: true,
      user: { id: 'u1' },
    });
    expect(getPluginHotKvCache('vendor.routerone', 'provider_cache_v1')).toEqual({
      hit: true,
      value: { signedIn: true, user: { id: 'u1' } },
    });
    expect(buildPluginKvSnapshot('vendor.routerone')).toEqual({
      provider_cache_v1: { signedIn: true, user: { id: 'u1' } },
    });

    // 浮窗初始 0 iframe，打开一次后关闭再打开复用同一 iframe
    render(<PluginChromePillHost slot="titlebar.pill" />);
    expect(document.querySelectorAll('iframe').length).toBe(0);

    fireEvent.click(screen.getByTestId('plugin-pill-vendor.routerone-workspace-pill'));
    const firstFrame = document.querySelector('iframe');
    expect(firstFrame).toBeTruthy();

    fireEvent.click(screen.getByTestId('plugin-pill-backdrop'));
    expect(document.querySelectorAll('iframe').length).toBe(1);

    fireEvent.click(screen.getByTestId('plugin-pill-vendor.routerone-workspace-pill'));
    expect(document.querySelector('iframe')).toBe(firstFrame);
  });
});
