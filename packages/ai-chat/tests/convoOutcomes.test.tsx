// @vitest-environment happy-dom
/**
 * #408：Nomi 流式发送出错（仅写错误卡片、未设 global error）或主动停止（stopGeneration）时，
 * 结束后的结果记录为 error / stopped，绝不标进 doneConvos 显示绿色完成圆点。
 */
import type { ClientAIClient } from '@nomi-ai/ai-sdk-client';
import { act, cleanup, render } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { AiChatContextProvider, useAiChat } from '../src/contexts/AiChatContext';
import {
  prepareConversationStore,
  resetPreparedConversationStore,
} from '../src/services/conversationBoot';
import { createMemoryConversationKernel } from '../src/services/conversationKernel';
import type { SdkIPCClient } from '../src/services/IPCClient';

import type { ApiMockState } from './helpers/knowledgeApi';

const apiMock = vi.hoisted(() => ({ transport: false }) as ApiMockState);
vi.mock('../src/services/api', async () =>
  (await import('./helpers/knowledgeApi')).createApiMock(apiMock),
);

type Api = ReturnType<typeof useAiChat>;

function mountClient(mode: 'ok' | 'fail' | 'hang') {
  let release: (() => void) | undefined;
  const client = {
    chat: {
      agentStream: vi.fn(() =>
        (async function* () {
          yield { type: 'delta', content: 'partial' };
          if (mode === 'fail') throw new Error('upstream boom');
          if (mode === 'hang') {
            await new Promise<void>((r) => {
              release = r;
            });
          }
        })(),
      ),
      stream: vi.fn(),
      sendMessage: vi.fn(),
      abort: vi.fn(),
      steer: vi.fn(async () => false),
    },
    memory: { userProfile: { get: () => undefined, set: vi.fn() } },
    dispose: vi.fn(),
  } as unknown as ClientAIClient;

  const ref: { api?: Api } = {};
  const Probe = () => {
    ref.api = useAiChat();
    return null;
  };
  const r = render(
    <AiChatContextProvider client={client}>
      <Probe />
    </AiChatContextProvider>,
  );
  return { ref: ref as { api: Api }, unmount: r.unmount, release: () => release?.() };
}

const tick = () => act(async () => void (await new Promise((r) => setTimeout(r, 0))));

describe('Nomi 发送结局 outcome (#408)', () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => {
    resetPreparedConversationStore();
    vi.restoreAllMocks();
    cleanup();
  });

  it('流式报错写入错误卡片时记为 error，不进 doneConvos', async () => {
    const kernel = createMemoryConversationKernel();
    await prepareConversationStore({ kernel });
    const ui = mountClient('fail');
    await tick();
    const ipc = ui.ref.api.state.ipcClient as SdkIPCClient;
    const id = ipc.conversationStore().create().id;
    ipc.conversationStore().switchTo(id);
    await act(async () => {
      await ui.ref.api.actions.loadChatHistory();
    });

    await act(async () => {
      await ui.ref.api.actions.sendStreamMessage('触发报错');
    });
    expect(ui.ref.api.state.doneConvos).toEqual([]);
    expect(ui.ref.api.state.convoOutcomes?.[id]).toBe('error');
  });

  it('主动调用 stopGeneration 中止生成时记为 stopped，不进 doneConvos', async () => {
    const kernel = createMemoryConversationKernel();
    await prepareConversationStore({ kernel });
    const ui = mountClient('hang');
    await tick();
    const ipc = ui.ref.api.state.ipcClient as SdkIPCClient;
    const id = ipc.conversationStore().create().id;
    ipc.conversationStore().switchTo(id);
    await act(async () => {
      await ui.ref.api.actions.loadChatHistory();
    });

    let sending!: Promise<void>;
    await act(async () => {
      sending = ui.ref.api.actions.sendStreamMessage('半路停下');
      await new Promise((r) => setTimeout(r, 20));
    });
    act(() => {
      ui.ref.api.actions.stopGeneration();
      ui.release();
    });
    await act(async () => {
      await sending;
    });
    expect(ui.ref.api.state.doneConvos).toEqual([]);
    expect(ui.ref.api.state.convoOutcomes?.[id]).toBe('stopped');
  });

  it('处于当前会话正常完成时不进 doneConvos、不写 unreadAt，切到新会话也不留完成点', async () => {
    const kernel = createMemoryConversationKernel();
    await prepareConversationStore({ kernel });
    const ui = mountClient('ok');
    await tick();
    const ipc = ui.ref.api.state.ipcClient as SdkIPCClient;
    const id = ipc.conversationStore().create().id;
    const otherId = ipc.conversationStore().create().id;
    ipc.conversationStore().switchTo(id);
    await act(async () => {
      await ui.ref.api.actions.loadChatHistory();
    });

    await act(async () => {
      await ui.ref.api.actions.sendStreamMessage('当前会话正常问答');
    });
    expect(ui.ref.api.state.doneConvos).toEqual([]);
    expect(ui.ref.api.state.convoOutcomes?.[id]).toBeUndefined();
    await tick();
    expect(ipc.conversationStore().get(id)?.unreadAt).toBeUndefined();

    // 切换到其他会话后，原会话仍然不留完成点与 unreadAt
    ipc.conversationStore().switchTo(otherId);
    await act(async () => {
      await ui.ref.api.actions.loadChatHistory();
    });
    expect(ui.ref.api.state.doneConvos).toEqual([]);
    expect(ipc.conversationStore().get(id)?.unreadAt).toBeUndefined();
  });

  it('发送中途切到其他会话（后台完成）时进 doneConvos 并写入 unreadAt', async () => {
    const kernel = createMemoryConversationKernel();
    await prepareConversationStore({ kernel });
    const ui = mountClient('hang');
    await tick();
    const ipc = ui.ref.api.state.ipcClient as SdkIPCClient;
    const bgId = ipc.conversationStore().create().id;
    const otherId = ipc.conversationStore().create().id;
    ipc.conversationStore().switchTo(bgId);
    await act(async () => {
      await ui.ref.api.actions.loadChatHistory();
    });

    let sending!: Promise<void>;
    await act(async () => {
      sending = ui.ref.api.actions.sendStreamMessage('切走后后台完成');
      await new Promise((r) => setTimeout(r, 20));
    });
    // 跑了一半切去别的会话
    ipc.conversationStore().switchTo(otherId);
    await act(async () => {
      await ui.ref.api.actions.loadChatHistory();
    });
    act(() => {
      ui.release();
    });
    await act(async () => {
      await sending;
    });
    expect(ui.ref.api.state.doneConvos).toEqual([bgId]);
    expect(ui.ref.api.state.convoOutcomes?.[bgId]).toBe('done');
    // #503：后台完成点落盘在 unreadAt 上（重启后侧栏照样显示未读）
    await tick();
    expect(ipc.conversationStore().get(bgId)?.unreadAt).toBeGreaterThan(0);
  });

  it('MARK_CONVO_OUTCOME：后台任务完成标记未读；查看中不留点；失败标记 error；handoff 不误标 stopped', async () => {
    const kernel = createMemoryConversationKernel();
    await prepareConversationStore({ kernel });
    const ui = mountClient('ok');
    await tick();
    const ipc = ui.ref.api.state.ipcClient as SdkIPCClient;
    const bgId = ipc.conversationStore().create().id;
    const viewingId = ipc.conversationStore().create().id;
    ipc.conversationStore().switchTo(viewingId);
    await act(async () => {
      await ui.ref.api.actions.loadChatHistory();
    });

    // 转后台结束（handoff: true）：不记为 stopped 也不误亮 done
    act(() => {
      ui.ref.api.dispatch({ type: 'SET_LOADING', payload: true, convoId: bgId });
      ui.ref.api.dispatch({
        type: 'SET_LOADING',
        payload: false,
        convoId: bgId,
        outcome: 'stopped',
        handoff: true,
      });
    });
    expect(ui.ref.api.state.doneConvos).toEqual([]);
    expect(ui.ref.api.state.convoOutcomes?.[bgId]).toBeUndefined();

    // 后台任务在非当前会话完成 → 亮起完成点并落盘 unreadAt
    act(() => {
      ui.ref.api.dispatch({ type: 'MARK_CONVO_OUTCOME', convoId: bgId, outcome: 'done' });
    });
    expect(ui.ref.api.state.doneConvos).toContain(bgId);
    expect(ui.ref.api.state.convoOutcomes?.[bgId]).toBe('done');
    await tick();
    expect(ipc.conversationStore().get(bgId)?.unreadAt).toBeGreaterThan(0);

    // 用户正在看的会话后台完成 → 不留未读点
    act(() => {
      ui.ref.api.dispatch({ type: 'MARK_CONVO_OUTCOME', convoId: viewingId, outcome: 'done' });
    });
    expect(ui.ref.api.state.doneConvos).not.toContain(viewingId);

    // 后台任务失败 → 移除完成点并标为 error
    act(() => {
      ui.ref.api.dispatch({ type: 'MARK_CONVO_OUTCOME', convoId: bgId, outcome: 'error' });
    });
    expect(ui.ref.api.state.doneConvos).not.toContain(bgId);
    expect(ui.ref.api.state.convoOutcomes?.[bgId]).toBe('error');
  });

  it('delegate.completed 后台完成：托管会话写入 doneConvos 并走 runtimeUpdateMeta 落盘 unreadAt', async () => {
    const prevTransport = apiMock.transport;
    const prevInvoke = apiMock.invoke;
    apiMock.transport = true;
    const updateMetaCalls: Array<{ id: string; unreadAt?: number | null }> = [];
    apiMock.invoke = vi.fn(async (name: string, input: unknown) => {
      if (name === 'conversations.runtimeUpdateMeta') {
        updateMetaCalls.push(input as { id: string; unreadAt?: number | null });
        return { ok: true };
      }
      return null;
    });
    try {
      const kernel = createMemoryConversationKernel();
      await prepareConversationStore({ kernel });
      const ui = mountClient('ok');
      await tick();
      const ipc = ui.ref.api.state.ipcClient as SdkIPCClient;
      const store = ipc.conversationStore();
      const managedId = store.create().id;
      const viewingId = store.create().id;
      vi.spyOn(store, 'isManaged').mockImplementation((id) => id === managedId);
      const refreshManagedSpy = vi
        .spyOn(store, 'refreshManaged')
        .mockImplementation(async () => undefined);
      const updateMetaSpy = vi.spyOn(store, 'updateMeta');
      store.switchTo(viewingId);
      await act(async () => {
        await ui.ref.api.actions.loadChatHistory();
      });

      await act(async () => {
        apiMock.router!.events.publish('delegate.completed', {
          taskId: 'task_bg_managed_1',
          cli: 'codex',
          status: 'done',
          background: true,
          persisted: true,
          conversationId: managedId,
          summary: '后台任务完成总结',
          filesVerified: false,
          approvals: { asked: 0, denied: 0, timedOut: 0 },
          durationMs: 1200,
        });
        await new Promise((r) => setTimeout(r, 20));
      });

      expect(ui.ref.api.state.doneConvos).toContain(managedId);
      expect(ui.ref.api.state.convoOutcomes?.[managedId]).toBe('done');
      expect(
        updateMetaCalls.some((c) => c.id === managedId && typeof c.unreadAt === 'number'),
      ).toBe(true);
      expect(refreshManagedSpy).toHaveBeenCalledWith(managedId);
      expect(updateMetaSpy).not.toHaveBeenCalledWith(managedId, expect.anything());
    } finally {
      apiMock.transport = prevTransport;
      apiMock.invoke = prevInvoke;
    }
  });
});
