// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const mockApi = vi.hoisted(() => ({
  hasTransport: vi.fn(() => false),
  on: vi.fn(() => () => {}),
  bots: {
    list: vi.fn(async () => []),
    listTemplates: vi.fn(async () => []),
    listInbox: vi.fn(async () => []),
    listDlq: vi.fn(async () => []),
    listRuns: vi.fn(async () => []),
    listLedger: vi.fn(async () => []),
    setEnabled: vi.fn(async () => ({})),
    validateDag: vi.fn(async () => ({ valid: true, issues: [] })),
  },
  blackboards: {
    list: vi.fn(async () => []),
    listEntries: vi.fn(async () => []),
    listLeases: vi.fn(async () => []),
    listRevisions: vi.fn(async () => []),
  },
  connectors: {
    list: vi.fn(async () => []),
    webhookStatus: vi.fn(async () => ({
      listening: false,
      listenAddr: '127.0.0.1:18731',
      port: 18731,
      routes: [],
    })),
  },
}));

vi.mock('../src/services/api', () => ({
  hasTransport: mockApi.hasTransport,
  api: {
    on: mockApi.on,
    bots: mockApi.bots,
    blackboards: mockApi.blackboards,
    connectors: mockApi.connectors,
  },
}));

vi.mock('../src/contexts/AiChatContext', () => {
  const api = {
    state: {
      messages: [],
      ipcClient: {
        listConversations: async () => [],
        currentConversationId: () => 'conv-1',
        conversationStore: () => undefined,
      },
    },
    actions: {},
  };
  return { useAiChat: () => api };
});

import { BotAvatarPicker } from '../src/components/Bots/BotAvatarPicker';
import { BotChatPanel } from '../src/components/Bots/BotChatPanel';
import { extractRunPreviewText, readBotPreview } from '../src/components/Bots/botDefaults';
import { BotsPage } from '../src/components/Bots/BotsPage';
import { ConnectorsPanel } from '../src/components/Bots/ConnectorsPanel';
import { InboxPanel } from '../src/components/Bots/InboxPanel';
import type { BotsDataController } from '../src/components/Bots/useBotsData';
import { Sidebar } from '../src/components/Sidebar';

afterEach(() => {
  cleanup();
  localStorage.clear();
});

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
  vi.clearAllMocks();
  mockApi.hasTransport.mockReturnValue(false);
});

function createMockController(): BotsDataController {
  return {
    bots: [
      {
        id: 'bot-1',
        name: 'Triage Bot',
        enabled: true,
        triggers: [{ id: 'tr1', kind: 'github', enabled: true }],
        schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
        playbook: {
          schemaVersion: 1,
          nodes: [{ id: 'n_tr', type: 'trigger', label: 'Trigger', position: { x: 40, y: 120 } }],
          edges: [],
        },
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
      },
      {
        id: 'bot-2',
        name: 'Release Bot',
        enabled: true,
        triggers: [{ id: 'tr2', kind: 'manual', enabled: true }],
        schedulePolicy: { mode: 'concurrent', maxConcurrency: 2 },
        playbook: {
          schemaVersion: 1,
          nodes: [
            { id: 'n_tr2', type: 'trigger', label: 'Trigger 2', position: { x: 40, y: 120 } },
          ],
          edges: [],
        },
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
      },
    ],
    templates: [
      {
        id: 'intel-blackboard-team',
        name: 'Multi-Bot Intel Team',
        description: 'Three bots sharing intel-board',
        category: 'research',
        source: 'builtin',
        bots: [],
      },
    ],
    inbox: [
      {
        id: 'inb-1',
        botId: 'bot-1',
        runId: 'run-1',
        nodeId: 'n_gate',
        title: 'Approve outbound send',
        status: 'pending',
        provenance: {
          triggerKind: 'email',
          causationId: 'evt-1',
          summary: 'External request detected',
          tainted: true,
        },
        impactDiff: { to: 'client@allowed.com' },
        allowedActions: ['approve', 'abort'],
        createdAt: 1000,
      },
    ],
    dlq: [
      {
        id: 'dlq-1',
        botId: 'bot-1',
        runId: 'run-err',
        failedNodeId: 'n_llm',
        errorMessage: 'timeout',
        retryCount: 2,
        status: 'open',
        createdAt: 1000,
      },
    ],
    runs: [
      {
        id: 'run-12345678',
        botId: 'bot-1',
        status: 'waiting_approval',
        triggerKind: 'email',
        hopCount: 0,
        taintedFromExternal: true,
        usage: { inputTokens: 10, outputTokens: 15, totalTokens: 25, costUsd: 0.001 },
        startedAt: 1000,
      },
    ],
    ledger: [
      {
        botId: 'bot-1',
        entityKey: 'iss-10',
        status: 'open',
        title: 'Bug report',
        version: 2,
      },
    ],
    boards: [{ id: 'intel-board', name: 'Intel Board', scope: 'global', acl: {} }],
    boardEntries: [
      {
        boardId: 'intel-board',
        key: 'raw/1',
        kind: 'finding',
        value: { topic: 'AI' },
        version: 1,
        hopCount: 1,
        tainted: true,
        updatedAt: 1000,
      },
    ],
    boardLeases: [
      {
        boardId: 'intel-board',
        key: 'raw/1',
        botId: 'intel-analyst',
        runId: 'run-2',
        token: 'tok-1',
        expiresAt: 9999999999999,
        createdAt: 1000,
      },
    ],
    boardRevisions: [
      {
        id: 'rev-1',
        boardId: 'intel-board',
        key: 'raw/1',
        prevVersion: 0,
        newVersion: 1,
        value: { topic: 'AI' },
        authorType: 'bot',
        authorId: 'intel-collector',
        reason: 'initial',
        createdAt: 1000,
      },
    ],
    connectors: [
      {
        id: 'wh-1',
        provider: 'webhook',
        name: 'Inbound Hook',
        enabled: true,
        settings: { routeId: 'inbox' },
        hasSecret: true,
        status: 'ok',
        createdAt: 1000,
        updatedAt: 1000,
      },
    ],
    webhookStatus: {
      listening: true,
      listenAddr: '127.0.0.1:18731',
      port: 18731,
      tunnelBaseUrl: 'https://hooks.example.com',
      routes: [
        {
          connectorId: 'wh-1',
          name: 'Inbound Hook',
          routeId: 'inbox',
          localUrl: 'http://127.0.0.1:18731/hooks/inbox',
          publicUrl: 'https://hooks.example.com/hooks/inbox',
          authMode: 'hmac_sha256',
        },
      ],
    },
    reloadAll: vi.fn(async () => {}),
    loadBotScope: vi.fn(async () => {}),
    loadBoardScope: vi.fn(async () => {}),
    createBot: vi.fn(async (b) => ({ ...b, id: 'bot-new' })),
    updateBot: vi.fn(async (b) => b),
    deleteBot: vi.fn(async () => {}),
    setBotEnabled: vi.fn(async () => {}),
    validateDag: vi.fn(async () => ({ valid: true, issues: [] })),
    generateFromPrompt: vi.fn(async () => null),
    triggerManual: vi.fn(async () => null),
    getRunDetail: vi.fn(async () => ({
      run: {
        id: 'run-12345678',
        botId: 'bot-1',
        status: 'waiting_approval',
        triggerKind: 'email',
        hopCount: 0,
        taintedFromExternal: true,
        usage: { inputTokens: 10, outputTokens: 15, totalTokens: 25, costUsd: 0.001 },
        startedAt: 1000,
      },
      checkpoints: [],
    })),
    cancelRun: vi.fn(async () => {}),
    replayFromStep: vi.fn(async () => null),
    instantiateTemplate: vi.fn(async () => []),
    upsertLedger: vi.fn(async () => {}),
    deleteLedger: vi.fn(async () => {}),
    resolveInbox: vi.fn(async () => {}),
    replayDlq: vi.fn(async () => {}),
    dismissDlq: vi.fn(async () => {}),
    createBoard: vi.fn(async (b) => ({ ...b, id: 'board-new' })),
    updateBoard: vi.fn(async (b) => b),
    deleteBoard: vi.fn(async () => {}),
    putBoardEntry: vi.fn(async () => {}),
    deleteBoardEntry: vi.fn(async () => {}),
    releaseBoardLease: vi.fn(async () => {}),
    createConnector: vi.fn(async () => null),
    updateConnector: vi.fn(async () => null),
    deleteConnector: vi.fn(async () => {}),
    testConnector: vi.fn(async () => ({ ok: true, message: 'connected' })),
    setTunnelBaseUrl: vi.fn(async () => {}),
    rotateWebhookSecret: vi.fn(async () => ({ secret: 'new-sec' })),
  };
}

describe('BotsPage Console & Panels', () => {
  it('switches Hub & Studio views, enforces HITL allowedActions, manages Blackboards & Connectors, and instantiates templates', async () => {
    const ctrl = createMockController();
    render(<BotsPage active controller={ctrl} />);

    expect(screen.getByTestId('bots-page')).toBeTruthy();
    expect(screen.getByTestId('bots-hub')).toBeTruthy();

    // Enter Studio for bot-1
    fireEvent.click(screen.getByTestId('bot-card-studio-bot-1'));

    // Ledger via Bot Details drawer
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    fireEvent.click(screen.getByTestId('bot-detail-open-ledger'));
    expect(screen.getByText('iss-10')).toBeTruthy();

    // DLQ via Bot Details drawer + Replay
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    fireEvent.click(screen.getByTestId('bot-detail-open-dlq'));
    fireEvent.click(screen.getByRole('button', { name: /Replay|重放此任务/ }));
    expect(ctrl.replayDlq).toHaveBeenCalledWith('dlq-1', {});

    // Back to Hub via Bot Details drawer -> Global HITL Inbox -> enforces allowedActions: ['approve', 'abort']
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    fireEvent.click(screen.getByTestId('bot-detail-back-hub'));
    fireEvent.click(screen.getByTestId('bots-hub-tab-inbox'));
    expect(screen.getByText('Approve outbound send')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Edit & Approve|按修改参数批准/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /Reject|带意见打回/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Approve|批准执行/ }));
    expect(ctrl.resolveInbox).toHaveBeenCalledWith('inb-1', { action: 'approve' });

    // Shared Blackboards + Lease release
    fireEvent.click(screen.getByTestId('bots-hub-tab-blackboards'));
    expect(screen.getByText('raw/1')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Release Lease|强制释放租约/ }));
    expect(ctrl.releaseBoardLease).toHaveBeenCalledWith('intel-board', 'raw/1');

    // Connectors + Webhook URL + Set Tunnel URL
    fireEvent.click(screen.getByTestId('bots-hub-tab-connectors'));
    expect(screen.getByText('https://hooks.example.com/hooks/inbox')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Apply Tunnel|应用穿透地址/ }));
    expect(ctrl.setTunnelBaseUrl).toHaveBeenCalled();

    // Template gallery instantiate
    fireEvent.click(screen.getByRole('button', { name: /Templates|蓝图模板库/ }));
    expect(screen.getByText('Multi-Bot Intel Team')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Instantiate|一键实例化/ }));
    await waitFor(() => {
      expect(ctrl.instantiateTemplate).toHaveBeenCalledWith('intel-blackboard-team');
    });
  });

  it('clears X-Ray run detail when switching bots so runs never leak across bots', async () => {
    const ctrl = createMockController();
    const { rerender } = render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'runs', nonce: 1 }}
      />,
    );

    fireEvent.click(screen.getByRole('button', { name: /X-Ray 透视|X-Ray/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Exit X-Ray|退出 X-Ray/ })).toBeTruthy();
    });

    // Switch to bot-2 via routeTarget -> X-Ray overlay must clear
    rerender(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-2', tab: 'dag', nonce: 2 }}
      />,
    );
    expect(screen.queryByRole('button', { name: /Exit X-Ray|退出 X-Ray/ })).toBeNull();
  });

  it('rejects non-object JSON arrays in InboxPanel edit_payload', () => {
    const onResolve = vi.fn();
    render(
      <InboxPanel
        items={[
          {
            id: 'inb-2',
            botId: 'bot-1',
            runId: 'run-2',
            nodeId: 'n_gate',
            title: 'Edit test',
            status: 'pending',
            provenance: { triggerKind: 'manual', summary: 'manual', tainted: false },
            allowedActions: ['edit_payload'],
            createdAt: 1000,
          },
        ]}
        onResolve={onResolve}
      />,
    );

    const ta = screen.getByLabelText(/Impact Diff|拟执行动作差异预览/);
    fireEvent.change(ta, { target: { value: '[1, 2, 3]' } });
    fireEvent.click(screen.getByRole('button', { name: /Edit & Approve|按修改参数批准/ }));
    expect(onResolve).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toBeTruthy();
  });

  it('syncs tunnelUrl on async load and renders custom Email IMAP/SMTP fields inside create modal', () => {
    const { rerender } = render(
      <ConnectorsPanel
        connectors={[]}
        webhookStatus={null}
        onCreate={vi.fn()}
        onDelete={vi.fn()}
        onTest={vi.fn(async () => ({ ok: true, message: 'ok' }))}
        onSetTunnelBaseUrl={vi.fn()}
        onRotateWebhookSecret={vi.fn(async () => null)}
      />,
    );

    rerender(
      <ConnectorsPanel
        connectors={[]}
        webhookStatus={{
          listening: true,
          listenAddr: '127.0.0.1:18731',
          port: 18731,
          tunnelBaseUrl: 'https://sync.example.com',
          routes: [],
        }}
        onCreate={vi.fn()}
        onDelete={vi.fn()}
        onTest={vi.fn(async () => ({ ok: true, message: 'ok' }))}
        onSetTunnelBaseUrl={vi.fn()}
        onRotateWebhookSecret={vi.fn(async () => null)}
      />,
    );

    const tunnelInput = screen.getByPlaceholderText(/Tunnel|穿透/i) as HTMLInputElement;
    expect(tunnelInput.value).toBe('https://sync.example.com');

    fireEvent.click(screen.getByTestId('connectors-add-btn'));
    fireEvent.click(screen.getByRole('combobox', { name: /Provider|连接器协议/ }));
    fireEvent.click(screen.getByRole('option', { name: /Email|邮件/ }));
    fireEvent.click(screen.getByRole('combobox', { name: /Email Preset|邮箱服务商预设/ }));
    fireEvent.click(screen.getByRole('option', { name: /Custom|自定义/ }));
    expect(screen.getByPlaceholderText(/IMAP Host|IMAP 主机/)).toBeTruthy();
    expect(screen.getByPlaceholderText(/SMTP Host|SMTP 主机/)).toBeTruthy();
  });

  it('automatically loads scoped runs, ledger, and blackboard data for initial auto-selected bot and board', async () => {
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.bots.list.mockResolvedValue([
      {
        id: 'bot-auto',
        name: 'Auto Bot',
        enabled: true,
        triggers: [],
        schedulePolicy: { mode: 'serial' },
        playbook: {
          schemaVersion: 1,
          nodes: [{ id: 'tr', type: 'trigger', label: 'T', position: { x: 0, y: 0 } }],
          edges: [],
        },
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxHops: 5 },
      },
      {
        id: 'bot-auto-2',
        name: 'Auto Bot 2',
        enabled: true,
        triggers: [],
        schedulePolicy: { mode: 'serial' },
        playbook: {
          schemaVersion: 1,
          nodes: [{ id: 'tr2', type: 'trigger', label: 'T2', position: { x: 0, y: 0 } }],
          edges: [],
        },
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxHops: 5 },
      },
    ]);
    mockApi.blackboards.list.mockResolvedValue([
      { id: 'board-auto', name: 'Auto Board', scope: 'global', acl: {} },
      { id: 'board-auto-2', name: 'Auto Board 2', scope: 'global', acl: {} },
    ]);

    render(<BotsPage active />);

    await waitFor(() => {
      expect(mockApi.bots.listRuns).toHaveBeenCalledWith({ botId: 'bot-auto', limit: 30 });
      expect(mockApi.bots.listLedger).toHaveBeenCalledWith({ botId: 'bot-auto', limit: 200 });
      expect(mockApi.blackboards.listEntries).toHaveBeenCalledWith({
        boardId: 'board-auto',
        limit: 200,
      });
      expect(mockApi.blackboards.listLeases).toHaveBeenCalledWith({ boardId: 'board-auto' });
      expect(mockApi.blackboards.listRevisions).toHaveBeenCalledWith({
        boardId: 'board-auto',
        limit: 50,
      });
    });

    // Switching bot & board must load new scopes once without re-calling reloadAll (bots.list) or re-subscribing
    const listCallsBefore = mockApi.bots.list.mock.calls.length;
    const onCallsBefore = mockApi.on.mock.calls.length;
    fireEvent.click(screen.getByTestId('bot-card-studio-bot-auto-2'));
    await waitFor(() => {
      expect(mockApi.bots.listRuns).toHaveBeenCalledWith({ botId: 'bot-auto-2', limit: 30 });
    });
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    fireEvent.click(screen.getByTestId('bot-detail-back-hub'));
    fireEvent.click(screen.getByTestId('bots-hub-tab-blackboards'));
    fireEvent.click(screen.getByRole('button', { name: /Auto Board 2/ }));
    await waitFor(() => {
      expect(mockApi.blackboards.listEntries).toHaveBeenCalledWith({
        boardId: 'board-auto-2',
        limit: 200,
      });
    });
    expect(
      mockApi.blackboards.listEntries.mock.calls.filter(
        ([arg]) => (arg as { boardId?: string })?.boardId === 'board-auto-2',
      ),
    ).toHaveLength(1);
    expect(
      mockApi.blackboards.listLeases.mock.calls.filter(
        ([arg]) => (arg as { boardId?: string })?.boardId === 'board-auto-2',
      ),
    ).toHaveLength(1);
    expect(
      mockApi.blackboards.listRevisions.mock.calls.filter(
        ([arg]) => (arg as { boardId?: string })?.boardId === 'board-auto-2',
      ),
    ).toHaveLength(1);
    expect(mockApi.bots.list.mock.calls.length).toBe(listCallsBefore);
    expect(mockApi.on.mock.calls.length).toBe(onCallsBefore);
  });

  it('ignores stale validateDag responses after switching bots and reverts enabled switch on failure', async () => {
    const controller = createMockController();
    controller.bots = [
      {
        id: 'bot-a',
        name: 'Bot A',
        enabled: false,
        triggers: [],
        schedulePolicy: { mode: 'serial' },
        playbook: {
          schemaVersion: 1,
          nodes: [{ id: 'tr', type: 'trigger', label: 'Trigger', position: { x: 0, y: 0 } }],
          edges: [],
        },
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxHops: 5 },
      },
      {
        id: 'bot-b',
        name: 'Bot B',
        enabled: true,
        triggers: [],
        schedulePolicy: { mode: 'serial' },
        playbook: {
          schemaVersion: 1,
          nodes: [{ id: 'tr2', type: 'trigger', label: 'Trigger B', position: { x: 0, y: 0 } }],
          edges: [],
        },
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxHops: 5 },
      },
    ];

    let resolveVal!: (v: {
      valid: boolean;
      issues: Array<{ severity: 'error' | 'warning'; code: string; message: string }>;
    }) => void;
    controller.validateDag = vi.fn(
      () =>
        new Promise((r) => {
          resolveVal = r;
        }),
    ) as BotsDataController['validateDag'];

    let rejectToggle!: (err: Error) => void;
    controller.setBotEnabled = vi.fn(
      () =>
        new Promise<void>((_res, rej) => {
          rejectToggle = rej;
        }),
    );

    const { rerender } = render(
      <BotsPage
        active
        controller={controller}
        routeTarget={{ mode: 'studio', botId: 'bot-a', tab: 'dag', nonce: 1 }}
      />,
    );

    // Trigger debounced validateDag on Bot A by adding a palette node
    fireEvent.click(screen.getByRole('button', { name: /确定性转换|Transform/i }));
    await waitFor(() => {
      expect(controller.validateDag).toHaveBeenCalledTimes(1);
    });

    // Toggle Bot A enabled switch inside Bot Details drawer (async rejection will fire later)
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    const toggleSwitch = screen.getByRole('switch', {
      name: /启用 Bot|Enabled/,
    });
    expect(toggleSwitch.getAttribute('aria-checked')).toBe('false');
    fireEvent.click(toggleSwitch);
    expect(toggleSwitch.getAttribute('aria-checked')).toBe('true');

    // Switch to Bot B while validateDag + setBotEnabled from Bot A are still in flight
    rerender(
      <BotsPage
        active
        controller={controller}
        routeTarget={{ mode: 'studio', botId: 'bot-b', tab: 'dag', nonce: 2 }}
      />,
    );

    // Resolve stale Bot A validateDag with an error issue: must NOT appear on Bot B
    resolveVal({
      valid: false,
      issues: [{ severity: 'error', code: 'stale_err', message: 'Stale error from Bot A' }],
    });
    rejectToggle(new Error('enable failed'));

    await waitFor(() => {
      expect(screen.getByText('enable failed')).toBeTruthy();
    });
    expect(screen.queryByText('Stale error from Bot A')).toBeNull();

    // Switching back to Bot A must reflect reverted enabled=false
    rerender(
      <BotsPage
        active
        controller={controller}
        routeTarget={{ mode: 'studio', botId: 'bot-a', tab: 'dag', nonce: 3 }}
      />,
    );
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    const switchBack = screen.getByRole('switch', {
      name: /启用 Bot|Enabled/,
    });
    expect(switchBack.getAttribute('aria-checked')).toBe('false');
  });

  it('shows Rotate Secret for GitHub webhook mode and hides it for poll mode', async () => {
    const onRotate = vi.fn(async () => ({ secret: 'new-sec' }));
    render(
      <ConnectorsPanel
        connectors={[
          {
            id: 'gh-wh',
            provider: 'github',
            name: 'GitHub Hook',
            enabled: true,
            settings: { repo: 'acme/repo', mode: 'webhook', routeId: 'gh-1' },
            hasSecret: true,
          },
          {
            id: 'gh-poll',
            provider: 'github',
            name: 'GitHub Poll',
            enabled: true,
            settings: { repo: 'acme/repo', mode: 'poll' },
            hasSecret: true,
          },
        ]}
        webhookStatus={null}
        onCreate={vi.fn(async () => null)}
        onUpdate={vi.fn(async () => null)}
        onDelete={vi.fn(async () => {})}
        onRotateWebhookSecret={onRotate}
        onSetTunnelBaseUrl={vi.fn(async () => {})}
        onTest={vi.fn(async () => ({ ok: true, message: 'ok' }))}
      />,
    );
    const rotateBtns = screen.getAllByRole('button', { name: /轮换密钥|Rotate Secret/ });
    expect(rotateBtns).toHaveLength(1);
    fireEvent.click(rotateBtns[0]!);
    await waitFor(() => {
      expect(onRotate).toHaveBeenCalledWith('gh-wh');
    });
  });

  it('opens freeform BotCreateView, picks cartoon avatar, fills role & creates starter Bot into chat', async () => {
    const ctrl = createMockController();
    ctrl.createBot = vi.fn(async (b) => {
      const created = { ...b, id: 'bot-starter' };
      ctrl.bots = [...ctrl.bots, created];
      return created;
    });
    render(<BotsPage active controller={ctrl} />);

    fireEvent.click(screen.getByTestId('bots-hub-create'));
    expect(screen.getByTestId('bot-create-view')).toBeTruthy();

    const submitBtn = screen.getByTestId('bot-create-submit') as HTMLButtonElement;
    expect(submitBtn.disabled).toBe(true);

    // Pick a cartoon avatar
    fireEvent.click(screen.getByTestId('bot-avatar-picker-trigger'));
    expect(screen.getByTestId('bot-avatar-picker-popover')).toBeTruthy();
    fireEvent.click(screen.getByTestId('avatar-preset-cartoon:owl'));

    // Fill name & role freely
    fireEvent.change(screen.getByTestId('bot-create-name'), {
      target: { value: 'Daily Research Owl' },
    });
    fireEvent.change(screen.getByTestId('bot-create-role'), {
      target: { value: 'Summarize daily updates.\nKeep output concise.' },
    });

    expect(submitBtn.disabled).toBe(false);
    fireEvent.click(submitBtn);

    await waitFor(() => {
      expect(ctrl.createBot).toHaveBeenCalledTimes(1);
    });
    const createdArg = (ctrl.createBot as ReturnType<typeof vi.fn>).mock.calls[0][0];
    expect(createdArg.name).toBe('Daily Research Owl');
    expect(createdArg.icon).toBe('cartoon:owl');
    expect(createdArg.description).toBe('Summarize daily updates.');
    expect(createdArg.playbook.nodes.map((n: { type: string }) => n.type)).toEqual([
      'trigger',
      'llm',
    ]);
    expect(createdArg.playbook.nodes[1].config.system).toBe(
      'Summarize daily updates.\nKeep output concise.',
    );
    expect(createdArg.playbook.edges).toHaveLength(1);

    await waitFor(() => {
      expect(screen.getByTestId('bot-chat-panel')).toBeTruthy();
    });
  });

  it('supports switching runtime base (Built-in vs CLI Agent) in BotCreateView', async () => {
    const ctrl = createMockController();
    ctrl.createBot = vi.fn(async (b) => ({ ...b, id: 'bot-cli' }));
    render(<BotsPage active controller={ctrl} />);

    fireEvent.click(screen.getByTestId('bots-hub-create'));
    fireEvent.click(screen.getByTestId('bot-runtime-picker-trigger'));
    expect(screen.getByTestId('bot-runtime-picker-popover')).toBeTruthy();
    expect(screen.getByTestId('runtime-kind-nomi')).toBeTruthy();
    expect(screen.getByTestId('runtime-kind-cli')).toBeTruthy();

    fireEvent.click(screen.getByTestId('runtime-kind-cli'));
    expect(screen.getByTestId('runtime-cli-open-picker')).toBeTruthy();

    fireEvent.change(screen.getByTestId('bot-create-name'), {
      target: { value: 'CLI Repo Bot' },
    });
    fireEvent.change(screen.getByTestId('bot-create-role'), {
      target: { value: 'Review PR diffs carefully.' },
    });
    fireEvent.click(screen.getByTestId('bot-create-submit'));

    await waitFor(() => {
      expect(ctrl.createBot).toHaveBeenCalledTimes(1);
    });
    const createdArg = (ctrl.createBot as ReturnType<typeof vi.fn>).mock.calls[0][0];
    expect(createdArg.playbook.nodes[1].type).toBe('agent');
    expect(createdArg.playbook.nodes[1].config.agentId).toBe('claude');
    expect(createdArg.capabilities.allowedCustomAgents).toEqual(['claude']);
  });

  it('supports uploading custom image file in BotAvatarPicker', async () => {
    const onChange = vi.fn();
    render(<BotAvatarPicker seed="bot-custom" value="nomi:0" onChange={onChange} />);

    fireEvent.click(screen.getByTestId('bot-avatar-picker-trigger'));
    const fileInput = screen.getByTestId('bot-avatar-file-input') as HTMLInputElement;
    const pngBytes = new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]);
    const file = new File([pngBytes], 'avatar.png', { type: 'image/png' });
    fireEvent.change(fileInput, { target: { files: [file] } });

    await waitFor(() => {
      expect(onChange).toHaveBeenCalledWith(expect.stringMatching(/^data:image\//));
    });
  });

  it('sends messages directly in BotChatPanel and displays run reply', async () => {
    const onSend = vi.fn(async () => ({
      id: 'run-chat-1',
      botId: 'bot-1',
      status: 'completed',
      triggerKind: 'manual',
      triggerPayload: { message: 'Hello Bot' },
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 5, outputTokens: 10, totalTokens: 15, costUsd: 0 },
      startedAt: 1000,
    }));
    const onGetDetail = vi.fn(async () => ({
      run: {
        id: 'run-chat-1',
        botId: 'bot-1',
        status: 'completed',
        triggerKind: 'manual',
        triggerPayload: { message: 'Hello Bot' },
        hopCount: 0,
        taintedFromExternal: false,
        usage: { inputTokens: 5, outputTokens: 10, totalTokens: 15, costUsd: 0 },
        startedAt: 1000,
      },
      checkpoints: [
        {
          runId: 'run-chat-1',
          nodeId: 'n_reply',
          attempt: 1,
          status: 'completed',
          output: 'Hi there! Ready to help.',
          startedAt: 1000,
          durationMs: 42,
          tokensUsed: 15,
        },
      ],
    }));

    const { rerender } = render(
      <BotChatPanel
        bot={{
          id: 'bot-1',
          name: 'Starter Bot',
          enabled: true,
          triggers: [],
          schedulePolicy: { mode: 'serial' },
          playbook: { schemaVersion: 1, nodes: [], edges: [] },
          capabilities: {},
          budget: {},
        }}
        runs={[]}
        inbox={[]}
        busy={false}
        onSendMessage={onSend}
        onGetRunDetail={onGetDetail}
        onCancelRun={vi.fn(async () => {})}
        onResolveInbox={vi.fn(async () => {})}
        onInspectXRay={vi.fn()}
        onSwitchToDag={vi.fn()}
      />,
    );

    const input = screen.getByTestId('bot-chat-input');
    fireEvent.change(input, { target: { value: 'Hello Bot' } });
    fireEvent.click(screen.getByTestId('bot-chat-send'));

    await waitFor(() => {
      expect(onSend).toHaveBeenCalledWith('Hello Bot');
    });

    rerender(
      <BotChatPanel
        bot={{
          id: 'bot-1',
          name: 'Starter Bot',
          enabled: true,
          triggers: [],
          schedulePolicy: { mode: 'serial' },
          playbook: { schemaVersion: 1, nodes: [], edges: [] },
          capabilities: {},
          budget: {},
        }}
        runs={[
          {
            id: 'run-chat-1',
            botId: 'bot-1',
            status: 'completed',
            triggerKind: 'manual',
            triggerPayload: { message: 'Hello Bot' },
            hopCount: 0,
            taintedFromExternal: false,
            usage: { inputTokens: 5, outputTokens: 10, totalTokens: 15, costUsd: 0 },
            startedAt: 1000,
          },
        ]}
        inbox={[]}
        busy={false}
        onSendMessage={onSend}
        onGetRunDetail={onGetDetail}
        onCancelRun={vi.fn(async () => {})}
        onResolveInbox={vi.fn(async () => {})}
        onInspectXRay={vi.fn()}
        onSwitchToDag={vi.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText('Hi there! Ready to help.')).toBeTruthy();
    });
  });

  it('renders enabled Bots and opens the inline creation form', async () => {
    const onOpenBotChat = vi.fn();
    const onCreateBot = vi.fn(async (_name: string, _role: string) => {});
    render(
      <Sidebar
        collapsed={false}
        onToggle={vi.fn()}
        onNewChat={vi.fn()}
        quickNav={{
          openPage: 'bots',
          tasksNeedsYou: 0,
          tasksRunning: 0,
          agentsNeedsYou: 0,
          agentsRunning: 0,
          botsInboxCount: 1,
          activeBotId: 'bot-1',
          botsList: [
            {
              id: 'bot-1',
              name: 'Nomi 品牌官',
              enabled: true,
              preview: 'Hi Matthew,',
              pendingCount: 1,
            },
            {
              id: 'bot-2',
              name: '常规测试',
              enabled: true,
              preview: 'Sent 1 spreadsheet',
              pendingCount: 0,
            },
            {
              id: 'bot-disabled',
              name: '已停用 Bot',
              enabled: false,
              pendingCount: 0,
            },
          ],
          onOpenTasks: vi.fn(),
          onOpenFleet: vi.fn(),
          onOpenBots: vi.fn(),
          onOpenBotChat,
          onCreateBot,
        }}
      />,
    );

    expect(screen.queryByTestId('sidebar-quick-workbench')).toBeNull();
    expect(screen.queryByTestId('sidebar-quick-tasks')).toBeNull();
    expect(screen.getByTestId('sidebar-bots-list')).toBeTruthy();
    expect(screen.getByText('Nomi 品牌官')).toBeTruthy();
    expect(screen.getByText('常规测试')).toBeTruthy();
    // Disabled bot must not appear in sidebar list
    expect(screen.queryByTestId('sidebar-bot-item-bot-disabled')).toBeNull();
    expect(screen.queryByText('已停用 Bot')).toBeNull();
    // Single-line compact row: preview text is omitted
    expect(screen.queryByText('Sent 1 spreadsheet')).toBeNull();

    fireEvent.click(screen.getByTestId('sidebar-bot-item-bot-2'));
    expect(onOpenBotChat).toHaveBeenCalledWith('bot-2');

    fireEvent.click(screen.getByTestId('sidebar-quick-bots-new'));
    const form = screen.getByTestId('sidebar-bot-form');
    const [name, role] = within(form).getAllByRole('textbox');
    fireEvent.change(name!, { target: { value: 'PRD review' } });
    fireEvent.change(role!, { target: { value: 'Check acceptance criteria' } });
    onCreateBot.mockRejectedValueOnce(new Error('offline'));
    fireEvent.submit(form);
    expect(await within(form).findByRole('alert')).toBeTruthy();
    expect((name as HTMLInputElement).value).toBe('PRD review');
    expect((role as HTMLTextAreaElement).value).toBe('Check acceptance criteria');
    fireEvent.submit(form);
    await waitFor(() => expect(screen.queryByTestId('sidebar-bot-form')).toBeNull());
    expect(onCreateBot).toHaveBeenLastCalledWith('PRD review', 'Check acceptance criteria');
  });

  it('blocks enabling unbound external trigger with inline guidance and saves+enables once connector is bound', async () => {
    const ctrl = createMockController();
    ctrl.bots = [
      {
        id: 'bot-gh',
        name: 'GitHub Collab Bot',
        enabled: false,
        triggers: [{ id: 'tr_gh', kind: 'github', enabled: true, config: { watch: 'issues' } }],
        schedulePolicy: { mode: 'concurrent', maxConcurrency: 2 },
        playbook: {
          schemaVersion: 1,
          nodes: [{ id: 'n_trigger', type: 'trigger', label: 'Trigger', position: { x: 0, y: 0 } }],
          edges: [],
        },
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxHops: 5 },
      },
    ];
    ctrl.connectors = [
      {
        id: 'gh-conn-1',
        provider: 'github',
        name: 'Main GitHub',
        enabled: true,
        settings: { repo: 'acme/app', mode: 'webhook' },
        hasSecret: true,
      },
    ];

    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-gh', tab: 'chat', nonce: 1 }}
      />,
    );

    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    const enableSwitch = screen.getByRole('switch', { name: /启用 Bot|Enabled/ });

    // First attempt without connectorId must block locally and display warning notice
    fireEvent.click(enableSwitch);
    expect(ctrl.setBotEnabled).not.toHaveBeenCalled();
    expect(screen.getByTestId('bot-details-enable-error')).toBeTruthy();

    // Bind matching GitHub connector in the drawer
    fireEvent.click(screen.getByRole('combobox', { name: /绑定连接器|Bind connector/ }));
    fireEvent.click(screen.getByRole('option', { name: 'Main GitHub' }));

    // Re-click enable switch -> saves draft with enabled: true and clears error
    fireEvent.click(enableSwitch);
    await waitFor(() => {
      expect(ctrl.updateBot).toHaveBeenCalledWith(
        expect.objectContaining({
          id: 'bot-gh',
          enabled: true,
          triggers: [
            expect.objectContaining({
              id: 'tr_gh',
              config: expect.objectContaining({ connectorId: 'gh-conn-1' }),
            }),
          ],
          capabilities: expect.objectContaining({
            connections: [expect.objectContaining({ connectionId: 'gh-conn-1' })],
          }),
        }),
      );
    });
    expect(screen.queryByTestId('bot-details-enable-error')).toBeNull();
  });

  it('ignores raw trigger JSON outputs in extractRunPreviewText and readBotPreview', () => {
    const preview = extractRunPreviewText(
      {
        id: 'run-json',
        botId: 'bot-4',
        status: 'completed',
        triggerKind: 'manual',
        triggerPayload: { kind: 'manual', payload: {} },
        hopCount: 0,
        taintedFromExternal: false,
        usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
        startedAt: 1000,
      },
      {
        run: {
          id: 'run-json',
          botId: 'bot-4',
          status: 'completed',
          triggerKind: 'manual',
          triggerPayload: { kind: 'manual', payload: {} },
          hopCount: 0,
          taintedFromExternal: false,
          usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
          startedAt: 1000,
        },
        checkpoints: [
          {
            runId: 'run-json',
            nodeId: 'n_trigger',
            attempt: 1,
            status: 'completed',
            output: { kind: 'manual', payload: {} },
            startedAt: 1000,
            durationMs: 2,
            tokensUsed: 0,
          },
        ],
      },
    );
    expect(preview).toBe('');

    localStorage.setItem(
      'nomi.bots.preview.v1',
      JSON.stringify({ 'bot-4': '{ "kind": "manual", "payload": {} }' }),
    );
    expect(readBotPreview('bot-4')).toBe('');
  });

  it('keeps chat header minimal and updates bot details from the Bot Details drawer', async () => {
    const ctrl = createMockController();
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );

    // Minimal chat header: no tablist, no inline combobox switcher, no inline name textbox
    expect(screen.queryByRole('tablist')).toBeNull();
    expect(screen.queryByRole('combobox')).toBeNull();
    expect(screen.queryByTestId('studio-back-hub')).toBeNull();
    expect(screen.getByTestId('bot-details-toggle')).toBeTruthy();
    expect(screen.getByTestId('bot-chat-panel')).toBeTruthy();

    // Open Bot Details drawer, edit name, and save
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    expect(screen.getByTestId('bot-details-drawer')).toBeTruthy();

    fireEvent.change(screen.getByTestId('bot-details-name-input'), {
      target: { value: 'Triage Bot Updated' },
    });
    fireEvent.click(screen.getByTestId('bot-details-save'));

    await waitFor(() => {
      expect(ctrl.updateBot).toHaveBeenCalledWith(
        expect.objectContaining({ id: 'bot-1', name: 'Triage Bot Updated' }),
      );
    });
  });
});
