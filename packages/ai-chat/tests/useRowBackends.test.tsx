// @vitest-environment happy-dom
import { act, cleanup, renderHook, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const listeners = new Map<string, Set<(data: unknown) => void>>();
const runtimeStateMock = vi.fn();

vi.mock('../src/services/api', () => ({
  hasTransport: () => true,
  api: {
    conversations: {
      runtimeState: (...args: unknown[]) => runtimeStateMock(...args),
    },
    on(event: string, fn: (data: unknown) => void) {
      let set = listeners.get(event);
      if (!set) {
        set = new Set();
        listeners.set(event, set);
      }
      set.add(fn);
      return () => set?.delete(fn);
    },
  },
}));

import { useRowBackends } from '../src/components/Sidebar/useRowBackends';
import { CONVERSATIONS_CHANGED_EVENT } from '../src/services/conversationStore';
import type { ConversationBackend } from '../src/types/chat';

type Item = { id: string; backend: ConversationBackend; runtimeBackend?: string };

function emit(event: string, payload: unknown): void {
  for (const fn of listeners.get(event) ?? []) fn(payload);
}

describe('useRowBackends', () => {
  beforeEach(() => {
    listeners.clear();
    runtimeStateMock.mockReset();
  });

  afterEach(() => {
    cleanup();
  });

  it('元信息已携带 runtimeBackend 时不发起 runtimeState 请求并正确映射底座', () => {
    const items: Item[] = [
      { id: 'mg-claude', backend: 'nomi', runtimeBackend: 'claude' },
      { id: 'mg-api', backend: 'nomi', runtimeBackend: 'api' },
      { id: 'cli-codex', backend: 'codex' },
      { id: 'plain-nomi', backend: 'nomi' },
    ];
    const store = { isManaged: (id: string) => id.startsWith('mg-') };

    const { result } = renderHook(() => useRowBackends(items, store));

    expect(runtimeStateMock).not.toHaveBeenCalled();
    expect(result.current.get('mg-claude')).toBe('claude');
    expect(result.current.get('mg-api')).toBe('nomi');
    expect(result.current.get('cli-codex')).toBe('codex');
    expect(result.current.get('plain-nomi')).toBe('nomi');
  });

  it('缺省 runtimeBackend 的托管会话仍会兜底查询一次 runtimeState', async () => {
    runtimeStateMock.mockResolvedValue({ backend: 'codex' });
    const items: Item[] = [{ id: 'mg-legacy', backend: 'nomi' }];
    const store = { isManaged: () => true };

    const { result } = renderHook(() => useRowBackends(items, store));

    await waitFor(() => {
      expect(result.current.get('mg-legacy')).toBe('codex');
    });
    expect(runtimeStateMock).toHaveBeenCalledTimes(1);
    expect(runtimeStateMock).toHaveBeenCalledWith({ id: 'mg-legacy' });
  });

  it('响应 runtimeChanged 并在 CONVERSATIONS_CHANGED_EVENT 刷新权威列表后消除 ABA 残留', () => {
    const managedSet = new Set(['mg-1']);
    const store = { isManaged: (id: string) => managedSet.has(id) };
    let items: Item[] = [{ id: 'mg-1', backend: 'nomi', runtimeBackend: 'claude' }];

    const { result, rerender } = renderHook(
      ({ list }: { list: Item[] }) => useRowBackends(list, store),
      { initialProps: { list: items } },
    );
    expect(result.current.get('mg-1')).toBe('claude');

    // A -> B: runtimeChanged 先把底座切成 codex
    act(() => {
      emit('conversations.runtimeChanged', { id: 'mg-1', backend: 'codex' });
    });
    expect(result.current.get('mg-1')).toBe('codex');

    // 列表随后刷新为 codex 并触发 CONVERSATIONS_CHANGED_EVENT
    items = [{ id: 'mg-1', backend: 'nomi', runtimeBackend: 'codex' }];
    act(() => {
      window.dispatchEvent(new Event(CONVERSATIONS_CHANGED_EVENT));
    });
    rerender({ list: items });
    expect(result.current.get('mg-1')).toBe('codex');

    // B -> A: 切回 claude，若旧事件覆盖未清理会误命中 claude->codex 的旧记录
    items = [{ id: 'mg-1', backend: 'nomi', runtimeBackend: 'claude' }];
    act(() => {
      window.dispatchEvent(new Event(CONVERSATIONS_CHANGED_EVENT));
    });
    rerender({ list: items });
    expect(result.current.get('mg-1')).toBe('claude');
    expect(runtimeStateMock).not.toHaveBeenCalled();
  });
});
