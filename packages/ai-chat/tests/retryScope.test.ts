// @vitest-environment happy-dom
/**
 * gateway.retrying 的来源过滤：压缩 / 记忆召回 / 标题补全这些后台请求（scope=helper）
 * 与主对话共用 client=nomi，它们的重连不能把状态行变成「请求失败，正在重试」。
 */
import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

const listeners = vi.hoisted(() => new Set<(e: unknown) => void>());

vi.mock('../src/services/gatewayClient', () => ({
  gatewayClient: {
    onRetrying: (fn: (e: unknown) => void) => {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  },
}));

import { useGatewayRetry, useLiveWithGatewayRetry } from '../src/hooks/useGatewayRetry';
import { deriveStatus } from '../src/utils/convStatus';

function emit(e: Record<string, unknown>) {
  act(() => {
    for (const fn of [...listeners]) fn(e);
  });
}

const reconnecting = {
  client: 'nomi',
  provider: 'XY Mass',
  previous: 'XY Mass',
  status: 502,
  attempt: 2,
  waitMs: 1000,
};

beforeEach(() => listeners.clear());

describe('网关重连提示的来源过滤', () => {
  it('主对话（scope=turn）的重连照常显示', () => {
    const { result } = renderHook(() => useGatewayRetry(true));
    emit({ ...reconnecting, scope: 'turn', reqId: 'req_1' });
    expect(result.current?.kind).toBe('retry');
    const shown = deriveStatus({
      phase: 'running',
      live: { text: '', startedAt: 1000, status: result.current },
      items: [],
    });
    expect(shown.label).toContain('正在重试');
  });

  it('后台辅助请求（scope=helper）的重连不抢状态行', () => {
    const { result } = renderHook(() => useGatewayRetry(true));
    emit({ ...reconnecting, scope: 'helper', reqId: 'req_compact' });
    expect(result.current).toBeUndefined();
  });

  it('没带 scope 的旧事件仍然可用（向后兼容）', () => {
    const { result } = renderHook(() => useGatewayRetry(true));
    emit(reconnecting);
    expect(result.current?.kind).toBe('retry');
  });

  it('别的 client（claude / codex）不显示在 nomi 对话里', () => {
    const { result } = renderHook(() => useGatewayRetry(true));
    emit({ ...reconnecting, client: 'claude', scope: 'turn' });
    expect(result.current).toBeUndefined();
  });

  it('压缩中的 live 不会被 helper 重连覆盖', () => {
    const live = { text: '', startedAt: 1000, status: { kind: 'compact' as const } };
    const { result } = renderHook(() => useLiveWithGatewayRetry(live));
    emit({ ...reconnecting, scope: 'helper' });
    expect(result.current?.status?.kind).toBe('compact');
  });

  it('这一轮没在跑时订阅不生效', () => {
    const { result } = renderHook(() => useGatewayRetry(false));
    emit({ ...reconnecting, scope: 'turn' });
    expect(result.current).toBeUndefined();
  });
});
