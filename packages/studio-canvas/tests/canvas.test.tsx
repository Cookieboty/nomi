// @vitest-environment happy-dom
// @ts-expect-error studio-canvas tsconfig intentionally limits types to vite/client
import fs from 'node:fs';
// @ts-expect-error studio-canvas tsconfig intentionally limits types to vite/client
import path from 'node:path';
// @ts-expect-error studio-canvas tsconfig intentionally limits types to vite/client
import { fileURLToPath } from 'node:url';

import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { App } from '../src/App';
import { createHostBridge, createStandaloneDemoBridge } from '../src/bridge';
import { exportCanvasToSvg } from '../src/exportSvg';
import type { StudioDocView } from '../src/types';

afterEach(() => {
  cleanup();
});

function createSampleView(): StudioDocView {
  return {
    document: {
      id: 'doc_canvas_1',
      studioType: 'ui-canvas',
      title: 'Product Board',
      pages: [{ id: 'page_1', title: 'Main', order: 0 }],
      items: {
        itm_note: {
          id: 'itm_note',
          pageId: 'page_1',
          title: 'Login Flow Note',
          contentType: 'custom-json',
          payloadRef: 'items/itm_note.json',
          currentHash: 'h2',
          baselineHash: 'h1',
          changed: true,
          layout: { x: 80, y: 100, w: 220, h: 160, order: 0, zIndex: 1 },
          updatedAt: 1000,
        },
        itm_html: {
          id: 'itm_html',
          pageId: 'page_1',
          title: 'Sign In Screen',
          contentType: 'html',
          payloadRef: 'items/itm_html.html',
          currentHash: 'h1',
          baselineHash: 'h1',
          changed: false,
          layout: { x: 360, y: 100, w: 320, h: 240, order: 1, zIndex: 2 },
          updatedAt: 1000,
        },
      },
      edges: [{ id: 'e1', fromItemId: 'itm_note', toItemId: 'itm_html', kind: 'flow' }],
      annotations: [
        {
          id: 'ann_1',
          itemId: 'itm_html',
          author: 'user',
          anchor: { xPct: 0.4, yPct: 0.3 },
          body: 'Make CTA contrast stronger',
          status: 'open',
          replies: [],
          createdAt: 1000,
          updatedAt: 1000,
        },
      ],
      headRevision: 2,
      createdAt: 500,
      updatedAt: 1000,
    },
    payloads: {
      itm_note: JSON.stringify({
        kind: 'sticky',
        text: 'User clicks <Sign In>',
        fill: '#fef3c7',
        stroke: '#f59e0b',
        textColor: '#451a03',
      }),
      itm_html: '<button>Sign In</button>',
    },
  };
}

describe('studio-canvas exportSvg', () => {
  it('escapes XML characters and includes shapes, frames, and edges', () => {
    const svg = exportCanvasToSvg(createSampleView(), 'page_1');
    expect(svg).toContain('<svg ');
    expect(svg).toContain('User clicks &lt;Sign In&gt;');
    expect(svg).toContain('Sign In Screen');
    expect(svg).toContain('<line ');
  });
});

describe('studio-canvas bridge handshake & interactive flows', () => {
  it('connects via MessageChannel handshake, renders HTML frame in sandbox="", creates notes, comments, attaches, and exports SVG', async () => {
    const sample = createSampleView();
    const rpcCalls: Array<{ method: string; params: unknown }> = [];

    const channel = new MessageChannel();
    channel.port1.onmessage = (ev: MessageEvent) => {
      const req = ev.data as { id: string; method: string; params?: Record<string, unknown> };
      rpcCalls.push({ method: req.method, params: req.params });

      let result: unknown = { ok: true };
      if (req.method === 'studio.getDoc') {
        result = structuredClone(sample);
      } else if (req.method === 'kv.get') {
        result = { found: false };
      } else if (req.method === 'studio.upsertItems') {
        const items = (req.params?.items ?? []) as Array<Record<string, unknown>>;
        const newId = 'itm_new_1';
        sample.document.items[newId] = {
          id: newId,
          pageId: 'page_1',
          title: String(items[0]?.title ?? 'Note'),
          contentType: 'custom-json',
          payloadRef: 'items/itm_new_1.json',
          currentHash: 'hx',
          baselineHash: 'hx',
          changed: false,
          layout: items[0]?.layout as StudioDocView['document']['items'][string]['layout'],
          updatedAt: 2000,
        };
        if (sample.payloads) {
          sample.payloads[newId] = String(items[0]?.payload ?? '{}');
        }
        result = { document: structuredClone(sample.document), updatedItemIds: [newId] };
      } else if (req.method === 'studio.addComment') {
        sample.document.annotations.push({
          id: 'ann_new',
          itemId: String(req.params?.itemId),
          author: 'plugin:nomi.studio.canvas',
          body: String(req.params?.body),
          status: 'open',
          replies: [],
          createdAt: 2000,
          updatedAt: 2000,
        });
      }

      channel.port1.postMessage({
        jsonrpc: '2.0',
        id: req.id,
        result,
      });
    };
    channel.port1.start?.();

    const { connectNomiHost } = await import('@nomi-ai/plugin-sdk/client');
    const clientPromise = connectNomiHost({ handshakeTimeoutMs: 2000 });

    window.dispatchEvent(
      new MessageEvent('message', {
        data: {
          type: 'nomi:bridge-handshake',
          mountId: 'm_1',
          nonce: 'n_1',
          init: {
            slot: 'studio',
            id: 'main-canvas',
            pluginId: 'nomi.studio.canvas',
            locale: 'zh-CN',
            themeVars: {},
            settings: {},
            context: { docId: 'doc_canvas_1', studioType: 'ui-canvas' },
          },
        },
        ports: [channel.port2],
      }),
    );

    const client = await clientPromise;
    const bridge = createHostBridge(client);

    render(<App bridge={bridge} />);

    await waitFor(() => expect(screen.getByTestId('canvas-node-itm_note')).toBeTruthy());
    const iframe = screen
      .getByTestId('canvas-frame-itm_html')
      .querySelector('iframe') as HTMLIFrameElement;
    expect(iframe).toBeTruthy();
    expect(iframe.getAttribute('sandbox')).toBe('');

    // 大纲筛选：「有改动」应仅保留 itm_note
    fireEvent.click(screen.getByTestId('toggle-outline'));
    expect(screen.getByTestId('outline-drawer')).toBeTruthy();
    fireEvent.click(screen.getByTestId('outline-filter-changed'));
    expect(screen.getByTestId('outline-item-itm_note')).toBeTruthy();
    expect(screen.queryByTestId('outline-item-itm_html')).toBeNull();
    fireEvent.click(screen.getByTestId('outline-filter-all'));

    // 工具栏新建便签触发 studio.upsertItems
    fireEvent.click(screen.getByTestId('tool-sticky'));
    fireEvent.pointerDown(screen.getByTestId('canvas-viewport'), {
      button: 0,
      clientX: 200,
      clientY: 200,
    });
    await waitFor(() => expect(rpcCalls.some((c) => c.method === 'studio.upsertItems')).toBe(true));

    // 选中并引用到对话触发 chat.attachContext
    fireEvent.pointerDown(screen.getByTestId('canvas-node-itm_note'), { button: 0 });

    // 修饰键快捷键保护：Cmd/Ctrl+C 不应切到批注工具，Cmd/Ctrl+Backspace 不应触发删除确认
    fireEvent.keyDown(window, { key: 'c', ctrlKey: true });
    expect(screen.getByTestId('tool-comment').getAttribute('aria-pressed')).toBe('false');
    fireEvent.keyDown(window, { key: 'Backspace', metaKey: true });
    expect(rpcCalls.some((c) => c.method === 'ui.confirm')).toBe(false);

    fireEvent.click(screen.getByTestId('btn-attach-chat'));
    await waitFor(() => expect(rpcCalls.some((c) => c.method === 'chat.attachContext')).toBe(true));

    // 批注抽屉新增评论触发 studio.addComment
    fireEvent.click(screen.getByTestId('toggle-comments'));
    fireEvent.change(screen.getByTestId('comment-draft-input'), {
      target: { value: '调整配色对比度' },
    });
    fireEvent.click(screen.getByTestId('comment-submit-btn'));
    await waitFor(() => expect(rpcCalls.some((c) => c.method === 'studio.addComment')).toBe(true));

    // 导出 SVG 触发 export.saveFile
    fireEvent.click(screen.getByTestId('btn-export-menu'));
    fireEvent.click(screen.getByTestId('export-svg'));
    await waitFor(() => expect(rpcCalls.some((c) => c.method === 'export.saveFile')).toBe(true));

    // 缩放至 < 35% 验证 HTML 帧 LOD 降级（先测底部缩小按钮，再测 Ctrl+Wheel）
    const zoomOutBtn = screen.getByTestId('btn-zoom-out');
    for (let i = 0; i < 6; i += 1) {
      fireEvent.click(zoomOutBtn);
    }
    await waitFor(() => {
      const pct = Number.parseInt(screen.getByTestId('btn-reset-zoom').textContent ?? '100', 10);
      expect(pct).toBeLessThan(35);
      expect(screen.getByTestId('canvas-frame-lod-itm_html')).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId('btn-reset-zoom'));
    expect(screen.getByTestId('btn-reset-zoom').textContent).toBe('100%');

    const zoomCtrl = screen.getByTestId('canvas-viewport');
    for (let i = 0; i < 11; i += 1) {
      const ev = new WheelEvent('wheel', { bubbles: true, cancelable: true, deltaY: 100 });
      Object.defineProperty(ev, 'ctrlKey', { value: true });
      fireEvent(zoomCtrl, ev);
    }
    await waitFor(() => expect(screen.getByTestId('canvas-frame-lod-itm_html')).toBeTruthy());

    await act(async () => {
      bridge.dispose();
    });
  });

  it('renders image items via bridge.readAssetDataUrl and svg items as data URL img', async () => {
    const baseBridge = createStandaloneDemoBridge('doc_media');
    const resolvedUrl = 'data:image/png;base64,iVBORw0KGgo=';
    const readAssetDataUrl = vi.fn(async (_docId: string, ref: string) =>
      ref === 'studio-asset://doc_media/assets/shot.png' ? resolvedUrl : null,
    );
    const view = createSampleView();
    view.document.id = 'doc_media';
    view.document.items = {
      itm_img: {
        id: 'itm_img',
        pageId: 'page_1',
        title: 'Desktop Shot',
        contentType: 'image',
        payloadRef: 'items/itm_img.txt',
        currentHash: 'hi',
        baselineHash: 'hi',
        changed: false,
        layout: { x: 40, y: 40, w: 300, h: 200, order: 0, zIndex: 1 },
        updatedAt: Date.now(),
      },
      itm_svg: {
        id: 'itm_svg',
        pageId: 'page_1',
        title: 'Vector Card',
        contentType: 'svg',
        payloadRef: 'items/itm_svg.svg',
        currentHash: 'hs',
        baselineHash: 'hs',
        changed: false,
        layout: { x: 380, y: 40, w: 200, h: 160, order: 1, zIndex: 2 },
        updatedAt: Date.now(),
      },
    };
    view.payloads = {
      itm_img: 'studio-asset://doc_media/assets/shot.png',
      itm_svg:
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>',
    };
    const bridge = {
      ...baseBridge,
      docId: 'doc_media',
      getDoc: async () => structuredClone(view),
      readAssetDataUrl,
    };

    render(<App bridge={bridge} />);
    await waitFor(() => {
      const img = screen.getByTestId('canvas-frame-img-itm_img') as HTMLImageElement;
      expect(img.getAttribute('src')).toBe(resolvedUrl);
    });
    expect(readAssetDataUrl).toHaveBeenCalledWith(
      'doc_media',
      'studio-asset://doc_media/assets/shot.png',
    );
    const svgImg = screen.getByTestId('canvas-frame-img-itm_svg') as HTMLImageElement;
    expect(svgImg.getAttribute('src')).toContain('data:image/svg+xml;charset=utf-8,');
  });

  it('produces a self-contained single-file dist/ui/index.html when built', () => {
    const here = path.dirname(fileURLToPath(import.meta.url));
    const indexPath = path.resolve(here, '../dist/ui/index.html');
    if (!fs.existsSync(indexPath)) return;
    const html = fs.readFileSync(indexPath, 'utf8');
    expect(html).toContain('<script type="module">');
    expect(html).toContain('<style>');
    expect(html).not.toMatch(/(?:src|href)=["']\.\/assets\//i);
  });
});
