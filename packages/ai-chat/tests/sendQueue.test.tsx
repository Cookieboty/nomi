// @vitest-environment happy-dom
import { act, renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

import { useSendQueue } from '../src/hooks/useSendQueue';

describe('useSendQueue', () => {
  it('忙碌时只排队；空闲后按顺序逐条发送，不会并发派发', async () => {
    const sent: string[] = [];
    let release: () => void = () => undefined;
    const send = vi.fn((text: string) => {
      sent.push(text);
      return new Promise<void>((r) => {
        release = r;
      });
    });
    const { result, rerender } = renderHook(({ busy }) => useSendQueue(busy, send), {
      initialProps: { busy: true },
    });
    act(() => {
      result.current.enqueue('一');
      result.current.enqueue('二');
    });
    expect(sent).toEqual([]);
    expect(result.current.items.map((i) => i.text)).toEqual(['一', '二']);

    rerender({ busy: false });
    await act(async () => vi.waitFor(() => expect(sent).toEqual(['一'])));
    expect(result.current.items.map((i) => i.text)).toEqual(['二']);
    // 状态还没变忙碌时不会提前派发第二条
    rerender({ busy: false });
    expect(sent).toEqual(['一']);

    rerender({ busy: true });
    await act(async () => {
      release();
    });
    rerender({ busy: false });
    await act(async () => vi.waitFor(() => expect(sent).toEqual(['一', '二'])));
    expect(result.current.items.map((i) => i.text)).toEqual([]);
  });

  it('可移出队列；resetKey 变化清空队列', () => {
    const { result, rerender } = renderHook(({ k }) => useSendQueue(true, () => undefined, k), {
      initialProps: { k: 'a' },
    });
    act(() => {
      result.current.enqueue('一');
      result.current.enqueue('二');
    });
    act(() => result.current.remove(result.current.items[0]!.id));
    expect(result.current.items.map((i) => i.text)).toEqual(['二']);
    rerender({ k: 'b' });
    expect(result.current.items.map((i) => i.text)).toEqual([]);
  });

  it('入队时冻结知识库意图：出队按原意图发送，普通消息不带 kb 标记（#37）', async () => {
    const send = vi.fn();
    const { result, rerender } = renderHook(({ busy }) => useSendQueue(busy, send), {
      initialProps: { busy: true },
    });
    act(() => {
      result.current.enqueue('问知识库', { kb: true });
      result.current.enqueue('普通问题');
    });
    expect(result.current.items.map((i) => i.text)).toEqual(['问知识库', '普通问题']);
    rerender({ busy: false });
    await act(async () =>
      vi.waitFor(() => expect(send).toHaveBeenCalledWith('问知识库', { kb: true })),
    );
    rerender({ busy: true });
    rerender({ busy: false });
    await act(async () =>
      vi.waitFor(() => expect(send).toHaveBeenCalledWith('普通问题', undefined)),
    );
  });
});

describe('useSendQueue 越过旧行为（#502）', () => {
  it('队列里已有待发项时新消息不越队：Enter 也按排队进，之后的插入排在它们后面', async () => {
    let release: () => void = () => undefined;
    const send = vi.fn(
      () =>
        new Promise<void>((r) => {
          release = r;
        }),
    );
    const { result, rerender } = renderHook(({ busy }) => useSendQueue(busy, send), {
      initialProps: { busy: true },
    });
    act(() => result.current.enqueue('先排的', { mode: 'queue' }));
    act(() => result.current.enqueue('后说的'));
    act(() => result.current.enqueue('最后说的'));
    expect(result.current.items.map((i) => [i.text, i.mode])).toEqual([
      ['先排的', 'queue'],
      ['后说的', 'queue'],
      ['最后说的', 'queue'],
    ]);
    // send 挂起直到 release：忙碌态仍为 false 时也不会连发下一条（与上一个用例同一保底）
    rerender({ busy: false });
    await act(async () => vi.waitFor(() => expect(send).toHaveBeenCalledTimes(1)));
    expect(send).toHaveBeenNthCalledWith(1, '先排的', undefined);
    expect(result.current.items.map((i) => i.text)).toEqual(['后说的', '最后说的']);
    await act(async () => {
      release();
    });
  });

  it('切会话后原会话异步发送失败不得污染新会话队列或落盘存储', async () => {
    let rejectSend!: (err: Error) => void;
    const saved: Array<{ key: string; texts: string[] }> = [];
    const store = {
      read: () => [],
      save: (key: string, items: Array<{ text: string }>) => {
        saved.push({ key, texts: items.map((i) => i.text) });
      },
      persist: async () => undefined,
    };
    const send = vi.fn(
      () =>
        new Promise<void>((_, rej) => {
          rejectSend = rej;
        }),
    );
    const { result, rerender } = renderHook(
      ({ busy, k }) => useSendQueue(busy, send, k, undefined, store),
      { initialProps: { busy: true, k: 'conv-a' } },
    );
    act(() => result.current.enqueue('会话A消息'));
    rerender({ busy: false, k: 'conv-a' });
    await act(async () => vi.waitFor(() => expect(send).toHaveBeenCalledTimes(1)));

    // 切换至会话 B 后，旧会话 A 的发送 promise 才失败
    saved.length = 0;
    rerender({ busy: false, k: 'conv-b' });
    await act(async () => {
      rejectSend(new Error('network fail'));
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(result.current.items).toEqual([]);
    expect(result.current.failure).toBeUndefined();
    expect(saved.some((s) => s.key === 'conv-b' && s.texts.includes('会话A消息'))).toBe(false);
  });
});
