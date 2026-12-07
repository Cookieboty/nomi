/**
 * #503 手动「标记为未读 / 已读」：内存里的 unreadConvos + 落盘的元信息（unreadAt）。
 * 打开会话 = 已读：两边一起清。这里用 mock 的存储 / 标签接口，不碰真实 userData。
 */
import { describe, expect, it, vi } from 'vitest';

import { aiChatReducer, buildInitialState, type AiChatState } from '../src/contexts/aiChatState';
import { ConversationStore } from '../src/services/conversationStore';
import {
  markOpenedRead,
  metaUnread,
  persistUnreadMark,
  type UnreadChannel,
} from '../src/services/unreadMarks';

const NOW = 1_700_000_000_000;

/** mock 存储：只记 unreadAt，setUnread 与真实 store 一样跳过重复写入 */
function fakeStore(init: Record<string, { unreadAt?: number }> = {}) {
  const metas = new Map(Object.entries(init));
  const setUnread = vi.fn((id: string, unread: boolean) => {
    metas.set(id, unread ? { unreadAt: NOW } : {});
  });
  const store = {
    get: (id: string) => metas.get(id),
    setUnread,
    isManaged: (id: string) => id.startsWith('managed:'),
  };
  return { store, setUnread, metas };
}

function channel(
  over: Partial<UnreadChannel> = {},
): UnreadChannel & { updateManaged: ReturnType<typeof vi.fn> } {
  const updateManaged = vi.fn(async () => undefined);
  return {
    store: undefined,
    api: {},
    updateManaged,
    ...over,
  } as never;
}

describe('persistUnreadMark — Nomi 对话', () => {
  it('标未读写元信息（unreadAt = now），标已读删掉；不改内存的完成点', async () => {
    const { store, metas } = fakeStore({ c1: {} });
    const ch = channel({ store });
    expect(
      await persistUnreadMark({
        target: { id: 'c1' },
        unread: true,
        now: NOW,
        channel: ch,
        memoryUnread: false,
      }),
    ).toBe(true);
    expect(metas.get('c1')!.unreadAt).toBe(NOW);
    expect(store.setUnread).toHaveBeenCalledWith('c1', true);

    expect(
      await persistUnreadMark({
        target: { id: 'c1' },
        unread: false,
        now: NOW,
        channel: ch,
        memoryUnread: true,
      }),
    ).toBe(true);
    expect(metas.get('c1')!.unreadAt).toBeUndefined();
  });

  it('普通会话没标过未读就点开 / 标已读：不写盘', async () => {
    const { store } = fakeStore({ c1: {} });
    const changed = await persistUnreadMark({
      target: { id: 'c1' },
      unread: false,
      now: NOW,
      channel: channel({ store }),
      memoryUnread: false,
    });
    expect(changed).toBe(false);
    expect(store.setUnread).not.toHaveBeenCalled();
  });

  it('托管会话走 conversations.runtimeUpdateMeta（unreadAt / null）并刷新元信息', async () => {
    const { store } = fakeStore({ 'managed:c1': {} });
    const refreshManaged = vi.fn(async () => undefined);
    const ch = channel({ store, refreshManaged });
    await persistUnreadMark({
      target: { id: 'managed:c1' },
      unread: true,
      now: NOW,
      channel: ch,
      memoryUnread: false,
    });
    expect(ch.updateManaged).toHaveBeenCalledWith('managed:c1', { unreadAt: NOW });
    expect(refreshManaged).toHaveBeenCalledWith('managed:c1');
    expect(store.setUnread).not.toHaveBeenCalled();
  });

  it('没有存储（独立渲染的侧栏）时只改内存', async () => {
    const changed = await persistUnreadMark({
      target: { id: 'c1' },
      unread: true,
      now: NOW,
      channel: channel(),
      memoryUnread: false,
    });
    expect(changed).toBe(true);
  });
});

describe('persistUnreadMark — CLI 标签', () => {
  it('标未读 / 已读都发给标签，已经是目标状态时不重复发', async () => {
    const tabMarkUnread = vi.fn(async () => ({}));
    const ch = channel({ store: fakeStore().store, api: { harness: { tabMarkUnread } } });
    await persistUnreadMark({
      target: { id: 'c1', tabId: 't1', backend: 'claude' },
      unread: true,
      now: NOW,
      channel: ch,
      memoryUnread: false,
    });
    expect(tabMarkUnread).toHaveBeenCalledWith({ id: 't1', unreadAt: NOW });

    tabMarkUnread.mockClear();
    await persistUnreadMark({
      target: { id: 'c1', tabId: 't1', backend: 'claude' },
      unread: true,
      now: NOW,
      channel: ch,
      memoryUnread: true,
      tabUnreadAt: NOW,
    });
    expect(tabMarkUnread).not.toHaveBeenCalled();

    await persistUnreadMark({
      target: { id: 'c1', tabId: 't1', backend: 'claude' },
      unread: false,
      now: NOW,
      channel: ch,
      memoryUnread: true,
      tabUnreadAt: NOW,
    });
    expect(tabMarkUnread).toHaveBeenCalledWith({ id: 't1', unreadAt: null });
  });
});

describe('markOpenedRead', () => {
  it('元信息里记着未读才清（Nomi：setUnread(false)；标签：tabMarkUnread null）', async () => {
    const { store } = fakeStore({ c1: { unreadAt: 5 } });
    await markOpenedRead({ target: { id: 'c1' }, now: NOW, channel: channel({ store }) });
    expect(store.setUnread).toHaveBeenCalledWith('c1', false);

    const clean = fakeStore({ c2: {} }).store;
    await markOpenedRead({ target: { id: 'c2' }, now: NOW, channel: channel({ store: clean }) });
    expect(clean.setUnread).not.toHaveBeenCalled();

    const tabMarkUnread = vi.fn(async () => ({}));
    const ch = channel({ store: fakeStore().store, api: { harness: { tabMarkUnread } } });
    await markOpenedRead({
      target: { id: 'c3', tabId: 't3', backend: 'claude' },
      now: NOW,
      channel: ch,
      tabUnreadAt: 9,
    });
    expect(tabMarkUnread).toHaveBeenCalledWith({ id: 't3', unreadAt: null });
  });
});

describe('metaUnread', () => {
  it('Nomi 看会话自己的 unreadAt，CLI 看标签的', () => {
    expect(metaUnread({ unreadAt: 1 })).toBe('manual');
    expect(metaUnread({})).toBeNull();
    expect(metaUnread({ unreadAt: 1, tabId: 't1' }, {})).toBeNull();
    expect(metaUnread({ tabId: 't1' }, { unreadAt: 2 })).toBe('done');
  });
});

describe('reducer：手动未读', () => {
  const run = (from: AiChatState, ...actions: Parameters<typeof aiChatReducer>[1][]) =>
    actions.reduce((s, a) => aiChatReducer(s, a), from);

  it('SET_UNREAD 记下 / 清除，状态不变时同一个引用', () => {
    let s = run(buildInitialState(), { type: 'SET_UNREAD', convoId: 'c1', unread: true });
    expect(s.unreadConvos).toEqual(['c1']);
    const same = aiChatReducer(s, { type: 'SET_UNREAD', convoId: 'c1', unread: true });
    expect(same).toBe(s);
    s = run(s, { type: 'SET_UNREAD', convoId: 'c1', unread: false });
    expect(s.unreadConvos).toEqual([]);
  });

  it('打开会话（SET_MESSAGES）同时清掉完成点与手动未读', () => {
    const s = run(
      buildInitialState(),
      { type: 'SET_LOADING', payload: true, convoId: 'c1' },
      { type: 'SET_LOADING', payload: false, convoId: 'c1' },
      { type: 'SET_UNREAD', convoId: 'c1', unread: true },
      { type: 'SET_UNREAD', convoId: 'c2', unread: true },
    );
    expect(s.doneConvos).toEqual(['c1']);
    expect(s.unreadConvos).toEqual(['c1', 'c2']);
    const opened = aiChatReducer(s, { type: 'SET_MESSAGES', payload: [], convoId: 'c1' });
    expect(opened.doneConvos).toEqual([]);
    expect(opened.unreadConvos).toEqual(['c2']);
    // 别的会话的未读不受影响
    expect(aiChatReducer(opened, { type: 'CLEAR_DONE', convoId: 'c1' }).unreadConvos).toEqual([
      'c2',
    ]);
  });

  it('CLEAR_MESSAGES（新建会话）也清掉该会话的手动未读', () => {
    const s = run(
      buildInitialState(),
      { type: 'SET_UNREAD', convoId: 'c1', unread: true },
      { type: 'CLEAR_MESSAGES', convoId: 'c1' },
    );
    expect(s.unreadConvos).toEqual([]);
  });

  it('HYDRATE_UNREAD：从元信息补回未读（done / manual），重复补不叠加，空列表不改引用', () => {
    const base = buildInitialState();
    const s = run(
      base,
      {
        type: 'HYDRATE_UNREAD',
        entries: [
          { id: 'a', kind: 'done' },
          { id: 'b', kind: 'manual' },
        ],
      },
      { type: 'HYDRATE_UNREAD', entries: [{ id: 'a', kind: 'done' }] },
    );
    expect(s.doneConvos).toEqual(['a']);
    expect(s.unreadConvos).toEqual(['b']);
    expect(aiChatReducer(s, { type: 'HYDRATE_UNREAD', entries: [] })).toBe(s);
  });
});

describe('ConversationStore.setUnread', () => {
  it('落盘在元信息 unreadAt 上，不改更新时间；置顶 / 已读不影响别的字段', () => {
    const store = new ConversationStore({ now: () => NOW });
    const a = store.create({ name: 'a' }).id;
    const before = store.get(a)!.updatedAt;
    store.setUnread(a, true);
    expect(store.get(a)!.unreadAt).toBe(NOW);
    expect(store.get(a)!.updatedAt).toBe(before);
    // 幂等：已经是未读时不再改（同一个元信息引用）
    const meta = store.get(a);
    store.setUnread(a, true);
    expect(store.get(a)).toBe(meta);
    store.setUnread(a, false);
    expect(store.get(a)!.unreadAt).toBeUndefined();
    expect(store.get(a)!.updatedAt).toBe(before);
  });
});
