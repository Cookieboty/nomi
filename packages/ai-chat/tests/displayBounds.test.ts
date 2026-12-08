import { describe, expect, it } from 'vitest';

import { aiChatReducer, buildInitialState } from '../src/contexts/aiChatState';
import { createMemoryConversationKernel } from '../src/services/conversationKernel';
import { ConversationStore } from '../src/services/conversationStore';
import {
  boundDisplayMessages,
  DISPLAY_SESSION_LIMIT,
  fitDisplayMessages,
  slimChatMessageForDisplay,
  slimTraceForDisplay,
} from '../src/services/conversationStore/displayBounds';
import type { ChatMessage } from '../src/types/chat';

const msg = (i: number, extra: Partial<ChatMessage> = {}): ChatMessage => ({
  id: `m${i}`,
  role: i % 2 ? 'assistant' : 'user',
  content: `c${i}`,
  timestamp: i,
  ...(i % 2
    ? {
        steps: JSON.stringify([{ role: 'assistant', content: `step-${i}` }]),
        trace: [
          {
            type: 'tool',
            name: 'bash',
            at: i,
            input: 'x'.repeat(5000),
            output: 'ok',
          },
        ],
      }
    : {}),
  ...extra,
});

describe('displayBounds：进行中会话边界', () => {
  it('slim 去掉 steps 并截断轨迹大字段', () => {
    const slim = slimChatMessageForDisplay(msg(1));
    expect(slim.steps).toBeUndefined();
    expect(slim.trace?.[0]?.input?.length).toBeLessThanOrEqual(2048 + 1);
    expect(slim.trace?.[0]?.input?.endsWith('…')).toBe(true);
  });

  it('fitDisplayMessages 保留尾部并报告 dropped', () => {
    const all = Array.from({ length: DISPLAY_SESSION_LIMIT + 25 }, (_, i) => msg(i));
    const { messages, dropped } = fitDisplayMessages(all);
    expect(dropped).toBe(25);
    expect(messages).toHaveLength(DISPLAY_SESSION_LIMIT);
    expect(messages[0]?.id).toBe(`m${25}`);
    expect(messages.at(-1)?.id).toBe(`m${DISPLAY_SESSION_LIMIT + 24}`);
  });

  it('store append 超窗口后标记 earlier，内核仍有完整 steps', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel });
    const id = store.create('grow').id;
    await store.flush();
    for (let i = 0; i < DISPLAY_SESSION_LIMIT + 10; i++) {
      store.append(msg(i), id);
    }
    await store.flush();
    const cached = store.getMessages(id);
    expect(cached.length).toBeLessThanOrEqual(DISPLAY_SESSION_LIMIT);
    expect(store.hasEarlierMessages(id)).toBe(true);
    expect(cached.some((m) => m.steps)).toBe(false);
    const full = await store.loadMessagesForSend(id);
    expect(full.length).toBe(DISPLAY_SESSION_LIMIT + 10);
    expect(full.filter((m) => m.steps).length).toBeGreaterThan(0);
  });

  it('AiChat UPSERT 超窗口会裁尾部并置 displayTruncated', () => {
    let state = buildInitialState();
    for (let i = 0; i < DISPLAY_SESSION_LIMIT + 5; i++) {
      state = aiChatReducer(state, { type: 'UPSERT_MESSAGES', payload: [msg(i)] });
    }
    expect(state.messages.length).toBe(DISPLAY_SESSION_LIMIT);
    expect(state.displayTruncated).toBe(true);
    expect(state.messages.some((m) => m.steps)).toBe(false);
  });

  it('SET_MESSAGES 不因会话窗口裁掉 load-earlier 结果', () => {
    let state = buildInitialState();
    const payload = Array.from({ length: DISPLAY_SESSION_LIMIT + 15 }, (_, i) => msg(i));
    state = aiChatReducer(state, { type: 'SET_MESSAGES', payload, convoId: 'c1' });
    expect(state.messages.length).toBe(DISPLAY_SESSION_LIMIT + 15);
    expect(state.displayTruncated).toBeUndefined();
    // 仍会瘦身
    expect(state.messages.some((m) => m.steps)).toBe(false);
  });

  it('slimTraceForDisplay 可限制事件数', () => {
    const trace = Array.from({ length: 50 }, (_, i) => ({
      type: 'tool' as const,
      name: `t${i}`,
      at: i,
      input: 'hi',
    }));
    const capped = slimTraceForDisplay(trace, 100, 10);
    expect(capped).toHaveLength(10);
    expect(capped?.[0]?.name).toBe('t40');
  });
});
