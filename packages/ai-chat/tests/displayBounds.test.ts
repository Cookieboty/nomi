import { describe, expect, it } from 'vitest';

import { aiChatReducer, buildInitialState } from '../src/contexts/aiChatState';
import { createMemoryConversationKernel } from '../src/services/conversationKernel';
import { ConversationStore } from '../src/services/conversationStore';
import {
  DISPLAY_CACHE_TRACE_EVENTS,
  DISPLAY_SESSION_LIMIT,
  DISPLAY_SETTLED_TRACE_EVENTS,
  fitDisplayMessages,
  slimChatMessageForDisplay,
  slimHarnessMessagesForDisplay,
  slimTraceForDisplay,
} from '../src/services/conversationStore/displayBounds';
import type { HarnessTabMessage, HarnessTraceEvent } from '../src/services/harnessClient';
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

  it('先合并两万条 thinking 碎片再截尾，前置工具调用不会被碎片挤掉', () => {
    const trace: HarnessTraceEvent[] = [
      { type: 'tool', name: 'Read', status: 'done', id: 'keep-tool', at: 500, input: 'a.ts' },
      ...Array.from({ length: 20_000 }, (_, i) => ({
        type: 'thinking' as const,
        text: '思',
        at: 1000 + i,
      })),
    ];
    const slimMsg = slimChatMessageForDisplay(msg(1, { trace }));
    expect(slimMsg.trace).toHaveLength(2);
    expect(slimMsg.trace?.length).toBeLessThanOrEqual(DISPLAY_CACHE_TRACE_EVENTS);
    expect(slimMsg.trace?.[0]).toMatchObject({ type: 'tool', id: 'keep-tool' });
    expect(slimMsg.trace?.[1]?.type).toBe('thinking');
    if (slimMsg.trace?.[1]?.type === 'thinking') {
      expect(slimMsg.trace[1].text.length).toBeLessThanOrEqual(2048 + 1);
      expect(slimMsg.trace[1].at).toBe(1000);
      expect(slimMsg.trace[1].lastAt).toBe(20_999);
    }

    const settled = slimTraceForDisplay(trace, undefined, DISPLAY_SETTLED_TRACE_EVENTS);
    expect(settled).toHaveLength(2);
    expect(settled?.[0]).toMatchObject({ type: 'tool', id: 'keep-tool' });
  });

  it('slimHarnessMessagesForDisplay 截断 CLI 标签超大工具输出并复用未超限引用', () => {
    const small: HarnessTabMessage = {
      id: 'h1',
      role: 'assistant',
      content: 'ok',
      timestamp: 1,
      trace: [{ type: 'tool', name: 'Read', at: 1, input: 'a.ts', output: 'small' }],
    };
    const huge: HarnessTabMessage = {
      id: 'h2',
      role: 'assistant',
      content: 'ok',
      timestamp: 2,
      trace: [{ type: 'tool', name: 'Bash', at: 2, output: 'z'.repeat(10_000) }],
    };
    const slimmed = slimHarnessMessagesForDisplay([small, huge]);
    expect(slimmed[0]).toBe(small);
    expect(slimmed[1]).not.toBe(huge);
    const out = slimmed[1]?.trace?.[0];
    expect(out && 'output' in out ? out.output?.length : 0).toBeLessThanOrEqual(2048 + 1);
    expect(out && 'output' in out ? out.output?.endsWith('…') : false).toBe(true);
  });
});
