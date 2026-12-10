// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';

import { BotsPage } from '../src/components/Bots/BotsPage';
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
    deleteBoard: vi.fn(async () => {}),
    putBoardEntry: vi.fn(async () => {}),
    releaseBoardLease: vi.fn(async () => {}),
    createConnector: vi.fn(async () => null),
    deleteConnector: vi.fn(async () => {}),
    testConnector: vi.fn(async () => ({ ok: true, message: 'connected' })),
    setTunnelBaseUrl: vi.fn(async () => {}),
    rotateWebhookSecret: vi.fn(async () => ({ secret: 'new-sec' })),
  };
}

describe('BotsPage Console & Panels', () => {
  it('switches tabs, resolves HITL Inbox, manages Blackboards & Connectors, replays DLQ, and instantiates templates', () => {
    const ctrl = createMockController();
    render(<BotsPage active controller={ctrl} />);

    expect(screen.getByTestId('bots-page')).toBeTruthy();

    // Ledger tab
    fireEvent.click(screen.getByRole('button', { name: /^Bot 实体账本|^Entity Ledger/ }));
    expect(screen.getByText('iss-10')).toBeTruthy();

    // DLQ tab + Replay
    fireEvent.click(screen.getByRole('button', { name: /DLQ|死信/ }));
    fireEvent.click(screen.getByRole('button', { name: /Replay|重放此任务/ }));
    expect(ctrl.replayDlq).toHaveBeenCalledWith('dlq-1', {});

    // Global HITL Inbox + Approve
    fireEvent.click(screen.getByRole('button', { name: /HITL/ }));
    expect(screen.getByText('Approve outbound send')).toBeTruthy();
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
    expect(ctrl.instantiateTemplate).toHaveBeenCalledWith('intel-blackboard-team');
  });
});
