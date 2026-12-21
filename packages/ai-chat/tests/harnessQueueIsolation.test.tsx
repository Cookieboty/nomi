// @vitest-environment happy-dom
import { act, cleanup, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  HarnessTabsProvider,
  useHarnessTabQueue,
  useHarnessTabs,
  useHarnessTabsCore,
} from '../src/contexts/HarnessTabsContext';
import type { HarnessTabMeta, HarnessTabsState } from '../src/services/harnessClient';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(() => {
  cleanup();
  resetFakeApi();
  localStorage.clear();
});

const tab = (over: Partial<HarnessTabMeta>): HarnessTabMeta => ({
  id: 'x',
  title: 'X',
  backend: 'claude',
  cwd: '/w',
  cliSessionId: null,
  status: 'idle',
  unread: 0,
  createdAt: 0,
  updatedAt: 0,
  ...over,
});

const stateOf = (tabs: HarnessTabMeta[], activeTabId: string): HarnessTabsState => ({
  tabs: [tab({ id: 'main', title: 'Chat', backend: 'nomi' }), ...tabs],
  activeTabId,
  running: 0,
  queued: 0,
});

describe('HarnessTabsContext queue isolation & FIFO guard', () => {
  it('enqueues behind a draining queue when idle instead of bypassing head', async () => {
    let state = stateOf([tab({ id: 'a', status: 'running' })], 'a');
    let releaseFirst: (() => void) | null = null;
    const sent: string[] = [];
    const invoke = vi.fn(async (ch: string, i?: { prompt?: string }) => {
      if (ch === 'harness.tabs') return state;
      if (ch === 'harness.tabMessages') return [];
      if (ch === 'harness.tabSend') {
        const text = String(i?.prompt);
        sent.push(text);
        if (text === '队首') {
          await new Promise<void>((r) => {
            releaseFirst = r;
          });
        }
        return { ok: true };
      }
      return state;
    });
    const fake = installFakeApi(invoke);
    const ref: { current: ReturnType<typeof useHarnessTabs> | null } = { current: null };
    const Probe = () => {
      ref.current = useHarnessTabs();
      return null;
    };
    render(
      <HarnessTabsProvider>
        <Probe />
      </HarnessTabsProvider>,
    );
    await waitFor(() => expect(ref.current?.state?.tabs).toHaveLength(2));

    await act(async () => {
      await ref.current!.sendToTab('a', '队首', undefined, undefined, 'queue');
    });
    // Tag transitions to idle; autoSend starts dispatching 队首 (in-flight).
    await act(async () => {
      state = stateOf([tab({ id: 'a', status: 'idle' })], 'a');
      await fake.emit('harness.tabsChanged', state);
    });
    await waitFor(() => expect(sent).toEqual(['队首']));

    // While 队首 is still in flight on idle tab, new send must queue behind it (FIFO).
    await act(async () => {
      await ref.current!.sendToTab('a', '第二条', undefined, undefined, 'steer');
    });
    expect(sent).toEqual(['队首']);
    expect(ref.current!.queues.a?.map((i) => i.text)).toEqual(['队首', '第二条']);

    await act(async () => {
      releaseFirst?.();
    });
    await waitFor(() => expect(sent).toEqual(['队首', '第二条']));
    await waitFor(() => expect(ref.current!.queues.a ?? []).toEqual([]));
  });

  it('does not re-render useHarnessTabsCore consumers when queues mutate', async () => {
    const initial = stateOf(
      [tab({ id: 'a', status: 'running' }), tab({ id: 'b', status: 'running' })],
      'a',
    );
    const invoke = vi.fn(async (ch: string) => {
      if (ch === 'harness.tabs') return initial;
      if (ch === 'harness.tabMessages') return [];
      return initial;
    });
    installFakeApi(invoke);

    let coreRenders = 0;
    let queueBRenders = 0;
    let queueAItems = 0;
    const coreRef: { current: ReturnType<typeof useHarnessTabsCore> | null } = { current: null };

    const CoreProbe = () => {
      coreRenders += 1;
      coreRef.current = useHarnessTabsCore();
      return null;
    };
    const QueueAProbe = () => {
      queueAItems = useHarnessTabQueue('a').length;
      return null;
    };
    const QueueBProbe = () => {
      queueBRenders += 1;
      useHarnessTabQueue('b');
      return null;
    };

    render(
      <HarnessTabsProvider>
        <CoreProbe />
        <QueueAProbe />
        <QueueBProbe />
      </HarnessTabsProvider>,
    );
    await waitFor(() => expect(coreRef.current?.activeTabId).toBe('a'));

    const beforeCore = coreRenders;
    const beforeQueueB = queueBRenders;

    await act(async () => {
      await coreRef.current!.sendToTab('a', '排队一', undefined, undefined, 'queue');
      await coreRef.current!.sendToTab('a', '排队二', undefined, undefined, 'queue');
    });

    expect(queueAItems).toBe(2);
    expect(coreRef.current!.queues.a?.map((i) => i.text)).toEqual(['排队一', '排队二']);
    expect(coreRenders).toBe(beforeCore);
    expect(queueBRenders).toBe(beforeQueueB);
  });
});
