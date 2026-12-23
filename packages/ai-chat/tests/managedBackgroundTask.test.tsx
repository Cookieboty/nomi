// @vitest-environment happy-dom
import { ContractError } from '@nomi-ai/contract';
import { t } from '@nomi-ai/ui';
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { AiChatState } from '../src/contexts/AiChatContext';
import type { ActiveStream } from '../src/contexts/chatTurn';
import { useBackgroundHandoff } from '../src/contexts/sends/backgroundHandoff';
import { buildManagedHandoffSnapshot } from '../src/contexts/sends/managedSend';
import { useAiChatBridges } from '../src/contexts/useAiChatBridges';
import type { ChatMessage } from '../src/types/chat';
import type { IPCClient } from '../src/types/ipc';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(() => {
  cleanup();
  resetFakeApi();
  vi.restoreAllMocks();
});

const forbidden = () =>
  vi.fn(() => {
    throw new Error('view must not write a managed conversation');
  });

const prior: ChatMessage = { id: 'old', role: 'assistant', content: 'earlier', timestamp: 1 };

function setup(opts: {
  managed: boolean;
  authoritative?: ChatMessage[];
  messages?: ChatMessage[];
  activeStream?: Map<string, ActiveStream>;
}) {
  const refreshManaged = vi.fn(async () => undefined);
  const getChatHistory = vi.fn(async () => opts.authoritative ?? [prior]);
  const save = opts.managed ? forbidden() : vi.fn(async () => undefined);
  const client = {
    ensureConversationId: () => 'c',
    currentConversationId: () => 'c',
    isManagedConversation: () => opts.managed,
    conversationStore: () => ({
      get: () => ({ id: 'c', backend: 'nomi', projectId: 'p1' }),
      getMessages: () => opts.messages ?? [prior],
      refreshManaged,
    }),
    getChatHistory,
    saveMessage: save,
    saveMessageTo: save,
  } as unknown as IPCClient;
  const dispatch = vi.fn();
  const stateRef = {
    current: { ipcClient: client, messages: opts.messages ?? [prior], config: {} } as AiChatState,
  };
  const activeStream = { current: opts.activeStream ?? new Map<string, ActiveStream>() };
  const hook = renderHook(() => useBackgroundHandoff({ stateRef, dispatch, activeStream }));
  return { hook, dispatch, save, refreshManaged, getChatHistory, activeStream };
}

const actions = (dispatch: ReturnType<typeof vi.fn>, type: string) =>
  dispatch.mock.calls.map(([a]) => a).filter((a) => a.type === type);

describe('托管会话（CLI 底座）发后台任务', () => {
  it('不再拒绝：经内核写入两条记录，乐观显示用户这条，最终以内核投影为准', async () => {
    const authoritative: ChatMessage[] = [
      prior,
      { id: 'm_x', role: 'user', content: '扫描全部 TODO', timestamp: 2 },
      {
        id: 'm_x__bg_task',
        role: 'assistant',
        content: 'moved',
        timestamp: 2,
        handoffTaskId: 't_bg',
      },
    ];
    const fake = installFakeApi({ 'tasks.handoffFromChat': () => ({ id: 't_bg' }) });
    const f = setup({ managed: true, authoritative });
    let id: string | null = null;
    await act(async () => {
      id = await f.hook.result.current.sendAsBackgroundTask('  扫描全部 TODO  ');
    });
    expect(id).toBe('t_bg');
    const inputs = fake.inputs('tasks.handoffFromChat') as Array<Record<string, unknown>>;
    expect(inputs).toHaveLength(1);
    expect(inputs[0]).toMatchObject({
      conversationId: 'c',
      projectId: 'p1',
      userGoal: '扫描全部 TODO',
    });
    expect(inputs[0]!.messageId).toEqual(expect.stringMatching(/^m_/));
    expect(inputs[0]!.reqId).toBeUndefined();

    const sets = actions(f.dispatch, 'SET_MESSAGES');
    // 先乐观显示用户这条（id 就是交给内核的 messageId）
    expect(sets[0].payload).toEqual([
      prior,
      expect.objectContaining({ id: inputs[0]!.messageId, role: 'user', content: '扫描全部 TODO' }),
    ]);
    // 最终换成内核投影（带 handoffTaskId 的任务卡）
    expect(sets.at(-1)).toEqual({ type: 'SET_MESSAGES', payload: authoritative, convoId: 'c' });
    expect(f.refreshManaged).toHaveBeenCalledWith('c');
    expect(f.save).not.toHaveBeenCalled();
    expect(actions(f.dispatch, 'ADD_MESSAGE')).toHaveLength(0);
    expect(actions(f.dispatch, 'SET_ERROR').filter((a) => a.payload)).toHaveLength(0);
  });

  it('会话正忙（内核 RUNTIME_BUSY）：撤掉乐观消息、明确提示，不写视图存储', async () => {
    installFakeApi({
      'tasks.handoffFromChat': () => {
        throw new ContractError('RUNTIME_BUSY', 'conversationruntime: not idle');
      },
    });
    const f = setup({ managed: true });
    let id: string | null = 'unset';
    await act(async () => {
      id = await f.hook.result.current.sendAsBackgroundTask('后台跑');
    });
    expect(id).toBeNull();
    expect(actions(f.dispatch, 'SET_MESSAGES').at(-1)).toEqual({
      type: 'SET_MESSAGES',
      payload: [prior],
      convoId: 'c',
    });
    expect(actions(f.dispatch, 'SET_ERROR').at(-1)?.payload).toBe(
      t('ui.chat-settings.managed-error-busy'),
    );
    expect(actions(f.dispatch, 'SET_ERROR').map((a) => a.payload)).not.toContain(
      t('ui.chat-settings.managed-unsupported'),
    );
    expect(f.save).not.toHaveBeenCalled();
  });

  it('非托管会话：原路径不变（视图写两条，不带 messageId）', async () => {
    const fake = installFakeApi({ 'tasks.handoffFromChat': () => ({ id: 't_plain' }) });
    const f = setup({ managed: false });
    await act(async () => {
      await f.hook.result.current.sendAsBackgroundTask('普通会话');
    });
    const inputs = fake.inputs('tasks.handoffFromChat') as Array<Record<string, unknown>>;
    expect(inputs[0]).toMatchObject({ conversationId: 'c', userGoal: '普通会话' });
    expect(inputs[0]!.messageId).toBeUndefined();
    const saved = f.save.mock.calls.map(([m]) => m as ChatMessage);
    expect(saved.some((m) => m.role === 'user' && m.content === '普通会话')).toBe(true);
    expect(saved.some((m) => m.role === 'assistant' && m.handoffTaskId === 't_plain')).toBe(true);
    expect(f.refreshManaged).not.toHaveBeenCalled();
  });
});

describe('托管会话（CLI / API 底座）运行中转后台', () => {
  it('成功接管：发 tasks.handoffFromChat（含快照与 reqId），不调用 controller.abort()，刷新托管缓存', async () => {
    const fake = installFakeApi({ 'tasks.handoffFromChat': () => ({ id: 't_in_flight' }) });
    const controller = new AbortController();
    const abortSpy = vi.spyOn(controller, 'abort');
    const messages: ChatMessage[] = [
      prior,
      { id: 'u_now', role: 'user', content: '分析当前项目', timestamp: 2 },
      {
        id: 'draft_1',
        role: 'assistant',
        content: '已经查到核心模块',
        timestamp: 2,
        trace: [{ type: 'tool', id: 'tc1', name: 'fs_search', status: 'done' }],
      },
    ];
    const map = new Map<string, ActiveStream>([
      [
        'c',
        {
          reqId: 'req_m1',
          convoId: 'c',
          projectId: 'p1',
          userGoal: '分析当前项目',
          controller,
          getHandoffSnapshot: () => buildManagedHandoffSnapshot(messages, '分析当前项目'),
        },
      ],
    ]);
    const f = setup({ managed: true, messages, activeStream: map });

    let id: string | null = null;
    await act(async () => {
      id = await f.hook.result.current.handoffCurrentToBackground();
    });
    expect(id).toBe('t_in_flight');
    expect(abortSpy).not.toHaveBeenCalled();
    expect(f.refreshManaged).toHaveBeenCalledWith('c');
    expect(f.save).not.toHaveBeenCalled();
    const inputs = fake.inputs('tasks.handoffFromChat') as Array<Record<string, unknown>>;
    expect(inputs).toHaveLength(1);
    expect(inputs[0]).toMatchObject({
      reqId: 'req_m1',
      conversationId: 'c',
      projectId: 'p1',
      userGoal: '分析当前项目',
      partialContent: '已经查到核心模块',
      progressSummary: 'fs_search(done)',
      historyContext: 'assistant: earlier',
    });
  });

  it('接管失败：保留前台流并给出错误提示，不调用 controller.abort()', async () => {
    installFakeApi({
      'tasks.handoffFromChat': () => {
        throw new ContractError('TASKS_STORAGE_ERROR', 'storage unavailable');
      },
    });
    const controller = new AbortController();
    const abortSpy = vi.spyOn(controller, 'abort');
    const map = new Map<string, ActiveStream>([
      [
        'c',
        {
          reqId: 'req_fail',
          convoId: 'c',
          userGoal: '分析项目',
          controller,
        },
      ],
    ]);
    const f = setup({ managed: true, activeStream: map });

    let id: string | null = 'unset';
    await act(async () => {
      id = await f.hook.result.current.handoffCurrentToBackground();
    });
    expect(id).toBeNull();
    expect(abortSpy).not.toHaveBeenCalled();
    expect(actions(f.dispatch, 'SET_ERROR').at(-1)?.payload).toBe(
      t('ui.providers-schedule.task-handoff-failed-kept-foreground', 'storage unavailable'),
    );
  });

  it('超长 userGoal 与 partialContent 自动按契约上限截断', async () => {
    const fake = installFakeApi({ 'tasks.handoffFromChat': () => ({ id: 't_clip' }) });
    const controller = new AbortController();
    const longGoal = 'G'.repeat(9500);
    const longPartial = `${'A'.repeat(5000)}${'B'.repeat(20000)}`;
    const map = new Map<string, ActiveStream>([
      [
        'c',
        {
          reqId: 'req_clip',
          convoId: 'c',
          userGoal: longGoal,
          controller,
          getHandoffSnapshot: () => ({
            partialContent: longPartial,
            progressSummary: '',
            historyContext: '',
          }),
        },
      ],
    ]);
    const f = setup({ managed: true, activeStream: map });

    await act(async () => {
      await f.hook.result.current.handoffCurrentToBackground();
    });
    const input = fake.inputs('tasks.handoffFromChat')[0] as Record<string, string>;
    expect(input.userGoal).toHaveLength(8000);
    expect(input.partialContent).toHaveLength(20000);
    expect(input.partialContent).toBe('B'.repeat(20000));
  });

  it('托管会话收到 delegate.completed（带 messageId 与 persisted）时使用 UPSERT 去重且不调 legacy save', async () => {
    const fake = installFakeApi(() => null);
    const f = setup({ managed: true });
    renderHook(() =>
      useAiChatBridges({
        ipcClient: {
          currentConversationId: () => 'c',
          isManagedConversation: () => true,
          saveMessage: f.save,
          saveMessageTo: f.save,
          conversationStore: () => ({
            getMessages: () => [prior],
            refreshManaged: f.refreshManaged,
          }),
        } as unknown as IPCClient,
        stateRef: {
          current: { ipcClient: {} as IPCClient, messages: [prior], config: {} } as AiChatState,
        },
        dispatch: f.dispatch,
        activeStream: { current: new Map() },
        inflight: { current: new Map() },
        sendStreamRef: { current: null },
      }),
    );

    await act(async () => {
      fake.emit('delegate.completed', {
        taskId: 't_bg',
        cli: 'nomi',
        status: 'done',
        summary: '托管任务完成总结',
        filesVerified: false,
        approvals: { asked: 0, denied: 0, timedOut: 0 },
        durationMs: 120,
        background: true,
        conversationId: 'c',
        messageId: 'delegate-t_bg-att1',
        persisted: true,
      });
      await fake.settle();
    });

    expect(f.save).not.toHaveBeenCalled();
    expect(actions(f.dispatch, 'ADD_MESSAGE')).toHaveLength(0);
    expect(actions(f.dispatch, 'UPSERT_MESSAGES')).toEqual([
      {
        type: 'UPSERT_MESSAGES',
        payload: [
          expect.objectContaining({
            id: 'delegate-t_bg-att1',
            handoffResultTaskId: 't_bg',
            origin: 'background',
          }),
        ],
      },
    ]);
  });
});
