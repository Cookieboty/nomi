// @vitest-environment happy-dom
/**
 * Bot 对话内打开子 CLI 抽屉与 hasHost 回退测试：
 * - BotChatPanel 在外层主对话 SubagentPane 挂起（hasHost === false）时，点委派卡片「查看」直接在 Bot 右侧并列抽屉打开，
 *   显示子 CLI 转录与输入框，不污染外层主对话 SubagentPane，也不触发 harness.tabActivate；
 * - 点 AgentHoverCard 悬停卡片同样在 Bot 右侧抽屉打开子 CLI；
 * - active=true 时支持宽屏切换与 Esc 分层关闭（宽屏先退宽屏，再关标签）；active=false 时 Esc 不拦截不关闭；
 * - 无局部宿主的挂起 SubagentPane 下，DelegateCard 回退到 delegate-drawer 弹窗而非静默写入隐藏主对话。
 */
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React, { useEffect } from 'react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import { BotChatPanel } from '../src/components/Bots/BotChatPanel';
import type { BotRun, BotRunDetail, BotSpec } from '../src/components/Bots/DagEditor/types';
import { DelegateCard } from '../src/components/Conversation/DelegateCard';
import { resetDelegateResultsCache } from '../src/components/SessionDetails/useDelegateResults';
import { AiChatContextProvider } from '../src/contexts/AiChatContext';
import { HarnessTabsProvider } from '../src/contexts/HarnessTabsContext';
import { SubagentPaneProvider, useSubagentPane } from '../src/contexts/SubagentPaneContext';
import type { HarnessTabMeta } from '../src/services/harnessClient';
import type { ToolCall } from '../src/utils/toolTrace';

import { installFakeApi, resetFakeApi, type FakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const T0 = 1_800_000_000_000;
let fake: FakeApi;

const botSpec: BotSpec = {
  id: 'bot-cli-1',
  name: '代码助手',
  enabled: true,
  triggers: [{ id: 'tr-1', kind: 'manual', enabled: true }],
  schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
  playbook: {
    schemaVersion: 1,
    nodes: [
      { id: 'tr', type: 'trigger', label: 'Trigger', position: { x: 0, y: 0 } },
      { id: 'n_agent', type: 'agent', label: 'Agent', position: { x: 200, y: 0 } },
    ],
    edges: [{ id: 'e_starter_1', source: 'tr', target: 'n_agent' }],
  },
  capabilities: {},
  budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
};

const botRun: BotRun = {
  id: 'run-cli-1',
  botId: 'bot-cli-1',
  status: 'completed',
  triggerKind: 'manual',
  triggerPayload: { message: '排查 amuxai/api 启动报错' },
  startedAt: T0,
  finishedAt: T0 + 3000,
  output: { summary: '已完成排查' },
  usage: { inputTokens: 100, outputTokens: 50, totalTokens: 150 },
};

const delegatedTab: HarnessTabMeta = {
  id: 'tab-bot-codex',
  title: 'Codex · 排查报错',
  backend: 'codex',
  cwd: '/w/app',
  cliSessionId: 'cli-bot-1',
  status: 'done',
  unread: 0,
  createdAt: T0,
  updatedAt: T0 + 2000,
  delegation: {
    by: 'nomi',
    callId: 'bot_drv_run-cli-1_n_agent_1',
    goal: '排查 amuxai/api 启动报错',
    approvals: { asked: 0, denied: 0, timedOut: 0 },
  },
};

const delegateOutput = JSON.stringify({
  ok: true,
  data: {
    taskId: 'tab-bot-codex',
    cli: 'codex',
    status: 'done',
    summary: '已定位 exports 配置缺失',
    report: { done: '已定位 exports 配置缺失' },
    approvals: { asked: 0, denied: 0, timedOut: 0 },
  },
});

const botRunDetail: BotRunDetail = {
  run: botRun,
  checkpoints: [
    {
      runId: botRun.id,
      nodeId: 'n_agent',
      attempt: 1,
      status: 'completed',
      startedAt: T0,
      finishedAt: T0 + 3000,
      durationMs: 3000,
      output: '已完成排查',
      trace: [
        {
          type: 'tool',
          id: 'bot_drv_run-cli-1_n_agent_1',
          name: 'delegate_to_cli',
          status: 'start',
          input: JSON.stringify({ cli: 'codex', goal: '排查 amuxai/api 启动报错' }),
          at: T0 + 100,
          textAt: 0,
        },
        {
          type: 'tool',
          id: 'bot_drv_run-cli-1_n_agent_1',
          name: 'delegate_to_cli',
          status: 'done',
          input: JSON.stringify({ cli: 'codex', goal: '排查 amuxai/api 启动报错' }),
          output: delegateOutput,
          at: T0 + 2500,
          textAt: 0,
        },
      ],
    },
  ],
};

const SuspendOuterHost: React.FC = () => {
  const pane = useSubagentPane();
  const setSuspended = pane?.setHostSuspended;
  useEffect(() => {
    setSuspended?.(true);
    return () => setSuspended?.(false);
  }, [setSuspended]);
  return <span data-testid="outer-pane-targets">{pane?.targets.length ?? 0}</span>;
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
  resetDelegateResultsCache();
});

afterEach(() => {
  cleanup();
  resetDelegateResultsCache();
  resetFakeApi();
  localStorage.clear();
});

function setupFake() {
  fake = installFakeApi({
    'bots.dialogue': () => [],
    'harness.tabs': () => ({ tabs: [delegatedTab], activeTabId: 'main', running: 0, queued: 0 }),
    'harness.tabMessages': ({ id }: { id: string }) =>
      id === 'tab-bot-codex'
        ? [
            { id: 'u1', role: 'user', content: '排查 amuxai/api 启动报错', timestamp: T0 + 200 },
            {
              id: 'a1',
              role: 'assistant',
              content: '子 CLI 输出：已找到 exports 缺失',
              timestamp: T0 + 1800,
            },
          ]
        : [],
    'harness.modelCatalog': () => ({
      backend: 'codex',
      defaultModel: null,
      models: [],
    }),
    'shortcuts.list': () => [],
    'ai.userQuestion.pending': () => [],
    'delegate.status': () => null,
  });
}

describe('BotChatPanel 子 CLI 侧栏抽屉与 hasHost 回退', () => {
  it('外层主对话挂起时，点 DelegateCard 查看在 Bot 右侧抽屉打开子 CLI 且不污染外层', async () => {
    setupFake();

    render(
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <SuspendOuterHost />
            <BotChatPanel
              active
              bot={botSpec}
              runs={[botRun]}
              inbox={[]}
              busy={false}
              onSendMessage={vi.fn(async () => null)}
              onGetRunDetail={vi.fn(async () => botRunDetail)}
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

    const viewBtn = await screen.findByTestId('delegate-view');
    fireEvent.click(viewBtn);

    const drawer = await screen.findByTestId('bot-side-drawer');
    expect(drawer.getAttribute('data-active-kind')).toBe('agent');
    expect(screen.getAllByTestId('bot-side-tab')).toHaveLength(1);
    await waitFor(() => expect(drawer.textContent).toContain('子 CLI 输出：已找到 exports 缺失'));
    expect(within(drawer).getByTestId('chat-input')).toBeTruthy();

    // 不污染外层主对话 SubagentPane，也不切主窗口标签
    expect(screen.getByTestId('outer-pane-targets').textContent).toBe('0');
    expect(fake.calls.some(([ch]) => ch === 'harness.tabActivate')).toBe(false);
    expect(fake.calls.some(([ch]) => ch === 'harness.activateTab')).toBe(false);
  });

  it('在 BotChatPanel 中点击 AgentHoverCard 也能在 Bot 右侧抽屉打开子 CLI', async () => {
    setupFake();

    render(
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <SuspendOuterHost />
            <BotChatPanel
              active
              bot={botSpec}
              runs={[botRun]}
              inbox={[]}
              busy={false}
              onSendMessage={vi.fn(async () => null)}
              onGetRunDetail={vi.fn(async () => botRunDetail)}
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

    const card = await screen.findByTestId('delegate-card');
    const title = card.querySelector('span[class*="title"]') ?? card;
    fireEvent.pointerEnter(title, { pointerType: 'mouse', buttons: 0 });

    const hoverCard = await screen.findByTestId('agent-hover-card', {}, { timeout: 2000 });
    fireEvent.click(hoverCard);

    const drawer = await screen.findByTestId('bot-side-drawer');
    await waitFor(() => expect(drawer.textContent).toContain('子 CLI 输出：已找到 exports 缺失'));
    expect(screen.getByTestId('outer-pane-targets').textContent).toBe('0');
  });

  it('宽屏与 Esc 分层关闭在 active=true 时生效，active=false 时不拦截 Esc', async () => {
    setupFake();

    const makeTree = (active: boolean) => (
      <AiChatContextProvider>
        <HarnessTabsProvider>
          <SubagentPaneProvider scope="main-conv">
            <SuspendOuterHost />
            <BotChatPanel
              active={active}
              bot={botSpec}
              runs={[botRun]}
              inbox={[]}
              busy={false}
              onSendMessage={vi.fn(async () => null)}
              onGetRunDetail={vi.fn(async () => botRunDetail)}
              onCancelRun={vi.fn(async () => undefined)}
              onResolveInbox={vi.fn(async () => undefined)}
              onInspectXRay={vi.fn()}
              onSwitchToDag={vi.fn()}
            />
          </SubagentPaneProvider>
        </HarnessTabsProvider>
      </AiChatContextProvider>
    );

    const { rerender } = render(makeTree(true));
    await act(() => fake.settle());

    fireEvent.click(await screen.findByTestId('delegate-view'));
    const drawer = await screen.findByTestId('bot-side-drawer');
    const layout = screen.getByTestId('bot-chat-layout');

    // active=false 时按 Esc 不应关闭抽屉
    rerender(makeTree(false));
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(screen.getByTestId('bot-side-drawer')).toBeTruthy();
    expect(screen.getAllByTestId('bot-side-tab')).toHaveLength(1);

    // active=true 后展开宽屏，第一次 Esc 退宽屏，第二次 Esc 关闭标签
    rerender(makeTree(true));
    fireEvent.click(within(drawer).getByTestId('bot-side-drawer-expand'));
    expect(layout.getAttribute('data-side-wide')).toBe('true');

    fireEvent.keyDown(window, { key: 'Escape' });
    expect(layout.getAttribute('data-side-wide')).toBeNull();
    expect(screen.getByTestId('bot-side-drawer')).toBeTruthy();

    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => expect(screen.queryByTestId('bot-side-drawer')).toBeNull());
  });

  it('无局部宿主的挂起 SubagentPane 下，DelegateCard 回退到 delegate-drawer 弹窗', async () => {
    setupFake();
    const call: ToolCall = {
      id: 'bot_drv_run-cli-1_n_agent_1',
      name: 'delegate_to_cli',
      status: 'done',
      input: JSON.stringify({ cli: 'codex', goal: '排查 amuxai/api 启动报错' }),
      output: delegateOutput,
      startedAt: T0,
      endedAt: T0 + 2500,
    };

    render(
      <HarnessTabsProvider>
        <SubagentPaneProvider scope="main-conv">
          <SuspendOuterHost />
          <DelegateCard call={call} />
        </SubagentPaneProvider>
      </HarnessTabsProvider>,
    );
    await act(() => fake.settle());

    fireEvent.click(await screen.findByTestId('delegate-view'));
    const modal = await screen.findByTestId('delegate-drawer');
    await waitFor(() => expect(modal.textContent).toContain('子 CLI 输出：已找到 exports 缺失'));
    expect(screen.getByTestId('outer-pane-targets').textContent).toBe('0');
  });
});
