// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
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

import { BotsPage } from '../src/components/Bots/BotsPage';
import { ConnectorsPanel } from '../src/components/Bots/ConnectorsPanel';
import { InboxPanel } from '../src/components/Bots/InboxPanel';
import type { BotsDataController } from '../src/components/Bots/useBotsData';

afterEach(() => {
  cleanup();
});

beforeAll(() => {
  if (typeof globalThis.ResizeObserver === 'undefined') {
    globalThis.ResizeObserver = class {
      observe() {}
      unobserve() {}
      disconnect() {}
    };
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
  it('switches tabs, enforces HITL allowedActions, manages Blackboards & Connectors, and instantiates templates', async () => {
    const ctrl = createMockController();
    render(<BotsPage active controller={ctrl} />);

    expect(screen.getByTestId('bots-page')).toBeTruthy();

    // Ledger tab
    fireEvent.click(screen.getByRole('tab', { name: /^Bot 实体账本|^Entity Ledger/ }));
    expect(screen.getByText('iss-10')).toBeTruthy();

    // DLQ tab + Replay
    fireEvent.click(screen.getByRole('tab', { name: /DLQ|死信/ }));
    fireEvent.click(screen.getByRole('button', { name: /Replay|重放此任务/ }));
    expect(ctrl.replayDlq).toHaveBeenCalledWith('dlq-1', {});

    // Global HITL Inbox -> enforces allowedActions: ['approve', 'abort']
    fireEvent.click(screen.getByRole('button', { name: /HITL/ }));
    expect(screen.getByText('Approve outbound send')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /Edit & Approve|按修改参数批准/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /Reject|带意见打回/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Approve|批准执行/ }));
    expect(ctrl.resolveInbox).toHaveBeenCalledWith('inb-1', { action: 'approve' });

    // Shared Blackboards + Lease release
    fireEvent.click(screen.getByRole('button', { name: /Blackboards|黑板空间/ }));
    expect(screen.getAllByText('raw/1').length).toBeGreaterThanOrEqual(2);
    fireEvent.click(screen.getByRole('button', { name: /Release Lease|强制释放租约/ }));
    expect(ctrl.releaseBoardLease).toHaveBeenCalledWith('intel-board', 'raw/1');

    // Connectors + Webhook URL + Set Tunnel URL
    fireEvent.click(screen.getByRole('button', { name: /Connectors|协议连接器/ }));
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
    render(<BotsPage active controller={ctrl} />);

    fireEvent.click(screen.getByRole('tab', { name: /Runs & X-Ray|运行与 X-Ray/ }));
    fireEvent.click(screen.getByRole('button', { name: /^X-Ray 透视$|^X-Ray$/i }));
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Exit X-Ray|退出 X-Ray/ })).toBeTruthy();
    });

    // Switch to bot-2 -> X-Ray overlay must clear
    fireEvent.click(screen.getByRole('button', { name: /Release Bot/ }));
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

  it('syncs tunnelUrl on async load and renders custom Email IMAP/SMTP fields', () => {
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
    fireEvent.click(screen.getByRole('button', { name: /Auto Bot 2/ }));
    await waitFor(() => {
      expect(mockApi.bots.listRuns).toHaveBeenCalledWith({ botId: 'bot-auto-2', limit: 30 });
    });
    fireEvent.click(screen.getByRole('button', { name: /Blackboards|黑板空间/ }));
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

  it('ignores stale validateDag responses after switching bots and reverts enabled toggle on failure', async () => {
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

    render(<BotsPage active controller={controller} />);

    // Trigger debounced validateDag on Bot A by adding a palette node in DagEditor
    fireEvent.click(screen.getByRole('button', { name: /确定性转换|transform/i }));
    await waitFor(() => {
      expect(controller.validateDag).toHaveBeenCalledTimes(1);
    });

    // Toggle Bot A enabled checkbox (async rejection will fire later)
    const toggleBox = screen.getByRole('checkbox', {
      name: /启用 Bot|Enable Bot/,
    }) as HTMLInputElement;
    expect(toggleBox.checked).toBe(false);
    fireEvent.click(toggleBox);
    expect(toggleBox.checked).toBe(true);

    // Switch to Bot B while validateDag + setBotEnabled from Bot A are still in flight
    fireEvent.click(screen.getByRole('button', { name: /Bot B/ }));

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
    fireEvent.click(screen.getByRole('button', { name: /Bot A/ }));
    const toggleBack = screen.getByRole('checkbox', {
      name: /启用 Bot|Enable Bot/,
    }) as HTMLInputElement;
    expect(toggleBack.checked).toBe(false);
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
});
