// @vitest-environment happy-dom
/** 对话里点开图片：生成的图片（素材库里的）用查看器，其它图片仍是简单预览 */
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { MarkdownImage } from '../src/components/Conversation/MarkdownImage';

import { installFakeApi, resetFakeApi, type FakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

let fake: FakeApi;
beforeEach(() => {
  fake = installFakeApi({
    'chatAssets.localImage': ({ src }: { src: string }) =>
      src.endsWith('auth-qr.png') ? { dataUrl: 'data:image/png;base64,AA==' } : null,
    'chatAssets.list': () => [
      {
        file: 'nomi-b.png',
        url: 'chat-asset://images/nomi-b.png',
        source: 'nomi',
        createdAt: 1,
        bytes: 1,
        model: 'amux/openai/gpt-image-2',
        prompt: 'a red fox',
      },
    ],
  });
});
afterEach(() => {
  cleanup();
  resetFakeApi();
});

describe('对话里的图片查看', () => {
  it('对话内图片：展示图片卡片并打开居中卡片弹窗（含文件名、格式与引用按钮）', async () => {
    render(<MarkdownImage src="chat-asset://images/nomi-b.png" alt="cat" />);
    expect(screen.getByTestId('md-img-card')).toBeTruthy();
    expect(screen.getByTestId('md-img-footer').textContent).toContain('nomi-b.png');
    expect(screen.getByTestId('md-img-expand')).toBeTruthy();
    fireEvent.click(screen.getByTestId('md-img'));
    await act(() => fake.settle());
    expect(screen.getByTestId('md-img-preview')).toBeTruthy();
    expect(screen.getByTestId('image-lightbox-title').textContent).toBe('nomi-b.png');
    expect(screen.getByTestId('image-lightbox-meta').textContent).toContain('PNG');
    expect(screen.getByTestId('image-lightbox-quote')).toBeTruthy();
    expect(screen.queryByTestId('image-viewer')).toBeNull();
  });

  it('本机图片：内核读成 data URL 后显示；读不了时显示路径兜底', async () => {
    render(<MarkdownImage src="/Users/me/proj/auth-qr.png" alt="qr" />);
    await act(() => fake.settle());
    expect(screen.getByTestId('md-img').querySelector('img')?.getAttribute('src')).toBe(
      'data:image/png;base64,AA==',
    );
    cleanup();
    render(<MarkdownImage src="/etc/secret.png" alt="x" />);
    await act(() => fake.settle());
    expect(screen.queryByTestId('md-img')).toBeNull();
    expect(document.body.textContent).toContain('/etc/secret.png');
  });

  it('其它图片：简单预览', () => {
    render(<MarkdownImage src="https://example.com/a.png" alt="x" />);
    fireEvent.click(screen.getByTestId('md-img'));
    expect(screen.getByTestId('md-img-preview')).toBeTruthy();
    expect(screen.queryByTestId('image-viewer')).toBeNull();
  });
});
