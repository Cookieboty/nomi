import { describe, expect, it } from 'vitest';

import { createMemoryConversationKernel } from '../src/services/conversationKernel';
import { ConversationStore } from '../src/services/conversationStore';
import { DISPLAY_PAGE_LIMIT } from '../src/services/conversationStore/types';
import { alignSendHistoryWithFull } from '../src/services/IPCClient';
import type { ChatMessage } from '../src/types/chat';

const msg = (i: number, extra: Partial<ChatMessage> = {}): ChatMessage => ({
  id: `m${i}`,
  role: i % 2 ? 'assistant' : 'user',
  content: `c${i}`,
  timestamp: i,
  ...(i % 2
    ? {
        steps: JSON.stringify([{ role: 'assistant', content: `step-${i}` }]),
        trace: [{ type: 'tool', name: 'x' }],
      }
    : {}),
  ...extra,
});

describe('会话消息首屏分页与 display/full', () => {
  it('首屏只拉 display 尾部窗口，不含 steps，并标记 earlier', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel });
    const id = store.create('long').id;
    await store.flush();
    const all = Array.from({ length: 90 }, (_, i) => msg(i));
    await kernel.replace({ id, messages: all });
    store.invalidate();

    const page = await store.loadMessages(id);
    expect(page.length).toBe(DISPLAY_PAGE_LIMIT);
    expect(page[0]?.id).toBe('m50');
    expect(page.at(-1)?.id).toBe('m89');
    expect(page.some((m) => (m as { steps?: string }).steps)).toBe(false);
    expect(store.hasEarlierMessages(id)).toBe(true);
  });

  it('loadEarlier 向内核再取更早一页并拼到前面', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel });
    const id = store.create('long').id;
    await store.flush();
    await kernel.replace({ id, messages: Array.from({ length: 90 }, (_, i) => msg(i)) });
    store.invalidate();

    await store.loadMessages(id);
    const next = await store.loadEarlierMessages(id);
    expect(next.length).toBe(DISPLAY_PAGE_LIMIT * 2);
    expect(next[0]?.id).toBe('m10');
    expect(next.at(-1)?.id).toBe('m89');
    expect(store.hasEarlierMessages(id)).toBe(true);

    const third = await store.loadEarlierMessages(id);
    expect(third[0]?.id).toBe('m0');
    expect(store.hasEarlierMessages(id)).toBe(false);
  });

  it('发送用 full 能拿回 steps；短会话首屏仍是全部', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel });
    const id = store.create('short').id;
    await store.flush();
    await kernel.replace({ id, messages: [msg(0), msg(1), msg(2)] });
    store.invalidate();

    const display = await store.loadMessages(id);
    expect(display).toHaveLength(3);
    expect(store.hasEarlierMessages(id)).toBe(false);
    expect(display.some((m) => (m as { steps?: string }).steps)).toBe(false);

    const full = await store.loadMessagesForSend(id);
    expect(full).toHaveLength(3);
    expect((full[1] as { steps?: string }).steps).toContain('step-1');
  });

  it('长会话在 earlier=true 时调用 upsert / upsertAfter / removeMessage 不会丢掉更早历史与 steps', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel });
    const id = store.create('long-mutate').id;
    await store.flush();
    await kernel.replace({ id, messages: Array.from({ length: 90 }, (_, i) => msg(i)) });
    store.invalidate();

    await store.loadMessages(id);
    expect(store.hasEarlierMessages(id)).toBe(true);

    // 1. upsert 同 id 覆盖末尾消息（模拟记忆召回补充后二次落盘）
    await store.upsert(
      msg(88, { role: 'user', content: 'updated-88', memory: { text: 'mem', ids: ['k1'] } }),
      id,
    );
    // 2. upsertAfter 插在窗口内某条后面触发 replace 重排
    await store.upsertAfter(msg(880, { id: 'steer-1', role: 'user', content: 'steer' }), id, 'm87');
    // 3. removeMessage 删除刚插入的临时消息
    await store.removeMessage('steer-1', id);
    await store.flush();

    const full = await store.loadMessagesForSend(id);
    expect(full).toHaveLength(90);
    expect(full[0]?.id).toBe('m0');
    expect((full[1] as { steps?: string }).steps).toContain('step-1');
    expect(full.find((m) => m.id === 'm88')?.content).toBe('updated-88');

    // clear() 后重置 hasEarlierMessages 与 hasMessages
    store.clear(id);
    await store.flush();
    expect(store.hasEarlierMessages(id)).toBe(false);
    expect(store.hasMessages(id)).toBe(false);
  });

  it('显式传 beforeId 与 currentMessages 翻页（支持未缓存或 displayTruncated 场景），到顶不死循环', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel });
    const id = store.create('explicit-cursor').id;
    await store.flush();
    await kernel.replace({ id, messages: Array.from({ length: 60 }, (_, i) => msg(i)) });
    store.invalidate();

    const tail = [msg(50), msg(51)];
    const page1 = await store.loadEarlierMessages(id, { beforeId: 'm50', currentMessages: tail });
    expect(page1[0]?.id).toBe('m10');
    expect(page1.at(-1)?.id).toBe('m51');
    expect(store.hasEarlierMessages(id)).toBe(true);

    const page2 = await store.loadEarlierMessages(id, {
      beforeId: 'm10',
      currentMessages: page1,
    });
    expect(page2[0]?.id).toBe('m0');
    expect(page2).toHaveLength(52);
    expect(store.hasEarlierMessages(id)).toBe(false);

    // 到顶后即使再次传 beforeId 也不会重复或死循环
    const again = await store.loadEarlierMessages(id, { beforeId: 'm0', currentMessages: page2 });
    expect(again).toHaveLength(52);
    expect(store.hasEarlierMessages(id)).toBe(false);
  });

  it('alignSendHistoryWithFull：空 fallback 保持为空，末尾未落盘临时条保留且前面补齐 full steps', () => {
    const full = [msg(0), msg(1), msg(2), msg(3)];
    expect(alignSendHistoryWithFull([], full)).toEqual([]);

    const unsaved = msg(99, { id: 'temp-99', role: 'user', content: 'unsaved' });
    const slimmedWithUnsaved: ChatMessage[] = [
      { id: 'm2', role: 'user', content: 'c2', timestamp: 2 },
      { id: 'm3', role: 'assistant', content: 'c3', timestamp: 3 },
      unsaved,
    ];
    const aligned = alignSendHistoryWithFull(slimmedWithUnsaved, full);
    expect(aligned.map((m) => m.id)).toEqual(['m0', 'm1', 'm2', 'm3', 'temp-99']);
    expect((aligned[1] as { steps?: string }).steps).toContain('step-1');
    expect(aligned[4]?.content).toBe('unsaved');
  });
});
