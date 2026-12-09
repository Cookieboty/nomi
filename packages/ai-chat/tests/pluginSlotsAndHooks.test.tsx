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
import { HooksTab } from '../src/components/SettingsView/WorkbenchStudio/HooksTab';
import { initHooks } from '../src/services/hooks';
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
    expect(trace.textContent).toContain('[H] hello world');
  });

  it('hosts a newly contributed statusbar.item slot as a sandboxed iframe', async () => {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'acme.status',
          enabled: true,
          tier: 'sandboxed',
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
});
