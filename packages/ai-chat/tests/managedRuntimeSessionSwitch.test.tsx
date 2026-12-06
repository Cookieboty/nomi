// @vitest-environment happy-dom
import { act, cleanup, render, waitFor } from '@testing-library/react';
import React, { useLayoutEffect } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import {
  ManagedRuntimeProvider,
  useManagedRuntime,
  type ManagedRuntimeContextValue,
} from '../src/contexts/ManagedRuntimeContext';
import { clearManagedDefaultRuntime } from '../src/services/chatPrefs';
import type { ChatMessage } from '../src/types/chat';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const harness = vi.hoisted(() => {
  const convos: Record<string, { id: string; backend: string; projectId?: string }> = {
    'conv-a': { id: 'conv-a', backend: 'nomi', projectId: 'p1' },
    'conv-b': { id: 'conv-b', backend: 'nomi', projectId: 'p1' },
  };
  const managedIds = new Set<string>(['conv-a', 'conv-b']);
  let currentId = 'conv-a';
  const store = {
    isNomi: (id: string) => Boolean(convos[id]),
    isManaged: (id: string) => managedIds.has(id),
    get: (id: string) => convos[id],
    currentId: () => currentId,
    defaultNomiProject: () => 'p1',
    hasMessages: () => false,
    updateMeta: vi.fn(),
    flush: vi.fn(async () => undefined),
    refreshManaged: vi.fn(async () => undefined),
  };
  const ipcClient = {
    currentConversationId: () => currentId,
    conversationStore: () => store,
    ensureConversationId: () => currentId,
  };
  const state = {
    messages: [] as ChatMessage[],
    ipcClient,
  };
  return {
    managedIds,
    store,
    ipcClient,
    state,
    setCurrentId: (id: string) => {
      currentId = id;
    },
  };
});

vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({
    state: harness.state,
    actions: { newConversation: async () => undefined },
    dispatch: () => undefined,
  }),
}));

const bridges = {
  computer: { status: 'unsupported' as const, detail: '' },
  mcp: { status: 'unsupported' as const, detail: '' },
  persona: { status: 'degraded' as const, detail: '' },
  memory: { status: 'degraded' as const, detail: '' },
  knowledge: { status: 'unsupported' as const, detail: '' },
  skills: { status: 'degraded' as const, detail: '' },
  attachments: { status: 'unsupported' as const, detail: '' },
};

function makeState(id: string, backend: string, model: string, permissionMode = 'ask', gen = 1) {
  return {
    id,
    backend,
    source: 'official',
    generation: gen,
    phase: 'idle',
    queued: 0,
    partial: '',
    detail: '',
    approvals: [],
    recovery: 'none',
    model,
    permissionMode,
    effort: '',
    capabilities: {
      resume: true,
      cancel: true,
      approval: true,
      attachments: false,
      permissionModes: ['deny', 'ask', 'acceptEdits', 'auto'],
      degraded: [],
      bridges,
    },
  };
}

const choices = [
  {
    id: 'api',
    available: true,
    status: 'requires-provider',
    detail: '',
    login: 'not-applicable',
    requiresProject: false,
    degraded: [],
    models: [{ id: 'chat-route', label: 'Gateway Default' }],
    permissionModes: ['deny', 'ask', 'acceptEdits', 'auto'],
    bridges,
  },
  {
    id: 'claude',
    available: true,
    status: 'ready',
    detail: '',
    login: 'unverified',
    requiresProject: true,
    degraded: [],
    models: [
      { id: 'claude-sonnet-4-5', label: 'Claude Sonnet 4.5' },
      { id: 'claude-opus-4-5', label: 'Claude Opus 4.5' },
    ],
    permissionModes: ['deny', 'ask', 'acceptEdits', 'auto'],
    bridges,
  },
  {
    id: 'gemini',
    available: true,
    status: 'ready',
    detail: '',
    login: 'unverified',
    requiresProject: true,
    degraded: [],
    models: [{ id: 'gemini-2.5-pro', label: 'Gemini 2.5 Pro' }],
    permissionModes: ['deny', 'ask', 'acceptEdits'],
    bridges,
  },
];

const ctxHolder: { current: ManagedRuntimeContextValue | null } = { current: null };
const Probe: React.FC = () => {
  const ctx = useManagedRuntime();
  useLayoutEffect(() => {
    ctxHolder.current = ctx;
  });
  return null;
};

beforeEach(() => {
  clearManagedDefaultRuntime();
  harness.setCurrentId('conv-a');
  harness.managedIds.clear();
  harness.managedIds.add('conv-a');
  harness.managedIds.add('conv-b');
  ctxHolder.current = null;
});

afterEach(() => {
  cleanup();
  resetFakeApi();
});

describe('ManagedRuntimeContext session switch isolation (#494)', () => {
  it('ignores late success response from session A after switching to session B and preserves A cache', async () => {
    const states: Record<string, ReturnType<typeof makeState>> = {
      'conv-a': makeState('conv-a', 'claude', 'claude-sonnet-4-5', 'ask', 1),
      'conv-b': makeState('conv-b', 'gemini', 'gemini-2.5-pro', 'acceptEdits', 1),
    };
    let resolveSwitchA!: (val: ReturnType<typeof makeState>) => void;
    let switchACount = 0;

    installFakeApi({
      'conversations.state': () => ({
        managed: ['conv-a', 'conv-b'],
        activeId: harness.ipcClient.currentConversationId(),
      }),
      'conversations.runtimeCapabilities': () => ({ supported: true, detail: '', choices }),
      'conversations.runtimeState': ({ id }: { id: string }) => states[id],
      'conversations.runtimeSwitch': (input: {
        id: string;
        backend: string;
        model?: string;
        permissionMode?: string;
      }) => {
        if (input.id === 'conv-a') {
          switchACount += 1;
          return new Promise((resolve) => {
            resolveSwitchA = (next) => {
              states['conv-a'] = next;
              resolve(next);
            };
          });
        }
        return states[input.id];
      },
    });

    const { rerender } = render(
      <ManagedRuntimeProvider conversationId="conv-a">
        <Probe />
      </ManagedRuntimeProvider>,
    );

    await waitFor(() => expect(ctxHolder.current?.view?.backend).toBe('claude'));
    expect(ctxHolder.current?.view?.model).toBe('claude-sonnet-4-5');

    // 在会话 A 发起切换配置并保持挂起
    let pendingSwitch!: Promise<boolean>;
    act(() => {
      pendingSwitch = ctxHolder.current!.updateConfig({
        model: 'claude-opus-4-5',
        permissionMode: 'auto',
      });
    });
    await waitFor(() => expect(switchACount).toBe(1));

    // 切换到会话 B
    harness.setCurrentId('conv-b');
    rerender(
      <ManagedRuntimeProvider conversationId="conv-b">
        <Probe />
      </ManagedRuntimeProvider>,
    );
    await waitFor(() => expect(ctxHolder.current?.view?.backend).toBe('gemini'));
    expect(ctxHolder.current?.view?.model).toBe('gemini-2.5-pro');
    expect(ctxHolder.current?.view?.permissionMode).toBe('acceptEdits');

    // 释放会话 A 的延迟成功响应
    await act(async () => {
      resolveSwitchA(makeState('conv-a', 'claude', 'claude-opus-4-5', 'auto', 2));
      await pendingSwitch;
    });

    // 会话 B 的视图和错误完全不受影响
    expect(ctxHolder.current?.conversationId).toBe('conv-b');
    expect(ctxHolder.current?.view?.backend).toBe('gemini');
    expect(ctxHolder.current?.view?.model).toBe('gemini-2.5-pro');
    expect(ctxHolder.current?.view?.permissionMode).toBe('acceptEdits');
    expect(ctxHolder.current?.view?.error).toBeUndefined();

    // 切回会话 A，立即显示最新状态且后台校验一致
    harness.setCurrentId('conv-a');
    rerender(
      <ManagedRuntimeProvider conversationId="conv-a">
        <Probe />
      </ManagedRuntimeProvider>,
    );
    expect(ctxHolder.current?.view?.backend).toBe('claude');
    expect(ctxHolder.current?.view?.model).toBe('claude-opus-4-5');
    expect(ctxHolder.current?.view?.permissionMode).toBe('auto');
    await waitFor(() => expect(ctxHolder.current?.view?.generation).toBe(2));
  });

  it('ignores late rejection from session A after switching to session B without polluting B error', async () => {
    const states: Record<string, ReturnType<typeof makeState>> = {
      'conv-a': makeState('conv-a', 'claude', 'claude-sonnet-4-5', 'ask', 1),
      'conv-b': makeState('conv-b', 'gemini', 'gemini-2.5-pro', 'acceptEdits', 1),
    };
    let rejectSwitchA!: (err: Error) => void;

    installFakeApi({
      'conversations.state': () => ({
        managed: ['conv-a', 'conv-b'],
        activeId: harness.ipcClient.currentConversationId(),
      }),
      'conversations.runtimeCapabilities': () => ({ supported: true, detail: '', choices }),
      'conversations.runtimeState': ({ id }: { id: string }) => states[id],
      'conversations.runtimeSwitch': (input: { id: string }) => {
        if (input.id === 'conv-a') {
          return new Promise((_resolve, reject) => {
            rejectSwitchA = reject;
          });
        }
        return states[input.id];
      },
    });

    const { rerender } = render(
      <ManagedRuntimeProvider conversationId="conv-a">
        <Probe />
      </ManagedRuntimeProvider>,
    );
    await waitFor(() => expect(ctxHolder.current?.view?.backend).toBe('claude'));

    let pendingSwitch!: Promise<boolean>;
    act(() => {
      pendingSwitch = ctxHolder.current!.updateConfig({ model: 'claude-opus-4-5' });
    });
    await waitFor(() => expect(rejectSwitchA).toBeTypeOf('function'));

    harness.setCurrentId('conv-b');
    rerender(
      <ManagedRuntimeProvider conversationId="conv-b">
        <Probe />
      </ManagedRuntimeProvider>,
    );
    await waitFor(() => expect(ctxHolder.current?.view?.backend).toBe('gemini'));

    await act(async () => {
      rejectSwitchA(new Error('switch A failed late'));
      const ok = await pendingSwitch;
      expect(ok).toBe(false);
    });

    expect(ctxHolder.current?.conversationId).toBe('conv-b');
    expect(ctxHolder.current?.view?.backend).toBe('gemini');
    expect(ctxHolder.current?.view?.model).toBe('gemini-2.5-pro');
    expect(ctxHolder.current?.view?.error).toBeUndefined();

    harness.setCurrentId('conv-a');
    rerender(
      <ManagedRuntimeProvider conversationId="conv-a">
        <Probe />
      </ManagedRuntimeProvider>,
    );
    await waitFor(() => expect(ctxHolder.current?.view?.backend).toBe('claude'));
    expect(ctxHolder.current?.view?.model).toBe('claude-sonnet-4-5');
    expect(ctxHolder.current?.view?.error).toBeUndefined();
  });

  it('ignores non-snapshot late completion from session A after switching to session B', async () => {
    const states: Record<string, ReturnType<typeof makeState>> = {
      'conv-a': makeState('conv-a', 'claude', 'claude-sonnet-4-5', 'ask', 1),
      'conv-b': makeState('conv-b', 'gemini', 'gemini-2.5-pro', 'acceptEdits', 1),
    };
    let resolveNonSnapshot!: (val: unknown) => void;
    const runtimeStateCalls: string[] = [];

    installFakeApi({
      'conversations.state': () => ({
        managed: ['conv-a', 'conv-b'],
        activeId: harness.ipcClient.currentConversationId(),
      }),
      'conversations.runtimeCapabilities': () => ({ supported: true, detail: '', choices }),
      'conversations.runtimeState': ({ id }: { id: string }) => {
        runtimeStateCalls.push(id);
        return states[id];
      },
      'conversations.runtimeApprove': () =>
        new Promise((resolve) => {
          resolveNonSnapshot = resolve;
        }),
    });

    // 让 conv-a 具有合法 RuntimeToken 以便调用 approve
    states['conv-a'] = {
      ...states['conv-a']!,
      token: { conversationId: 'conv-a', attemptId: 'att-1', generation: 1 },
    } as unknown as ReturnType<typeof makeState>;

    const { rerender } = render(
      <ManagedRuntimeProvider conversationId="conv-a">
        <Probe />
      </ManagedRuntimeProvider>,
    );
    await waitFor(() => expect(ctxHolder.current?.view?.backend).toBe('claude'));

    let pendingApprove!: Promise<void>;
    act(() => {
      pendingApprove = ctxHolder.current!.approve('ap-1', true);
    });
    await waitFor(() => expect(resolveNonSnapshot).toBeTypeOf('function'));

    harness.setCurrentId('conv-b');
    rerender(
      <ManagedRuntimeProvider conversationId="conv-b">
        <Probe />
      </ManagedRuntimeProvider>,
    );
    await waitFor(() => expect(ctxHolder.current?.view?.backend).toBe('gemini'));
    const callsBeforeLateResolve = runtimeStateCalls.length;

    await act(async () => {
      resolveNonSnapshot({ ok: true });
      await pendingApprove;
    });

    expect(ctxHolder.current?.conversationId).toBe('conv-b');
    expect(ctxHolder.current?.view?.backend).toBe('gemini');
    expect(runtimeStateCalls.length).toBe(callsBeforeLateResolve);
  });
});
