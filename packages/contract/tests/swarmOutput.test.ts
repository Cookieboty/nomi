/**
 * swarm.start 的输出必须能过客户端校验。
 *
 * 线上的真实故障：Go 侧 cloneSession 用 append([]string(nil), empty...) 拷贝，
 * 空 slice 变成 nil，序列化成 {"preferredCLIs":null,"mentions":null}，
 * 而契约里这些字段是必填数组 → 前端报「发生了未知错误 / Invalid output of 'swarm.start'」。
 * 因为 Go 那边这时蜂群已经建好了，第二次发送走 SWARM_ALREADY_ACTIVE 反而正常，
 * 于是表现成「第一次报错、第二次就好了」。
 */
import { describe, expect, it } from 'vitest';

import { appContract } from '../src/app';
import { createTestClient } from '../src/testing';

/** Go 侧 Start 真实返回的最小快照（空数组已按修复后的形态给出）。 */
const snapshot = (overrides: Record<string, unknown> = {}) => ({
  id: 'swarm_1',
  conversationId: 'conv-1',
  title: '改按钮颜色',
  goal: '改按钮颜色',
  status: 'active',
  preferredCLIs: [] as string[],
  linkedPeers: [{ conversationId: 'hist-1', title: '历史会话' }],
  maxReviewRounds: 3,
  totalTurns: 0,
  workers: [] as unknown[],
  board: [
    {
      id: 'post_1',
      seq: 1,
      swarmId: 'swarm_1',
      from: 'system',
      mentions: [] as string[],
      kind: 'system',
      content: '蜂群已启动',
      createdAt: 1700000000000,
    },
  ],
  createdAt: 1700000000000,
  updatedAt: 1700000000000,
  ...overrides,
});

const start = (output: unknown) =>
  createTestClient(
    appContract,
    {
      'swarm.start': () => output as never,
    },
    { caller: { surface: 'chat' as const, trusted: true } },
  );

describe('swarm.start 输出契约', () => {
  it('空数组（修复后的 Go 输出）能通过校验', async () => {
    const { api, close } = start(snapshot());
    try {
      const out = await api.swarm.start({ conversationId: 'conv-1', goal: '改按钮颜色' });
      expect(out.preferredCLIs).toEqual([]);
      expect(out.workers).toEqual([]);
      expect(out.board[0]?.mentions).toEqual([]);
    } finally {
      close();
    }
  });

  it('null 数组（修复前的 Go 输出）会被挡下，且错误落在 output 上', async () => {
    for (const broken of [
      snapshot({ preferredCLIs: null }),
      snapshot({ workers: null }),
      snapshot({
        board: [
          {
            id: 'post_1',
            seq: 1,
            swarmId: 'swarm_1',
            from: 'system',
            mentions: null,
            kind: 'system',
            content: '蜂群已启动',
            createdAt: 1700000000000,
          },
        ],
      }),
    ]) {
      const { api, close } = start(broken);
      try {
        await expect(
          api.swarm.start({ conversationId: 'conv-1', goal: '改按钮颜色' }),
        ).rejects.toThrow(/Invalid output of 'swarm\.start'/);
      } finally {
        close();
      }
    }
  });
});
