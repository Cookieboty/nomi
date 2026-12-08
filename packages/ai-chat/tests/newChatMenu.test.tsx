// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { NewChatMenu } from '../src/components/NewChatMenu';
import { useNewChatMenuPrefs } from '../src/hooks/useNewChatMenuPrefs';
import { setAgentOrder } from '../src/services/chatPrefs';
import type { ConversationBackend } from '../src/types/chat';

const BACKENDS: readonly ConversationBackend[] = ['nomi', 'claude', 'codex', 'dsh', 'gemini'];
const BINS: Record<string, string | null> = {
  claude: '/usr/bin/claude',
  codex: '/usr/bin/codex',
  dsh: null,
  gemini: null,
};

const HarnessMenu: React.FC<{
  bins?: Record<string, string | null>;
  onPick?: (b: ConversationBackend) => void;
}> = ({ bins = BINS, onPick = vi.fn() }) => {
  const prefs = useNewChatMenuPrefs();
  return (
    <NewChatMenu backends={BACKENDS} bins={bins} strictBins customization={prefs} onPick={onPick} />
  );
};

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  cleanup();
});

describe('NewChatMenu 隐藏未安装 CLI 与自定义显示项', () => {
  it('默认隐藏未安装的 CLI，支持关闭开关后再显示', async () => {
    const r = render(<HarnessMenu />);

    expect(r.getByTestId('new-chat-nomi')).toBeTruthy();
    expect(r.getByTestId('new-chat-claude')).toBeTruthy();
    expect(r.getByTestId('new-chat-codex')).toBeTruthy();
    expect(r.queryByTestId('new-chat-dsh')).toBeNull();
    expect(r.queryByTestId('new-chat-gemini')).toBeNull();
    expect(r.getByTestId('new-chat-hidden-count').textContent).toContain('2');

    // 打开自定义面板关闭「隐藏未安装的 CLI」
    fireEvent.click(r.getByTestId('new-chat-customize-toggle'));
    expect(r.getByTestId('new-chat-customize-panel')).toBeTruthy();
    fireEvent.click(r.getByTestId('new-chat-hide-uninstalled'));
    fireEvent.click(r.getByTestId('new-chat-customize-done'));

    await waitFor(() => expect(r.getByTestId('new-chat-dsh')).toBeTruthy());
    expect(r.getByTestId('new-chat-gemini')).toBeTruthy();
    expect((r.getByTestId('new-chat-dsh') as HTMLButtonElement).disabled).toBe(true);
    expect(localStorage.getItem('ai-chat:newChatHideUninstalled')).toBe('off');
  });

  it('支持自定义隐藏/勾选显示项、调整顺序与恢复默认', async () => {
    const r = render(<HarnessMenu />);

    fireEvent.click(r.getByTestId('new-chat-customize-toggle'));
    // 取消勾选 claude
    fireEvent.click(r.getByTestId('new-chat-toggle-claude'));
    // 将 codex 上移
    // 重新勾选 claude 后再调序
    fireEvent.click(r.getByTestId('new-chat-customize-done'));

    expect(r.queryByTestId('new-chat-claude')).toBeNull();
    expect(r.getByTestId('new-chat-codex')).toBeTruthy();
    expect(r.getByTestId('new-chat-nomi')).toBeTruthy();

    // 重新打开自定义，勾选回 claude 并上移 codex 到首位
    fireEvent.click(r.getByTestId('new-chat-customize-toggle'));
    fireEvent.click(r.getByTestId('new-chat-toggle-claude'));
    // 此时顺序是 codex, (未安装已选中项), claude；点下移或恢复默认
    fireEvent.click(r.getByTestId('new-chat-move-up-claude'));
    fireEvent.click(r.getByTestId('new-chat-move-up-claude'));
    fireEvent.click(r.getByTestId('new-chat-move-up-claude'));
    fireEvent.click(r.getByTestId('new-chat-customize-done'));

    const itemsAfterMove = [
      ...r.getByTestId('new-chat-menu').querySelectorAll('[role=menuitem]'),
    ].map((el) => el.getAttribute('data-testid'));
    expect(itemsAfterMove).toEqual(['new-chat-nomi', 'new-chat-claude', 'new-chat-codex']);

    // 卸载重挂仍保留自定义偏好
    r.unmount();
    const r2 = render(<HarnessMenu />);
    const persisted = [...r2.getByTestId('new-chat-menu').querySelectorAll('[role=menuitem]')].map(
      (el) => el.getAttribute('data-testid'),
    );
    expect(persisted).toEqual(['new-chat-nomi', 'new-chat-claude', 'new-chat-codex']);

    // 调整 codex 在 claude 前后点恢复默认
    fireEvent.click(r2.getByTestId('new-chat-customize-toggle'));
    fireEvent.click(r2.getByTestId('new-chat-move-up-codex'));
    fireEvent.click(r2.getByTestId('new-chat-customize-done'));
    expect(
      [...r2.getByTestId('new-chat-menu').querySelectorAll('[role=menuitem]')].map((el) =>
        el.getAttribute('data-testid'),
      ),
    ).toEqual(['new-chat-nomi', 'new-chat-codex', 'new-chat-claude']);

    fireEvent.click(r2.getByTestId('new-chat-customize-toggle'));
    fireEvent.click(r2.getByTestId('new-chat-customize-reset'));
    fireEvent.click(r2.getByTestId('new-chat-customize-done'));
    expect(
      [...r2.getByTestId('new-chat-menu').querySelectorAll('[role=menuitem]')].map((el) =>
        el.getAttribute('data-testid'),
      ),
    ).toEqual(['new-chat-nomi', 'new-chat-claude', 'new-chat-codex']);
  });

  it('自动模式跟随侧边栏 agentOrder，且两个独立菜单实例实时同步', async () => {
    setAgentOrder(['codex', 'claude']);
    const r = render(
      <>
        <HarnessMenu />
        <HarnessMenu />
      </>,
    );
    const menus = r.getAllByTestId('new-chat-menu');
    const items0 = [...menus[0]!.querySelectorAll('[role=menuitem]')].map((el) =>
      el.getAttribute('data-testid'),
    );
    expect(items0).toEqual(['new-chat-nomi', 'new-chat-codex', 'new-chat-claude']);

    // 在第一个菜单中取消显示 codex，第二个菜单同步隐藏 codex
    fireEvent.click(r.getAllByTestId('new-chat-customize-toggle')[0]!);
    fireEvent.click(r.getAllByTestId('new-chat-toggle-codex')[0]!);
    fireEvent.click(r.getByTestId('new-chat-customize-done'));

    await waitFor(() => {
      const items1 = [
        ...r.getAllByTestId('new-chat-menu')[1]!.querySelectorAll('[role=menuitem]'),
      ].map((el) => el.getAttribute('data-testid'));
      expect(items1).toEqual(['new-chat-nomi', 'new-chat-claude']);
    });
  });
});
