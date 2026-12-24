// @vitest-environment happy-dom
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { act, cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { AtPathPalette } from '../src/components/AtPathPalette';
import { ConversationMenu } from '../src/components/ConversationMenu';
import { DispatchCli } from '../src/components/DispatchCli';
import { DEV_MOCK_JOINABLES, DEV_MOCK_SWARM_CLUSTERS } from '../src/components/Fleet/devMockSwarm';
import { FleetIndicator } from '../src/components/Fleet/FleetIndicator';
import { FleetPage } from '../src/components/Fleet/FleetPage';
import { MessageInput } from '../src/components/MessageInput';
import { SwarmComposerChip } from '../src/components/MessageInput/SwarmComposerChip';
import { ThreadItem } from '../src/components/Sidebar/SidebarRows';
import { SwarmBoardDrawer } from '../src/components/Swarm/SwarmBoardDrawer';
import { SwarmInboxBanner } from '../src/components/Swarm/SwarmInboxBanner';
import { SwarmOverviewBar } from '../src/components/Swarm/SwarmOverviewBar';
import { SwarmProposalDock } from '../src/components/Swarm/SwarmProposalDock';
import { buildTopologyLayout } from '../src/components/Swarm/swarmTraceUtils';
import { SwarmTraceView } from '../src/components/Swarm/SwarmTraceView';
import type { AiChatState } from '../src/contexts/aiChatState';
import { AiChatStoreContext, createAiChatStore } from '../src/contexts/aiChatStore';
import { resolveSwarmPin } from '../src/contexts/sends/swarmSend';
import { __resetSwarmMailboxForTests, useSwarmMailbox } from '../src/hooks/useSwarmMailbox';
import type * as SwarmClientModule from '../src/services/swarmClient';
import {
  bindNextSwarmConversation,
  consumePendingSwarmPeers,
  getNextSwarm,
  setNextSwarm,
  type SwarmCluster,
  type SwarmJoinableSession,
  type SwarmNotification,
  type SwarmProposal,
  type SwarmSnapshot,
} from '../src/services/swarmClient';
import { nomiAdapter } from '../src/slash/adapters/nomi';
import { formatAtPathInsert } from '../src/slash/atPathComplete';

const mockRespondProposal = vi.fn();
const mockPost = vi.fn();
const mockPauseAll = vi.fn();
const mockResumeAll = vi.fn();
const mockStop = vi.fn();
const mockMerge = vi.fn();
const mockLinkPeer = vi.fn();
const mockNotifyPeer = vi.fn();
const mockAckNotification = vi.fn();
const mockSetJoinable = vi.fn();
const mockJoinables = vi.fn();
const mockInbox = vi.fn();
let notifyListener: ((n: SwarmNotification) => void) | null = null;
let joinablesListener: ((items: SwarmJoinableSession[]) => void) | null = null;
const mockConfirm = vi.fn();
const mockPrompt = vi.fn();
const mockOpenSubagent = vi.fn();

vi.mock('../src/contexts/SubagentPaneContext', () => ({
  useSubagentPane: () => ({
    scope: 'c1',
    openTarget: null,
    openSubagent: mockOpenSubagent,
    openSideChat: vi.fn(),
    openTerminal: vi.fn(),
    close: vi.fn(),
    selectTab: vi.fn(),
  }),
}));

vi.mock('../src/services/swarmClient', async (orig) => {
  const real = await orig<typeof SwarmClientModule>();
  return {
    ...real,
    swarmClient: {
      ...real.swarmClient,
      available: () => true,
      respondProposal: (...args: unknown[]) => mockRespondProposal(...args),
      post: (...args: unknown[]) => mockPost(...args),
      pauseAll: (...args: unknown[]) => mockPauseAll(...args),
      resumeAll: (...args: unknown[]) => mockResumeAll(...args),
      stop: (...args: unknown[]) => mockStop(...args),
      merge: (...args: unknown[]) => mockMerge(...args),
      linkPeer: (...args: unknown[]) => mockLinkPeer(...args),
      notifyPeer: (...args: unknown[]) => mockNotifyPeer(...args),
      inbox: (...args: unknown[]) => mockInbox(...args),
      ackNotification: (...args: unknown[]) => mockAckNotification(...args),
      setJoinable: (...args: unknown[]) => mockSetJoinable(...args),
      joinables: (...args: unknown[]) => mockJoinables(...args),
      onNotify: (fn: (n: SwarmNotification) => void) => {
        notifyListener = fn;
        return () => {
          if (notifyListener === fn) notifyListener = null;
        };
      },
      onJoinablesChanged: (fn: (items: SwarmJoinableSession[]) => void) => {
        joinablesListener = fn;
        return () => {
          if (joinablesListener === fn) joinablesListener = null;
        };
      },
    },
  };
});

vi.mock('../src/components/ConfirmDialog', () => ({
  confirmDialog: (...args: unknown[]) => mockConfirm(...args),
  promptDialog: (...args: unknown[]) => mockPrompt(...args),
}));

beforeEach(() => {
  vi.clearAllMocks();
  __resetSwarmMailboxForTests();
  notifyListener = null;
  joinablesListener = null;
  bindNextSwarmConversation('c1');
  setNextSwarm(null);
  consumePendingSwarmPeers('c1');
  mockRespondProposal.mockResolvedValue({ accepted: true, swarm: null });
  mockPost.mockResolvedValue({ id: 'p2', seq: 2 });
  mockPauseAll.mockResolvedValue({});
  mockResumeAll.mockResolvedValue({});
  mockStop.mockResolvedValue({});
  mockLinkPeer.mockResolvedValue({});
  mockNotifyPeer.mockResolvedValue({ id: 'n-out' });
  mockInbox.mockResolvedValue([]);
  mockAckNotification.mockResolvedValue({ id: 'n-1', status: 'acknowledged' });
  mockSetJoinable.mockResolvedValue({
    conversationId: 'c1',
    joinable: true,
    updatedAt: Date.now(),
  });
  mockJoinables.mockResolvedValue([]);
  mockPrompt.mockResolvedValue('服务端契约字段已就绪');
  mockMerge.mockResolvedValue({
    ok: true,
    swarmId: 'sw-1',
    mergedFiles: ['a.ts'],
    conflictedFiles: [],
    summary: 'done',
  });
  mockConfirm.mockResolvedValue(true);
});

afterEach(cleanup);

const sampleSwarm: SwarmSnapshot = {
  id: 'sw-1',
  conversationId: 'c1',
  title: '重构支付',
  goal: '重构并测试',
  status: 'active',
  preferredCLIs: ['claude', 'codex'],
  maxReviewRounds: 3,
  totalTurns: 4,
  usage: { inputTokens: 1500, outputTokens: 500, costUsd: 0.025 },
  workers: [
    {
      name: 'coder',
      role: '开发',
      cli: 'claude',
      workspaceMode: 'worktree',
      status: 'working',
      tabId: 'tab-coder',
      brief: '实现',
      changedFiles: ['pay.ts'],
      turns: 2,
      reviewRound: 0,
      updatedAt: Date.now(),
    },
    {
      name: 'reviewer',
      role: '审查',
      cli: 'codex',
      workspaceMode: 'inherit',
      status: 'waiting',
      tabId: 'tab-rev',
      brief: '审查',
      changedFiles: [],
      turns: 2,
      reviewRound: 1,
      updatedAt: Date.now(),
    },
  ],
  board: [
    {
      id: 'b1',
      seq: 1,
      swarmId: 'sw-1',
      from: 'coordinator',
      mentions: ['coder'],
      triggeredWorkers: ['coder'],
      kind: 'brief',
      content: '@coder 请完成重构',
      createdAt: Date.now(),
    },
    {
      id: 'b2',
      seq: 2,
      swarmId: 'sw-1',
      from: 'coder',
      mentions: ['reviewer'],
      triggeredWorkers: ['reviewer'],
      kind: 'handoff',
      content: '@reviewer 已实现，请审查',
      createdAt: Date.now() + 1000,
    },
  ],
  createdAt: Date.now(),
  updatedAt: Date.now(),
};

describe('蜂群 UI 触点', () => {
  it('/swarm 斜杠命令：无参激活、off 取消、带需求直接发', async () => {
    const cmds = nomiAdapter({
      backend: 'nomi',
      cwd: '',
      scopeKey: 's1',
      messages: [],
      session: null,
    });
    const swarmCmd = cmds.find((c) => c.name === 'swarm');
    expect(swarmCmd).toBeTruthy();

    const ctx = { actions: {} } as Parameters<NonNullable<typeof swarmCmd>['run']>[1];
    expect(await swarmCmd!.run('', ctx)).toEqual({ type: 'noop' });
    expect(getNextSwarm()).toEqual({ preferredCLIs: [] });

    const offRes = await swarmCmd!.run('off', ctx);
    expect(offRes.type).toBe('card');
    expect(getNextSwarm()).toBeNull();

    const sendRes = await swarmCmd!.run('重构登录并互审', ctx);
    expect(sendRes).toEqual({ type: 'send', text: '重构登录并互审' });
    expect(getNextSwarm()).toEqual({ preferredCLIs: [] });
    // 发送多轮不消费（会话级持久生效），仅后台跟进不消费
    expect(resolveSwarmPin('c1', false)).toEqual({ preferredCLIs: [] });
    expect(resolveSwarmPin('c1', true)).toBeNull();
    expect(getNextSwarm()).toEqual({ preferredCLIs: [] });
  });

  it('SwarmProposalDock：支持启动蜂群与拒绝按普通对话做', async () => {
    const prop: SwarmProposal = {
      proposalId: 'prop-1',
      conversationId: 'c1',
      title: '支付模块协作',
      goal: '重构支付',
      summary: '拆成开发与审查两名成员',
      suggestedWorkers: [
        { name: 'coder', role: '开发', cli: 'claude', workspaceMode: 'worktree' },
        { name: 'rev', role: '审查', cli: 'codex', workspaceMode: 'inherit' },
      ],
      status: 'pending',
      createdAt: Date.now(),
    };
    const onSettled = vi.fn();
    const r = render(<SwarmProposalDock proposal={prop} onSettled={onSettled} />);
    expect(r.getByTestId('swarm-proposal-card').textContent).toContain('支付模块协作');
    fireEvent.click(r.getByTestId('swarm-proposal-accept'));
    await waitFor(() =>
      expect(mockRespondProposal).toHaveBeenCalledWith({ proposalId: 'prop-1', accept: true }),
    );
    expect(onSettled).toHaveBeenCalled();
    await waitFor(() =>
      expect((r.getByTestId('swarm-proposal-decline') as HTMLButtonElement).disabled).toBe(false),
    );

    fireEvent.click(r.getByTestId('swarm-proposal-decline'));
    await waitFor(() =>
      expect(mockRespondProposal).toHaveBeenCalledWith({ proposalId: 'prop-1', accept: false }),
    );
  });

  it('SwarmOverviewBar & SwarmBoardDrawer：成员跳转、用量展示、消息板插话、合并与停止', async () => {
    const onToggleBoard = vi.fn();
    const onToast = vi.fn();

    const r = render(
      <>
        <SwarmOverviewBar
          swarm={sampleSwarm}
          boardOpen={false}
          onToggleBoard={onToggleBoard}
          onToast={onToast}
        />
        <SwarmBoardDrawer swarm={sampleSwarm} open onClose={vi.fn()} />
      </>,
    );

    expect(r.getByTestId('swarm-usage-stats').textContent).toContain('2.0k tok');
    fireEvent.click(r.getByTestId('swarm-worker-pill-coder'));
    expect(mockOpenSubagent).toHaveBeenCalledWith('tab-coder');

    fireEvent.click(r.getByTestId('swarm-board-toggle'));
    expect(onToggleBoard).toHaveBeenCalled();

    fireEvent.click(r.getByTestId('swarm-pause-toggle'));
    await waitFor(() => expect(mockPauseAll).toHaveBeenCalledWith('sw-1'));
    await waitFor(() =>
      expect((r.getByTestId('swarm-merge-btn') as HTMLButtonElement).disabled).toBe(false),
    );

    fireEvent.click(r.getByTestId('swarm-merge-btn'));
    await waitFor(() => expect(mockMerge).toHaveBeenCalledWith('sw-1'));
    expect(onToast).toHaveBeenCalled();
    await waitFor(() =>
      expect((r.getByTestId('swarm-stop-btn') as HTMLButtonElement).disabled).toBe(false),
    );

    fireEvent.click(r.getByTestId('swarm-stop-btn'));
    await waitFor(() => expect(mockStop).toHaveBeenCalledWith('sw-1'));
    await waitFor(() =>
      expect((r.getByTestId('swarm-stop-btn') as HTMLButtonElement).disabled).toBe(false),
    );

    // 抽屉默认即展示协作轨迹（移除冗余消息板 Tab，保留插话输入框）
    expect(r.getByTestId('swarm-trace-panel')).toBeTruthy();
    expect(r.queryByTestId('swarm-tab-board')).toBeNull();
    expect(r.queryByTestId('swarm-board-timeline')).toBeNull();
    expect(r.getByTestId('swarm-topology-graph')).toBeTruthy();
    expect(r.getAllByTestId(/^swarm-hop-b/).length).toBe(2);
    fireEvent.click(r.getByTestId('swarm-node-worker:c1:reviewer'));
    expect(r.getAllByTestId(/^swarm-hop-b/).length).toBe(1);
    fireEvent.click(r.getByTestId('swarm-topology-clear-filter'));
    expect(r.getAllByTestId(/^swarm-hop-b/).length).toBe(2);

    // 悬停「可被蜂群」和概览栏操作按钮时，通过 Portal FloatingTip 挂载到 document.body，不被抽屉/概览栏裁剪
    const drawerEl = r.getByTestId('swarm-board-drawer');
    const joinableBtn = r.getByTestId('swarm-drawer-joinable-toggle');
    fireEvent.mouseEnter(joinableBtn);
    const bodyTip = document.body.querySelector('.cd-floating-tip');
    expect(bodyTip).toBeTruthy();
    expect(drawerEl.contains(bodyTip)).toBe(false);
    fireEvent.mouseLeave(joinableBtn);
    expect(document.body.querySelector('.cd-floating-tip')).toBeNull();

    const barEl = r.getByTestId('swarm-overview-bar');
    const pauseBtn = r.getByTestId('swarm-pause-toggle');
    fireEvent.mouseEnter(pauseBtn);
    const barTip = document.body.querySelector('.cd-floating-tip');
    expect(barTip).toBeTruthy();
    expect(barEl.contains(barTip)).toBe(false);
    fireEvent.mouseLeave(pauseBtn);

    // 直接使用底部插话输入框发帖唤醒成员
    fireEvent.change(r.getByTestId('swarm-board-input'), {
      target: { value: '@reviewer 重点看边界' },
    });
    fireEvent.click(r.getByTestId('swarm-board-send'));
    await waitFor(() =>
      expect(mockPost).toHaveBeenCalledWith({ swarmId: 'sw-1', content: '@reviewer 重点看边界' }),
    );
  });

  it('DispatchCli 与 Sidebar ThreadItem：派出蜂群按钮与侧栏蜂群徽标', () => {
    const onDispatchSwarm = vi.fn();
    const r = render(
      <>
        <DispatchCli onDispatchNomi={vi.fn()} onDispatchSwarm={onDispatchSwarm} />
        <ThreadItem
          c={{ id: 'c1', name: '重构支付', updatedAt: Date.now() }}
          active={false}
          onOpen={vi.fn()}
          onCtx={vi.fn()}
          swarm={{
            id: 'sw-1',
            conversationId: 'c1',
            title: '重构支付',
            status: 'active',
            workerCount: 2,
            activeWorkerCount: 2,
            totalTurns: 3,
            updatedAt: Date.now(),
          }}
        />
      </>,
    );
    fireEvent.click(r.getByTestId('dispatch-swarm'));
    expect(onDispatchSwarm).toHaveBeenCalledTimes(1);
    const badge = r.getByTestId('thread-swarm-badge');
    expect(badge.textContent).toContain('2');
  });

  it('跨主 Nomi 联结、发单向通知、顶部收件箱处理与侧栏未读通知徽标', async () => {
    const onHandle = vi.fn();
    const onToast = vi.fn();
    const swarmWithPeer: SwarmSnapshot = {
      ...sampleSwarm,
      linkedPeers: [{ conversationId: 'c2', title: '移动端联调' }],
    };
    const notes: SwarmNotification[] = [
      {
        id: 'n-1',
        fromSwarmId: 'sw-other',
        fromConversationId: 'c3',
        fromTitle: '后台鉴权改造',
        fromActor: 'coordinator',
        toConversationId: 'c1',
        content: 'Token 校验已切换到 JWT v2',
        kind: 'handoff',
        status: 'unread',
        createdAt: Date.now(),
      },
    ];
    const r = render(
      <>
        <SwarmInboxBanner notifications={notes} onHandle={onHandle} />
        <SwarmBoardDrawer
          swarm={swarmWithPeer}
          open
          onClose={vi.fn()}
          availablePeers={[
            { id: 'c2', title: '移动端联调', folderName: 'nomi-mobile', sameWorkspace: false },
            { id: 'c3', title: '后台鉴权改造', folderName: 'nomi-server', sameWorkspace: true },
          ]}
          onToast={onToast}
        />
        <ThreadItem
          c={{ id: 'c1', name: '主对话', updatedAt: Date.now() }}
          active={false}
          onOpen={vi.fn()}
          onCtx={vi.fn()}
          unreadSwarmNotifyCount={2}
        />
      </>,
    );

    // 侧栏展示未读跨对话通知徽标
    expect(r.getByTestId('thread-swarm-notify-badge').textContent).toContain('2');
    // 已联结气泡显示目录名
    expect(r.getByTestId('swarm-peer-c2').textContent).toContain('nomi-mobile');

    // 打开可搜索的联结选择器，按目录搜索并点击联结
    fireEvent.click(r.getByTestId('swarm-link-peer-toggle'));
    expect(r.getByTestId('swarm-link-peer-option-c3').textContent).toContain('nomi-server');
    fireEvent.change(r.getByTestId('swarm-link-peer-search'), { target: { value: 'nomi-server' } });
    fireEvent.click(r.getByTestId('swarm-link-peer-option-c3'));
    await waitFor(() =>
      expect(mockLinkPeer).toHaveBeenCalledWith({
        swarmId: 'sw-1',
        conversationId: 'c3',
        title: '后台鉴权改造',
      }),
    );
    fireEvent.click(r.getByTestId('swarm-peer-notify-c2'));
    await waitFor(() =>
      expect(mockNotifyPeer).toHaveBeenCalledWith({
        fromConversationId: 'c1',
        toConversationId: 'c2',
        content: '服务端契约字段已就绪',
        kind: 'handoff',
      }),
    );
    expect(onToast).toHaveBeenCalled();

    // 顶部收件箱处理与忽略
    fireEvent.click(r.getByTestId('swarm-inbox-handle-n-1'));
    await waitFor(() =>
      expect(mockAckNotification).toHaveBeenCalledWith({
        notificationId: 'n-1',
        status: 'acknowledged',
      }),
    );
    expect(onHandle).toHaveBeenCalledWith(notes[0]);
    await waitFor(() =>
      expect((r.getByTestId('swarm-inbox-dismiss-n-1') as HTMLButtonElement).disabled).toBe(false),
    );

    fireEvent.click(r.getByTestId('swarm-inbox-dismiss-n-1'));
    await waitFor(() =>
      expect(mockAckNotification).toHaveBeenCalledWith({
        notificationId: 'n-1',
        status: 'dismissed',
      }),
    );
  });

  it('FleetPage 蜂群拓扑视图：展示多主 Nomi 蜂群编组与互相调用轨迹跳转', () => {
    const clusters: SwarmCluster[] = [
      {
        clusterId: 'cluster_c1',
        title: '全栈鉴权蜂群',
        status: 'active',
        nomiCount: 2,
        workerCount: 2,
        activeWorkerCount: 2,
        hopCount: 2,
        totalTurns: 5,
        superagents: [
          {
            conversationId: 'c1',
            title: '后端主 Nomi',
            swarmId: 'sw-1',
            status: 'active',
            totalTurns: 3,
            workers: sampleSwarm.workers,
            updatedAt: Date.now(),
          },
          {
            conversationId: 'c2',
            title: '前端主 Nomi',
            status: 'idle',
            totalTurns: 0,
            workers: [],
            updatedAt: 0,
          },
        ],
        hops: [
          {
            id: 'h1',
            at: 1700000001000,
            swarmId: 'sw-1',
            conversationId: 'c1',
            fromId: 'worker:c1:coder',
            fromKind: 'worker',
            fromLabel: '@coder',
            toId: 'worker:c1:reviewer',
            toKind: 'worker',
            toLabel: '@reviewer',
            action: 'handoff',
            triggered: true,
            summary: '@reviewer 请审查 JWT 接口',
          },
          {
            id: 'h2',
            at: 1700000002000,
            swarmId: 'sw-1',
            conversationId: 'c1',
            fromId: 'nomi:c1',
            fromKind: 'nomi',
            fromLabel: '后端主 Nomi',
            toId: 'nomi:c2',
            toKind: 'nomi',
            toLabel: '前端主 Nomi',
            action: 'peer_notify',
            triggered: true,
            summary: '后端鉴权字段已冻结，请对接拦截器',
          },
        ],
        updatedAt: Date.now(),
      },
    ];

    const onOpenChat = vi.fn();
    const onOpenTab = vi.fn();
    const r = render(
      <FleetPage
        active
        state={{
          nomi: {},
          agents: [],
          externalIdle: { processes: 0, items: [], rssBytes: 0 },
          governor: { autoPause: false },
          policy: { mode: 'balanced', maxParallel: 4 },
          policyOptions: [],
          system: { pressure: 'normal', totalMemBytes: 1024, cores: 8, cpuPercent: 10 },
          sampledAt: Date.now(),
        }}
        swarmClusters={clusters}
        onBack={vi.fn()}
        onOpenChat={onOpenChat}
        onOpenTab={onOpenTab}
      />,
    );

    // 默认在列表视图时显示蜂群汇总条，点击切换到蜂群拓扑视图
    expect(r.getByTestId('fleet-swarm-banner')).toBeTruthy();
    fireEvent.click(r.getByTestId('fleet-swarm-banner-open'));

    expect(r.getByTestId('fleet-swarm-clusters')).toBeTruthy();
    expect(r.getByTestId('fleet-swarm-summary').textContent).toContain('1 组蜂群');
    expect(r.getByTestId('fleet-swarm-summary').textContent).toContain('2 个主 Nomi');
    expect(r.getByTestId('fleet-swarm-cluster-cluster_c1')).toBeTruthy();

    fireEvent.click(r.getByTestId('swarm-hop-open-tab-h1'));
    expect(onOpenTab).toHaveBeenCalledWith('tab-rev');

    fireEvent.click(r.getByTestId('swarm-hop-open-chat-h2'));
    expect(onOpenChat).toHaveBeenCalledWith('c2');
  });

  it('SwarmTraceView：支持 consult 只读问询跳标签显示', () => {
    const clusters: SwarmCluster[] = [
      {
        clusterId: 'cluster_consult',
        title: '问询轨迹',
        status: 'active',
        nomiCount: 2,
        workerCount: 0,
        activeWorkerCount: 0,
        hopCount: 1,
        totalTurns: 1,
        superagents: [
          {
            conversationId: 'c1',
            title: '开发',
            status: 'active',
            totalTurns: 1,
            workers: [],
            updatedAt: Date.now(),
          },
          {
            conversationId: 'c2',
            title: '测试',
            status: 'idle',
            totalTurns: 0,
            workers: [],
            updatedAt: Date.now(),
          },
        ],
        hops: [
          {
            id: 'h-c',
            at: 1700000003000,
            conversationId: 'c1',
            fromId: 'nomi:c1',
            fromKind: 'nomi',
            fromLabel: '开发',
            toId: 'nomi:c2',
            toKind: 'nomi',
            toLabel: '测试',
            action: 'consult',
            triggered: true,
            summary: '只读核对接口契约',
          },
        ],
        updatedAt: Date.now(),
      },
    ];
    const r = render(
      <FleetPage
        active
        initialView="swarms"
        state={{
          nomi: {},
          agents: [],
          externalIdle: { processes: 0, items: [], rssBytes: 0 },
          governor: { autoPause: false },
          policy: { mode: 'balanced', maxParallel: 4 },
          policyOptions: [],
          system: { pressure: 'normal', totalMemBytes: 1024, cores: 8, cpuPercent: 10 },
          sampledAt: Date.now(),
        }}
        swarmClusters={clusters}
        onBack={vi.fn()}
      />,
    );
    expect(r.getByTestId('swarm-hop-h-c').textContent).toContain('只读问询');
  });

  it('可被蜂群状态切换、侧栏待命徽标、重叠文件警示、consult 轨迹与看板待命区', async () => {
    const joinableList: SwarmJoinableSession[] = [
      {
        conversationId: 'c-qa',
        title: '专职测试会话',
        projectId: 'p1',
        joinable: true,
        updatedAt: Date.now(),
      },
    ];
    mockJoinables.mockResolvedValue(joinableList);

    const onOpenChat = vi.fn();
    const overlapSwarm: SwarmSnapshot = {
      ...sampleSwarm,
      overlappingSwarms: [
        {
          swarmId: 'sw-other',
          conversationId: 'c-other',
          title: '并行前端重构',
          files: ['src/auth.ts', 'src/api.ts'],
        },
      ],
    };

    const r = render(
      <>
        <ConversationMenu x={10} y={10} isTab={false} onDismiss={vi.fn()} />
        <SwarmOverviewBar swarm={overlapSwarm} boardOpen={false} onToggleBoard={vi.fn()} />
        <SwarmBoardDrawer swarm={overlapSwarm} open onClose={vi.fn()} />
        <ThreadItem
          c={{ id: 'c-qa', name: '专职测试会话', updatedAt: Date.now() }}
          active={false}
          onOpen={vi.fn()}
          onCtx={vi.fn()}
          joinable
        />
        <FleetPage
          active
          initialView="swarms"
          state={{
            nomi: {},
            agents: [],
            externalIdle: { processes: 0, items: [], rssBytes: 0 },
            governor: { autoPause: false },
            policy: { mode: 'balanced', maxParallel: 4 },
            policyOptions: [],
            system: { pressure: 'normal', totalMemBytes: 1024, cores: 8, cpuPercent: 10 },
            sampledAt: Date.now(),
          }}
          swarmClusters={[]}
          onBack={vi.fn()}
          onOpenChat={onOpenChat}
        />
      </>,
    );

    // 会话菜单已不再承载「可被蜂群」选项（统一收口到输入栏协作模式菜单）
    expect(r.queryByTestId('conversation-toggle-joinable')).toBeNull();

    // 侧栏显示可被蜂群待命徽标
    expect(r.getByTestId('thread-swarm-joinable-badge')).toBeTruthy();

    // 概览栏显示并行文件重叠警告
    expect(r.getByTestId('swarm-overlap-warning').textContent).toContain('1');

    // 抽屉顶栏点击「可被蜂群」合二为一弹窗并保存开启
    mockPrompt.mockResolvedValueOnce('  专职回归验收  ');
    fireEvent.click(r.getByTestId('swarm-drawer-joinable-toggle'));
    await waitFor(() =>
      expect(mockSetJoinable).toHaveBeenCalledWith({
        conversationId: 'c1',
        joinable: true,
        rolePrompt: '专职回归验收',
      }),
    );

    // Fleet 看板展示待命对话并支持跳转
    await waitFor(() => expect(r.getByTestId('fleet-swarm-joinables')).toBeTruthy());
    fireEvent.click(r.getByTestId('fleet-swarm-joinable-c-qa'));
    expect(onOpenChat).toHaveBeenCalledWith('c-qa');
  });

  it('输入框 @对话 自动点亮蜂群并加入待联结对端', async () => {
    const store = createAiChatStore({
      messages: [],
      isLoading: false,
      streaming: false,
      busyConvos: [],
      doneConvos: [],
      convoOutcomes: {},
      config: {} as AiChatState['config'],
      ipcClient: {
        currentConversationId: () => 'c1',
        conversationStore: () => ({
          get: (id: string) =>
            id === 'c1'
              ? { id: 'c1', backend: 'nomi', name: '开发会话', projectId: 'p1', updatedAt: 2 }
              : undefined,
          list: () => [
            { id: 'c1', backend: 'nomi', name: '开发会话', projectId: 'p1', updatedAt: 2 },
            { id: 'c-test', backend: 'nomi', name: '回归测试', projectId: 'p1', updatedAt: 1 },
          ],
        }),
      } as unknown as AiChatState['ipcClient'],
    });

    const opt = {
      path: 'nomi:c-test',
      kind: 'nomi' as const,
      label: '回归测试',
      display: '回归测试 · 可被蜂群',
      conversationId: 'c-test',
    };
    expect(formatAtPathInsert(opt)).toBe('@[回归测试] ');
    const pal = render(
      <AtPathPalette options={[opt]} active={0} onPick={vi.fn()} onHover={vi.fn()} />,
    );
    expect(pal.getByTestId('at-path-item').getAttribute('data-kind')).toBe('nomi');
    expect(pal.getByTestId('at-path-item').textContent).toContain('对话');
    pal.unmount();

    const r = render(
      <AiChatStoreContext.Provider
        value={{
          store,
          dispatch: vi.fn(),
          actions: {
            stopGeneration: vi.fn(),
            sendStreamMessage: vi.fn(),
            askKnowledge: vi.fn(),
          } as unknown as React.ComponentProps<
            typeof AiChatStoreContext.Provider
          >['value']['actions'],
        }}
      >
        <MessageInput onSend={vi.fn()} />
      </AiChatStoreContext.Provider>,
    );

    const textarea = r.getByTestId('chat-input') as HTMLTextAreaElement;
    fireEvent.change(textarea, {
      target: { value: '@回归', selectionStart: 3 },
    });

    await waitFor(() => expect(r.getByTestId('at-path-menu')).toBeTruthy());
    fireEvent.click(r.getByTestId('at-path-item'));

    expect(textarea.value).toBe('@[回归测试] ');
    expect(getNextSwarm()).toEqual({ preferredCLIs: [] });
    expect(consumePendingSwarmPeers('c1')).toEqual(['c-test']);
  });

  it('useSwarmMailbox：空闲自动唤醒与正忙排队合批续接', async () => {
    const sendSwarmHandoffMessage = vi.fn().mockResolvedValue(undefined);
    const makeState = (busyConvos: string[]): AiChatState =>
      ({
        messages: [],
        isLoading: false,
        streaming: false,
        busyConvos,
        doneConvos: [],
        convoOutcomes: {},
        config: {} as AiChatState['config'],
        ipcClient: { currentConversationId: () => 'c1' } as unknown as AiChatState['ipcClient'],
      }) as AiChatState;

    const store = createAiChatStore(makeState(['c-qa']));
    const MailboxHarness: React.FC = () => {
      useSwarmMailbox();
      return null;
    };

    render(
      <AiChatStoreContext.Provider
        value={{
          store,
          dispatch: vi.fn(),
          actions: {
            sendSwarmHandoffMessage,
          } as unknown as React.ComponentProps<
            typeof AiChatStoreContext.Provider
          >['value']['actions'],
        }}
      >
        <MailboxHarness />
      </AiChatStoreContext.Provider>,
    );

    await waitFor(() => expect(notifyListener).not.toBeNull());

    // 1) 目标对话正在忙：推送 2 条 autoWake 通知应先排队不立即执行
    notifyListener!({
      id: 'n-q1',
      fromSwarmId: 'sw-dev',
      fromConversationId: 'c1',
      fromTitle: '开发 A',
      fromActor: 'coordinator',
      toConversationId: 'c-qa',
      content: '模块 A 已完成',
      kind: 'handoff',
      status: 'unread',
      autoWake: true,
      hopDepth: 1,
      createdAt: Date.now(),
    });
    notifyListener!({
      id: 'n-q2',
      fromSwarmId: 'sw-dev',
      fromConversationId: 'c2',
      fromTitle: '开发 B',
      fromActor: 'coordinator',
      toConversationId: 'c-qa',
      content: '模块 B 已完成',
      kind: 'handoff',
      status: 'unread',
      autoWake: true,
      hopDepth: 1,
      createdAt: Date.now(),
    });
    expect(sendSwarmHandoffMessage).not.toHaveBeenCalled();

    // 2) 目标变空闲：两条合批为一轮唤醒
    store.set(makeState([]));
    await waitFor(() => expect(sendSwarmHandoffMessage).toHaveBeenCalledTimes(1));
    expect(mockAckNotification).toHaveBeenCalledWith({
      notificationId: 'n-q1',
      status: 'acknowledged',
      autoTriggered: true,
    });
    expect(mockAckNotification).toHaveBeenCalledWith({
      notificationId: 'n-q2',
      status: 'acknowledged',
      autoTriggered: true,
    });
    expect(sendSwarmHandoffMessage.mock.calls[0]?.[0]).toBe('c-qa');
    expect(sendSwarmHandoffMessage.mock.calls[0]?.[1]).toContain('模块 A 已完成');
    expect(sendSwarmHandoffMessage.mock.calls[0]?.[1]).toContain('模块 B 已完成');
  });

  it('SwarmComposerChip：悬停展示 Portal FloatingTip，点击展开协作模式与被动待命菜单', () => {
    vi.useFakeTimers();
    const onSelectMode = vi.fn();
    const onToggleJoinable = vi.fn();
    const onEditJoinableRole = vi.fn();
    try {
      const r = render(
        <SwarmComposerChip
          active={false}
          onSelectMode={onSelectMode}
          joinable={false}
          onToggleJoinable={onToggleJoinable}
          onEditJoinableRole={onEditJoinableRole}
        />,
      );
      const chip = r.getByTestId('composer-topology-chip');
      expect(r.queryByTestId('composer-topology-joinable-dot')).toBeNull();

      // 悬停弹出 Portal FloatingTip
      fireEvent.mouseEnter(chip);
      act(() => {
        vi.advanceTimersByTime(150);
      });
      const tip = document.body.querySelector('[role="tooltip"]');
      expect(tip?.textContent).toContain('中心编排模式');
      expect(tip?.textContent).toContain('点击切换协作模式或配置「可被其他蜂群调用」');

      fireEvent.mouseLeave(chip);
      expect(document.body.querySelector('[role="tooltip"]')).toBeNull();

      // 点击展开弹出浮层，选择「蜂群」
      fireEvent.click(chip);
      expect(chip.getAttribute('aria-expanded')).toBe('true');
      expect(r.getByTestId('composer-topology-menu')).toBeTruthy();
      expect(r.queryByTestId('composer-topology-role-prompt')).toBeNull();

      fireEvent.click(r.getByTestId('composer-topology-swarm'));
      expect(onSelectMode).toHaveBeenCalledWith(true);
      expect(chip.getAttribute('aria-expanded')).toBe('false');

      // 点击「可被其他蜂群调用」开关
      fireEvent.click(chip);
      fireEvent.click(r.getByTestId('composer-topology-joinable-toggle'));
      expect(onToggleJoinable).toHaveBeenCalledTimes(1);

      // 切换到 active + joinable 状态：出现状态点、角色提示词微调行及 Esc 收起
      r.rerender(
        <SwarmComposerChip
          active
          onSelectMode={onSelectMode}
          joinable
          joinableRolePrompt="专职 E2E 回归"
          onToggleJoinable={onToggleJoinable}
          onEditJoinableRole={onEditJoinableRole}
        />,
      );
      expect(r.getByTestId('composer-topology-joinable-dot')).toBeTruthy();

      fireEvent.mouseEnter(r.getByTestId('composer-topology-chip'));
      act(() => {
        vi.advanceTimersByTime(150);
      });
      const activeTip = document.body.querySelector('[role="tooltip"]');
      expect(activeTip?.textContent).toContain('蜂群协作模式（已开启）');
      expect(activeTip?.textContent).toContain('本会话持续生效 · 点击切换模式或配置被动待命');

      fireEvent.click(r.getByTestId('composer-topology-chip'));
      expect(document.body.querySelector('[role="tooltip"]')).toBeNull();
      expect(r.getByTestId('composer-topology-role-prompt').textContent).toContain('专职 E2E 回归');
      fireEvent.click(r.getByTestId('composer-topology-role-prompt'));
      expect(onEditJoinableRole).toHaveBeenCalledTimes(1);

      fireEvent.click(r.getByTestId('composer-topology-chip'));
      fireEvent.click(r.getByTestId('composer-topology-orchestra'));
      expect(onSelectMode).toHaveBeenCalledWith(false);

      fireEvent.click(r.getByTestId('composer-topology-chip'));
      expect(r.getByTestId('composer-topology-chip').getAttribute('aria-expanded')).toBe('true');
      fireEvent.keyDown(window, { key: 'Escape' });
      expect(r.getByTestId('composer-topology-chip').getAttribute('aria-expanded')).toBe('false');
    } finally {
      vi.useRealTimers();
    }
  });

  it('FleetIndicator 与 devMockSwarm：暴露活跃蜂群数直达与多跳拓扑演示数据', async () => {
    expect(DEV_MOCK_SWARM_CLUSTERS.length).toBe(2);
    expect(DEV_MOCK_JOINABLES.length).toBeGreaterThanOrEqual(2);
    const hopActions = DEV_MOCK_SWARM_CLUSTERS.flatMap((c) => c.hops.map((h) => h.action));
    expect(hopActions).toEqual(expect.arrayContaining(['consult', 'peer_notify', 'handoff']));

    const onOpenBoard = vi.fn();
    const onOpenSwarms = vi.fn();
    const onOpenChange = vi.fn();
    const mockFleetState = {
      agents: [],
      nomi: { usage: { rssBytes: 128 * 1024 * 1024, cpuPercent: 1, processes: 1 } },
      externalIdle: { processes: 0, rssBytes: 0, items: [] },
      system: {
        totalMemBytes: 16 * 1024 * 1024 * 1024,
        cores: 8,
        cpuPercent: 12,
        pressure: 'normal' as const,
        availablePercent: 55,
      },
      governor: { autoPause: false },
      policy: { mode: 'balanced' as const, maxParallel: 4 },
      policyOptions: [],
    };
    const r = render(
      <FleetIndicator
        state={mockFleetState}
        swarmClusterCount={2}
        onOpenBoard={onOpenBoard}
        onOpenSwarms={onOpenSwarms}
        onOpenChange={onOpenChange}
      />,
    );

    expect(r.getByTestId('fleet-indicator-swarm').textContent).toContain('2');
    fireEvent.click(r.getByTestId('fleet-indicator'));
    await waitFor(() =>
      expect(document.body.querySelector('[data-testid="fleet-popover-open-swarms"]')).toBeTruthy(),
    );
    fireEvent.click(document.body.querySelector('[data-testid="fleet-popover-open-swarms"]')!);
    expect(onOpenSwarms).toHaveBeenCalledTimes(1);
  });

  it('可被蜂群角色提示词：合二为一交互、移除独立入口、开启弹窗、一键关闭与 @候选展示', async () => {
    const qaPrompt = '专职集成测试与回归：收口后跑 E2E 验证，只汇报缺陷';
    mockJoinables.mockResolvedValue([
      {
        conversationId: 'c1',
        title: '测试中心',
        projectId: 'p1',
        joinable: true,
        rolePrompt: qaPrompt,
        updatedAt: Date.now(),
      },
    ]);
    mockPrompt.mockResolvedValueOnce('  专职安全与依赖审计  ');

    const r = render(
      <>
        <ConversationMenu x={10} y={10} isTab={false} onDismiss={vi.fn()} />
        <SwarmBoardDrawer swarm={sampleSwarm} open onClose={vi.fn()} />
        <AtPathPalette
          options={[
            {
              path: 'nomi:c-qa',
              kind: 'nomi',
              label: '专职测试会话',
              folderName: 'nomi-ai',
              sameWorkspace: true,
              joinable: true,
              rolePrompt: qaPrompt,
            },
          ]}
          active={0}
          onPick={vi.fn()}
          onHover={vi.fn()}
        />
      </>,
    );

    // 会话菜单独立入口与旧微调入口均已收口移除
    expect(r.queryByTestId('conversation-toggle-joinable')).toBeNull();
    expect(r.queryByTestId('conversation-edit-joinable-role')).toBeNull();
    expect(r.queryByTestId('swarm-drawer-role-prompt-btn')).toBeNull();

    // 已开启时抽屉内横幅与 @ 候选提示均展示角色提示词
    await waitFor(() => expect(r.getByTestId('swarm-drawer-role-prompt-banner')).toBeTruthy());
    expect(r.getByTestId('swarm-drawer-role-prompt-banner').textContent).toContain(qaPrompt);
    expect(r.getByTestId('at-peer-role-hint').textContent).toBe(qaPrompt);

    // 点击横幅可微调角色提示词
    fireEvent.click(r.getByTestId('swarm-drawer-role-prompt-banner'));
    await waitFor(() =>
      expect(mockSetJoinable).toHaveBeenCalledWith({
        conversationId: 'c1',
        joinable: true,
        rolePrompt: '专职安全与依赖审计',
      }),
    );
    await waitFor(() =>
      expect((r.getByTestId('swarm-drawer-joinable-toggle') as HTMLButtonElement).disabled).toBe(
        false,
      ),
    );

    // 已开启状态下点击开关直接一键关闭，不再弹窗
    const promptCallsBeforeClose = mockPrompt.mock.calls.length;
    fireEvent.click(r.getByTestId('swarm-drawer-joinable-toggle'));
    await waitFor(() =>
      expect(mockSetJoinable).toHaveBeenCalledWith({
        conversationId: 'c1',
        joinable: false,
      }),
    );
    expect(mockPrompt.mock.calls.length).toBe(promptCallsBeforeClose);
  });

  it('buildTopologyLayout：compact 模式下 3 worker 适配抽屉宽度且双向边徽章不重叠不越界', () => {
    const cluster: SwarmCluster = {
      clusterId: 'cluster_bi',
      title: '双向拓扑测试',
      status: 'active',
      nomiCount: 2,
      workerCount: 3,
      activeWorkerCount: 2,
      hopCount: 6,
      totalTurns: 6,
      superagents: [
        {
          conversationId: 'c1',
          title: '从main拉最新的分支',
          status: 'active',
          totalTurns: 4,
          workers: [
            {
              name: 'kling-v3',
              role: '审查',
              cli: 'claude',
              workspaceMode: 'inherit',
              status: 'working',
              brief: '1',
              changedFiles: [],
              turns: 1,
              reviewRound: 0,
              updatedAt: 1,
            },
            {
              name: 'banana3',
              role: '审查',
              cli: 'claude',
              workspaceMode: 'inherit',
              status: 'working',
              brief: '2',
              changedFiles: [],
              turns: 1,
              reviewRound: 0,
              updatedAt: 1,
            },
            {
              name: 'wan-happywan',
              role: '审查',
              cli: 'claude',
              workspaceMode: 'inherit',
              status: 'working',
              brief: '3',
              changedFiles: [],
              turns: 1,
              reviewRound: 0,
              updatedAt: 1,
            },
          ],
          updatedAt: 1,
        },
        {
          conversationId: 'c2',
          title: '协作会话',
          status: 'idle',
          totalTurns: 2,
          workers: [],
          updatedAt: 1,
        },
      ],
      hops: [
        {
          id: 'h1',
          at: 1,
          conversationId: 'c1',
          fromId: 'nomi:c1',
          fromKind: 'nomi',
          fromLabel: '主1',
          toId: 'worker:c1:banana3',
          toKind: 'worker',
          toLabel: '@banana3',
          action: 'dispatch',
          triggered: true,
          summary: '派发',
        },
        {
          id: 'h2',
          at: 2,
          conversationId: 'c1',
          fromId: 'worker:c1:banana3',
          fromKind: 'worker',
          fromLabel: '@banana3',
          toId: 'nomi:c1',
          toKind: 'nomi',
          toLabel: '主1',
          action: 'report',
          triggered: false,
          summary: '汇报',
        },
        {
          id: 'h3',
          at: 3,
          conversationId: 'c1',
          fromId: 'nomi:c1',
          fromKind: 'nomi',
          fromLabel: '主1',
          toId: 'nomi:c2',
          toKind: 'nomi',
          toLabel: '主2',
          action: 'peer_notify',
          triggered: true,
          summary: '跨主1',
        },
        {
          id: 'h4',
          at: 4,
          conversationId: 'c2',
          fromId: 'nomi:c2',
          fromKind: 'nomi',
          fromLabel: '主2',
          toId: 'nomi:c1',
          toKind: 'nomi',
          toLabel: '主1',
          action: 'peer_notify',
          triggered: true,
          summary: '跨主2',
        },
        {
          id: 'h5',
          at: 5,
          conversationId: 'c1',
          fromId: 'worker:c1:kling-v3',
          fromKind: 'worker',
          fromLabel: '@kling-v3',
          toId: 'worker:c1:banana3',
          toKind: 'worker',
          toLabel: '@banana3',
          action: 'handoff',
          triggered: true,
          summary: '互审1',
        },
        {
          id: 'h6',
          at: 6,
          conversationId: 'c1',
          fromId: 'worker:c1:banana3',
          fromKind: 'worker',
          fromLabel: '@banana3',
          toId: 'worker:c1:kling-v3',
          toKind: 'worker',
          toLabel: '@kling-v3',
          action: 'review',
          triggered: true,
          summary: '互审2',
        },
      ],
      updatedAt: 1,
    };

    const singleCluster: SwarmCluster = {
      ...cluster,
      nomiCount: 1,
      superagents: [cluster.superagents[0]!],
      hops: cluster.hops.filter((h) => h.fromId !== 'nomi:c2' && h.toId !== 'nomi:c2'),
    };
    const singleCompact = buildTopologyLayout(singleCluster, { compact: true });
    expect(singleCompact.width).toBeLessThanOrEqual(378);

    const bi = buildTopologyLayout(cluster, { compact: true });
    const dist = (a: { labelX: number; labelY: number }, b: { labelX: number; labelY: number }) =>
      Math.hypot(a.labelX - b.labelX, a.labelY - b.labelY);

    const down = bi.edges.find((e) => e.key === 'nomi:c1->worker:c1:banana3')!;
    const up = bi.edges.find((e) => e.key === 'worker:c1:banana3->nomi:c1')!;
    expect(dist(down, up)).toBeGreaterThanOrEqual(24);

    const cn1 = bi.edges.find((e) => e.key === 'nomi:c1->nomi:c2')!;
    const cn2 = bi.edges.find((e) => e.key === 'nomi:c2->nomi:c1')!;
    expect(dist(cn1, cn2)).toBeGreaterThanOrEqual(10);

    const pw1 = bi.edges.find((e) => e.key === 'worker:c1:kling-v3->worker:c1:banana3')!;
    const pw2 = bi.edges.find((e) => e.key === 'worker:c1:banana3->worker:c1:kling-v3')!;
    expect(dist(pw1, pw2)).toBeGreaterThanOrEqual(10);

    for (const edge of bi.edges) {
      expect(edge.labelX).toBeGreaterThanOrEqual(11);
      expect(edge.labelX).toBeLessThanOrEqual(bi.width - 11);
      expect(edge.labelY).toBeGreaterThanOrEqual(9);
      expect(edge.labelY).toBeLessThanOrEqual(bi.height - 9);
    }
  });

  it('SwarmTraceView：SVG 分层渲染、mask 镂空数字徽章及长中文标题截断', () => {
    const cluster: SwarmCluster = {
      clusterId: 'cluster_mask',
      title: '非常长的中文主对话标题用于验证节点截断保护',
      status: 'active',
      nomiCount: 1,
      workerCount: 1,
      activeWorkerCount: 1,
      hopCount: 1,
      totalTurns: 1,
      superagents: [
        {
          conversationId: 'c1',
          title: '非常长的中文主对话标题用于验证节点截断保护',
          status: 'active',
          totalTurns: 1,
          workers: [
            {
              name: 'wan-happywan-long-worker',
              role: '审查',
              cli: 'claude',
              workspaceMode: 'inherit',
              status: 'working',
              brief: 'b',
              changedFiles: [],
              turns: 1,
              reviewRound: 0,
              updatedAt: 1,
            },
          ],
          updatedAt: 1,
        },
      ],
      hops: [
        {
          id: 'h1',
          at: 1,
          conversationId: 'c1',
          fromId: 'nomi:c1',
          fromKind: 'nomi',
          fromLabel: '主',
          toId: 'worker:c1:wan-happywan-long-worker',
          toKind: 'worker',
          toLabel: '@wan-happywan-long-worker',
          action: 'dispatch',
          triggered: true,
          summary: '派发',
        },
      ],
      updatedAt: 1,
    };

    const r = render(<SwarmTraceView cluster={cluster} compact />);
    const svg = r.getByTestId('swarm-topology-graph');
    const children = Array.from(svg.children);
    const layers = children.map((el) => el.getAttribute('data-layer')).filter(Boolean);
    expect(layers).toEqual(['edges', 'edge-labels', 'nodes']);

    const edgesLayer = svg.querySelector('g[data-layer="edges"]')!;
    const maskAttr = edgesLayer.getAttribute('mask') ?? '';
    const maskId = /^url\(#([^)]+)\)$/.exec(maskAttr)?.[1];
    expect(maskId).toBeTruthy();
    const maskEl = svg.querySelector(`mask[id="${maskId}"]`);
    expect(maskEl).toBeTruthy();
    expect(maskEl!.querySelectorAll('rect[fill="#000"]').length).toBe(1);

    const nomiNode = r.getByTestId('swarm-node-nomi:c1');
    const titleText = nomiNode.querySelector('text')?.textContent ?? '';
    expect(titleText.endsWith('…')).toBe(true);
    expect(titleText.length).toBeLessThan(12);
  });

  it('蜂群布局 CSS 契约：抽屉避让概览栏、防压扁与实心徽章背景', () => {
    const readCss = (rel: string) => readFileSync(resolve(__dirname, '..', rel), 'utf8');
    const drawerCss = readCss('src/components/Swarm/SwarmBoardDrawer.module.css');
    expect(drawerCss).toContain('--swarm-drawer-top');
    expect(drawerCss).toMatch(/\.drawer\s*\{[^}]*bottom:\s*var\(--cd-space-3\)/s);
    expect(drawerCss).toMatch(/\.timeline\s*\{[^}]*min-height:\s*0/s);
    for (const sel of ['.head', '.peersSection', '.composer']) {
      const esc = sel.replace('.', '\\.');
      expect(drawerCss, `${sel} 应包含 flex-shrink: 0`).toMatch(
        new RegExp(`${esc}\\s*\\{[^}]*flex-shrink:\\s*0`, 's'),
      );
    }

    const traceCss = readCss('src/components/Swarm/SwarmTraceView.module.css');
    expect(traceCss).not.toMatch(/\.edgeActive\s+\.edgePill\s*\{[^}]*--cd-color-accent-soft/s);
    expect(traceCss).not.toContain('.compact .hopList');

    const barCss = readCss('src/components/Swarm/SwarmOverviewBar.module.css');
    expect(barCss).toMatch(/\.bar\s*\{[^}]*flex-shrink:\s*0/s);
    expect(barCss).toMatch(/\.bar\s*\{[^}]*flex-wrap:\s*wrap/s);
    expect(barCss).toMatch(/\.workers\s*\{[^}]*overflow-x:\s*auto/s);
  });
});
