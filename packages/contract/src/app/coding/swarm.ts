import { z } from 'zod';

import type { ProcedureMap } from '../../contract';

import {
  SwarmBoardPost,
  SwarmCluster,
  SwarmJoinableSession,
  SwarmMergeResult,
  SwarmNotification,
  SwarmNotificationKind,
  SwarmRunnerSpec,
  SwarmSnapshot,
  SwarmSummary,
} from './schemas';

export const swarmProcedures = {
  /** 获取当前会话的蜂群快照（无蜂群返回 null） */
  'swarm.get': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.object({ conversationId: z.string() }),
    output: SwarmSnapshot.nullable(),
  },
  /** 列出全部蜂群摘要（供侧栏与概览显示徽标） */
  'swarm.list': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.void(),
    output: z.array(SwarmSummary),
  },
  /** 按连通关系聚合蜂群编组与多主/层内调用轨迹（供看板拓扑与轨迹面板使用） */
  'swarm.clusters': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.void(),
    output: z.array(SwarmCluster),
  },
  /** 在指定会话创建并启动一个活跃蜂群 */
  'swarm.start': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      conversationId: z.string().min(1),
      projectId: z.string().optional(),
      title: z.string().max(120).optional(),
      goal: z.string().min(1).max(4000),
      preferredCLIs: z.array(z.string()).optional(),
      preferredRunners: z.array(SwarmRunnerSpec).optional(),
      linkedPeerIds: z.array(z.string()).optional(),
    }),
    output: SwarmSnapshot,
  },
  /** 响应 Nomi 发起的蜂群升级提议 */
  'swarm.respondProposal': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({
      proposalId: z.string().min(1),
      accept: z.boolean(),
      preferredCLIs: z.array(z.string()).optional(),
      preferredRunners: z.array(SwarmRunnerSpec).optional(),
    }),
    output: z.looseObject({
      accepted: z.boolean(),
      swarm: SwarmSnapshot.nullable().optional(),
    }),
  },
  /** 用户在共享消息板发帖并可选 @ 指定成员 */
  'swarm.post': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({
      swarmId: z.string().min(1),
      content: z.string().min(1).max(8000),
      mentions: z.array(z.string()).optional(),
    }),
    output: SwarmBoardPost,
  },
  /** 一键冻结当前蜂群内所有活跃成员 */
  'swarm.pauseAll': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({ swarmId: z.string().min(1) }),
    output: SwarmSnapshot,
  },
  /** 一键恢复当前蜂群内所有被暂停的成员 */
  'swarm.resumeAll': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({ swarmId: z.string().min(1) }),
    output: SwarmSnapshot,
  },
  /** 停止单个成员或整个蜂群 */
  'swarm.stop': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      swarmId: z.string().min(1),
      workerName: z.string().optional(),
    }),
    output: SwarmSnapshot,
  },
  /** 合并所有 worktree 成员的改动到主工作区（合并前自动创建检查点） */
  'swarm.merge': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({ swarmId: z.string().min(1) }),
    output: SwarmMergeResult,
  },
  /** 在蜂群中联结或取消联结其他主 Nomi 对话 */
  'swarm.linkPeer': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({
      swarmId: z.string().optional(),
      fromConversationId: z.string().optional(),
      conversationId: z.string().min(1),
      title: z.string().max(120).optional(),
      unlink: z.boolean().optional(),
    }),
    output: SwarmSnapshot,
  },
  /** 向另一主 Nomi 对话发送跨对话通知或异步续接 */
  'swarm.notifyPeer': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({
      fromConversationId: z.string().min(1),
      toConversationId: z.string().min(1),
      title: z.string().max(120).optional(),
      content: z.string().min(1).max(4000),
      kind: SwarmNotificationKind.optional(),
      autoWake: z.boolean().optional(),
      hopDepth: z.number().optional(),
    }),
    output: SwarmNotification,
  },
  /** 查询指定对话（或全量未读）的跨对话单向通知收件箱 */
  'swarm.inbox': {
    kind: 'query',
    surfaces: ['chat'],
    input: z
      .object({
        conversationId: z.string().optional(),
        includeHandled: z.boolean().optional(),
      })
      .optional(),
    output: z.array(SwarmNotification),
  },
  /** 标记跨对话通知为已处理或已忽略 */
  'swarm.ackNotification': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({
      notificationId: z.string().min(1),
      status: z.enum(['acknowledged', 'dismissed']),
      autoTriggered: z.boolean().optional(),
    }),
    output: SwarmNotification,
  },
  /** 设置或取消指定主 Nomi 会话的「可被蜂群」开关与角色提示词 */
  'swarm.setJoinable': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({
      conversationId: z.string().min(1),
      joinable: z.boolean(),
      rolePrompt: z.string().max(2000).optional(),
    }),
    output: SwarmJoinableSession,
  },
  /** 列出当前已开启「可被蜂群」的会话列表（可按 projectId 过滤） */
  'swarm.joinables': {
    kind: 'query',
    surfaces: ['chat'],
    input: z
      .object({
        projectId: z.string().optional(),
      })
      .optional(),
    output: z.array(SwarmJoinableSession),
  },
} as const satisfies ProcedureMap;
