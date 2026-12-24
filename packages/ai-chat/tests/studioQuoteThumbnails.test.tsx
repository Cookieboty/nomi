// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { selectionFill } from '../src/app/useSelectionActions';
import { UserMessage } from '../src/components/Conversation/Messages';
import { MessageInput } from '../src/components/MessageInput';
import { initStudio, resetStudioStoreForTests } from '../src/services/studio';
import {
  resetStudioQuoteThumbnailCacheForTests,
  resolveSafeStudioImagePreview,
} from '../src/services/studioQuoteThumbnails';
import {
  extractStudioQuoteRefs,
  formatStudioQuoteLabel,
  parseStudioQuoteRef,
} from '../src/utils/studioQuoteRef';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({
    state: { messages: [], isLoading: false, streaming: false },
    actions: { stopGeneration: vi.fn(), sendStreamMessage: vi.fn(), askKnowledge: vi.fn() },
  }),
}));

afterEach(() => {
  cleanup();
  resetStudioQuoteThumbnailCacheForTests();
  resetStudioStoreForTests();
  resetFakeApi();
});

function makeItem(
  id: string,
  title: string,
  contentType = 'image',
  thumbnailRef?: string,
  order = 0,
) {
  return {
    id,
    pageId: 'page_1',
    title,
    layout: { x: 0, y: 0, w: 480, h: 300, order, zIndex: 1 },
    contentType,
    payloadRef: `items/${id}.txt`,
    ...(thumbnailRef !== undefined ? { thumbnailRef } : {}),
    currentHash: 'h1',
    baselineHash: 'h1',
    changed: false,
    updatedAt: 1,
  };
}

describe('studioQuoteRef parsing', () => {
  it('parses single item, multi item with brackets/group, itemIds, comments, and whole doc', () => {
    const single = parseStudioQuoteRef({
      source: '空间工坊 · Nomi Desktop 全页面截图',
      text: 'doc: studio://doc/doc_97895022fa4ee596\nitems (1): 输入框 · 更多功能 (s07-more-actions)',
    });
    expect(single).toEqual({
      docId: 'doc_97895022fa4ee596',
      docTitle: 'Nomi Desktop 全页面截图',
      items: [{ id: 's07-more-actions', title: '输入框 · 更多功能' }],
      commentCount: 0,
    });
    expect(formatStudioQuoteLabel(single!)).toBe('输入框 · 更多功能');

    const multi = parseStudioQuoteRef({
      source: 'Studio · Design Review',
      text: [
        'doc: studio://doc/doc_abc',
        'items (3): 创建 Bot（Bot 编排） [弹窗 · v2] (s06-create-bot), Card (draft) [列表] (s07-card), s08-raw (s08-raw)',
        'comments:',
        '- [s06-create-bot] 需要调整间距',
        '- [s07-card] 颜色偏灰',
      ].join('\n'),
    });
    expect(multi).toEqual({
      docId: 'doc_abc',
      docTitle: 'Design Review',
      items: [
        { id: 's06-create-bot', title: '创建 Bot（Bot 编排）' },
        { id: 's07-card', title: 'Card (draft)' },
        { id: 's08-raw' },
      ],
      commentCount: 2,
    });
    expect(formatStudioQuoteLabel(multi!)).toBe('Design Review');

    const byIds = parseStudioQuoteRef({
      source: '产物 · Slides',
      text: 'doc: studio://doc/doc_slides\nitemIds: slide_1, slide_2, ../bad',
    });
    expect(byIds).toEqual({
      docId: 'doc_slides',
      docTitle: 'Slides',
      items: [{ id: 'slide_1' }, { id: 'slide_2' }],
      commentCount: 0,
    });

    const wholeDoc = parseStudioQuoteRef({
      source: '产物 · 视觉审查',
      text: 'doc: studio://doc/doc_whole (ui-canvas)',
    });
    expect(wholeDoc).toEqual({
      docId: 'doc_whole',
      docTitle: '视觉审查',
      items: [],
      commentCount: 0,
    });
    expect(formatStudioQuoteLabel(wholeDoc!)).toBe('视觉审查');
  });

  it('rejects invalid docIds, ordinary quotes, and skips fenced code blocks', () => {
    expect(parseStudioQuoteRef({ source: 's', text: 'doc: studio://doc/../escape' })).toBeNull();
    expect(parseStudioQuoteRef({ source: 's', text: 'ordinary quoted text' })).toBeNull();

    const md = [
      '```md',
      '> [!quote] 空间工坊 · Fake',
      '> doc: studio://doc/doc_in_code',
      '```',
      '',
      '> [!quote] 空间工坊 · Real',
      '> doc: studio://doc/doc_real',
      '> items (1): 首页 (s01-home)',
    ].join('\n');
    const extracted = extractStudioQuoteRefs(md);
    expect(extracted).toHaveLength(1);
    expect(extracted[0]!.docId).toBe('doc_real');
  });
});

describe('resolveSafeStudioImagePreview', () => {
  it('allows same-doc studio-asset, assets/, chat-asset/images, data:image, and inline svg', () => {
    installFakeApi({});
    const docId = 'doc_1';

    expect(
      resolveSafeStudioImagePreview(
        docId,
        makeItem('i1', 'A', 'image', 'studio-asset://doc_1/assets/a.png'),
      )?.src,
    ).toBe('studio-asset://doc_1/assets/a.png');

    expect(
      resolveSafeStudioImagePreview(docId, makeItem('i2', 'B', 'image'), 'assets/b.png')?.src,
    ).toBe('studio-asset://doc_1/assets/b.png');

    expect(
      resolveSafeStudioImagePreview(
        docId,
        makeItem('i3', 'C', 'image'),
        'chat-asset://images/c.png',
      )?.src,
    ).toBe('chat-asset://images/c.png');

    expect(
      resolveSafeStudioImagePreview(
        docId,
        makeItem('i4', 'D', 'image'),
        'data:image/png;base64,iVBORw0KGgo=',
      )?.src,
    ).toBe('data:image/png;base64,iVBORw0KGgo=');

    expect(
      resolveSafeStudioImagePreview(
        docId,
        makeItem('i5', 'Svg', 'svg'),
        '<svg xmlns="http://www.w3.org/2000/svg"><rect width="1" height="1"/></svg>',
      )?.src,
    ).toContain('data:image/svg+xml;charset=utf-8,');
  });

  it('rejects cross-doc refs, traversal, non-image types, and unsafe schemes', () => {
    installFakeApi({});
    const docId = 'doc_1';

    expect(
      resolveSafeStudioImagePreview(
        docId,
        makeItem('x1', 'Cross', 'image', 'studio-asset://other_doc/assets/a.png'),
      ),
    ).toBeNull();
    expect(
      resolveSafeStudioImagePreview(docId, makeItem('x2', 'Trav', 'image'), 'assets/../secret.png'),
    ).toBeNull();
    expect(
      resolveSafeStudioImagePreview(
        docId,
        makeItem('x3', 'EncTrav', 'image', 'studio-asset://doc_1/assets/%2e%2e/secret.png'),
      ),
    ).toBeNull();
    expect(
      resolveSafeStudioImagePreview(
        docId,
        makeItem('x4', 'Http', 'image'),
        'https://evil.com/a.png',
      ),
    ).toBeNull();
    expect(
      resolveSafeStudioImagePreview(docId, makeItem('x5', 'File', 'image'), 'file:///etc/passwd'),
    ).toBeNull();
    expect(
      resolveSafeStudioImagePreview(docId, makeItem('x6', 'Js', 'image'), 'javascript:alert(1)'),
    ).toBeNull();
    expect(
      resolveSafeStudioImagePreview(docId, makeItem('x7', 'Html', 'html'), '<div>hi</div>'),
    ).toBeNull();
  });
});

describe('ComposerReferenceLinks studio thumbnails', () => {
  it('renders single thumbnail card with title, source, and opens lightbox on click', async () => {
    const fake = installFakeApi({
      'studio.getItems': () => [
        {
          item: makeItem(
            's07-more-actions',
            '输入框 · 更多功能',
            'image',
            'studio-asset://doc_97895022fa4ee596/assets/s07-more-actions.png',
          ),
          payload: 'studio-asset://doc_97895022fa4ee596/assets/s07-more-actions.png',
          annotations: [],
        },
      ],
    });

    const fillText = selectionFill({
      source: '空间工坊 · Nomi Desktop 全页面截图',
      text: 'doc: studio://doc/doc_97895022fa4ee596\nitems (1): 输入框 · 更多功能 (s07-more-actions)',
    });

    const r = render(<MessageInput onSend={vi.fn()} fill={null} />);
    r.rerender(<MessageInput onSend={vi.fn()} fill={{ text: fillText, nonce: 1 }} />);

    await waitFor(() => {
      expect(screen.getByTestId('composer-quote-thumb')).toBeTruthy();
    });
    expect(fake.inputs('studio.getItems')).toContainEqual({
      docId: 'doc_97895022fa4ee596',
      itemIds: ['s07-more-actions'],
    });
    const chip = screen.getByTestId('composer-quote-chip');
    expect(chip.getAttribute('data-has-thumbs')).toBe('true');
    expect(chip.textContent).toContain('输入框 · 更多功能');
    expect(chip.textContent).toContain('Nomi Desktop 全页面截图');

    const img = chip.querySelector('img') as HTMLImageElement;
    expect(img.getAttribute('src')).toBe(
      'studio-asset://doc_97895022fa4ee596/assets/s07-more-actions.png',
    );

    fireEvent.click(screen.getByTestId('composer-quote-thumb'));
    const lightbox = await screen.findByTestId('composer-quote-lightbox');
    expect(lightbox).toBeTruthy();
    fireEvent.click(screen.getByTestId('image-lightbox-close'));
    await waitFor(() => {
      expect(screen.queryByTestId('composer-quote-lightbox')).toBeNull();
    });
  });

  it('caps visible multi-image thumbs at 6, shows +N button, and switches images in lightbox', async () => {
    const count = 8;
    const items = Array.from({ length: count }, (_, i) => ({
      item: makeItem(
        `itm_${i}`,
        `页面 ${i + 1}`,
        'image',
        `studio-asset://doc_multi/assets/itm_${i}.png`,
        i,
      ),
      payload: `studio-asset://doc_multi/assets/itm_${i}.png`,
      annotations: [],
    }));
    installFakeApi({
      'studio.getItems': () => items,
    });

    const summary = items.map((x) => `${x.item.title} (${x.item.id})`).join(', ');
    const fillText = selectionFill({
      source: '空间工坊 · 多图审查',
      text: `doc: studio://doc/doc_multi\nitems (${count}): ${summary}`,
    });

    const r = render(<MessageInput onSend={vi.fn()} fill={null} />);
    r.rerender(<MessageInput onSend={vi.fn()} fill={{ text: fillText, nonce: 1 }} />);

    await waitFor(() => {
      expect(screen.getAllByTestId('composer-quote-thumb')).toHaveLength(6);
    });
    const moreBtn = screen.getByTestId('composer-quote-thumb-more');
    expect(moreBtn.textContent).toBe('+2');

    fireEvent.click(moreBtn);
    const lightbox = await screen.findByTestId('composer-quote-lightbox');
    expect(lightbox.textContent).toContain('7 / 8');
    fireEvent.click(screen.getByTestId('image-lightbox-next'));
    expect(lightbox.textContent).toContain('8 / 8');
  });

  it('loads first 4 cover thumbnails via studio.getDoc for whole-doc references', async () => {
    const docItems: Record<string, ReturnType<typeof makeItem>> = {};
    const payloads: Record<string, string> = {};
    for (let i = 0; i < 6; i++) {
      const id = `p_${i}`;
      docItems[id] = makeItem(
        id,
        `封面 ${i + 1}`,
        'image',
        `studio-asset://doc_cover/assets/${id}.png`,
        i,
      );
      payloads[id] = `studio-asset://doc_cover/assets/${id}.png`;
    }
    const fake = installFakeApi({
      'studio.getDoc': () => ({
        document: {
          id: 'doc_cover',
          studioType: 'ui-canvas',
          title: 'Cover Board',
          pages: [{ id: 'page_1', title: 'Page 1', order: 0 }],
          items: docItems,
          edges: [],
          annotations: [],
          headRevision: 1,
          createdAt: 1,
          updatedAt: 1,
        },
        payloads,
      }),
    });

    const fillText = selectionFill({
      source: '产物 · Cover Board',
      text: 'doc: studio://doc/doc_cover (ui-canvas)',
    });
    const r = render(<MessageInput onSend={vi.fn()} fill={null} />);
    r.rerender(<MessageInput onSend={vi.fn()} fill={{ text: fillText, nonce: 1 }} />);

    await waitFor(() => {
      expect(screen.getAllByTestId('composer-quote-thumb')).toHaveLength(4);
    });
    expect(fake.inputs('studio.getDoc')).toContainEqual({
      docId: 'doc_cover',
      includePayloads: true,
    });
  });

  it('shows readable fallback label for non-image items without rendering thumbnails', async () => {
    installFakeApi({
      'studio.getItems': () => [
        {
          item: makeItem('n1', '需求说明', 'markdown'),
          payload: '# hello',
          annotations: [],
        },
      ],
    });

    const fillText = selectionFill({
      source: '空间工坊 · 文档集',
      text: 'doc: studio://doc/doc_text\nitems (1): 需求说明 (n1)',
    });
    const r = render(<MessageInput onSend={vi.fn()} fill={null} />);
    r.rerender(<MessageInput onSend={vi.fn()} fill={{ text: fillText, nonce: 1 }} />);

    const chip = await screen.findByTestId('composer-quote-chip');
    expect(chip.textContent).toBe('需求说明');
    expect(screen.queryByTestId('composer-quote-thumb')).toBeNull();
  });

  it('invalidates cached thumbnails when studio.docChanged arrives', async () => {
    let rev = 1;
    const fake = installFakeApi({
      'studio.summary': () => ({ byProject: {}, bySession: {}, totalDocs: 1 }),
      'studio.getItems': () => [
        {
          item: makeItem(
            's1',
            rev === 1 ? '旧图' : '新图',
            'image',
            `studio-asset://doc_live/assets/v${rev}.png`,
          ),
          payload: `studio-asset://doc_live/assets/v${rev}.png`,
          annotations: [],
        },
      ],
    });
    const stop = initStudio();

    const fillText = selectionFill({
      source: '空间工坊 · Live Board',
      text: 'doc: studio://doc/doc_live\nitems (1): 节点 (s1)',
    });
    const r = render(<MessageInput onSend={vi.fn()} fill={null} />);
    r.rerender(<MessageInput onSend={vi.fn()} fill={{ text: fillText, nonce: 1 }} />);

    await waitFor(() => {
      const img = screen
        .getByTestId('composer-quote-thumb')
        .querySelector('img') as HTMLImageElement;
      expect(img.getAttribute('src')).toBe('studio-asset://doc_live/assets/v1.png');
    });

    rev = 2;
    await fake.emit('studio.docChanged', {
      docId: 'doc_live',
      studioType: 'ui-canvas',
      revision: 2,
      reason: 'upsert',
      updatedItemIds: ['s1'],
    });

    await waitFor(() => {
      const img = screen
        .getByTestId('composer-quote-thumb')
        .querySelector('img') as HTMLImageElement;
      expect(img.getAttribute('src')).toBe('studio-asset://doc_live/assets/v2.png');
    });
    stop();
  });
});

describe('UserMessage studio quote thumbnails', () => {
  it('renders thumbnails above user bubble for studio://doc/ quotes and opens lightbox', async () => {
    installFakeApi({
      'studio.getItems': () => [
        {
          item: makeItem(
            's07-more-actions',
            '输入框 · 更多功能',
            'image',
            'studio-asset://doc_97895022fa4ee596/assets/s07-more-actions.png',
          ),
          payload: 'studio-asset://doc_97895022fa4ee596/assets/s07-more-actions.png',
          annotations: [],
        },
      ],
    });

    render(
      <UserMessage
        message={{
          id: 'm1',
          role: 'user',
          text: '> [!quote] 空间工坊 · Nomi Desktop\n> doc: studio://doc/doc_97895022fa4ee596\n> items (1): 输入框 · 更多功能 (s07-more-actions)\n\n帮我调整这里',
          at: Date.now(),
        }}
        canEdit={false}
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId('msg-quote-thumbs')).toBeTruthy();
    });
    const thumb = screen.getByTestId('msg-quote-thumb');
    expect((thumb.querySelector('img') as HTMLImageElement).getAttribute('src')).toBe(
      'studio-asset://doc_97895022fa4ee596/assets/s07-more-actions.png',
    );
    fireEvent.click(thumb);
    expect(await screen.findByTestId('msg-quote-lightbox')).toBeTruthy();
  });

  it('does not call studio RPCs for ordinary user messages', () => {
    const fake = installFakeApi({
      'studio.getItems': () => [],
      'studio.getDoc': () => null,
    });

    render(
      <UserMessage
        message={{
          id: 'm2',
          role: 'user',
          text: '普通用户消息，没有任何引用',
          at: Date.now(),
        }}
        canEdit={false}
      />,
    );

    expect(screen.queryByTestId('msg-quote-thumbs')).toBeNull();
    expect(fake.inputs('studio.getItems')).toHaveLength(0);
    expect(fake.inputs('studio.getDoc')).toHaveLength(0);
  });
});
