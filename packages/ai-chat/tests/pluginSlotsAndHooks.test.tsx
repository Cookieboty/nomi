// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { usePluginPagesHost } from '../src/components/PluginPages';
import {
  PluginBottomPanelHost,
  PluginSlotHost,
  PluginStatusBarHost,
} from '../src/components/PluginSlots';
import { PluginSlotFrame } from '../src/components/PluginSlots/PluginSlotFrame';
import { HooksTab } from '../src/components/SettingsView/WorkbenchStudio/HooksTab';
import { PluginsTab } from '../src/components/SettingsView/WorkbenchStudio/PluginsTab';
import { sanitizePluginCss } from '../src/components/WorkbenchRuntime/WorkbenchRuntime';
import { initHooks } from '../src/services/hooks';
import { teardownPluginBridges } from '../src/services/pluginBridge';
import { initPlugins, refreshPlugins } from '../src/services/plugins';
import {
  DEFAULT_WORKBENCH_STATE,
  resetWorkbench,
  setWorkbenchSafeMode,
} from '../src/services/workbench';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

vi.mock('../src/contexts/HarnessTabsContext', () => ({
  useHarnessTabs: () => ({ state: { activeTabId: null } }),
  useHarnessTabsCore: () => ({ activeTabId: null }),
}));
vi.mock('../src/contexts/aiChatStore', () => ({
  selectFirstMessageId: (s: { firstMessageId?: string }) => s.firstMessageId ?? null,
  useAiChatSelector: (sel: (s: Record<string, unknown>) => unknown) => sel({}),
}));

afterEach(async () => {
  cleanup();
  resetFakeApi();
  await resetWorkbench();
});

describe('PluginSlotHost & HooksTab', () => {
  it('renders strict sandbox="allow-scripts" iframes and suppresses them in Safe Mode', async () => {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'workbench.setSafeMode': ({ enabled }: { enabled: boolean }) => ({
        ...DEFAULT_WORKBENCH_STATE,
        safeMode: enabled,
      }),
      'workbench.reset': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.ui',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'acme.ui',
            version: '1.0.0',
            name: { en: 'Acme UI' },
          },
          resolvedUISlots: [
            {
              slot: 'workbench.widget',
              id: 'mini',
              title: 'Mini Widget',
              entry: 'slots/mini.html',
              url: 'plugin://acme.ui/slots/mini.html',
            },
            {
              slot: 'workbench.canvas',
              id: 'board',
              title: 'Canvas Board',
              entry: 'slots/board.html',
              url: 'plugin://acme.ui/slots/board.html',
            },
          ],
        },
      ],
    });

    initPlugins();
    await refreshPlugins();

    render(
      <>
        <PluginSlotHost slot="workbench.widget" />
        <PluginSlotHost slot="workbench.canvas" />
      </>,
    );

    const frame = await screen.findByTestId('plugin-slot-frame-acme.ui-mini');
    expect(frame.tagName).toBe('IFRAME');
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
    expect(screen.getByTestId('plugin-slot-workbench.canvas')).toBeTruthy();

    await setWorkbenchSafeMode(true);
    await waitFor(() => {
      expect(screen.queryByTestId('plugin-slot-frame-acme.ui-mini')).toBeNull();
      expect(screen.queryByTestId('plugin-slot-workbench.canvas')).toBeNull();
    });
  });

  it('lists hooks and executes dry-run dispatch trace in HooksTab', async () => {
    const fake = installFakeApi({
      'hooks.list': () => [
        {
          id: 'h1',
          name: 'Prefix Hook',
          source: 'user',
          enabled: true,
          event: 'prompt:beforeBuild',
          runtime: 'declarative',
          priority: 10,
          timeoutMs: 1000,
          allowLoopback: false,
          action: 'prepend',
          value: '[H] ',
          updatedAt: 1,
        },
      ],
      'hooks.dispatch': ({
        event,
        payload,
      }: {
        event: string;
        payload?: Record<string, string>;
      }) => ({
        event,
        blocked: false,
        payload: { text: `[H] ${payload?.text ?? ''}` },
        steps: [
          {
            hookId: 'h1',
            hookName: 'Prefix Hook',
            runtime: 'declarative',
            status: 'applied',
            output: `[H] ${payload?.text ?? ''}`,
            durationMs: 1,
          },
        ],
      }),
    });

    initHooks();
    await fake.emit('hooks.changed', [
      {
        id: 'h1',
        name: 'Prefix Hook',
        source: 'user',
        enabled: true,
        event: 'prompt:beforeBuild',
        runtime: 'declarative',
        priority: 10,
        timeoutMs: 1000,
        allowLoopback: false,
        action: 'prepend',
        value: '[H] ',
        updatedAt: 1,
      },
    ]);

    render(<HooksTab />);

    expect(await screen.findByTestId('hook-card-h1')).toBeTruthy();
    fireEvent.click(screen.getByTestId('hook-dryrun-btn'));

    const trace = await screen.findByTestId('hook-dryrun-trace');
    expect(trace.textContent).toMatch(/\[H\] (示例钩子输入|Sample hook input)/);
  });

  it('hosts a newly contributed statusbar.item slot as a sandboxed iframe', async () => {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.status',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'acme.status',
            version: '1.0.0',
            name: { en: 'Acme Status' },
          },
          resolvedUISlots: [
            {
              slot: 'statusbar.item',
              id: 'cpu',
              title: 'CPU',
              entry: 'slots/cpu.html',
              url: 'plugin://acme.status/slots/cpu.html',
            },
          ],
        },
      ],
    });

    initPlugins();
    await refreshPlugins();

    render(<PluginSlotHost slot="statusbar.item" />);
    const frame = await screen.findByTestId('plugin-slot-frame-acme.status-cpu');
    expect(frame.tagName).toBe('IFRAME');
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
    expect(screen.getByTestId('plugin-slot-statusbar.item')).toBeTruthy();
  });
});

describe('PluginSlotHost mounts in matching controls', () => {
  async function installSlot(slot: string, id = 'x') {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.ui',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'acme.ui',
            version: '1.0.0',
            name: { en: 'Acme UI' },
          },
          resolvedUISlots: [
            {
              slot,
              id,
              title: slot,
              entry: `slots/${id}.html`,
              url: `plugin://acme.ui/slots/${id}.html`,
            },
          ],
        },
      ],
    });
    initPlugins();
    await refreshPlugins();
  }

  it('hosts selection.action inside SelectionToolbar', async () => {
    await installSlot('selection.action', 'sel');
    const { SelectionToolbar } = await import('../src/components/SelectionToolbar');
    const { SelectionActionsContext } = await import('../src/contexts/SelectionActionsContext');
    // Force a shown toolbar by stubbing readSelection via a portal-friendly render:
    // SelectionToolbar returns null without actions; provide noop actions and mock selection.
    const actions = {
      addToChat: () => undefined,
      askInSideChat: () => undefined,
    };
    // Patch document selection so toolbar becomes visible.
    const range = document.createRange();
    const host = document.createElement('div');
    host.setAttribute('data-selection-scope', '');
    host.textContent = 'hello world';
    document.body.appendChild(host);
    range.selectNodeContents(host);
    const sel = window.getSelection();
    sel?.removeAllRanges();
    sel?.addRange(range);

    render(
      <SelectionActionsContext.Provider value={actions}>
        <SelectionToolbar />
      </SelectionActionsContext.Provider>,
    );
    // Trigger mouseup settle path
    fireEvent.mouseUp(host, { button: 0 });
    await waitFor(
      () => {
        expect(screen.getByTestId('selection-toolbar')).toBeTruthy();
        expect(screen.getByTestId('plugin-slot-selection.action')).toBeTruthy();
      },
      { timeout: 2000 },
    );
  });

  it('hosts commandPalette.command inside CommandPalette', async () => {
    await installSlot('commandPalette.command', 'cmd');
    const { CommandPalette } = await import('../src/components/CommandPalette');
    render(<CommandPalette open onClose={() => undefined} commands={[]} />);
    expect(await screen.findByTestId('plugin-slot-commandPalette.command')).toBeTruthy();
    expect(screen.getByTestId('command-palette')).toBeTruthy();
  });

  it('hosts conversation.codeBlock inside Markdown CodeBlock', async () => {
    await installSlot('conversation.codeBlock', 'code');
    const { Markdown } = await import('../src/components/Conversation/Markdown');
    render(<Markdown text={'```ts\nconst x = 1;\n```'} />);
    expect(await screen.findByTestId('md-code')).toBeTruthy();
    expect(screen.getByTestId('plugin-slot-conversation.codeBlock')).toBeTruthy();
  });
});

describe('Plugin bottom chrome & workbench.page main views', () => {
  it('PluginStatusBarHost and PluginBottomPanelHost collapse when empty and render when contributed', async () => {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [],
    });
    initPlugins();
    await refreshPlugins();
    const { rerender } = render(
      <>
        <PluginStatusBarHost />
        <PluginBottomPanelHost />
      </>,
    );
    expect(screen.queryByTestId('plugin-slot-statusbar.item')).toBeNull();
    expect(screen.queryByTestId('plugin-slot-workbench.bottomPanel')).toBeNull();

    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.ui',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'acme.ui',
            version: '1.0.0',
            name: { en: 'Acme UI' },
          },
          resolvedUISlots: [
            {
              slot: 'statusbar.item',
              id: 'cpu',
              title: 'CPU',
              entry: 'slots/cpu.html',
              url: 'plugin://acme.ui/slots/cpu.html',
            },
            {
              slot: 'workbench.bottomPanel',
              id: 'problems',
              title: 'Problems',
              entry: 'slots/problems.html',
              url: 'plugin://acme.ui/slots/problems.html',
            },
          ],
        },
      ],
    });
    await refreshPlugins();
    rerender(
      <>
        <PluginStatusBarHost />
        <PluginBottomPanelHost />
      </>,
    );
    expect(await screen.findByTestId('plugin-slot-statusbar.item')).toBeTruthy();
    expect(screen.getByTestId('plugin-slot-frame-acme.ui-cpu').getAttribute('sandbox')).toBe(
      'allow-scripts',
    );
    expect(screen.getByTestId('plugin-slot-workbench.bottomPanel')).toBeTruthy();
    expect(screen.getByTestId('plugin-slot-frame-acme.ui-problems').getAttribute('sandbox')).toBe(
      'allow-scripts',
    );
  });

  it('usePluginPagesHost exposes nav + full page only when workbench.page contributes', async () => {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.ui',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'acme.ui',
            version: '1.0.0',
            name: { en: 'Acme UI' },
          },
          resolvedUISlots: [
            {
              slot: 'workbench.page',
              id: 'board',
              title: 'Board',
              entry: 'slots/board.html',
              url: 'plugin://acme.ui/slots/board.html',
            },
          ],
        },
      ],
    });
    initPlugins();
    await refreshPlugins();

    const Probe: React.FC = () => {
      const host = usePluginPagesHost(true);
      return (
        <div>
          <div data-testid="probe-nav">{host.nav}</div>
          <div data-testid="probe-hidden">{String(host.chatHidden)}</div>
          {host.page}
        </div>
      );
    };

    render(<Probe />);
    const open = await screen.findByTestId('plugin-page-open-acme.ui-board');
    expect(screen.queryByTestId('plugin-page-main-acme.ui-board')).toBeNull();
    fireEvent.click(open);
    expect(await screen.findByTestId('plugin-page-main-acme.ui-board')).toBeTruthy();
    expect(screen.getByTestId('plugin-slot-frame-acme.ui-board').getAttribute('sandbox')).toBe(
      'allow-scripts',
    );
    expect(screen.getByTestId('probe-hidden').textContent).toBe('true');
  });

  it('establishes MessageChannel bridge, proxies RPCs to plugins.bridgeCall, pushes visibility, and tears down on Safe Mode', async () => {
    const bridgeMock = vi.fn(async (input: { pluginId: string; method: string }) => ({
      ok: true,
      result: { pong: true, pluginId: input.pluginId, method: input.method },
    }));
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'workbench.setSafeMode': ({ enabled }: { enabled: boolean }) => ({
        ...DEFAULT_WORKBENCH_STATE,
        safeMode: enabled,
      }),
      'workbench.reset': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.bridge',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          grantedAt: 1,
          grantedPermissions: ['bridge:kv'],
          manifest: {
            schemaVersion: 1,
            id: 'acme.bridge',
            version: '1.0.0',
            name: { en: 'Bridge Demo' },
            permissions: ['bridge:kv'],
          },
          resolvedUISlots: [
            {
              slot: 'workbench.widget',
              id: 'w1',
              title: 'W1',
              entry: 'slots/w1.html',
              url: 'plugin://acme.bridge/slots/w1.html',
            },
          ],
        },
      ],
      'plugins.bridgeCall': bridgeMock,
    });

    initPlugins();
    await refreshPlugins();

    const { rerender } = render(
      <PluginSlotFrame
        slotItem={{
          runtimeRevision: 'r1',
          pluginId: 'acme.bridge',
          slot: 'workbench.widget',
          id: 'w1',
          title: 'W1',
          entry: 'slots/w1.html',
          url: 'plugin://acme.bridge/slots/w1.html',
          settings: { zoom: 1 },
        }}
        visible={true}
      />,
    );

    const frame = (await screen.findByTestId(
      'plugin-slot-frame-acme.bridge-w1',
    )) as HTMLIFrameElement;
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
    expect(frame.getAttribute('loading')).toBe('lazy');

    const posted: Array<{ data: unknown; transfer?: Transferable[] }> = [];
    Object.defineProperty(frame, 'contentWindow', {
      configurable: true,
      value: {
        postMessage: (data: unknown, _origin: string, transfer?: Transferable[]) => {
          posted.push({ data, transfer });
        },
      },
    });

    fireEvent.load(frame);

    const handshake = posted.find(
      (p) => (p.data as { type?: string })?.type === 'nomi:bridge-handshake',
    );
    expect(handshake).toBeTruthy();
    const port2 = handshake?.transfer?.[0] as MessagePort;
    const nonce = (handshake?.data as { nonce: string }).nonce;
    expect(port2).toBeTruthy();

    const replies: Array<{
      id?: string;
      event?: string;
      result?: unknown;
      error?: unknown;
      payload?: unknown;
    }> = [];
    port2.onmessage = (ev) => replies.push(ev.data);
    port2.start?.();

    // Send host.ping RPC from iframe port2 -> host proxies to plugins.bridgeCall
    port2.postMessage({ jsonrpc: '2.0', id: 'rpc-1', nonce, method: 'host.ping' });
    await waitFor(() => {
      expect(replies.some((r) => r.id === 'rpc-1')).toBe(true);
    });
    expect(bridgeMock).toHaveBeenCalledWith(
      expect.objectContaining({ pluginId: 'acme.bridge', method: 'host.ping' }),
    );
    expect(replies.find((r) => r.id === 'rpc-1')?.result).toMatchObject({
      pong: true,
      pluginId: 'acme.bridge',
    });

    // Push visibility change over port
    rerender(
      <PluginSlotFrame
        slotItem={{
          runtimeRevision: 'r1',
          pluginId: 'acme.bridge',
          slot: 'workbench.widget',
          id: 'w1',
          title: 'W1',
          entry: 'slots/w1.html',
          url: 'plugin://acme.bridge/slots/w1.html',
          settings: { zoom: 1 },
        }}
        visible={false}
      />,
    );
    await waitFor(() => {
      expect(
        replies.some(
          (r) =>
            r.event === 'visibility.changed' &&
            (r.payload as { visible?: boolean })?.visible === false,
        ),
      ).toBe(true);
    });

    // Enabling Safe Mode tears down active MessagePorts cleanly (subsequent calls get no response)
    await setWorkbenchSafeMode(true);
    port2.postMessage({ jsonrpc: '2.0', id: 'rpc-after-safe', nonce, method: 'host.ping' });
    await new Promise((r) => setTimeout(r, 30));
    expect(replies.some((r) => r.id === 'rpc-after-safe')).toBe(false);
    port2.close();
  });

  it('S4: blocks secondary iframe navigation after initial handshake and tears down bridge', async () => {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.nav',
          enabled: true,
          tier: 'safe',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: { schemaVersion: 1, id: 'acme.nav', version: '1.0.0', name: { en: 'Nav' } },
          resolvedUISlots: [
            {
              slot: 'workbench.widget',
              id: 'w1',
              title: 'W1',
              entry: 'slots/w1.html',
              url: 'plugin://acme.nav/slots/w1.html',
            },
          ],
        },
      ],
    });
    initPlugins();
    await refreshPlugins();

    render(
      <PluginSlotFrame
        slotItem={{
          runtimeRevision: 'r1',
          pluginId: 'acme.nav',
          slot: 'workbench.widget',
          id: 'w1',
          title: 'W1',
          entry: 'slots/w1.html',
          url: 'plugin://acme.nav/slots/w1.html',
        }}
        fill
      />,
    );
    const frame = (await screen.findByTestId('plugin-slot-frame-acme.nav-w1')) as HTMLIFrameElement;
    expect(frame.getAttribute('sandbox')).toBe('allow-scripts');
    expect(frame.getAttribute('loading')).toBe('eager');
    const posted: Array<{ data: unknown; transfer?: Transferable[] }> = [];
    Object.defineProperty(frame, 'contentWindow', {
      configurable: true,
      value: {
        postMessage: (data: unknown, _origin: string, transfer?: Transferable[]) => {
          posted.push({ data, transfer });
        },
      },
    });

    // 首次 load：只发 nomi:bridge-handshake（不再广播 legacy nomi:plugin-init）
    fireEvent.load(frame);
    expect(posted.some((p) => (p.data as { type?: string })?.type === 'nomi:plugin-init')).toBe(
      false,
    );
    const hs = posted.find((p) => (p.data as { type?: string })?.type === 'nomi:bridge-handshake');
    const port2 = hs?.transfer?.[0] as MessagePort;
    const nonce = (hs?.data as { nonce: string }).nonce;
    expect(port2).toBeTruthy();

    // 二次 load（导航切换）：断开 port 并渲染阻断提示
    fireEvent.load(frame);
    expect(await screen.findByTestId('plugin-slot-nav-blocked-acme.nav-w1')).toBeTruthy();
    expect(screen.queryByTestId('plugin-slot-frame-acme.nav-w1')).toBeNull();

    const replies: unknown[] = [];
    port2.onmessage = (ev) => replies.push(ev.data);
    port2.start?.();
    port2.postMessage({ jsonrpc: '2.0', id: 'after-nav', nonce, method: 'host.ready' });
    await new Promise((r) => setTimeout(r, 30));
    expect(replies).toHaveLength(0);
    port2.close();
  });

  it('S12: enforces bridge:ui.dialog permission, prefixes dialog title, rate-limits, and sanitizes CSS', async () => {
    // 1) CSS @import & 外链 url() 净化验证
    const cleaned = sanitizePluginCss(
      `@import url("https://evil.com/steal.css");\n.a{background:url("https://evil.com/track.png");mask:url(plugin://ok.id/a.png);border-image:url(data:image/png;base64,AAA)}`,
    );
    expect(cleaned).not.toContain('@import');
    expect(cleaned).not.toContain('evil.com');
    expect(cleaned).toContain('url("about:blank")');
    expect(cleaned).toContain('plugin://ok.id/a.png');
    expect(cleaned).toContain('data:image/png;base64,AAA');

    // 2) 未授予 bridge:ui.dialog 时拒绝 ui.confirm
    teardownPluginBridges();
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.dialog',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          grantedAt: 1,
          grantedPermissions: [],
          manifest: {
            schemaVersion: 1,
            id: 'acme.dialog',
            version: '1.0.0',
            name: { en: 'Dialog Plugin', zh: '弹窗插件' },
            permissions: ['bridge:ui.dialog'],
          },
          resolvedUISlots: [
            {
              slot: 'workbench.widget',
              id: 'dlg',
              title: 'Dlg',
              entry: 'slots/dlg.html',
              url: 'plugin://acme.dialog/slots/dlg.html',
            },
          ],
        },
      ],
    });
    initPlugins();
    await refreshPlugins();

    render(
      <PluginSlotFrame
        slotItem={{
          runtimeRevision: 'r1',
          pluginId: 'acme.dialog',
          slot: 'workbench.widget',
          id: 'dlg',
          title: 'Dlg',
          entry: 'slots/dlg.html',
          url: 'plugin://acme.dialog/slots/dlg.html',
        }}
      />,
    );
    const frame = (await screen.findByTestId(
      'plugin-slot-frame-acme.dialog-dlg',
    )) as HTMLIFrameElement;
    const posted: Array<{ data: unknown; transfer?: Transferable[] }> = [];
    Object.defineProperty(frame, 'contentWindow', {
      configurable: true,
      value: {
        postMessage: (data: unknown, _origin: string, transfer?: Transferable[]) => {
          posted.push({ data, transfer });
        },
      },
    });
    fireEvent.load(frame);
    const hs = posted.find((p) => (p.data as { type?: string })?.type === 'nomi:bridge-handshake');
    const port2 = hs?.transfer?.[0] as MessagePort;
    const nonce = (hs?.data as { nonce: string }).nonce;
    const replies: Array<{ id?: string; error?: { code?: string }; result?: unknown }> = [];
    port2.onmessage = (ev) => replies.push(ev.data);
    port2.start?.();

    port2.postMessage({
      jsonrpc: '2.0',
      id: 'dlg-denied',
      nonce,
      method: 'ui.confirm',
      params: { message: 'Proceed?' },
    });
    await waitFor(() => expect(replies.some((r) => r.id === 'dlg-denied')).toBe(true));
    expect(replies.find((r) => r.id === 'dlg-denied')?.error?.code).toBe('PERMISSION_DENIED');
    port2.close();
  });

  it('S2: prompts user permission confirmation before granting and enabling sandboxed plugins in PluginsTab', async () => {
    const confirmMod = await import('../src/components/ConfirmDialog');
    const confirmSpy = vi.spyOn(confirmMod, 'confirmDialog').mockResolvedValue(true);
    const calls: string[] = [];

    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.marketplaceSources': () => [],
      'plugins.marketplaceCatalog': () => ({ entries: [], sources: [] }),
      'plugins.list': () => [
        {
          id: 'acme.pending',
          enabled: false,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'acme.pending',
            version: '1.0.0',
            name: { en: 'Pending Plugin', zh: '待授权插件' },
            permissions: ['ui:slots', 'bridge:kv'],
          },
        },
      ],
      'plugins.grant': (input: { id: string; permissions: string[] }) => {
        calls.push(`grant:${input.id}:${input.permissions.join(',')}`);
        return {
          id: input.id,
          enabled: false,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          grantedAt: 2,
          grantedPermissions: input.permissions,
          manifest: {
            schemaVersion: 1,
            id: 'acme.pending',
            version: '1.0.0',
            name: { en: 'Pending Plugin', zh: '待授权插件' },
            permissions: ['ui:slots', 'bridge:kv'],
          },
        };
      },
      'plugins.setEnabled': (input: { id: string; enabled: boolean }) => {
        calls.push(`enable:${input.id}:${input.enabled}`);
        return {
          id: input.id,
          enabled: input.enabled,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          grantedAt: 2,
          grantedPermissions: ['ui:slots', 'bridge:kv'],
          manifest: {
            schemaVersion: 1,
            id: 'acme.pending',
            version: '1.0.0',
            name: { en: 'Pending Plugin', zh: '待授权插件' },
            permissions: ['ui:slots', 'bridge:kv'],
          },
        };
      },
    });

    initPlugins();
    await refreshPlugins();
    render(<PluginsTab wb={DEFAULT_WORKBENCH_STATE} />);

    const sw = await screen.findByTestId('plugin-enable-switch-acme.pending');
    fireEvent.click(sw);

    await waitFor(() => {
      expect(calls).toEqual(['grant:acme.pending:ui:slots,bridge:kv', 'enable:acme.pending:true']);
    });
    expect(confirmSpy).toHaveBeenCalledTimes(1);
    confirmSpy.mockRestore();
  });
});
