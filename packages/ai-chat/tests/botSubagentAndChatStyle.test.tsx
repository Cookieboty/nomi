// @vitest-environment happy-dom
/**
 * Bot 子代理卡片（NomiDelegateCard）与 BotChatPanel 新 CLI 会话样式测试：
 * - 运行中 delegate_to_nomi（output 尚未返回时经 tasks.list 按 executor.callId 关联）外显渲染 nomi-delegate-card；
 * - 展示 Nomi EndpointIcon、目标、实时步骤，支持在 BotSideDrawer 打开后台 Nomi 子会话与点击停止调用 tasks.cancel；
 * - 已完成的 delegate_to_nomi 展示结构化汇报与改动文件列表；
 * - BotChatPanel 渲染助手品牌身份徽标、用户气泡链接高亮、双层输入栏与停止按钮。
 */
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import { BotChatPanel } from '../src/components/Bots/BotChatPanel';
import type { BotRun, BotRunDetail, BotSpec } from '../src/components/Bots/DagEditor/types';
import { AiChatContextProvider } from '../src/contexts/AiChatContext';
import { HarnessTabsProvider } from '../src/contexts/HarnessTabsContext';
import { SubagentPaneProvider } from '../src/contexts/SubagentPaneContext';

import { installFakeApi, resetFakeApi, type FakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const T0 = 1_800_000_000_000;
let fake: FakeApi;

const releaseBot: BotSpec = {
  id: 'bot-release',
  name: '发布助手',
  description: '负责发布与回归验证',
  enabled: true,
  triggers: [{ id: 'tr-1', kind: 'manual', enabled: true }],
  schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
  playbook: {
    schemaVersion: 1,
    nodes: [
      { id: 'tr', type: 'trigger', label: 'Trigger', position: { x: 0, y: 0 } },
      { id: 'n_reply', type: 'llm', label: 'Reply', position: { x: 200, y: 0 } },
    ],
    edges: [{ id: 'e_starter_1', source: 'tr', target: 'n_reply' }],
  },
  capabilities: {},
  budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
};

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
  }
  if (!Element.prototype.scrollIntoView) {
    Element.prototype.scrollIntoView = vi.fn();
  }
});

beforeEach(() => {
  localStorage.clear();
});

afterEach(() => {
  cleanup();
  resetFakeApi();
  localStorage.clear();
});

describe('NomiDelegateCard 与 BotChatPanel CLI 对齐样式', () => {
  it('运行中 delegate_to_nomi 通过 executor.callId 关联后台任务，外显卡片并支持查看与停止', async () => {
    const callId = 'bot_drv_run-rel-1_n_reply_1';
    const runningRun: BotRun = {
      id: 'run-rel-1',
      botId: 'bot-release',
      status: 'running',
      triggerKind: 'manual',
      triggerPayload: { message: '帮我发布 https://example.com/release 2.6.16' },
      startedAt: T0,
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
    };
    const runningDetail: BotRunDetail = {
      run: runningRun,
      checkpoints: [
        {
          runId: runningRun.id,
          nodeId: 'n_reply',
          attempt: 1,
          status: 'running',
          startedAt: T0,
          durationMs: 0,
          trace: [
            {
              type: 'tool',
              id: 't-prep',
              name: 'workspace_run',
              status: 'start',
              input: JSON.stringify({ command: 'git status' }),
              at: T0 + 100,
              textAt: 0,
            },
            {
              type: 'tool',
              id: 't-prep',
              name: 'workspace_run',
              status: 'done',
              input: JSON.stringify({ command: 'git status' }),
              output: 'clean',
              at: T0 + 200,
              textAt: 0,
            },
            {
              type: 'tool',
              id: callId,
              name: 'delegate_to_nomi',
              status: 'start',
              input: JSON.stringify({ goal: '等待 GitHub CI 完成并核对产物' }),
              at: T0 + 300,
              textAt: 0,
            },
          ],
        },
      ],
      traces: [],
      artifacts: [],
    };
    const bgTask = {
      id: 'task-nomi-1',
      title: 'Nomi · 发布 CI 跟进',
      goal: '等待 GitHub CI 完成并核对产物',
      origin: { createdBy: 'nomi', createdAt: T0 + 300, via: 'delegate' },
      trigger: { kind: 'manual' },
      executor: { kind: 'nomi', tools: [], callId },
      grant: { version: 1, level: 4, paths: [], connections: [], grantedAt: T0 + 300 },
      budget: { maxRetries: 1 },
      acceptance: 'auto',
      status: 'running',
      enabled: true,
      gen: 1,
      consecutiveFailures: 0,
      updatedAt: T0 + 500,
    };

    fake = installFakeApi({
      'bots.dialogue': () => [],
      'harness.tabs': () => ({ tabs: [], activeTabId: 'main', running: 0, queued: 0 }),
      'tasks.list': () => ({ tasks: [bgTask], legacy: [] }),
      'tasks.get': ({ id }: { id: string }) =>
        id === 'task-nomi-1' ? { task: bgTask, attempts: [] } : null,
      'tasks.trace': ({ id }: { id: string }) =>
        id === 'task-nomi-1'
          ? {
              attemptId: 'att-1',
              lines: [
                {
                  at: T0 + 600,
                  tool: 'workspace_run',
                  id: 'sub-t1',
                  input: JSON.stringify({ command: 'gh run list' }),
                  output: 'running',
                },
              ],
              live: {
                attemptId: 'att-1',
                text: '',
                tools: [
                  {
                    id: 'sub-t2',
                    name: 'workspace_run',
                    input: JSON.stringify({ command: 'gh run watch 12345' }),
                    at: T0 + 700,
                    textAt: 0,
                  },
                ],
              },
            }
          : { attemptId: null, lines: [] },
      'tasks.cancel': () => ({ ok: true }),
      'shortcuts.list': () => [],
      'ai.userQuestion.pending': () => [],
    });

    const onCancelRun = vi.fn(async () => undefined);
    render(
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <BotChatPanel
              active
              bot={releaseBot}
              runs={[runningRun]}
              inbox={[]}
              busy={false}
              onSendMessage={vi.fn(async () => null)}
              onGetRunDetail={vi.fn(async () => runningDetail)}
              onCancelRun={onCancelRun}
              onResolveInbox={vi.fn(async () => undefined)}
              onInspectXRay={vi.fn()}
              onSwitchToDag={vi.fn()}
            />
          </SubagentPaneProvider>
        </HarnessTabsProvider>
      </AiChatContextProvider>,
    );
    await act(() => fake.settle());

    // 用户气泡里的 URL 渲染为可点击链接
    const userLink = screen.getByRole('link', { name: 'https://example.com/release' });
    expect(userLink).toBeTruthy();

    // 助手顶部身份徽标渲染彩色 Nomi 图标
    expect(screen.getByTestId('conv-agent-label')).toBeTruthy();

    // delegate_to_nomi 外显为结构化卡片而非折叠在 minimal-steps 内
    const card = await screen.findByTestId('nomi-delegate-card');
    expect(card.getAttribute('data-phase')).toBe('running');
    expect(within(card).getByTestId('endpoint-icon-nomi')).toBeTruthy();
    expect(card.textContent).toContain('等待 GitHub CI 完成并核对产物');
    await waitFor(() => {
      expect(within(card).getByTestId('nomi-delegate-step').textContent).toContain(
        'gh run watch 12345',
      );
    });

    // 停止按钮调用 tasks.cancel
    const stopBtn = within(card).getByTestId('nomi-delegate-stop');
    fireEvent.click(stopBtn);
    await waitFor(() => {
      expect(
        fake.calls.some(
          ([ch, arg]) => ch === 'tasks.cancel' && (arg as { id?: string })?.id === 'task-nomi-1',
        ),
      ).toBe(true);
    });

    // 点击查看子任务在 BotSideDrawer 打开后台 Nomi 子会话
    const viewBtn = within(card).getByTestId('nomi-delegate-view');
    fireEvent.click(viewBtn);
    const drawer = await screen.findByTestId('bot-side-drawer');
    expect(drawer.textContent).toContain('等待 GitHub CI 完成并核对产物');

    // 底部输入框在单运行且无草稿时切换为停止按钮
    const composerStop = screen.getByTestId('bot-composer-stop');
    fireEvent.click(composerStop);
    expect(onCancelRun).toHaveBeenCalledWith('run-rel-1');
  });

  it('已完成 delegate_to_nomi 展示结构化汇报与改动文件列表', async () => {
    const doneRun: BotRun = {
      id: 'run-rel-done',
      botId: 'bot-release',
      status: 'completed',
      triggerKind: 'manual',
      triggerPayload: { message: '检查发布结果' },
      startedAt: T0,
      finishedAt: T0 + 5000,
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 100, outputTokens: 50, totalTokens: 150, costUsd: 0 },
    };
    const doneDetail: BotRunDetail = {
      run: doneRun,
      checkpoints: [
        {
          runId: doneRun.id,
          nodeId: 'n_reply',
          attempt: 1,
          status: 'completed',
          startedAt: T0,
          finishedAt: T0 + 5000,
          durationMs: 5000,
          output: '发布核对已完成。',
          trace: [
            {
              type: 'tool',
              id: 'call-done-1',
              name: 'delegate_to_nomi',
              status: 'start',
              input: JSON.stringify({ goal: '核对 2.6.16 release 资产' }),
              at: T0 + 100,
              textAt: 0,
            },
            {
              type: 'tool',
              id: 'call-done-1',
              name: 'delegate_to_nomi',
              status: 'done',
              input: JSON.stringify({ goal: '核对 2.6.16 release 资产' }),
              output: JSON.stringify({
                ok: true,
                data: {
                  taskId: 'task-done-1',
                  cli: 'nomi',
                  status: 'done',
                  summary: '所有安装包校验通过',
                  changedFiles: ['CHANGELOG.md'],
                  filesVerified: true,
                  durationMs: 4200,
                  approvals: { asked: 0, denied: 0, timedOut: 0 },
                },
              }),
              at: T0 + 4300,
              textAt: 0,
            },
          ],
        },
      ],
      traces: [],
      artifacts: [],
    };

    fake = installFakeApi({
      'bots.dialogue': () => [],
      'harness.tabs': () => ({ tabs: [], activeTabId: 'main', running: 0, queued: 0 }),
      'tasks.get': () => null,
      'tasks.trace': () => ({ attemptId: null, lines: [] }),
      'shortcuts.list': () => [],
      'ai.userQuestion.pending': () => [],
    });

    render(
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <BotChatPanel
              active
              bot={releaseBot}
              runs={[doneRun]}
              inbox={[]}
              busy={false}
              onSendMessage={vi.fn(async () => null)}
              onGetRunDetail={vi.fn(async () => doneDetail)}
              onCancelRun={vi.fn(async () => undefined)}
              onResolveInbox={vi.fn(async () => undefined)}
              onInspectXRay={vi.fn()}
              onSwitchToDag={vi.fn()}
            />
          </SubagentPaneProvider>
        </HarnessTabsProvider>
      </AiChatContextProvider>,
    );
    await act(() => fake.settle());

    const card = await screen.findByTestId('nomi-delegate-card');
    expect(card.getAttribute('data-phase')).toBe('done');
    expect(within(card).getByTestId('nomi-delegate-report').textContent).toContain(
      '所有安装包校验通过',
    );
    expect(within(card).getByTestId('nomi-delegate-files').textContent).toContain('CHANGELOG.md');
  });

  it('运行中支持 Enter 中途插入（带 steerRunId）并渲染 interject 轨迹', async () => {
    const runningRun: BotRun = {
      id: 'run-steer-1',
      botId: 'bot-release',
      status: 'running',
      triggerKind: 'manual',
      triggerPayload: { message: '检查发布流水线' },
      startedAt: T0,
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
    };
    const runningDetail: BotRunDetail = {
      run: runningRun,
      checkpoints: [
        {
          runId: runningRun.id,
          nodeId: 'n_reply',
          attempt: 1,
          status: 'running',
          startedAt: T0,
          durationMs: 0,
          trace: [
            {
              type: 'tool',
              id: 't-1',
              name: 'workspace_run',
              status: 'start',
              input: JSON.stringify({ command: 'gh run list' }),
              at: T0 + 100,
              textAt: 0,
            },
            {
              type: 'interject',
              text: '先看 macOS arm64 的包',
              at: T0 + 200,
              textAt: 0,
            },
          ],
        },
      ],
      traces: [],
      artifacts: [],
    };
    const onSendMessage = vi.fn(async () => runningRun);
    fake = installFakeApi({
      'bots.dialogue': () => [],
      'harness.tabs': () => ({ tabs: [], activeTabId: 'main', running: 0, queued: 0 }),
      'tasks.list': () => ({ tasks: [], legacy: [] }),
      'shortcuts.list': () => [],
      'ai.userQuestion.pending': () => [],
    });

    render(
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <BotChatPanel
              active
              bot={releaseBot}
              runs={[runningRun]}
              inbox={[]}
              busy={false}
              onSendMessage={onSendMessage}
              onGetRunDetail={vi.fn(async () => runningDetail)}
              onCancelRun={vi.fn(async () => undefined)}
              onResolveInbox={vi.fn(async () => undefined)}
              onInspectXRay={vi.fn()}
              onSwitchToDag={vi.fn()}
            />
          </SubagentPaneProvider>
        </HarnessTabsProvider>
      </AiChatContextProvider>,
    );
    await act(() => fake.settle());

    const interject = await screen.findByTestId('trace-interject');
    expect(interject.textContent).toContain('你插入了');
    expect(interject.textContent).toContain('先看 macOS arm64 的包');

    const input = screen.getByTestId('bot-chat-input');
    fireEvent.change(input, { target: { value: '顺便检查 Windows' } });
    expect(screen.getByTestId('bot-chat-insert')).toBeTruthy();
    expect(screen.getByTestId('bot-chat-queue')).toBeTruthy();
    fireEvent.keyDown(input, { key: 'Enter' });

    await waitFor(() => {
      expect(onSendMessage).toHaveBeenCalledWith('顺便检查 Windows', undefined, {
        steerRunId: 'run-steer-1',
      });
    });
  });

  it('运行中 Ctrl+Enter 排队，queued 轮次收纳到 bot-queued-dock 支持撤回编辑与停止并发送', async () => {
    const runningRun: BotRun = {
      id: 'run-live-1',
      botId: 'bot-release',
      status: 'running',
      triggerKind: 'manual',
      triggerPayload: { message: '正在跑的任务' },
      startedAt: T0,
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
    };
    const queuedRun: BotRun = {
      id: 'run-q-1',
      botId: 'bot-release',
      status: 'queued',
      triggerKind: 'manual',
      triggerPayload: { message: '等会再发的补充' },
      startedAt: T0 + 1000,
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
    };
    const onSendMessage = vi.fn(async () => queuedRun);
    const onCancelRun = vi.fn(async () => undefined);
    fake = installFakeApi({
      'bots.dialogue': () => [],
      'harness.tabs': () => ({ tabs: [], activeTabId: 'main', running: 0, queued: 0 }),
      'tasks.list': () => ({ tasks: [], legacy: [] }),
      'shortcuts.list': () => [],
      'ai.userQuestion.pending': () => [],
    });

    render(
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <BotChatPanel
              active
              bot={releaseBot}
              runs={[runningRun, queuedRun]}
              inbox={[]}
              busy={false}
              onSendMessage={onSendMessage}
              onGetRunDetail={vi.fn(async () => null)}
              onCancelRun={onCancelRun}
              onResolveInbox={vi.fn(async () => undefined)}
              onInspectXRay={vi.fn()}
              onSwitchToDag={vi.fn()}
            />
          </SubagentPaneProvider>
        </HarnessTabsProvider>
      </AiChatContextProvider>,
    );
    await act(() => fake.settle());

    const dock = screen.getByTestId('bot-queued-dock');
    expect(dock.textContent).toContain('等会再发的补充');
    expect(screen.queryByTestId('bot-chat-turn-run-q-1')).toBeNull();

    fireEvent.click(within(dock).getByTestId('bot-stop-and-send'));
    expect(onCancelRun).toHaveBeenCalledWith('run-live-1');

    fireEvent.click(within(dock).getByTestId('bot-queued-edit'));
    expect(onCancelRun).toHaveBeenCalledWith('run-q-1');
    expect((screen.getByTestId('bot-chat-input') as HTMLTextAreaElement).value).toBe(
      '等会再发的补充',
    );

    const input = screen.getByTestId('bot-chat-input');
    fireEvent.change(input, { target: { value: '改为排队的新消息' } });
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true });
    await waitFor(() => {
      expect(onSendMessage).toHaveBeenCalledWith('改为排队的新消息');
    });
  });

  it('失败/中断轮次渲染继续执行按钮并调用 onReplayFromStep', async () => {
    const failedRun: BotRun = {
      id: 'run-fail-1',
      botId: 'bot-release',
      status: 'dead_lettered',
      triggerKind: 'manual',
      triggerPayload: { message: '发布 2.6.16' },
      startedAt: T0,
      finishedAt: T0 + 5000,
      error: 'context deadline exceeded',
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
    };
    const failedDetail: BotRunDetail = {
      run: failedRun,
      checkpoints: [
        {
          runId: failedRun.id,
          nodeId: 'tr',
          attempt: 1,
          status: 'completed',
          startedAt: T0,
          durationMs: 10,
        },
        {
          runId: failedRun.id,
          nodeId: 'n_reply',
          attempt: 1,
          status: 'failed',
          startedAt: T0 + 10,
          durationMs: 4990,
          error: 'context deadline exceeded',
        },
      ],
      traces: [],
      artifacts: [],
    };
    const onReplayFromStep = vi.fn(async () => failedRun);
    fake = installFakeApi({
      'bots.dialogue': () => [],
      'harness.tabs': () => ({ tabs: [], activeTabId: 'main', running: 0, queued: 0 }),
      'shortcuts.list': () => [],
      'ai.userQuestion.pending': () => [],
    });

    render(
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <BotChatPanel
              active
              bot={releaseBot}
              runs={[failedRun]}
              inbox={[]}
              busy={false}
              onSendMessage={vi.fn(async () => null)}
              onReplayFromStep={onReplayFromStep}
              onGetRunDetail={vi.fn(async () => failedDetail)}
              onCancelRun={vi.fn(async () => undefined)}
              onResolveInbox={vi.fn(async () => undefined)}
              onInspectXRay={vi.fn()}
              onSwitchToDag={vi.fn()}
            />
          </SubagentPaneProvider>
        </HarnessTabsProvider>
      </AiChatContextProvider>,
    );
    await act(() => fake.settle());

    const btn = await screen.findByTestId('bot-continue-run');
    fireEvent.click(btn);
    expect(onReplayFromStep).toHaveBeenCalledWith('run-fail-1', 'n_reply');
  });
});
