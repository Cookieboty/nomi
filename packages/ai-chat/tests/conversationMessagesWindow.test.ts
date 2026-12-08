import { ContractError } from '@nomi-ai/contract';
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

  it('长会话单条更新/锚点插入/删除走 upsertMessage/removeMessage（不触发 replace），压缩插到 userMessage 前并剥离旧 steps', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel, retryDelays: [1], stalledRetryMs: 60_000 });
    const id = store.create('incremental').id;
    await store.flush();
    await kernel.replace({ id, messages: Array.from({ length: 90 }, (_, i) => msg(i)) });
    store.invalidate();
    await store.loadMessages(id);
    kernel.calls.length = 0;

    await store.upsert(msg(88, { role: 'user', content: 'with-mem' }), id);
    store.append(
      msg(90, {
        role: 'assistant',
        content: 'new-reply',
        steps: JSON.stringify([{ role: 'assistant', content: 'step-90' }]),
      }),
      id,
    );
    await store.upsertBefore(
      msg(900, { id: 'compact-1', role: 'assistant', origin: 'compaction', content: 'SUMMARY' }),
      id,
      'm88',
    );
    await store.upsertAfter(msg(901, { id: 'steer-1', role: 'user', content: 'steer' }), id, 'm87');
    await store.removeMessage('steer-1', id);
    await store.flush();

    expect(kernel.calls).not.toContain('replace');
    expect(kernel.calls).toContain('upsertMessage');
    expect(kernel.calls).toContain('removeMessage');

    const full = await store.loadMessagesForSend(id);
    const compIdx = full.findIndex((m) => m.id === 'compact-1');
    const u88Idx = full.findIndex((m) => m.id === 'm88');
    expect(compIdx).toBeGreaterThan(0);
    expect(u88Idx).toBe(compIdx + 1);
    expect((full[1] as { steps?: string }).steps).toBeUndefined();
    expect((full.find((m) => m.id === 'm90') as { steps?: string }).steps).toContain('step-90');
  });

  it('upsertMessage 遇到瞬时传输错误直接重发单条不退化为 put；BAD_REQUEST 立即放弃不卡队列', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel, retryDelays: [1], stalledRetryMs: 60_000 });
    const id = store.create('retry-policy').id;
    store.append(msg(0, { content: 'q0' }), id);
    await store.flush();
    kernel.calls.length = 0;

    let transientOnce = true;
    kernel.failNext = (name) => {
      if (name === 'upsertMessage' && transientOnce) {
        transientOnce = false;
        return new ContractError('TRANSPORT', 'WebSocket connection lost');
      }
      return false;
    };
    await store.upsert(msg(0, { content: 'q0-updated' }), id);
    await store.flush();
    expect(kernel.calls.filter((c) => c === 'upsertMessage')).toHaveLength(2);
    expect(kernel.calls).not.toContain('put');
    expect(kernel.data.messages.get(id)?.[0]?.content).toBe('q0-updated');

    // BAD_REQUEST（例如前端拦截超限帧）不重试直接放弃，且不阻塞后续写入
    kernel.calls.length = 0;
    kernel.failNext = (name) =>
      name === 'upsertMessage' ? new ContractError('BAD_REQUEST', 'frame too large') : false;
    await store.upsert(msg(0, { content: 'oversized' }), id);
    store.append(msg(2, { content: 'q2-still-works' }), id);
    await store.flush();
    expect(kernel.calls.filter((c) => c === 'upsertMessage')).toHaveLength(1);
    expect(kernel.data.messages.get(id)?.at(-1)?.content).toBe('q2-still-works');
    store.dispose();
  });
});
