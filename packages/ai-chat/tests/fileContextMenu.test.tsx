// @vitest-environment happy-dom
// 文件列表 / 顶栏右键菜单：在访达中显示、拷贝/剪切文件本身、添加到当前对话。
// 这里只测菜单本身（谁弹、点了走哪条通道、平台不支持怎么表现）；路径守卫在 Go 侧单测。
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
  FileMenuProvider,
  fileMenuFromEvent,
  useFileMenu,
  type FileMenuTarget,
} from '../src/components/FileContextMenu';
import { CHAT_DROP_FILE_PATH_EVENT } from '../src/utils/filePathDrag';
import { CHAT_REFERENCE_FILE_EVENT } from '../src/utils/fileReference';

const calls: { proc: string; input: unknown }[] = [];
let clipboardReply: { ok: boolean; supported: boolean; code?: string } = {
  ok: true,
  supported: true,
};
let revealReply: { ok: boolean; path?: string } = { ok: true, path: '/ws/src/a.ts' };

vi.mock('../src/services/api', () => ({
  hostAssetUrl: (url: string) => url,
  api: {
    harness: {
      workspaceReveal: vi.fn(async (input: unknown) => {
        calls.push({ proc: 'reveal', input });
        return revealReply;
      }),
      workspaceClipboardFiles: vi.fn(async (input: unknown) => {
        calls.push({ proc: 'clipboard', input });
        return clipboardReply;
      }),
      workspaceTrash: vi.fn(async (input: unknown) => {
        calls.push({ proc: 'trash', input });
        return { ok: true, path: '/ws/src/a.ts' };
      }),
    },
  },
}));

// 删除要过一道确认框；这里直接让它「确认」
vi.mock('../src/components/ConfirmDialog', () => ({
  confirmDialog: vi.fn(async () => true),
}));

/** 一个最小的行：右键就弹菜单 */
const Row: React.FC<{ target: FileMenuTarget; label: string }> = ({ target, label }) => {
  const menu = useFileMenu();
  return (
    <button
      type="button"
      data-testid={`row-${label}`}
      onContextMenu={(event) => fileMenuFromEvent(event, target, menu.open)}
    >
      {label}
    </button>
  );
};

const file: FileMenuTarget = { cwd: '/ws', path: 'src/a.ts', name: 'a.ts', kind: 'file' };
const dir: FileMenuTarget = { cwd: '/ws', path: '', name: 'ws', kind: 'dir' };

function renderRows() {
  return render(
    <FileMenuProvider>
      <Row target={file} label="file" />
      <Row target={dir} label="dir" />
    </FileMenuProvider>,
  );
}

beforeEach(() => {
  calls.length = 0;
  clipboardReply = { ok: true, supported: true };
  revealReply = { ok: true, path: '/ws/src/a.ts' };
  window.getSelection()?.removeAllRanges();
});
afterEach(cleanup);

describe('文件右键菜单', () => {
  it('默认不显示；右键某个文件才出现，抬头是文件名', () => {
    renderRows();
    expect(screen.queryByTestId('file-context-menu')).toBeNull();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    const menu = screen.getByTestId('file-context-menu');
    expect(menu.textContent).toContain('a.ts');
    // 能力都在；「剪切文件」已下掉（跨应用移动做不到，拷只就够用）
    expect(screen.getByTestId('file-menu-reveal')).toBeTruthy();
    expect(screen.getByTestId('file-menu-copy')).toBeTruthy();
    expect(screen.queryByTestId('file-menu-cut')).toBeNull();
    expect(screen.getByTestId('file-menu-add-to-chat')).toBeTruthy();
    expect(screen.getByTestId('file-menu-copy-path')).toBeTruthy();
  });

  it('菜单顺序：添加到对话 | 复制 / 删除 | 复制地址 / 打开位置', () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    const menu = screen.getByTestId('file-context-menu');
    // 按 DOM 顺序抽出所有带 testid 的行，去掉抬头（无 testid）
    const order = [...menu.querySelectorAll('[data-testid]')]
      .map((el) => el.getAttribute('data-testid'))
      .filter((id) => id?.startsWith('file-menu-') && id !== 'file-menu-status');
    expect(order).toEqual([
      'file-menu-add-to-chat',
      'file-menu-copy',
      // 这条 Row 没传 canDelete，所以没有 delete
      'file-menu-copy-path',
      'file-menu-reveal',
    ]);
  });

  it('「在访达中显示」走 harness.workspaceReveal，带上工作区与相对路径，点完收起', async () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    fireEvent.click(screen.getByTestId('file-menu-reveal'));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toEqual({ proc: 'reveal', input: { cwd: '/ws', path: 'src/a.ts' } });
    await waitFor(() => expect(screen.queryByTestId('file-context-menu')).toBeNull());
  });

  it('拷贝文件本身：走 workspaceClipboardFiles（不再传 cut），成功后给反馈再收起', async () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    fireEvent.click(screen.getByTestId('file-menu-copy'));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toEqual({
      proc: 'clipboard',
      input: { cwd: '/ws', paths: ['src/a.ts'] },
    });
    expect((await screen.findByTestId('file-menu-status')).textContent).toContain('已拷贝');
  });

  it('菜单里没有「剪切文件」：原生做不到真移动，拷贝就够用', () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    expect(screen.queryByTestId('file-menu-cut')).toBeNull();
    // 连带 i18n 词条也不该再被引用
    expect(screen.getByTestId('file-context-menu').textContent).not.toContain('剪切');
  });

  it('平台不支持把文件放进剪贴板：拷贝置灰，点了也不发请求', async () => {
    clipboardReply = { ok: false, supported: false };
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    fireEvent.click(screen.getByTestId('file-menu-copy'));
    await waitFor(() =>
      expect((screen.getByTestId('file-menu-copy') as HTMLButtonElement).disabled).toBe(true),
    );
    expect(screen.getByTestId('file-menu-status').textContent).toContain('不支持');
  });

  it('「添加到当前对话」对文件生成引用卡片（不再插 @ 文本）', () => {
    const seen: unknown[] = [];
    const onRef = (event: Event) => seen.push((event as CustomEvent).detail);
    window.addEventListener(CHAT_REFERENCE_FILE_EVENT, onRef);
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    fireEvent.click(screen.getByTestId('file-menu-add-to-chat'));
    window.removeEventListener(CHAT_REFERENCE_FILE_EVENT, onRef);
    // 相对路径先解析成绝对路径：引用卡片要能在工作区之外独立打开
    expect(seen).toEqual([{ path: '/ws/src/a.ts', kind: 'file' }]);
  });

  it('目录没有行号概念，还是走 @ 路径那条通道（空路径回落为工作区 cwd）', () => {
    const seen: unknown[] = [];
    const onDrop = (event: Event) => seen.push((event as CustomEvent).detail);
    window.addEventListener(CHAT_DROP_FILE_PATH_EVENT, onDrop);
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-dir'));
    fireEvent.click(screen.getByTestId('file-menu-add-to-chat'));
    window.removeEventListener(CHAT_DROP_FILE_PATH_EVENT, onDrop);
    expect(seen).toEqual([{ path: '/ws', kind: 'dir' }]);
  });

  it('目录也能右键：空路径表示工作区目录自己', async () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-dir'));
    expect(screen.getByTestId('file-context-menu').textContent).toContain('ws');
    fireEvent.click(screen.getByTestId('file-menu-reveal'));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toEqual({ proc: 'reveal', input: { cwd: '/ws', path: '' } });
  });

  it('Escape 收起，点外面也收起', () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.queryByTestId('file-context-menu')).toBeNull();

    fireEvent.contextMenu(screen.getByTestId('row-file'));
    expect(screen.getByTestId('file-context-menu')).toBeTruthy();
    fireEvent.pointerDown(document.body);
    expect(screen.queryByTestId('file-context-menu')).toBeNull();
  });

  it('选中的是文字时也接管，并且把残留选区清掉（蓝底会穿透半透明菜单）', () => {
    renderRows();
    // 曾经：只要 window 上有选中文字就不接管 → 聊天里选过一段字之后，
    // 文件树右键全变成系统菜单（Look Up / Translate / Copy / Services）。
    const cleared = vi.fn();
    const spy = vi.spyOn(window, 'getSelection').mockReturnValue({
      toString: () => 'a.ts',
      removeAllRanges: cleared,
    } as unknown as Selection);
    const prevented = vi.fn();
    const taken = fileMenuFromEvent(
      {
        preventDefault: prevented,
        stopPropagation: () => undefined,
        clientX: 10,
        clientY: 12,
      } as never,
      file,
      (x, y, target) => {
        expect(x).toBe(10);
        expect(y).toBe(12);
        expect(target.name).toBe('a.ts');
      },
    );
    spy.mockRestore();
    expect(taken).toBe(true);
    expect(prevented).toHaveBeenCalled();
    // 残留选区要清掉：它会以系统蓝底的形式穿透半透明菜单
    expect(cleared).toHaveBeenCalled();
  });

  it('复制文件地址：拼成绝对路径写进剪贴板', async () => {
    renderRows();
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    fireEvent.click(screen.getByTestId('file-menu-copy-path'));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('/ws/src/a.ts'));
    expect((await screen.findByTestId('file-menu-status')).textContent).toContain('已复制文件地址');
  });

  it('目录右键复制地址就是工作区目录本身', async () => {
    renderRows();
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
    fireEvent.contextMenu(screen.getByTestId('row-dir'));
    fireEvent.click(screen.getByTestId('file-menu-copy-path'));
    await waitFor(() => expect(writeText).toHaveBeenCalledWith('/ws'));
  });

  it('菜单文字真的查到了词典，不会出原始 key', () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    const text = screen.getByTestId('file-context-menu').textContent ?? '';
    // 曾经：新建了 file-menu.json 却没跑 refresh-catalog，
    // 运行时词典里没有这些 key，t() 原样返回 key → 菜单上一排「ui.file-menu.reveal」。
    expect(text).not.toContain('ui.file-menu');
    expect(text).toContain('打开文件所在位置');
    expect(text).toContain('拷贝文件');
    expect(text).not.toContain('剪切文件');
    expect(text).toContain('添加到当前对话');
    expect(text).toContain('复制文件地址');
  });

  it('默认没有「删除文件」：顶栏 / 胶囊这种不给 canDelete', () => {
    renderRows();
    fireEvent.contextMenu(screen.getByTestId('row-file'));
    expect(screen.queryByTestId('file-menu-delete')).toBeNull();
  });

  it('侧边栏（canDelete）才有删除：确认后走 workspaceTrash，成功叫回刷新', async () => {
    const deleted: string[] = [];
    render(
      <FileMenuProvider>
        <Row target={{ ...file, canDelete: true, onDeleted: (p) => deleted.push(p) }} label="fd" />
      </FileMenuProvider>,
    );
    fireEvent.contextMenu(screen.getByTestId('row-fd'));
    expect(screen.getByTestId('file-menu-delete')).toBeTruthy();
    // 删除是「文件操作」那组的最后一项：紧跟在剪切后面，在复制地址 / 打开位置之前
    const menu = screen.getByTestId('file-context-menu');
    const order = [...menu.querySelectorAll('[data-testid]')]
      .map((el) => el.getAttribute('data-testid'))
      .filter((id) => id?.startsWith('file-menu-') && id !== 'file-menu-status');
    expect(order).toEqual([
      'file-menu-add-to-chat',
      'file-menu-copy',
      'file-menu-delete',
      'file-menu-copy-path',
      'file-menu-reveal',
    ]);
    fireEvent.click(screen.getByTestId('file-menu-delete'));
    await waitFor(() => expect(calls.filter((c) => c.proc === 'trash')).toHaveLength(1));
    expect(calls.find((c) => c.proc === 'trash')?.input).toEqual({ cwd: '/ws', path: 'src/a.ts' });
    await waitFor(() => expect(deleted).toEqual(['src/a.ts']));
  });
});
