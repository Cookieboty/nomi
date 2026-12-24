// @vitest-environment jsdom
/**
 * #568：Diff 里看 CRLF 文件、切到编辑再切回、不输入文字时不应出现未保存草稿；
 * 点保存也不应把整份文件的 CRLF 改成 LF。
 */
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { FileReview, type ReviewFile } from '../src/components/SessionWorkspace/FileReview';
import {
  dropReviewDrafts,
  isReviewDirty,
  reviewContentForSave,
  reviewDraftStore,
  saveReviewDraft,
} from '../src/components/SessionWorkspace/reviewDrafts';
import { harnessClient } from '../src/services/harnessClient';
import { resourcePreviewClient } from '../src/services/resourcePreviewClient';
import type { FileDiff } from '../src/utils/toolTrace';

vi.mock('../src/services/harnessClient', () => ({
  harnessClient: {
    workspaceRead: vi.fn(),
    workspaceWrite: vi.fn(),
    workspaceDelete: vi.fn(),
    workspaceGitCheckout: vi.fn(),
    gitDiff: vi.fn(),
  },
}));
vi.mock('../src/services/resourcePreviewClient', () => ({
  resourcePreviewClient: { open: vi.fn(), save: vi.fn(), close: vi.fn() },
}));

const CRLF = 'after\r\nmore\r\n';
const diff: FileDiff = {
  file: 'a.txt',
  diff: {
    added: 1,
    removed: 0,
    lines: [{ type: 'add', text: 'more', newNo: 2 }],
  },
};
const file: ReviewFile = {
  key: 'k-crlf',
  path: 'a.txt',
  change: {
    file: 'a.txt',
    added: 1,
    removed: 0,
    status: 'modified',
    letter: 'M',
    diff,
    messageId: 'm1',
  },
};

const mount = () =>
  render(
    <FileReview
      files={[file]}
      activeKey="k-crlf"
      cwd="/w"
      draftKey="crlf-test"
      onActiveKey={() => undefined}
      onClose={() => undefined}
    />,
  );

beforeEach(() => {
  vi.mocked(harnessClient.workspaceRead).mockResolvedValue({ ok: true, content: CRLF });
  vi.mocked(harnessClient.gitDiff).mockResolvedValue({
    ok: true,
    status: '',
    stat: '',
    diff: '',
    truncated: false,
  });
  vi.mocked(resourcePreviewClient.open).mockResolvedValue({
    ok: true,
    editable: true,
    content: CRLF,
    url: 'cap',
    revision: 'r1',
  });
  vi.mocked(resourcePreviewClient.save).mockResolvedValue({ ok: true, revision: 'r2' });
  vi.mocked(resourcePreviewClient.close).mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
  dropReviewDrafts(['crlf-test']);
  vi.clearAllMocks();
});

describe('CRLF 文件在 Diff / 编辑间切换 (#568)', () => {
  it('只切换模式不输入：不出现未保存草稿，也不写盘', async () => {
    mount();
    fireEvent.click(screen.getByTestId('preview-mode-file'));
    const ta = (await screen.findByTestId('preview-editor')) as HTMLTextAreaElement;
    // 浏览器 / jsdom 的 textarea.value 会是 LF 归一化后的值
    await waitFor(() => expect(ta.value).toBe('after\nmore\n'));
    // 切回 Diff 再切回编辑：不输入任何文字
    const diffTab = screen.getAllByRole('tab').find((tab) => tab.textContent === 'Diff')!;
    fireEvent.click(diffTab);
    fireEvent.click(screen.getByTestId('preview-mode-file'));
    await waitFor(() => expect(screen.getByTestId('preview-editor')).toBeTruthy());
    const state = reviewDraftStore('crlf-test').views.get('k-crlf');
    expect(state?.dirty ?? false).toBe(false);
    expect(screen.queryByText('未保存')).toBeNull();
    expect(resourcePreviewClient.save).not.toHaveBeenCalled();
  });

  it('不输入文字直接保存：写回的内容保持原 CRLF 字节', async () => {
    mount();
    fireEvent.click(screen.getByTestId('preview-mode-file'));
    const ta = (await screen.findByTestId('preview-editor')) as HTMLTextAreaElement;
    await waitFor(() => expect(ta.value).toBe('after\nmore\n'));
    fireEvent.click(screen.getByTestId('preview-save'));
    await waitFor(() => expect(resourcePreviewClient.save).toHaveBeenCalled());
    expect(resourcePreviewClient.save).toHaveBeenCalledWith('cap', 'r1', CRLF);
  });

  it('真正改了字再保存：新内容仍按 CRLF 写回（不把整份文件变 LF）', async () => {
    mount();
    fireEvent.click(screen.getByTestId('preview-mode-file'));
    const ta = (await screen.findByTestId('preview-editor')) as HTMLTextAreaElement;
    await waitFor(() => expect(ta.value).toBe('after\nmore\n'));
    fireEvent.change(ta, { target: { value: 'after\nmore\nadded\n' } });
    fireEvent.click(screen.getByTestId('preview-save'));
    await waitFor(() => expect(resourcePreviewClient.save).toHaveBeenCalled());
    expect(resourcePreviewClient.save).toHaveBeenCalledWith(
      'cap',
      'r1',
      'after\r\nmore\r\nadded\r\n',
    );
  });

  it('normalize helpers: LF vs CRLF 的比较与保存内容', () => {
    expect(isReviewDirty('after\nmore\n', CRLF)).toBe(false);
    expect(isReviewDirty('after\nchanged\n', CRLF)).toBe(true);
    expect(isReviewDirty('after\n\n', CRLF)).toBe(true);
    expect(reviewContentForSave('after\nmore\n', CRLF)).toBe(CRLF);
    expect(reviewContentForSave('after\nmore\nx\n', CRLF)).toBe('after\r\nmore\r\nx\r\n');
    // LF 基线保持 LF
    expect(reviewContentForSave('after\nmore\nx\n', 'after\nmore\n')).toBe('after\nmore\nx\n');
  });

  it('saveReviewDraft：未改动用原基线，改动后 CRLF 还原', async () => {
    const store = reviewDraftStore('crlf-unit');
    const base = {
      scrollTop: 0,
      selStart: 0,
      selEnd: 0,
      root: '/w',
      path: 'a.txt',
      baseline: CRLF,
      draft: 'after\nmore\n',
      dirty: false,
    };
    expect(await saveReviewDraft(store, { ...base })).toBeUndefined();
    expect(resourcePreviewClient.save).toHaveBeenLastCalledWith('cap', 'r1', CRLF);

    vi.mocked(resourcePreviewClient.save).mockClear();
    expect(
      await saveReviewDraft(store, { ...base, draft: 'after\nmore\nplus\n', dirty: true }),
    ).toBeUndefined();
    expect(resourcePreviewClient.save).toHaveBeenLastCalledWith(
      'cap',
      'r1',
      'after\r\nmore\r\nplus\r\n',
    );
    dropReviewDrafts(['crlf-unit']);
  });
});
