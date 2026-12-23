// @vitest-environment happy-dom
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { AssetLibraryPage } from '../src/components/AssetLibrary/AssetLibraryPage';
import { ArtifactsTab } from '../src/components/SideWorkspace/ArtifactsTab';
import { ArtifactLibraryProvider, LIBRARY_ID } from '../src/contexts/ArtifactLibrary';
import { SelectionActionsContext } from '../src/contexts/SelectionActionsContext';
import { normalizeArtifactSessionId, studioTypeToArtifactKind } from '../src/services/artifacts';
import { refreshPlugins } from '../src/services/plugins';
import { initStudio, resetStudioStoreForTests } from '../src/services/studio';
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
vi.mock('../src/components/ConfirmDialog', () => import('./helpers/confirmViaWindow'));

afterEach(() => {
  cleanup();
  resetStudioStoreForTests();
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

describe('ArtifactsTab session-bound panel', () => {
  const host = {
    active: true,
    sessionId: 's1',
    market: false,
    openMarket: vi.fn(),
    openLibrary: vi.fn(),
    leave: vi.fn(),
    toast: vi.fn(),
  };
  it('does not enumerate documents or images with the library disabled', async () => {
    const fake = installFakeApi({ 'plugins.list': () => [] });
    await refreshPlugins();
    render(
      <ArtifactLibraryProvider {...host}>
        <ArtifactsTab sessionId="nomi:s1" />
      </ArtifactLibraryProvider>,
    );
    await act(() => fake.settle());
    expect(fake.inputs('studio.listDocs')).toHaveLength(0);
    expect(fake.inputs('chatAssets.list')).toHaveLength(0);
    expect(screen.queryByTestId('artifacts-grid')).toBeNull();
  });
  it('lists studio artifacts and images bound to session, inspects revisions and attaches to chat', async () => {
    const addToChat = vi.fn();
    let currentHeading = '{"heading":"Q4 业务回顾"}';
    const fake = installFakeApi({
      'studio.summary': () => ({ byProject: {}, bySession: {}, totalDocs: 1 }),
      'plugins.list': () => [
        { id: LIBRARY_ID, builtin: true, enabled: true, manifest: { name: { en: 'Library' } } },
      ],
      'studio.listDocs': (filter?: { sessionId?: string }) => {
        if (filter?.sessionId === 's1') {
          return [
            {
              id: 'doc_ppt_1',
              studioType: 'slides-ppt',
              title: 'Q4 汇报 PPT',
              sessionId: 's1',
              pageCount: 1,
              itemCount: 3,
              changedCount: 1,
              openComments: 1,
              headRevision: 2,
              updatedAt: 2000,
            },
          ];
        }
        return [];
      },
      'chatAssets.list': () => [
        {
          file: 'nomi-s1.png',
          url: 'chat-asset://images/nomi-s1.png',
          source: 'nomi',
          createdAt: 1500,
          bytes: 100,
          prompt: '会话1封面图',
          conversationId: 's1',
          projectId: 'proj_1',
          category: 'illustration',
          tags: [],
        },
        {
          file: 'nomi-s2.png',
          url: 'chat-asset://images/nomi-s2.png',
          source: 'nomi',
          createdAt: 1600,
          bytes: 100,
          prompt: '会话2图片不应出现',
          conversationId: 's2',
          projectId: 'proj_2',
          category: 'illustration',
          tags: [],
        },
      ],
      'studio.getDoc': () => ({
        document: {
          id: 'doc_ppt_1',
          studioType: 'slides-ppt',
          title: 'Q4 汇报 PPT',
          sessionId: 's1',
          pages: [{ id: 'p1', title: '封面', order: 0 }],
          items: {
            slide_1: {
              id: 'slide_1',
              pageId: 'p1',
              title: '第一页：核心结论',
              layout: { x: 0, y: 0, w: 960, h: 540, order: 0, zIndex: 1 },
              contentType: 'slide-json',
              payloadRef: 'items/slide_1.json',
              currentHash: 'h2',
              baselineHash: 'h1',
              changed: true,
              updatedAt: 2000,
            },
          },
          edges: [],
          annotations: [
            {
              id: 'ann_1',
              itemId: 'slide_1',
              author: 'user',
              body: '把标题改得更简洁',
              status: 'open',
              replies: [],
              createdAt: 1900,
              updatedAt: 1900,
            },
          ],
          headRevision: 2,
          createdAt: 1000,
          updatedAt: 2000,
        },
        payloads: {
          slide_1: currentHeading,
        },
      }),
      'studio.listRevisions': () => [
        {
          revision: 2,
          author: 'agent',
          summary: '更新第一页数据',
          timestamp: 2000,
          affectedItemIds: ['slide_1'],
        },
        { revision: 1, author: 'user', summary: '初始化', timestamp: 1000, affectedItemIds: [] },
      ],
      'studio.restoreRevision': () => ({ id: 'doc_ppt_1', headRevision: 3 }),
      'studio.createDoc': (input: { studioType: string; title: string; sessionId?: string }) => ({
        id: 'doc_new_doc',
        studioType: input.studioType,
        title: input.title,
        sessionId: input.sessionId,
        pages: [],
        items: {},
        edges: [],
        annotations: [],
        headRevision: 1,
        createdAt: 3000,
        updatedAt: 3000,
      }),
    });

    const stopStudio = initStudio();
    await refreshPlugins();
    render(
      <SelectionActionsContext.Provider value={{ addToChat, askInSideChat: vi.fn() }}>
        <ArtifactLibraryProvider {...host} projectId="proj_1">
          <ArtifactsTab sessionId="nomi:s1" projectId="proj_1" />
        </ArtifactLibraryProvider>
      </SelectionActionsContext.Provider>,
    );
    await act(() => fake.settle());

    // 仅展示当前会话 s1 的产物（过滤掉 s2 图片）
    expect(screen.getByTestId('artifact-card-doc_ppt_1')).toBeTruthy();
    expect(screen.getByTestId('artifact-card-nomi-s1.png')).toBeTruthy();
    expect(screen.queryByTestId('artifact-card-nomi-s2.png')).toBeNull();

    // 切到「当前项目」范围：应包含同项目的图片，排除其他项目图片
    fireEvent.click(screen.getByTestId('artifacts-scope-project'));
    await act(() => fake.settle());
    expect(screen.getByTestId('artifact-card-nomi-s1.png')).toBeTruthy();
    expect(screen.queryByTestId('artifact-card-nomi-s2.png')).toBeNull();
    fireEvent.click(screen.getByTestId('artifacts-scope-session'));
    await act(() => fake.settle());

    // 形态筛选：只看 PPT
    fireEvent.click(screen.getByTestId('artifacts-kind-slides'));
    expect(screen.getByTestId('artifact-card-doc_ppt_1')).toBeTruthy();
    expect(screen.queryByTestId('artifact-card-nomi-s1.png')).toBeNull();
    fireEvent.click(screen.getByTestId('artifacts-kind-all'));

    // 打开内置检视器，查看内容、版本历史并恢复、引用到对话
    fireEvent.click(screen.getByTestId('artifact-inspect-doc_ppt_1'));
    await waitFor(() => expect(screen.getByTestId('artifact-item-slide_1')).toBeTruthy());
    expect(screen.getByText('{"heading":"Q4 业务回顾"}')).toBeTruthy();
    expect(screen.getByText('把标题改得更简洁')).toBeTruthy();

    // 检视页停留期间收到 studio.docChanged 应自动刷新文档内容
    currentHeading = '{"heading":"Q4 最终版结论"}';
    await fake.emit('studio.docChanged', {
      docId: 'doc_ppt_1',
      studioType: 'slides-ppt',
      revision: 3,
      reason: 'agent-upsert',
    });
    await waitFor(() => expect(screen.getByText('{"heading":"Q4 最终版结论"}')).toBeTruthy());

    fireEvent.click(screen.getByTestId('artifacts-toggle-revisions'));
    expect(screen.getByTestId('artifacts-revisions-panel')).toBeTruthy();

    (window as unknown as { confirm: unknown }).confirm = vi.fn(() => true);
    fireEvent.click(screen.getByTestId('artifacts-restore-1'));
    await waitFor(() =>
      expect(fake.inputs('studio.restoreRevision')).toEqual([
        { docId: 'doc_ppt_1', revision: 1, author: 'user' },
      ]),
    );

    fireEvent.click(screen.getByTestId('artifacts-attach-chat'));
    expect(addToChat).toHaveBeenCalledWith(
      expect.objectContaining({
        text: 'doc: studio://doc/doc_ppt_1 (slides-ppt)',
      }),
    );

    // 已有产物仍可以查看，未启用编辑器时不提供空白文件。
    fireEvent.click(screen.getByTestId('artifacts-back-list'));
    expect(screen.queryByTestId('artifacts-new-button')).toBeNull();
    expect(fake.inputs('studio.createDoc')).toHaveLength(0);
    stopStudio();
  });
});

describe('AssetLibraryPage multi-kind vault upgrade', () => {
  it('renders studio documents alongside generated images and triggers onOpenStudioDoc', async () => {
    const onOpenStudioDoc = vi.fn();
    const fake = installFakeApi({
      'chatAssets.list': () => [
        {
          file: 'nomi-1.png',
          url: 'chat-asset://images/nomi-1.png',
          source: 'nomi',
          createdAt: 1000,
          bytes: 50,
          category: 'other',
          tags: [],
        },
      ],
      'studio.listDocs': () => [
        {
          id: 'doc_canvas_1',
          studioType: 'ui-canvas',
          title: '产品白板',
          pageCount: 1,
          itemCount: 4,
          changedCount: 0,
          openComments: 0,
          headRevision: 1,
          updatedAt: 2000,
        },
      ],
      'studio.deleteDoc': () => null,
    });

    render(<AssetLibraryPage active onBack={vi.fn()} onOpenStudioDoc={onOpenStudioDoc} />);
    await act(() => fake.settle());

    expect(fake.inputs('chatAssets.list')).toHaveLength(1);
    expect(screen.getByTestId('vault-kind-bar')).toBeTruthy();
    expect(screen.getByTestId('vault-studio-doc_canvas_1')).toBeTruthy();
    expect(screen.getByTestId('asset-nomi-1.png')).toBeTruthy();

    // 搜索关键词应同时更新主类型标签计数（核心类型标签保持可见并更新为 0）
    fireEvent.change(screen.getByTestId('asset-search'), { target: { value: 'nomi-1' } });
    expect(screen.getByTestId('vault-kind-all').textContent).toContain('1');
    expect(screen.getByTestId('vault-kind-doc').textContent).toContain('0');
    expect(screen.getByTestId('vault-kind-canvas').textContent).toContain('0');
    expect(screen.getByTestId('vault-kind-image').textContent).toContain('1');
    fireEvent.change(screen.getByTestId('asset-search'), { target: { value: '' } });

    fireEvent.click(screen.getByTestId('vault-kind-canvas'));
    expect(screen.getByTestId('vault-studio-doc_canvas_1')).toBeTruthy();
    expect(screen.queryByTestId('asset-nomi-1.png')).toBeNull();

    fireEvent.click(screen.getByTestId('vault-studio-doc_canvas_1'));
    expect(onOpenStudioDoc).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'doc_canvas_1', title: '产品白板' }),
    );

    // 删除 Studio 文档：确认后调用 studio.deleteDoc
    (window as unknown as { confirm: unknown }).confirm = vi.fn(() => true);
    fireEvent.click(screen.getByTestId('vault-delete-doc_canvas_1'));
    await waitFor(() =>
      expect(fake.inputs('studio.deleteDoc')).toEqual([{ docId: 'doc_canvas_1' }]),
    );
  });
});
