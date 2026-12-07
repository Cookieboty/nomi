import { describe, expect, it } from 'vitest';

import { createMemoryConversationKernel } from '../src/services/conversationKernel';
import { ConversationStore } from '../src/services/conversationStore';
import { DISPLAY_PAGE_LIMIT } from '../src/services/conversationStore/types';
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
});
