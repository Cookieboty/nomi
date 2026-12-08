// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { resetConfirmDialogForTest } from '../src/components/ConfirmDialog';
import { PrivacySection } from '../src/components/SettingsView/PrivacySection';
import type { AiChatActionsValue, AiChatState } from '../src/contexts/AiChatContext';
import { AiChatStoreContext, createAiChatStore } from '../src/contexts/aiChatStore';

vi.mock('../src/components/SettingsView/DiagnosticsSettings', () => ({
  DiagnosticsSettings: () => null,
}));
vi.mock('../src/components/SettingsView/PrivacyModeSettings', () => ({
  PrivacyModeSettings: () => null,
}));
vi.mock('../src/components/lazyPanels', () => ({
  LocalPanel: () => null,
}));

function mountPrivacy(opts?: {
  messages?: Array<{ id: string; role: 'user' | 'assistant'; text: string; at: number }>;
  convoId?: string;
  convoName?: string;
  clearError?: string;
  onClear?: () => void;
}) {
  const messages = opts?.messages ?? [];
  const convoId = opts?.convoId ?? 'conv-1';
  const convoName = opts?.convoName ?? '技术讨论';

  const initialState = {
    messages,
    viewConvoId: convoId,
    error: undefined,
    ipcClient: {
      conversationStore: () => ({
        get: (id: string) => (id === convoId && convoName ? { id, name: convoName } : undefined),
      }),
    },
  } as unknown as AiChatState;

  const store = createAiChatStore(initialState);
  const clearChatHistory = vi.fn(async () => {
    opts?.onClear?.();
    if (opts?.clearError) {
      store.set({
        ...store.get(),
        error: opts.clearError,
      });
      return;
    }
    store.set({
      ...store.get(),
      messages: [],
      error: undefined,
    });
  });

  const actions = {
    clearChatHistory,
  } as unknown as AiChatActionsValue['actions'];

  const r = render(
    <AiChatStoreContext.Provider value={{ store, actions, dispatch: vi.fn() }}>
      <PrivacySection tab="data" onTab={vi.fn()} go={vi.fn()} />
    </AiChatStoreContext.Provider>,
  );

  return { r, clearChatHistory, store };
}

afterEach(() => {
  cleanup();
  resetConfirmDialogForTest();
  vi.restoreAllMocks();
});

describe('PrivacySection 清空当前对话反馈', () => {
  it('当前对话为空时直接提示暂无消息，不弹确认框也不调 clearChatHistory', async () => {
    const { r, clearChatHistory } = mountPrivacy({ messages: [] });
    fireEvent.click(r.getByTestId('privacy-clear-chat'));

    const notice = await waitFor(() => r.getByTestId('privacy-clear-result'));
    expect(notice.textContent).toContain('暂无消息可清空');
    expect(screen.queryByTestId('confirm-dialog')).toBeNull();
    expect(clearChatHistory).not.toHaveBeenCalled();
  });

  it('有消息时点击取消不会清空也不会展示结果提示', async () => {
    const { r, clearChatHistory } = mountPrivacy({
      messages: [
        { id: '1', role: 'user', text: 'hi', at: 1 },
        { id: '2', role: 'assistant', text: 'hello', at: 2 },
      ],
    });
    fireEvent.click(r.getByTestId('privacy-clear-chat'));

    const dialog = await screen.findByTestId('confirm-dialog');
    expect(dialog.textContent).toContain('技术讨论');
    expect(dialog.textContent).toContain('2 条消息');
    expect(dialog.textContent).toContain('不影响其他对话、CLI 会话、记忆与知识库');

    fireEvent.click(screen.getByTestId('confirm-dialog-cancel'));
    await waitFor(() => expect(screen.queryByTestId('confirm-dialog')).toBeNull());
    expect(clearChatHistory).not.toHaveBeenCalled();
    expect(r.queryByTestId('privacy-clear-result')).toBeNull();
  });

  it('确认清空成功后显示明确条数与受影响范围反馈', async () => {
    const { r, clearChatHistory } = mountPrivacy({
      messages: [
        { id: '1', role: 'user', text: 'a', at: 1 },
        { id: '2', role: 'assistant', text: 'b', at: 2 },
        { id: '3', role: 'user', text: 'c', at: 3 },
      ],
    });
    fireEvent.click(r.getByTestId('privacy-clear-chat'));

    await screen.findByTestId('confirm-dialog');
    fireEvent.click(screen.getByTestId('confirm-dialog-ok'));

    await waitFor(() => expect(clearChatHistory).toHaveBeenCalledTimes(1));
    const notice = await waitFor(() => r.getByTestId('privacy-clear-result'));
    expect(notice.textContent).toContain('3 条消息');
    expect(notice.textContent).toContain('其他对话、CLI 会话、记忆与知识库不受影响');
  });

  it('清空失败时显示错误反馈提示', async () => {
    const { r, clearChatHistory } = mountPrivacy({
      messages: [{ id: '1', role: 'user', text: 'a', at: 1 }],
      convoName: '',
      clearError: 'disk write failed',
    });
    fireEvent.click(r.getByTestId('privacy-clear-chat'));

    const dialog = await screen.findByTestId('confirm-dialog');
    expect(dialog.textContent).toContain('当前对话中的 1 条消息');
    fireEvent.click(screen.getByTestId('confirm-dialog-ok'));

    await waitFor(() => expect(clearChatHistory).toHaveBeenCalledTimes(1));
    const notice = await waitFor(() => r.getByTestId('privacy-clear-result'));
    expect(notice.textContent).toContain('disk write failed');
  });
});
