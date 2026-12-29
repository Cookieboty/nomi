// @vitest-environment happy-dom
import { t } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { DocumentTab } from '../src/components/SideWorkspace/DocumentTab';
import { ArtifactLibraryProvider, LIBRARY_ID } from '../src/contexts/ArtifactLibrary';
import {
  normalizeArtifactSessionId,
  resolveArtifactSessionId,
  studioTypeToArtifactKind,
} from '../src/services/artifacts';
import { refreshPlugins } from '../src/services/plugins';
import { resetStudioStoreForTests } from '../src/services/studio';
import {
  ARTIFACTS_SIDE_TAB,
  EMPTY_SIDE_TABS,
  openArtifactsTab,
  parseSideTabs,
  resolveActive,
  sideTabItems,
} from '../src/utils/sideTabs';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(async () => {
  cleanup();
  resetStudioStoreForTests();
  installFakeApi({ 'plugins.list': () => [] });
  await refreshPlugins();
  resetFakeApi();
});

describe('artifacts helpers & sideTabs state', () => {
  it('maps studio types to artifact kinds and normalizes sessionId', () => {
    expect(studioTypeToArtifactKind('ui-canvas')).toBe('canvas');
    expect(studioTypeToArtifactKind('slides-ppt')).toBe('slides');
    expect(studioTypeToArtifactKind('rich-doc')).toBe('doc');
    expect(studioTypeToArtifactKind('web-artifact')).toBe('web');
    expect(studioTypeToArtifactKind('sheet-table')).toBe('sheet');
    expect(studioTypeToArtifactKind('unknown-x')).toBe('other');

    expect(normalizeArtifactSessionId('nomi:conv-123')).toBe('conv-123');
    expect(normalizeArtifactSessionId('conv-123')).toBe('conv-123');
    expect(normalizeArtifactSessionId('  ')).toBe('');
  });

  it('resolves artifact sessionId across CLI mirrors, tabs, and Nomi sessions', () => {
    const store = {
      list: () => [
        { id: 'conv_tab', tabId: 't-1', backend: 'codex', cliSessionId: 'cli-1' },
        { id: 'conv_cli', tabId: 't-old', backend: 'codex', cliSessionId: 'cli-2' },
      ],
    };
    expect(
      resolveArtifactSessionId({
        store,
        cliTab: { id: 't-1', backend: 'codex', cliSessionId: 'cli-1' },
      }),
    ).toBe('conv_tab');
    expect(
      resolveArtifactSessionId({
        store,
        cliTab: { id: 't-new', backend: 'codex', cliSessionId: 'cli-2' },
      }),
    ).toBe('conv_cli');
    expect(
      resolveArtifactSessionId({
        store,
        cliTab: { id: 't-missing', backend: 'codex', cliSessionId: null },
      }),
    ).toBe('tab:t-missing');
    expect(
      resolveArtifactSessionId({
        store,
        sessionKey: 'cli:codex:cli-2',
      }),
    ).toBe('conv_cli');
    expect(
      resolveArtifactSessionId({
        store,
        sessionKey: 'nomi:conv_nomi_1',
      }),
    ).toBe('conv_nomi_1');
  });

  it('opens and persists artifacts tab uniquely in sideTabs', () => {
    const s1 = openArtifactsTab(EMPTY_SIDE_TABS, { docId: 'doc_1', kindFilter: 'slides' });
    expect(resolveActive(s1, false)).toBe(ARTIFACTS_SIDE_TAB);
    expect(sideTabItems(s1).some((x) => x.kind === 'artifacts')).toBe(true);

    const s2 = openArtifactsTab(s1, { docId: 'doc_2' });
    expect(s2.pages).toHaveLength(1);
    expect(s2.pages[0]).toMatchObject({ kind: 'artifacts', docId: 'doc_2' });

    const roundtrip = parseSideTabs(JSON.parse(JSON.stringify(s2)));
    expect(roundtrip?.pages).toHaveLength(1);
    expect(roundtrip?.pages[0]).toMatchObject({ kind: 'artifacts', docId: 'doc_2' });
  });
});

describe('DocumentTab lightweight preview & session list', () => {
  it('shows marketplace entry when no docId is selected and library plugin is not installed', async () => {
    const openMarket = vi.fn();
    const openLibrary = vi.fn();
    installFakeApi({
      'plugins.list': () => [],
      'studio.listDocs': () => [],
    });
    await refreshPlugins();
    render(
      <ArtifactLibraryProvider
        active
        sessionId="s1"
        market={false}
        openMarket={openMarket}
        openLibrary={openLibrary}
        leave={vi.fn()}
        toast={vi.fn()}
      >
        <DocumentTab sessionId="s1" />
      </ArtifactLibraryProvider>,
    );
    const btn = await screen.findByText(t('ui.session-workspace.studio-install-from-market'));
    fireEvent.click(btn);
    expect(openMarket).toHaveBeenCalled();
    expect(openLibrary).not.toHaveBeenCalled();
  });

  it('shows open library button when no artifacts exist and library plugin is enabled', async () => {
    const openMarket = vi.fn();
    const openLibrary = vi.fn();
    installFakeApi({
      'plugins.list': () => [
        {
          id: LIBRARY_ID,
          enabled: true,
          runtimeRevision: 'r1',
          installedAt: 1,
          grantedAt: 1,
          grantedPermissions: ['bridge:artifacts.read'],
          manifest: {
            schemaVersion: 1,
            id: LIBRARY_ID,
            version: '1.0.0',
            name: { en: 'Artifact Library' },
          },
          resolvedUISlots: [
            {
              id: 'vault',
              slot: 'workbench.page',
              title: { en: 'Library' },
              entry: 'index.html',
              url: `plugin://${LIBRARY_ID}/index.html`,
            },
          ],
        },
      ],
      'studio.listDocs': () => [],
    });
    await refreshPlugins();
    render(
      <ArtifactLibraryProvider
        active
        sessionId="s1"
        market={false}
        openMarket={openMarket}
        openLibrary={openLibrary}
        leave={vi.fn()}
        toast={vi.fn()}
      >
        <DocumentTab sessionId="s1" />
      </ArtifactLibraryProvider>,
    );
    const btn = await screen.findByText(t('ui.media.artifact-open'));
    fireEvent.click(btn);
    expect(openLibrary).toHaveBeenCalled();
    expect(openMarket).not.toHaveBeenCalled();
  });

  it('renders session artifact list, inspects markdown and multi-item studio docs, and returns to list', async () => {
    const openPluginStudio = vi.fn();
    const openMarket = vi.fn();
    const docs = [
      {
        id: 'doc_md_1',
        studioType: 'markdown',
        title: 'Design Notes',
        sessionId: 'conv_cli_1',
        pageCount: 1,
        itemCount: 1,
        changedCount: 0,
        openComments: 0,
        contentVersion: 2,
        headRevision: 2,
        updatedAt: 2000,
      },
      {
        id: 'doc_canvas_1',
        studioType: 'ui-canvas',
        title: 'Channel Console',
        sessionId: 'conv_cli_1',
        pageCount: 1,
        itemCount: 8,
        changedCount: 2,
        openComments: 1,
        headRevision: 4,
        updatedAt: 3000,
      },
    ];
    installFakeApi({
      'plugins.list': () => [],
      'studio.listDocs': ({ sessionId }) => (sessionId === 'conv_cli_1' ? docs : []),
      'studio.getDoc': ({ docId }) => {
        if (docId === 'doc_md_1') {
          return {
            document: {
              id: 'doc_md_1',
              studioType: 'markdown',
              title: 'Design Notes',
              items: {},
              contentVersion: 2,
              headRevision: 2,
            },
            payloads: { body: 'Palette details' },
          };
        }
        return {
          document: {
            id: 'doc_canvas_1',
            studioType: 'ui-canvas',
            title: 'Channel Console',
            headRevision: 4,
            items: {
              frame_1: {
                id: 'frame_1',
                pageId: 'page_1',
                title: 'Dark Console',
                layout: { x: 0, y: 0, w: 800, h: 600, order: 0, zIndex: 0 },
                contentType: 'html',
                payloadRef: 'frame_1.html',
                currentHash: 'h1',
                baselineHash: 'h0',
                changed: true,
                updatedAt: 3000,
              },
            },
            annotations: [
              {
                id: 'ann_1',
                itemId: 'frame_1',
                author: 'user',
                body: 'Increase border contrast',
                status: 'open',
                replies: [],
                createdAt: 3000,
                updatedAt: 3000,
              },
            ],
          },
          payloads: { frame_1: '<div class="console">Dark UI</div>' },
        };
      },
      'studio.listRevisions': () => [{ revision: 1, contentVersion: 1 }],
    });
    await refreshPlugins();

    render(
      <ArtifactLibraryProvider
        active
        sessionId="conv_nomi_other"
        market={false}
        openMarket={openMarket}
        openLibrary={vi.fn()}
        leave={vi.fn()}
        toast={vi.fn()}
      >
        <DocumentTab sessionId="conv_cli_1" onOpenPluginStudio={openPluginStudio} />
      </ArtifactLibraryProvider>,
    );

    await screen.findByTestId('artifacts-session-list');
    expect(screen.queryByText(t('ui.session-workspace.artifacts-empty'))).toBeNull();
    expect(screen.getByTestId('artifact-card-doc_md_1')).toBeTruthy();
    expect(screen.getByTestId('artifact-card-doc_canvas_1')).toBeTruthy();

    // 点击 markdown 产物查看正文，返回列表回到 2 份产物
    fireEvent.click(screen.getByTestId('artifact-inspect-doc_md_1'));
    await screen.findByText('Palette details');
    fireEvent.click(screen.getByText(t('ui.session-workspace.artifacts-back')));
    await screen.findByTestId('artifacts-session-list');

    // 未安装对应工坊插件时检视 ui-canvas 仍显示条目载荷与市场引导
    fireEvent.click(screen.getByTestId('artifact-inspect-doc_canvas_1'));
    await screen.findByTestId('artifact-item-frame_1');
    expect(screen.getByText('<div class="console">Dark UI</div>')).toBeTruthy();
    expect(screen.getByText('Increase border contrast')).toBeTruthy();
    fireEvent.click(screen.getByText(t('ui.session-workspace.studio-install-from-market')));
    expect(openMarket).toHaveBeenCalled();

    // 启用对应工坊插件后可直接打开编辑器
    installFakeApi({
      'plugins.list': () => [
        {
          id: 'nomi.canvas',
          enabled: true,
          runtimeRevision: 'r1',
          installedAt: 1,
          grantedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'nomi.canvas',
            version: '1.0.0',
            name: { en: 'Canvas' },
          },
          resolvedStudios: [
            {
              pluginId: 'nomi.canvas',
              studioType: 'ui-canvas',
              id: 'canvas',
              title: { en: 'UI Canvas' },
              entry: 'index.html',
              url: 'plugin://nomi.canvas/index.html',
            },
          ],
        },
      ],
      'studio.listDocs': () => docs,
      'studio.getDoc': () => ({
        document: {
          id: 'doc_canvas_1',
          studioType: 'ui-canvas',
          title: 'Channel Console',
          headRevision: 4,
          items: {},
          annotations: [],
        },
        payloads: {},
      }),
      'studio.listRevisions': () => [],
    });
    await refreshPlugins();

    await waitFor(() => expect(screen.getByTestId('document-preview-open-studio')).toBeTruthy());
    fireEvent.click(screen.getByTestId('document-preview-open-studio'));
    expect(openPluginStudio).toHaveBeenCalledWith({
      pluginId: 'nomi.canvas',
      studioType: 'ui-canvas',
      docId: 'doc_canvas_1',
      title: 'Channel Console',
    });
  });

  it('renders Markdown preview directly when docId is provided', async () => {
    installFakeApi({
      'studio.getDoc': () => ({
        document: { id: 'doc_md', title: 'Summary', items: {}, contentVersion: 1 },
        payloads: { body: 'Hello Markdown' },
      }),
      'studio.listRevisions': () => [{ contentVersion: 1 }],
    });
    render(
      <ArtifactLibraryProvider
        active
        sessionId="s1"
        market={false}
        openMarket={vi.fn()}
        openLibrary={vi.fn()}
        leave={vi.fn()}
        toast={vi.fn()}
      >
        <DocumentTab docId="doc_md" />
      </ArtifactLibraryProvider>,
    );
    await screen.findByText('Hello Markdown');
  });
});
