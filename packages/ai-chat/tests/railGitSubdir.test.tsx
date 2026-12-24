// @vitest-environment happy-dom
/**
 * #567：只打开 Git 仓库的子目录时，git status 的路径相对 cwd（settings.txt），
 * numstat / diff 的路径相对仓库根（service/settings.txt）。文件行也要有增删数，点开也能看 Diff。
 */
import { cleanup, fireEvent, render, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  ChangesUiProvider,
  CenterChangesHost,
  SessionChangesPanel,
} from '../src/components/SessionWorkspace';
import type { ConvMessage } from '../src/types/conversation';

const body = [
  'diff --git a/service/settings.txt b/service/settings.txt',
  'index 03770cf..e4ce04d 100644',
  '--- a/service/settings.txt',
  '+++ b/service/settings.txt',
  '@@ -1 +1,2 @@',
  ' version=1',
  '+extra=2',
].join('\n');

const gitResult = {
  ok: true,
  status: ' M settings.txt',
  stat: ' service/settings.txt | 1 +\n 1 file changed, 1 insertion(+)',
  diff: body,
  staged: '',
  unstaged: body,
  truncated: false,
  gitRoot: '/repo',
  numstat: {
    head: { 'service/settings.txt': { added: 1, removed: 0 } },
    staged: {},
    unstaged: { 'service/settings.txt': { added: 1, removed: 0 } },
  },
};

vi.mock('../src/services/harnessClient', () => ({
  harnessClient: {
    workspaceList: vi.fn(async () => ({ ok: true, entries: [] })),
    workspaceRead: vi.fn(async () => ({ ok: true, content: 'version=1\nextra=2\n' })),
    gitBranch: vi.fn(async () => ({ branch: 'main' })),
    gitSyncStatus: vi.fn(async () => null),
    gitWorktrees: vi.fn(async () => null),
    gitDiff: vi.fn(async (cwd: string) => (cwd === '/repo/service' ? gitResult : undefined)),
    gitRepos: vi.fn(async () => []),
    gitStage: vi.fn(async () => ({ ok: true })),
    gitUnstage: vi.fn(async () => ({ ok: true })),
  },
}));

afterEach(cleanup);

const messages: ConvMessage[] = [];

const mount = () =>
  render(
    <ChangesUiProvider>
      <CenterChangesHost messages={messages} cwd="/repo/service" />
      <SessionChangesPanel rail messages={messages} cwd="/repo/service" roots={['/repo/service']} />
    </ChangesUiProvider>,
  );

describe('rail · 打开 git 仓库子目录', () => {
  it('文件行显示增删数，点开能看 Diff（不只有合计正确）', async () => {
    const r = mount();
    await waitFor(() => expect(r.getAllByTestId('git-row')).toHaveLength(1));
    const row = r.getByTestId('git-row');
    expect(row.getAttribute('data-file')).toBe('settings.txt');
    // 文件行有 +1 −0（不是只有合计有）
    expect(within(row).getByText('+1')).toBeTruthy();
    expect(within(row).getByText('−0')).toBeTruthy();

    fireEvent.click(within(row).getByText('settings.txt'));
    // 打开的是 Diff（不是没有补丁只能进编辑），Diff 标签可切换
    await waitFor(() => expect(r.getByTestId('file-review')).toBeTruthy());
    const diffTab = r.getAllByRole('tab').find((tab) => tab.textContent === 'Diff') as
      HTMLButtonElement | undefined;
    expect(diffTab).toBeTruthy();
    expect(diffTab!.disabled).toBe(false);
    await waitFor(() => expect(r.getByTestId('preview-diff-body')).toBeTruthy());
  });
});
