/**
 * 上下文将满时先压缩，压缩请求（role=summary）和主对话共用 client=nomi 的 gateway.retrying 事件。
 * 之前把它渲染成这一轮「请求失败，正在重试」，用户以为对话挂了 —— 实际在压缩。
 * 这里固定两件事：压缩中的占位消息要给出 compact 状态；重连事件不能盖掉它。
 */
import { describe, expect, it } from 'vitest';

import { retryStatus } from '../src/hooks/useGatewayRetry';
import type { ChatMessage } from '../src/types/chat';
import { nomiLive, sameLive } from '../src/utils/convAdapters';
import { deriveStatus } from '../src/utils/convStatus';

const user: ChatMessage = {
  id: 'u1',
  role: 'user',
  content: '继续',
  timestamp: 1000,
};

function compactionPlaceholder(): ChatMessage {
  return {
    id: 'c1',
    role: 'assistant',
    content: '',
    timestamp: 2000,
    origin: 'compaction',
  } as ChatMessage;
}

describe('压缩上下文的等待态', () => {
  it('压缩中的占位消息给出 compact 状态', () => {
    const live = nomiLive([user, compactionPlaceholder()], true);
    expect(live?.status).toMatchObject({ kind: 'compact' });
    const st = deriveStatus({ phase: 'running', live, items: [] });
    expect(st.kind).toBe('compact');
  });

  it('压缩状态不会被网关重连提示盖成「请求失败，正在重试」', () => {
    const live = nomiLive([user, compactionPlaceholder()], true);
    const retry = retryStatus({
      client: 'nomi',
      provider: 'XY Mass',
      previous: 'XY Mass',
      status: 502,
      attempt: 2,
      waitMs: 1000,
    });
    // useLiveWithGatewayRetry 的判定：status.kind === 'compact' 时不注入 retry
    const compacting = live?.status?.kind === 'compact';
    expect(compacting).toBe(true);
    const shown = live && retry && compacting ? live : { ...live, status: retry };
    expect(deriveStatus({ phase: 'running', live: shown, items: [] }).kind).toBe('compact');
    // 对照：没有压缩状态时，同样的重连事件确实会显示成重试
    const plain = { text: '', startedAt: 2000 };
    expect(
      deriveStatus({ phase: 'running', live: { ...plain, status: retry }, items: [] }).kind,
    ).toBe('retry');
  });

  it('压缩完成后恢复正常等待态', () => {
    const done = { ...compactionPlaceholder(), content: '摘要…', durationMs: 1200 } as ChatMessage;
    const live = nomiLive([user, done], true);
    expect(live?.status).toBeUndefined();
  });

  it('压缩状态参与 live 浅比较，避免状态行不刷新', () => {
    const a = nomiLive([user, compactionPlaceholder()], true);
    const b = nomiLive([user, compactionPlaceholder()], true);
    expect(a && b && sameLive(a, b)).toBe(true);
    const plain = nomiLive([user, { ...compactionPlaceholder(), origin: undefined }], true);
    expect(a && plain && sameLive(a, plain)).toBe(false);
  });
});
