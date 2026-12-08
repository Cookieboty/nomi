// @vitest-environment happy-dom
import { cleanup, render, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { Sidebar } from '../src/components/Sidebar';
import type { ConvoOutcome } from '../src/contexts/aiChatState';
import { setChatMode } from '../src/services/chatPrefs';

const list = [
  { id: 'chat', name: '聊聊天气', backend: 'nomi', createdAt: 1, updatedAt: Date.now() },
  { id: 'idle', name: '旧对话', backend: 'nomi', createdAt: 1, updatedAt: Date.now() - 1000 },
];

/** Nomi 对话没有 CLI 标签，侧栏只能从 busyConvos 知道它在回复 */
const busy = vi.hoisted(() => ({
  ids: ['chat'],
  done: [] as string[],
  outcomes: {} as Record<string, ConvoOutcome>,
}));

vi.mock('../src/contexts/AiChatContext', () => {
  const api = {
    state: {
      messages: [],
      busyConvos: busy.ids,
      doneConvos: busy.done,
      convoOutcomes: busy.outcomes,
      ipcClient: {
        listConversations: async () => list,
        currentConversationId: () => 'chat',
        conversationStore: () => undefined,
      },
    },
    actions: {},
  };
  return { useAiChat: () => api };
});

beforeEach(() => setChatMode('normal'));
afterEach(() => {
  cleanup();
  localStorage.clear();
});

describe('Sidebar running dot', () => {
  it('Nomi rows show the running dot while that conversation is replying', async () => {
    const view = render(
      <Sidebar collapsed={false} onToggle={() => undefined} onNewChat={() => undefined} />,
    );
    const row = (id: string) =>
      view.container.querySelector(`[data-conversation-id="${id}"]`) as HTMLElement;
    // 会话列表是异步载入的
    await waitFor(() => expect(row('chat')).toBeTruthy());

    expect(row('chat').querySelector('[data-live="running"]')).toBeTruthy();
    // 仅保留行尾状态角标，不再渲染行首重复状态圆点
    expect(row('chat').querySelectorAll('[data-live]')).toHaveLength(1);
    expect(
      row('chat').querySelector('[data-testid="thread-live"]')?.getAttribute('data-live'),
    ).toBe('running');
    // 读屏也能读到「进行中」
    expect(row('chat').querySelector('[data-testid="thread-live"]')!.textContent).toBe('进行中');
    // 没在回复的会话不画点
    expect(row('idle').querySelector('[data-live="running"]')).toBeNull();
    expect(row('idle').querySelectorAll('[data-live]')).toHaveLength(0);
  });

  it('Nomi rows show the done dot for a turn that just finished', async () => {
    busy.done.push('idle');
    const view = render(
      <Sidebar collapsed={false} onToggle={() => undefined} onNewChat={() => undefined} />,
    );
    const row = (id: string) =>
      view.container.querySelector(`[data-conversation-id="${id}"]`) as HTMLElement;
    await waitFor(() => expect(row('idle')).toBeTruthy());

    // 跑完一轮但还没点进去：行首一个完成点
    expect(row('idle').querySelector('[data-live="done"]')).toBeTruthy();
    expect(row('idle').querySelector('[data-testid="thread-live"]')!.textContent).toBe('已完成');
    // 还在跑的会话看的是进行中的点，不重复
    expect(row('chat').querySelector('[data-live="done"]')).toBeNull();
    busy.done.length = 0;
  });

  it('当前打开着的会话跑完一轮不亮完成点，别的会话照常亮', async () => {
    // 让「chat」（当前打开的会话）不再运行，只标记为刚跑完
    const savedIds = [...busy.ids];
    busy.ids.length = 0;
    busy.done.push('chat', 'idle');
    const view = render(
      <Sidebar collapsed={false} onToggle={() => undefined} onNewChat={() => undefined} />,
    );
    const row = (id: string) =>
      view.container.querySelector(`[data-conversation-id="${id}"]`) as HTMLElement;
    await waitFor(() => expect(row('chat')).toBeTruthy());

    // 人就在这个会话里：不显示完成点 / 已完成角标
    expect(row('chat').querySelector('[data-live="done"]')).toBeNull();
    expect(row('chat').querySelector('[data-testid="thread-live"]')).toBeNull();
    // 其他会话的完成点不受影响
    expect(row('idle').querySelector('[data-live="done"]')).toBeTruthy();

    busy.done.length = 0;
    busy.ids.push(...savedIds);
  });

  it('Nomi 失败与主动停止渲染 error / stopped 点而不渲染 done 绿点 (#408)', async () => {
    busy.outcomes.idle = 'error';
    const r1 = render(
      <Sidebar collapsed={false} onToggle={() => undefined} onNewChat={() => undefined} />,
    );
    const row1 = (id: string) =>
      r1.container.querySelector(`[data-conversation-id="${id}"]`) as HTMLElement;
    await waitFor(() => expect(row1('idle')).toBeTruthy());
    expect(row1('idle').querySelector('[data-live="error"]')).toBeTruthy();
    expect(row1('idle').querySelector('[data-live="done"]')).toBeNull();
    cleanup();

    busy.outcomes.idle = 'stopped';
    const r2 = render(
      <Sidebar collapsed={false} onToggle={() => undefined} onNewChat={() => undefined} />,
    );
    const row2 = (id: string) =>
      r2.container.querySelector(`[data-conversation-id="${id}"]`) as HTMLElement;
    await waitFor(() => expect(row2('idle')).toBeTruthy());
    expect(row2('idle').querySelector('[data-live="stopped"]')).toBeTruthy();
    expect(row2('idle').querySelector('[data-live="done"]')).toBeNull();
    delete busy.outcomes.idle;
  });
});
