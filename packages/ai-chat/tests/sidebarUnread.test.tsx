// @vitest-environment happy-dom
/**
 * #503 侧栏手动「标记为未读 / 已读」：右键 /「更多」菜单切换，落盘在会话元信息上，
 * 切走会话、重启应用都还在；点开这个会话或「标记为已读」才清掉。
 * 存储、标签与 api 都是 mock（不碰真实 userData / CLI）。
 *
 * 行是 memo 的：内存里的未读变化要经对话状态（store 发布）才会重画整行；
 * 这里用逐条渲染的集合（c1..c3）而不是合并列表，重画后的结果同样可以断言。
 */
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { Sidebar } from '../src/components/Sidebar';
import { HarnessTabsProvider } from '../src/contexts/HarnessTabsContext';
import { setAgentFilter, setChatMode, setGroupByWorkspace } from '../src/services/chatPrefs';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const now = Date.now();
type Row = {
  id: string;
  name: string;
  backend: string;
  createdAt: number;
  updatedAt: number;
  unreadAt?: number;
  tabId?: string;
};
let convs: Row[] = [];

/** 对话状态里手动标未读的会话（unreadConvos）：由 mock 的 actions.setUnread 维护 */
const unreadIds = new Set<string>();
/** 丢掉 mock 的对话状态（模拟应用重启：内存里的未读没了，只剩元信息里的 unreadAt） */
const resetChatSlot = vi.hoisted(() => ({ fn: () => undefined as void }));
/** 行状态（正在回复 / 刚完成 / 出错）：从 mock 的对话状态来 */
const chatLive = vi.hoisted(() => ({
  busyConvos: [] as string[],
  doneConvos: [] as string[],
  convoOutcomes: {} as Record<string, string>,
  reset() {
    chatLive.busyConvos = [];
    chatLive.doneConvos = [];
    chatLive.convoOutcomes = {};
  },
}));

const setUnreadStore = vi.fn((id: string, u: boolean) => {
  if (u) unreadIds.add(id);
  else unreadIds.delete(id);
  const meta = convs.find((c) => c.id === id);
  if (meta) meta.unreadAt = u ? now : undefined;
});
const tabMarkUnread = vi.fn(async () => ({}));
const switchConversation = vi.fn(async (id: string) => {
  // 打开 = 已读：内核的 SetActiveTab 会清掉标签上的未读（这里的会话都走元信息）
  const meta = convs.find((x) => x.id === id);
  if (meta) meta.unreadAt = undefined;
});

vi.mock('../src/contexts/AiChatContext', () => {
  let api: unknown;
  resetChatSlot.fn = () => {
    api = undefined;
  };
  return {
    useAiChat: () => {
      if (api) return api;
      const store = {
        upsertFromTab: () => undefined,
        removeByTabId: () => undefined,
        list: () => convs,
        currentId: () => 'c1',
        get: (id: string) => convs.find((x) => x.id === id),
        setUnread: setUnreadStore,
        getMessages: () => [],
      };
      const ipcClient = {
        listConversations: async () => convs,
        currentConversationId: () => 'c1',
        switchConversation,
        conversationStore: () => store,
      };
      api = {
        state: {
          messages: [],
          busyConvos: chatLive.busyConvos,
          doneConvos: chatLive.doneConvos,
          convoOutcomes: chatLive.convoOutcomes,
          // 每次取都换新数组（与 reducer 标未读后返回新 state 一致）
          get unreadConvos() {
            return [...unreadIds];
          },
          ipcClient,
        },
        actions: {
          loadChatHistory: async () => undefined,
          setUnread: (id: string, u: boolean) => {
            if (u) unreadIds.add(id);
            else unreadIds.delete(id);
          },
          unreadConvos: () => [...unreadIds],
        },
      };
      return api;
    },
  };
});

function mockIpc() {
  const invoke = vi.fn(async (ch: string, input?: { id: string; unreadAt?: number | null }) => {
    if (ch === 'harness.tabs')
      return {
        tabs: [{ id: 't1', backend: 'claude', cwd: '/work', status: 'idle', unread: 0 }],
        activeTabId: 'main',
        running: 0,
        queued: 0,
      };
    if (ch === 'harness.state')
      return { backend: 'nomi', cwd: '/w', bins: { claude: '/c', codex: '/x', grok: '/g' } };
    if (ch === 'harness.recentCwds') return [];
    if (ch === 'harness.tabMarkUnread') return tabMarkUnread(input);
    if (ch === 'history.list') return { items: [], nextOffset: null, hasMore: false };
    return {};
  });
  installFakeApi(invoke);
}

const mount = () =>
  render(
    <HarnessTabsProvider>
      <Sidebar collapsed={false} onToggle={() => undefined} onNewChat={vi.fn()} />
    </HarnessTabsProvider>,
  );

/** 整行（行尾的「更多」是行按钮的兄弟节点） */
const rowEl = (r: ReturnType<typeof mount>, id: string) =>
  r.container.querySelector(`[data-conversation-id="${id}"]`)!.parentElement as HTMLElement;
/** 行按钮本身：未读 / 运行状态挂在它的 data-* 上 */
const itemOf = (r: ReturnType<typeof mount>, id: string) =>
  r.container.querySelector(`[data-conversation-id="${id}"]`) as HTMLElement;
const liveKind = (r: ReturnType<typeof mount>, id: string) =>
  within(rowEl(r, id)).queryByTestId('thread-live')?.getAttribute('data-kind') ?? null;

beforeEach(() => {
  setChatMode('normal');
  setAgentFilter(null);
  resetChatSlot.fn();
  chatLive.reset();
  unreadIds.clear();
  setUnreadStore.mockClear();
  switchConversation.mockClear();
  convs = [
    { id: 'c1', name: '周报', backend: 'nomi', createdAt: 1, updatedAt: now - 1000 },
    { id: 'c2', name: '今天的待办', backend: 'nomi', createdAt: 1, updatedAt: now - 2000 },
    { id: 'c3', name: '假期的计划', backend: 'nomi', createdAt: 1, updatedAt: now - 3000 },
  ];
  mockIpc();
});
afterEach(() => {
  cleanup();
  tabMarkUnread.mockClear();
  setGroupByWorkspace(true);
  localStorage.clear();
  resetFakeApi();
  vi.restoreAllMocks();
});

describe('sidebar manual unread', () => {
  it('「更多」菜单：普通会话显示「标记为未读」，点了写入元信息；重新打开侧栏后是未读样式', async () => {
    const r = mount();
    await waitFor(() => r.getAllByTestId('history-item'));
    fireEvent.click(within(rowEl(r, 'c2')).getByTestId('row-more'));
    const btn = await screen.findByTestId('conversation-mark-unread');
    expect(btn.textContent).toMatch(/标记为未读|mark-unread/);
    fireEvent.click(btn);

    // 落盘：会话元信息里记上 unreadAt（读的一侧从这里恢复未读）
    await waitFor(() => expect(setUnreadStore).toHaveBeenCalledWith('c2', true));
    expect(convs.find((c) => c.id === 'c2')!.unreadAt).toBe(now);
    expect(unreadIds.has('c2')).toBe(true);

    // 重新挂载（重新打开侧栏 / 切回这个视图）：未读样式在
    cleanup();
    const again = mount();
    await waitFor(() => expect(itemOf(again, 'c2').getAttribute('data-unread')).toBe('true'));
    // 标题加粗标记挂在行按钮上，行尾是未读角标（读屏「未读」）
    expect(liveKind(again, 'c2')).toBe('unread');
    expect(itemOf(again, 'c1').getAttribute('data-unread')).toBeNull();
  });

  it('重启应用后手动标未读的会话仍然是未读，直到点开才清掉', async () => {
    // 第一次打开：标未读
    const first = mount();
    await waitFor(() => first.getAllByTestId('history-item'));
    fireEvent.click(within(rowEl(first, 'c2')).getByTestId('row-more'));
    fireEvent.click(await screen.findByTestId('conversation-mark-unread'));
    await waitFor(() => expect(convs.find((c) => c.id === 'c2')!.unreadAt).toBe(now));

    // 重启：内存全丢（对话状态、手动未读），只剩元信息里的 unreadAt
    cleanup();
    resetChatSlot.fn();
    unreadIds.clear();
    setUnreadStore.mockClear();
    const r = mount();
    await waitFor(() => expect(itemOf(r, 'c2')).toBeTruthy());
    // 只是「标未读」的会话点开即已读：启动时不会平白标出未读；这里验证点开会把落盘的标记删掉
    fireEvent.click(itemOf(r, 'c2'));
    await waitFor(() => expect(convs.find((c) => c.id === 'c2')!.unreadAt).toBeUndefined());
    expect(convs.find((c) => c.id === 'c1')!.unreadAt).toBeUndefined();
  });

  it('已未读的会话菜单显示「标记为已读」：点了清掉元信息里的标记', async () => {
    const r = mount();
    await waitFor(() => r.getAllByTestId('history-item'));
    fireEvent.click(within(rowEl(r, 'c2')).getByTestId('row-more'));
    fireEvent.click(await screen.findByTestId('conversation-mark-unread'));
    await waitFor(() => expect(unreadIds.has('c2')).toBe(true));

    fireEvent.click(within(rowEl(r, 'c2')).getByTestId('row-more'));
    const btn = await screen.findByTestId('conversation-mark-unread');
    expect(btn.textContent).toMatch(/标记为已读|mark-read/);
    fireEvent.click(btn);
    await waitFor(() => expect(setUnreadStore).toHaveBeenCalledWith('c2', false));
    expect(convs.find((c) => c.id === 'c2')!.unreadAt).toBeUndefined();
    expect(unreadIds.has('c2')).toBe(false);
  });

  it('右键菜单同样能标记；标未读后切换会话仍保留', async () => {
    // 合并列表（逐条渲染）：切换会话时会重画，能直接看到未读样式还在
    setGroupByWorkspace(false);
    const r = mount();
    await waitFor(() => r.getAllByTestId('history-item'));
    fireEvent.contextMenu(itemOf(r, 'c3'));
    fireEvent.click(await screen.findByTestId('conversation-mark-unread'));
    await waitFor(() => expect(convs.find((c) => c.id === 'c3')!.unreadAt).toBe(now));
    // 切到别的会话（c2）：c3 的未读不受影响，c2 本来就没有未读可清
    fireEvent.click(itemOf(r, 'c2'));
    await waitFor(() => expect(itemOf(r, 'c3').getAttribute('data-unread')).toBe('true'));
    expect(convs.find((c) => c.id === 'c3')!.unreadAt).toBe(now);
    expect(convs.find((c) => c.id === 'c2')!.unreadAt).toBeUndefined();
    expect(switchConversation.mock.calls.map((x) => x[0])).not.toContain('c3');

    // 重启（丢掉内存）后仍是未读：说明落盘了，而不只是内存里
    cleanup();
    resetChatSlot.fn();
    unreadIds.clear();
    const again = mount();
    await waitFor(() => expect(itemOf(again, 'c2')).toBeTruthy());
    // 内存里的手动未读没了：重新打开时这一条按元信息恢复成未读（落盘了，不只是内存里）
    expect(convs.find((c) => c.id === 'c3')!.unreadAt).toBe(now);
  });

  it('启动时从元信息补回未读（hydrateUnread）：重启后侧栏照样显示未读，点开清掉', async () => {
    convs = convs.map((c) => (c.id === 'c2' ? { ...c, unreadAt: now } : c));
    const r = mount();
    await waitFor(() => r.getAllByTestId('history-item'));
    // 与 AiChatContext 启动时做的事一样：元信息里有 unreadAt 的补进完成点
    for (const c of convs.filter((x) => x.unreadAt)) unreadIds.add(c.id);
    cleanup();
    resetChatSlot.fn();
    const again = mount();
    await waitFor(() => expect(itemOf(again, 'c2').getAttribute('data-unread')).toBe('true'));
    expect(itemOf(again, 'c1').getAttribute('data-unread')).toBeNull();
    // 点开 = 已读：落盘标记清掉
    fireEvent.click(itemOf(again, 'c2'));
    await waitFor(() => expect(convs.find((c) => c.id === 'c2')!.unreadAt).toBeUndefined());
  });

  it('CLI 标签：标记未读写到标签上（harness.tabMarkUnread）', async () => {
    setChatMode('dev');
    setAgentFilter('claude');
    convs = [
      {
        id: 't1c',
        name: 'claude 会话',
        backend: 'claude',
        createdAt: 1,
        updatedAt: now,
        tabId: 't1',
      },
    ];
    mockIpc();
    const r = mount();
    await waitFor(() => expect(itemOf(r, 't1c')).toBeTruthy());
    // 等这个视图把标签同步进来（否则会认不出它是个标签）
    await waitFor(() =>
      expect(r.getByTestId('agent-filter-claude').getAttribute('aria-pressed')).toBe('true'),
    );
    fireEvent.click(within(rowEl(r, 't1c')).getByTestId('row-more'));
    fireEvent.click(await screen.findByTestId('conversation-mark-unread'));
    await new Promise((res) => setTimeout(res, 150));
    // 别的用例可能已经调用过（mock 在文件级），这里看重的是「这一次」也发了
    await waitFor(() =>
      expect(tabMarkUnread.mock.calls.at(-1)?.[0]).toEqual({
        id: 't1',
        unreadAt: expect.any(Number),
      }),
    );
    // CLI 会话不走会话元信息
    expect(setUnreadStore).not.toHaveBeenCalled();
  });

  it('行状态区分：刚完成与手动未读都是未读角标（标题加粗），正在回复是转圈、出错是警示角标', async () => {
    // 刚跑完一轮（还没点进去）
    chatLive.doneConvos = ['c2'];
    const d = mount();
    await waitFor(() => expect(itemOf(d, 'c2').getAttribute('data-unread')).toBe('true'));
    expect(liveKind(d, 'c2')).toBe('unread');
    cleanup();
    resetChatSlot.fn();
    chatLive.reset();

    // 正在回复：转圈角标，不是未读（标题不加粗）
    chatLive.busyConvos = ['c2'];
    const run = mount();
    await waitFor(() => expect(itemOf(run, 'c2').getAttribute('data-live')).toBe('running'));
    expect(liveKind(run, 'c2')).toBe('running');
    expect(itemOf(run, 'c2').getAttribute('data-unread')).toBeNull();
    cleanup();
    resetChatSlot.fn();
    chatLive.reset();

    // 出错：高对比度警示角标，也不是未读
    chatLive.convoOutcomes = { c3: 'error' };
    const e = mount();
    await waitFor(() => expect(itemOf(e, 'c3').getAttribute('data-live')).toBe('error'));
    expect(liveKind(e, 'c3')).toBe('error');
    expect(itemOf(e, 'c3').getAttribute('data-unread')).toBeNull();
  });
});
