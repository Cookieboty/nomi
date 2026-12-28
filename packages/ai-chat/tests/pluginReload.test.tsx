// @vitest-environment happy-dom
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, expect, it, vi } from 'vitest';

import { DynamicBackgroundLayers } from '../src/components/ChatBackground/DynamicBackgroundLayers';
import * as dialogs from '../src/components/ConfirmDialog';
import { PluginSlotHost } from '../src/components/PluginSlots/PluginSlotHost';
import { PluginsTab } from '../src/components/SettingsView/WorkbenchStudio/PluginsTab';
import { PluginStudioTab } from '../src/components/SideWorkspace/PluginStudioTab';
import { sanitizePluginCss } from '../src/components/WorkbenchRuntime/WorkbenchRuntime';
import {
  initPlugins,
  refreshPlugins,
  reloadPlugin,
  withPluginRevision,
  type InstalledPlugin,
} from '../src/services/plugins';
import { DEFAULT_WORKBENCH_STATE, type WorkbenchBackgroundLayer } from '../src/services/workbench';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

let dispose: (() => void) | undefined;
afterEach(() => {
  cleanup();
  dispose?.();
  dispose = undefined;
  resetFakeApi();
  vi.restoreAllMocks();
});

function plugin(id: string): InstalledPlugin {
  return {
    id,
    enabled: true,
    tier: 'sandboxed',
    installedAt: 1,
    grantedAt: 1,
    runtimeRevision: 'initial',
    marketplaceSourceId: 'official',
    manifest: { schemaVersion: 1, id, version: '1.0', name: { en: id } },
    resolvedUISlots: [
      { id: 'tool', slot: 'workbench.widget', title: id, entry: 'index.html', url: 'about:blank' },
    ],
    resolvedStudios: [
      {
        id: 'canvas',
        studioType: 'ui-canvas',
        title: { en: id },
        entry: 'index.html',
        url: 'about:blank',
      },
    ],
  };
}

it('only remounts the replaced plugin and rebinds the open Studio document to a fresh bridge', async () => {
  const board = plugin('test.board');
  const other = plugin('test.other');
  const api = installFakeApi({
    'plugins.list': () => [board, other],
    'plugins.reload': () => {
      board.runtimeRevision = 'reloaded';
      return board;
    },
    'plugins.mountOpen': () => undefined,
    'plugins.mountClose': () => undefined,
  });
  dispose = initPlugins();
  await refreshPlugins();
  render(
    <>
      <DynamicBackgroundLayers
        layers={[
          {
            id: 'bg',
            kind: 'image',
            src: 'plugin://test.board/image.png',
            enabled: true,
          } as WorkbenchBackgroundLayer,
        ]}
      />
      <PluginStudioTab
        pluginId={board.id}
        studioType="ui-canvas"
        docId="doc_A"
        projectId="p1"
        sessionId="s1"
      />
      <PluginSlotHost slot="workbench.widget" />
    </>,
  );
  const frame = (id: string) => screen.getByTestId(`plugin-slot-frame-${id}`);
  const canvas = () => frame('test.board-canvas');
  const first = canvas();
  const image = screen.getByTestId('workbench-bg-layers').querySelector('img');
  expect(image).toBeTruthy();
  const widget = frame('test.board-tool');
  const independent = frame('test.other-tool');
  const mounts = () => api.inputs('plugins.mountOpen') as Array<{ slot: string; mountId: string }>;
  const canvasMounts = () => mounts().filter((m) => m.slot === 'studio');
  async function loadCanvas(n: number) {
    await act(async () => {
      await api.settle();
    });
    if (canvasMounts().length < n) fireEvent.load(canvas());
    await waitFor(() => expect(canvasMounts()).toHaveLength(n));
  }
  await loadCanvas(1);
  const old = canvasMounts()[0]!;
  await act(async () => {
    board.settings = { zoom: 2 };
    await api.emit('plugins.changed', [board, other]);
  });
  expect(canvas()).toBe(first);
  expect(frame('test.board-tool')).toBe(widget);
  await act(async () => {
    await reloadPlugin(board.id);
    await api.emit('plugins.changed', [board, other]);
  });
  expect(canvas()).not.toBe(first);
  expect(screen.getByTestId('workbench-bg-layers').querySelector('img')).not.toBe(image);
  expect(frame('test.board-tool')).not.toBe(widget);
  expect(frame('test.other-tool')).toBe(independent);
  await loadCanvas(2);
  expect(api.inputs('plugins.mountClose')).toContainEqual({ mountId: old.mountId });
  expect(canvasMounts()[1]).toMatchObject({
    runtimeRevision: 'reloaded',
    docId: 'doc_A',
    projectId: 'p1',
    sessionId: 's1',
    studioType: 'ui-canvas',
  });
  expect(canvasMounts()[1]!.mountId).not.toBe(old.mountId);
  const reloaded = canvas();
  await act(async () => {
    await refreshPlugins();
  });
  expect(canvas()).toBe(reloaded);
  expect(canvasMounts()).toHaveLength(2);
});

it('restores a bounded view snapshot only within the same document', async () => {
  const board = plugin('test.view');
  const api = installFakeApi({
    'plugins.list': () => [board],
    'plugins.mountOpen': () => undefined,
    'plugins.mountClose': () => undefined,
  });
  dispose = initPlugins();
  await refreshPlugins();
  function tab(docId: string) {
    return <PluginStudioTab pluginId={board.id} studioType="ui-canvas" docId={docId} />;
  }
  const postMessage = vi.fn();
  vi.spyOn(HTMLIFrameElement.prototype, 'contentWindow', 'get').mockReturnValue({
    postMessage,
  } as unknown as Window);
  function handshake() {
    const frame = screen.getByTestId('plugin-slot-frame-test.view-canvas');
    if (!postMessage.mock.calls.length) fireEvent.load(frame);
    expect(postMessage).toHaveBeenCalledOnce();
    const [data, , ports] = postMessage.mock.calls[0]!;
    postMessage.mockClear();
    return {
      nonce: data.nonce as string,
      state: data.init.viewState,
      port: ports[0] as MessagePort,
    };
  }
  const view = render(tab('docA'));
  const first = handshake();
  const replies: Array<{ id: string; error?: { code: string } }> = [];
  first.port.onmessage = (e) => replies.push(e.data);
  const save = (id: string, params: Record<string, unknown>) =>
    first.port.postMessage({
      jsonrpc: '2.0',
      id,
      nonce: first.nonce,
      method: 'host.saveViewState',
      params,
    });
  save('one', { zoom: 2 });
  save('two', { big: 'x'.repeat(65537) });
  await waitFor(() => expect(replies.find((r) => r.id === 'two')?.error?.code).toBe('BAD_INPUT'));
  await act(async () => {
    await api.emit('plugins.changed', [{ ...board, runtimeRevision: 'two' }]);
  });
  const second = handshake();
  expect(second.state).toEqual({ zoom: 2 });
  view.rerender(tab('docB'));
  const third = handshake();
  expect(third.state).toBeUndefined();
  for (const mount of [first, second, third]) mount.port.close();
});

it('offers marketplace reinstall and replacement, and blocks enabling unverified installs', async () => {
  const board = plugin('test.board');
  const legacy = {
    ...plugin('test.legacy'),
    enabled: false,
    requiresMarketplaceInstall: true,
    marketplaceSourceId: undefined,
  };
  const confirm = vi
    .spyOn(dialogs, 'confirmDialog')
    .mockResolvedValueOnce(false)
    .mockResolvedValue(true);
  const api = installFakeApi({
    'plugins.list': () => [board, legacy],
    'plugins.marketplaceSources': () => [],
    'plugins.marketplaceCatalog': () => ({
      sources: [],
      entries: ['1.0', '2.0'].map((version) => ({
        sourceId: 'official',
        id: board.id,
        name: { en: 'Board' },
        version,
        downloadUrl: 'https://example.org/board',
        sha256: 'f'.repeat(64),
      })),
    }),
    'plugins.installFromMarketplace': ({ version }) => {
      board.runtimeRevision += 'x';
      board.manifest.version = version;
      return board;
    },
  });
  await refreshPlugins();
  render(<PluginsTab wb={DEFAULT_WORKBENCH_STATE} />);
  expect(screen.queryByTestId('plugin-enable-switch-test.legacy')).toBeNull();
  fireEvent.click(screen.getByTestId('workbench-market-refresh'));
  const reinstall = await screen.findByRole('button', { name: /重新安装|Reinstall/i });
  fireEvent.click(reinstall);
  await waitFor(() => expect(confirm).toHaveBeenCalledOnce());
  expect(api.inputs('plugins.installFromMarketplace')).toHaveLength(0);
  fireEvent.click(reinstall);
  const replace = await screen.findByRole('button', {
    name: /更新|Update|替换版本|Replace version/i,
  });
  await waitFor(() => expect(api.inputs('plugins.installFromMarketplace')).toHaveLength(1));
  await waitFor(() => expect(replace.hasAttribute('disabled')).toBe(false));
  fireEvent.click(replace);
  await waitFor(() =>
    expect(api.inputs('plugins.installFromMarketplace')).toEqual([
      { sourceId: 'official', pluginId: board.id, version: '1.0' },
      { sourceId: 'official', pluginId: board.id, version: '2.0' },
    ]),
  );
  await waitFor(() => expect(screen.getByRole('status').textContent).toContain('2.0'));
});

it('appends runtimeRevision query to plugin:// URLs and CSS assets without altering non-plugin URLs', () => {
  expect(withPluginRevision('plugin://demo.pack/ui/index.html', 'rev-1')).toBe(
    'plugin://demo.pack/ui/index.html?rev=rev-1',
  );
  expect(withPluginRevision('plugin://demo.pack/ui/index.html?a=1#top', 'rev 2')).toBe(
    'plugin://demo.pack/ui/index.html?a=1&rev=rev%202#top',
  );
  expect(withPluginRevision('about:blank', 'rev-1')).toBe('about:blank');
  expect(withPluginRevision('workbench-asset://media/bg.png', 'rev-1')).toBe(
    'workbench-asset://media/bg.png',
  );

  const css = `.card { background: url("plugin://demo.pack/bg.png"); mask: url("workbench-asset://media/m.png"); }`;
  const revised = sanitizePluginCss(css, 'rev-9');
  expect(revised).toContain('plugin://demo.pack/bg.png?rev=rev-9');
  expect(revised).toContain('workbench-asset://media/m.png');
  expect(revised).not.toContain('workbench-asset://media/m.png?rev=');
});
