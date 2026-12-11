import { ContractError } from '@nomi-ai/contract';
import { describe, expect, it } from 'vitest';

import { createMemoryConversationKernel } from '../src/services/conversationKernel';
import { ConversationStore } from '../src/services/conversationStore';

/**
 * 删除必须等内核确认：写不进去 / 被拒收 / 这个窗口没有内核时，delete() 返回 false，
 * 而且要把行放回列表 —— 不能像以前那样先乐观删掉、重启后又冒出来。
 */
describe('会话删除要拿到内核确认', () => {
  it('删成功：返回 true，内核里也没了', async () => {
    const kernel = createMemoryConversationKernel();
    const store = new ConversationStore({ kernel });
    const id = store.create('要删掉的').id;
    await store.flush();

    await expect(store.delete(id)).resolves.toBe(true);
    expect(store.list().some((c) => c.id === id)).toBe(false);
    const state = await kernel.state();
    expect(state.conversations.some((c) => c.id === id)).toBe(false);
  });

  it('内核拒收（永久错误）：返回 false，行放回列表', async () => {
    const memory = createMemoryConversationKernel();
    const kernel = {
      ...memory,
      remove: async () => {
        throw new ContractError({ code: 'BAD_REQUEST', message: 'nope' } as never);
      },
    };
    const store = new ConversationStore({ kernel, retryDelays: [1] });
    const id = store.create('删不掉的').id;
    await store.flush();

    await expect(store.delete(id)).resolves.toBe(false);
    expect(store.list().some((c) => c.id === id)).toBe(true);
  });

  it('写不进去（重试用尽）：返回 false，行放回列表', async () => {
    const memory = createMemoryConversationKernel();
    const kernel = {
      ...memory,
      remove: async () => {
        throw new Error('disk busy');
      },
    };
    const store = new ConversationStore({
      kernel,
      retryDelays: [1, 1, 1],
      stalledRetryMs: 60_000,
    });
    const id = store.create('写不进去').id;
    await store.flush();

    await expect(store.delete(id)).resolves.toBe(false);
    expect(store.list().some((c) => c.id === id)).toBe(true);
  });

  it('这个窗口没有内核：返回 false，不当成功', async () => {
    const store = new ConversationStore();
    const id = store.create('只在内存里').id;
    await expect(store.delete(id)).resolves.toBe(false);
    expect(store.list().some((c) => c.id === id)).toBe(true);
  });
});
