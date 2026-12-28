// @vitest-environment happy-dom
/** 图片查看器（ImageViewer）：从聊天消息或搜索打开后的查看、切换分类、标签与删除 */
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import React, { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ImageViewer, type AssetItem } from '../src/components/AssetLibrary/ImageViewer';

import { installFakeApi, resetFakeApi, type FakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/components/ConfirmDialog', () => import('./helpers/confirmViaWindow'));

const items: AssetItem[] = [
  {
    file: 'nomi-b.png',
    url: 'chat-asset://images/nomi-b.png',
    source: 'nomi',
    createdAt: 1_700_000_100_000,
    bytes: 10,
    model: 'amux/openai/gpt-image-2',
    prompt: 'a red fox',
    aspect: '3:2',
    editedFrom: 'grok-a.png',
    category: 'animal',
    tags: ['狐狸'],
    width: 1536,
    height: 1024,
  },
  {
    file: 'grok-a.png',
    url: 'chat-asset://images/grok-a.png',
    source: 'grok',
    createdAt: 1_700_000_000_000,
    bytes: 10,
    category: 'other',
    tags: [],
  },
];

let fake: FakeApi;
let list = items;
beforeEach(() => {
  list = items;
  fake = installFakeApi({
    'chatAssets.list': () => list,
    'chatAssets.remove': ({ files }: { files: string[] }) => {
      list = list.filter((x) => !files.includes(x.file));
      return { removed: files };
    },
    'chatAssets.reveal': () => true,
    'chatAssets.update': (patch: { file: string; category?: string; tags?: string[] }) => {
      list = list.map((x) => (x.file === patch.file ? { ...x, ...patch } : x));
      return list.find((x) => x.file === patch.file);
    },
    'chatAssets.saveAs': () => true,
  });
});
afterEach(() => {
  cleanup();
  resetFakeApi();
});

function ViewerHost() {
  const [cur, setCur] = useState<AssetItem | null>(items[0]!);
  if (!cur) return null;
  return (
    <ImageViewer
      item={cur}
      items={list}
      onNavigate={setCur}
      onClose={() => setCur(null)}
      onChange={(next) => setCur(next)}
    />
  );
}

describe('ImageViewer', () => {
  it('supports viewing resolution, navigating, updating category and tags', async () => {
    render(<ViewerHost />);
    expect(screen.getByTestId('viewer-resolution').textContent).toContain('1536 × 1024');
    fireEvent.click(screen.getByTestId('viewer-next'));
    fireEvent.click(screen.getByTestId('viewer-prev'));
    expect(screen.getByTestId('viewer-prompt').textContent).toBe('a red fox');
    fireEvent.change(screen.getByTestId('viewer-category'), { target: { value: 'people' } });
    await act(() => fake.settle());
    expect(fake.inputs('chatAssets.update').at(-1)).toMatchObject({ category: 'people' });
    fireEvent.click(screen.getByTestId('viewer-tag-add'));
    const input = screen.getByTestId('viewer-tag-input');
    fireEvent.change(input, { target: { value: '红色' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    await act(() => fake.settle());
    expect(fake.inputs('chatAssets.update').at(-1)).toMatchObject({ tags: ['狐狸', '红色'] });
  });
});
