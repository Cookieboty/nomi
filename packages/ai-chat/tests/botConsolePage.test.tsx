// @vitest-environment happy-dom
import { BUILTIN_CLI_IDS } from '@nomi-ai/cli-catalog';
import { act, cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

const mockApi = vi.hoisted(() => ({
  hasTransport: vi.fn(() => false),
  on: vi.fn(() => () => {}),
  hostOnlyListeners: new Set<
    (files: Array<{ path: string; name: string; url?: string; size?: number }>) => void
  >(),
  conversations: {
    attachmentImport: vi.fn(async () => ({ id: 'att-report', name: 'report.xlsx' })),
    attachmentRead: vi.fn(async () => ({
      attachment: { id: 'att-docx', name: 'report.docx' },
      data: btoa('docx-preview'),
    })),
    attachmentSaveAs: vi.fn(async () => ({ saved: true })),
  },
  bots: {
    list: vi.fn(async () => []),
    dialogue: vi.fn(async () => []),
    example: vi.fn(async () => ({
      input: '产品例会：小林周三提交报告。',
      result: '小林 · 周三提交报告',
    })),
    chat: vi.fn(async () => ({
      id: 'turn1',
      message: '整理周报：本周修了两个问题',
      reply: '可以整理为本周报告。',
      createdAt: 1001,
      workflowId: 'reports',
    })),
    listTemplates: vi.fn(async () => []),
    listInbox: vi.fn(async () => []),
    listDlq: vi.fn(async () => []),
    listRuns: vi.fn(async () => []),
    listActiveRuns: vi.fn(async () => []),
    cancelRun: vi.fn(async () => ({})),
    listManualScopes: vi.fn(async () => []),
    revokeManualScope: vi.fn(async () => true),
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
  connections: { list: vi.fn(), detect: vi.fn(), addGithub: vi.fn(), githubRepos: vi.fn() },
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
  currentHostDropTargetId: vi.fn(() => ''),
  hostDropTargetId: vi.fn(() => ''),
  hostPathForFile: vi.fn(async () => ''),
  isGoHost: vi.fn(() => false),
  onHostOnlyFiles: vi.fn(
    (fn: (files: Array<{ path: string; name: string; url?: string; size?: number }>) => void) => {
      mockApi.hostOnlyListeners.add(fn);
      return () => {
        mockApi.hostOnlyListeners.delete(fn);
      };
    },
  ),
  setCurrentHostDropTarget: vi.fn(),
  hasTransport: mockApi.hasTransport,
  api: {
    on: mockApi.on,
    desktop: { state: async () => ({ pending: [] }) },
    bots: mockApi.bots,
    conversations: mockApi.conversations,
    blackboards: mockApi.blackboards,
    connectors: mockApi.connectors,
    connections: mockApi.connections,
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

import { useBotsHost } from '../src/components/Bots';
import { BotAvatar } from '../src/components/Bots/BotAvatar';
import { BotAvatarPicker } from '../src/components/Bots/BotAvatarPicker';
import {
  BOOPFACE_AVATAR_PRESETS,
  defaultBoopAvatarForSeed,
  encodeBoopAvatar,
  parseBoopAvatar,
} from '../src/components/Bots/botAvatarPresets';
import { BotChatPanel } from '../src/components/Bots/BotChatPanel';
import {
  applyBotRuntime,
  extractRunPreviewText,
  hasExecutableSteps,
  readBotPreview,
  readBotRuntime,
} from '../src/components/Bots/botDefaults';
import { recoveryFor } from '../src/components/Bots/BotRecovery';
import { BotRunsPanel } from '../src/components/Bots/BotRunsPanel';
import { BotsPage } from '../src/components/Bots/BotsPage';
import { ConnectorsPanel } from '../src/components/Bots/ConnectorsPanel';
import { computeRunDurationMs } from '../src/components/Bots/DagEditor/xrayFormat';
import { InboxPanel } from '../src/components/Bots/InboxPanel';
import type { BotsDataController } from '../src/components/Bots/useBotsData';
import { Sidebar } from '../src/components/Sidebar';
import { SidebarBots } from '../src/components/Sidebar/SidebarBots';
import * as nomiModel from '../src/services/nomiModel';
import { __setProjectsForTest } from '../src/services/projects';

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
  it('persists Bot files before sending and uses an attachment reference', async () => {
    const ctrl = createMockController();
    ctrl.runs = [];
    mockApi.hasTransport.mockReturnValue(true);
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );

    const input = screen.getByTestId('bot-chat-input');
    // Binary ZIP header, no OS path: the composer must upload the original bytes.
    const file = new File([new Uint8Array([0x50, 0x4b, 3, 4, 0, 0])], 'report.xlsx', {
      type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
    });
    fireEvent.paste(input, { clipboardData: { files: [file] } });
    expect(await screen.findByText('report.xlsx')).toBeTruthy();
    fireEvent.change(input, { target: { value: '读取这个文件' } });
    fireEvent.keyDown(input, { key: 'Enter' });

    await waitFor(() => expect(ctrl.triggerManual).toHaveBeenCalled());
    expect(mockApi.conversations.attachmentImport).toHaveBeenCalledWith(
      expect.objectContaining({ id: 'bot_manual_bot-1', name: 'report.xlsx', data: 'UEsDBAAA' }),
    );
    expect(ctrl.triggerManual).toHaveBeenCalledWith(
      'bot-1',
      expect.objectContaining({
        message: expect.stringContaining('path="attachment:att-report"'),
        text: expect.stringContaining('path="attachment:att-report"'),
      }),
    );
  });

  function workflowController() {
    const ctrl = createMockController();
    ctrl.runs = [];
    const bot = ctrl.bots[0]!;
    bot.name = '会议纪要';
    bot.playbook.nodes.push({
      id: 'gate',
      type: 'hitl_gate',
      label: '确认',
      position: { x: 1, y: 0 },
    });
    bot.workflows = [
      {
        id: 'reports',
        name: '周报',
        description: '汇总本周进展',
        triggers: [],
        playbook: ctrl.bots[1]!.playbook,
        capabilities: {},
      },
    ];
    return ctrl;
  }

  it('selects a workflow without sending or losing the draft, then runs on a separate Enter', async () => {
    const ctrl = workflowController();
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    const input = screen.getByTestId('bot-chat-input');
    fireEvent.change(input, { target: { value: 'draft' } });
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true, isComposing: true });
    expect(screen.queryByTestId('quick-workflows-search')).toBeNull();
    fireEvent.keyDown(input, { key: 'Enter', ctrlKey: true });
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
    const search = screen.getByTestId('quick-workflows-search');
    fireEvent.change(search, { target: { value: '周报' } });
    fireEvent.keyDown(search, { key: 'Enter' });
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
    expect(screen.queryByTestId('quick-workflows-search')).toBeNull();
    expect(document.activeElement).toBe(input);
    expect((input as HTMLTextAreaElement).value).toBe('draft');
    expect(
      screen.getByRole('combobox', { name: /对话模式或任务流|Chat mode/ }).textContent,
    ).toContain('周报');
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() =>
      expect(ctrl.triggerManual).toHaveBeenCalledWith(
        'bot-1',
        { message: 'draft', text: 'draft' },
        'reports',
      ),
    );
    expect(mockApi.bots.chat).not.toHaveBeenCalled();
  });
  it('reopens the picker on Cmd+Enter and only runs on Cmd+Shift+Enter', async () => {
    const ctrl = workflowController();
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    fireEvent.click(screen.getByRole('combobox', { name: /对话模式或任务流|Chat mode/ }));
    fireEvent.click(screen.getByRole('option', { name: '周报' }));
    const input = screen.getByTestId('bot-chat-input');
    fireEvent.keyDown(input, { key: 'Enter', metaKey: true });
    const search = screen.getByTestId('quick-workflows-search');
    fireEvent.keyDown(search, { key: 'Escape' });
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
    expect(screen.queryByTestId('quick-workflows-search')).toBeNull();
    expect(document.activeElement).toBe(input);
    fireEvent.keyDown(input, { key: 'Enter', metaKey: true, shiftKey: true });
    await waitFor(() =>
      expect(ctrl.triggerManual).toHaveBeenCalledWith(
        'bot-1',
        { message: '', text: '' },
        'reports',
      ),
    );
  });

  it('suggests the matching task without running it, then sends the original message to that task', async () => {
    const ctrl = workflowController();
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    mockApi.hasTransport.mockReturnValue(true);
    const input = screen.getByTestId('bot-chat-input');
    const text = '整理周报：本周修了两个问题';
    fireEvent.change(input, { target: { value: text } });
    fireEvent.keyDown(input, { key: 'Enter' });
    const run = await screen.findByRole('button', { name: /运行「周报」|Run “周报”/ });
    expect(mockApi.bots.chat).toHaveBeenCalledWith({
      botId: 'bot-1',
      message: text,
      chatOnly: false,
    });
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
    fireEvent.click(run);
    await waitFor(() =>
      expect(ctrl.triggerManual).toHaveBeenCalledWith('bot-1', { message: text, text }, 'reports'),
    );
  });

  it('keeps pasted files in chat-only mode without starting a workflow', async () => {
    const ctrl = workflowController();
    mockApi.hasTransport.mockReturnValue(true);
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    fireEvent.click(screen.getByRole('combobox', { name: /对话模式或任务流|Chat mode/ }));
    fireEvent.click(screen.getByRole('option', { name: /仅聊天|Chat only/ }));
    const input = screen.getByTestId('bot-chat-input');
    fireEvent.paste(input, { clipboardData: { files: [new File(['example'], 'notes.txt')] } });
    expect(await screen.findByText('notes.txt')).toBeTruthy();
    fireEvent.keyDown(input, { key: 'Enter' });
    await waitFor(() =>
      expect(mockApi.bots.chat).toHaveBeenCalledWith({
        botId: 'bot-1',
        message: expect.stringContaining('path="attachment:att-report"'),
        chatOnly: true,
      }),
    );
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
  });

  it('shows example input and result, supports chat only, and never runs if intent recognition fails', async () => {
    const ctrl = workflowController();
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    mockApi.hasTransport.mockReturnValue(true);
    const input = screen.getByTestId('bot-chat-input') as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: '举个例子' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(await screen.findByText('小林 · 周三提交报告')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /填入输入框|Use this input/ }));
    expect(input.value).toBe('产品例会：小林周三提交报告。');
    fireEvent.click(screen.getByRole('combobox', { name: /对话模式或任务流|Chat mode/ }));
    fireEvent.click(screen.getByRole('option', { name: /仅聊天|Chat only/ }));
    mockApi.bots.chat.mockRejectedValueOnce(new Error('offline'));
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(mockApi.bots.chat).toHaveBeenCalledWith({
      botId: 'bot-1',
      message: input.value,
      chatOnly: true,
    });
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
  });

  it('adds a generated workflow to the existing Bot without replacing the first DAG', async () => {
    const ctrl = workflowController();
    ctrl.generateFromPrompt = vi.fn(async () => ({
      bot: { ...ctrl.bots[1]!, name: '日报', description: '每天汇总进展' },
      validation: { valid: true, issues: [] },
    }));
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: /添加任务流|Add workflow/ }));
    fireEvent.change(within(screen.getByRole('dialog')).getByRole('textbox'), {
      target: { value: '每天总结工作' },
    });
    fireEvent.click(screen.getByTestId('workflow-generate'));
    const confirm = await screen.findByTestId('workflow-confirm');
    expect(confirm.textContent).toContain('会议纪要');
    fireEvent.click(confirm);
    await waitFor(() => expect(ctrl.updateBot).toHaveBeenCalledTimes(1));
    const spec = vi.mocked(ctrl.updateBot).mock.calls[0]![0];
    expect(spec.id).toBe('bot-1');
    expect(spec.playbook).toEqual(ctrl.bots[0]!.playbook);
    expect(spec.workflows?.map((w) => w.name)).toEqual(['周报', '日报']);
    expect(ctrl.createBot).not.toHaveBeenCalled();
  });

  it('shows the draft before approval and keeps the answer instead of the approval receipt', async () => {
    const ctrl = workflowController();
    const run = {
      ...createMockController().runs[0]!,
      triggerKind: 'manual',
      triggerPayload: { message: '整理记录' },
      status: 'waiting_approval',
    };
    ctrl.runs = [run];
    ctrl.inbox = [
      {
        ...ctrl.inbox[0]!,
        runId: run.id,
        targetAction: 'hitl_gate',
        impactDiff: {},
        allowedActions: ['approve', 'edit_payload'],
        provenance: { triggerKind: 'manual', tainted: false },
      },
    ];
    const step = {
      runId: run.id,
      nodeId: 'notes',
      attempt: 1,
      status: 'completed',
      output: '待办：周三提交报告',
      startedAt: 1,
      durationMs: 1,
      tokensUsed: 1,
    };
    ctrl.getRunDetail = vi.fn(async () => ({ run, checkpoints: [step] }));
    const props = {
      active: true,
      controller: ctrl,
      routeTarget: { mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 } as const,
    };
    const page = render(<BotsPage {...props} />);
    expect(await screen.findByText(step.output)).toBeTruthy();
    expect(screen.queryByDisplayValue('{}')).toBeNull();
    const done = { ...run, status: 'completed' };
    ctrl.runs = [done];
    ctrl.getRunDetail = vi.fn(async () => ({
      run: done,
      checkpoints: [step, { ...step, nodeId: 'gate', output: { approved: true, payload: {} } }],
    }));
    page.rerender(<BotsPage {...props} />);
    await waitFor(() => expect(ctrl.getRunDetail).toHaveBeenCalled());
    expect(screen.getByText(step.output)).toBeTruthy();
    expect(screen.queryByText(/"approved"/)).toBeNull();
  });

  it('requires an active connector before saving a generated GitHub read and limits its grant', async () => {
    const ctrl = createMockController();
    const bot = ctrl.bots[0]!;
    ctrl.connectors = [
      {
        id: 'repo',
        name: 'My Repo',
        provider: 'github',
        enabled: true,
        settings: {},
        hasSecret: true,
      },
    ];
    ctrl.generateFromPrompt = vi.fn(async () => ({
      bot: {
        ...bot,
        triggers: [{ id: 's', kind: 'schedule', enabled: true, config: { cron: '0 9 * * *' } }],
        playbook: {
          ...bot.playbook,
          nodes: [
            ...bot.playbook.nodes,
            {
              id: 'read',
              type: 'connector_action',
              label: 'Issues',
              position: { x: 1, y: 2 },
              config: { action: 'github.read', connectionId: 'guessed' },
            },
          ],
        },
      },
      validation: { valid: true, issues: [] },
    }));
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getByTestId('bot-create-workflow'));
    fireEvent.click(screen.getByRole('button', { name: /GitHub Issues/i }));
    fireEvent.click(screen.getByTestId('workflow-generate'));
    const submit = (await screen.findByTestId('workflow-confirm')) as HTMLButtonElement;
    expect(submit.disabled).toBe(true);
    fireEvent.click(screen.getByRole('combobox', { name: /GitHub/ }));
    fireEvent.click(screen.getByRole('option', { name: 'My Repo' }));
    fireEvent.click(submit);
    await waitFor(() => expect(ctrl.createBot).toHaveBeenCalledTimes(1));
    const created = vi.mocked(ctrl.createBot).mock.calls[0]![0];
    expect(created.capabilities.connections).toEqual([
      { connectionId: 'repo', capabilities: ['github.read'], resources: [] },
    ]);
    expect(created.playbook.nodes[1]!.config?.connectionId).toBe('repo');
    expect(created.enabled).toBe(true);
  });

  it('creates a generated manual workflow enabled without starting a run or toggling twice', async () => {
    const ctrl = createMockController();
    ctrl.generateFromPrompt = vi.fn(async () => ({
      bot: { ...ctrl.bots[1]!, enabled: false },
      validation: { valid: true, issues: [] },
    }));
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.change(screen.getByTestId('bot-create-role'), { target: { value: 'Meeting notes' } });
    fireEvent.click(screen.getByTestId('bot-create-workflow'));
    fireEvent.click(screen.getByTestId('workflow-generate'));
    const confirm = await screen.findByTestId('workflow-confirm');
    expect(ctrl.createBot).not.toHaveBeenCalled();
    fireEvent.click(confirm);
    await waitFor(() => expect(screen.queryByTestId('workflow-dialog')).toBeNull());
    expect(ctrl.createBot).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ enabled: true }),
    );
    expect(ctrl.setBotEnabled).not.toHaveBeenCalled();
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
  });

  it('requires an explicit active binding only for enabled external triggers', async () => {
    const ctrl = createMockController();
    const mail = {
      id: 'mail',
      name: 'Mail',
      provider: 'email',
      enabled: true,
      settings: {},
      hasSecret: true,
    };
    ctrl.connectors = [
      mail,
      { ...mail, id: 'off', name: 'Inactive', enabled: false },
      { ...mail, id: 'other', name: 'Other', provider: 'github' },
    ];
    ctrl.generateFromPrompt = vi.fn(async () => ({
      bot: {
        ...ctrl.bots[0]!,
        enabled: false,
        triggers: [
          { id: 'in', kind: 'email', enabled: true, config: { connectorId: 'mail' } },
          { id: 'off', kind: 'webhook', enabled: false, config: { connectorId: 'guessed' } },
        ],
      },
      validation: { valid: true, issues: [] },
    }));
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.change(screen.getByTestId('bot-create-role'), {
      target: { value: 'Summarize mail' },
    });
    fireEvent.click(screen.getByTestId('bot-create-workflow'));
    fireEvent.click(screen.getByTestId('workflow-generate'));
    const confirm = (await screen.findByTestId('workflow-confirm')) as HTMLButtonElement;
    expect(confirm.disabled).toBe(true);
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('combobox'));
    expect(screen.queryByRole('option', { name: 'Inactive' })).toBeNull();
    expect(screen.queryByRole('option', { name: 'Other' })).toBeNull();
    fireEvent.click(screen.getByRole('option', { name: 'Mail' }));
    fireEvent.click(confirm);
    await waitFor(() => expect(ctrl.createBot).toHaveBeenCalledTimes(1));
    const created = vi.mocked(ctrl.createBot).mock.calls[0]![0];
    expect(created.enabled).toBe(true);
    expect(created.triggers[0]!.config?.connectorId).toBe('mail');
    expect(created.triggers[1]!.config?.connectorId).toBeUndefined();
    expect(created.capabilities).toEqual({});
  });

  it('filters scenarios, clears an empty search and prefills an editable starter without creating anything', async () => {
    const ctrl = createMockController();
    render(<BotsPage active controller={ctrl} />);
    fireEvent.click(screen.getByRole('button', { name: /场景模板|Templates/ }));
    const dialog = within(await screen.findByRole('dialog'));
    fireEvent.click(dialog.getByRole('button', { name: /学习|Study/ }));
    expect(dialog.queryByText(/会议纪要助手|Meeting notes/)).toBeNull();
    const search = dialog.getByLabelText(/搜索模板|Search templates/);
    fireEvent.change(search, { target: { value: 'no_match_123' } });
    fireEvent.click(dialog.getByRole('button', { name: /清空筛选|Clear filters/ }));
    fireEvent.click(dialog.getByRole('button', { name: /学习|Study/ }));
    fireEvent.click(dialog.getByRole('button', { name: /填入创建页|Customize/ }));
    expect(((await screen.findByTestId('bot-create-name')) as HTMLInputElement).value).toMatch(
      /随身助教|Study partner/,
    );
    expect((screen.getByTestId('bot-create-role') as HTMLTextAreaElement).value).toMatch(
      /练习题|exercise/,
    );
    expect(ctrl.createBot).not.toHaveBeenCalled();
    expect(ctrl.instantiateTemplate).not.toHaveBeenCalled();
  });

  it('previews and edits a timed workflow without trusting generated IDs, accounts or permissions', async () => {
    const ctrl = createMockController();
    ctrl.generateFromPrompt = vi.fn(async () => ({
      bot: {
        ...ctrl.bots[0]!,
        capabilities: { allowedTools: ['write'] },
        triggers: [{ kind: 'schedule', id: 's', enabled: true, config: { cron: '0 9 * * *' } }],
        playbook: {
          ...ctrl.bots[0]!.playbook,
          nodes: [
            ...ctrl.bots[0]!.playbook.nodes,
            {
              id: 'answer',
              type: 'llm',
              label: 'Brief',
              position: { x: 1, y: 2 },
              config: { accountId: 'private', prompt: 'Summarize' },
            },
          ],
        },
      },
      validation: {
        valid: true,
        issues: [{ severity: 'warning', code: 'nl_compile_fallback', message: 'fallback' }],
      },
    }));
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.change(screen.getByTestId('bot-create-role'), { target: { value: 'Daily at 9 am' } });
    fireEvent.click(screen.getByTestId('bot-create-workflow'));
    fireEvent.click(screen.getByTestId('workflow-generate'));
    const confirm = await screen.findByTestId('workflow-confirm');
    expect(confirm.textContent).toMatch(/创建并启用|Create and enable/);
    expect(screen.queryByText(/自动任务创建后默认暂停|paused by default/i)).toBeNull();
    expect(ctrl.generateFromPrompt).toHaveBeenCalledWith('Daily at 9 am');
    expect(ctrl.createBot).not.toHaveBeenCalled();
    expect(screen.getByText(/已使用基础流程|Basic workflow/)).toBeTruthy();
    const dialog = within(screen.getByRole('dialog'));
    fireEvent.click(dialog.getByLabelText(/每日运行时间|Daily run time/));
    fireEvent.click(document.querySelector('[data-unit="h"] [data-v="16"]')!);
    fireEvent.click(document.querySelector('[data-unit="m"] [data-v="45"]')!);
    fireEvent.keyDown(document.querySelector('[data-unit="m"] [data-v="45"]')!, { key: 'Escape' });
    fireEvent.change(dialog.getByRole('textbox', { name: /Bot 名称|Bot Name/i }), {
      target: { value: 'Evening notes' },
    });
    fireEvent.change(dialog.getByLabelText(/提示词模板|Prompt Template/i), {
      target: { value: 'Short notes' },
    });
    fireEvent.click(confirm);
    await waitFor(() => expect(ctrl.createBot).toHaveBeenCalledTimes(1));
    const spec = vi.mocked(ctrl.createBot).mock.calls[0]![0];
    expect(spec).toMatchObject({
      name: 'Evening notes',
      enabled: true,
      capabilities: {},
      triggers: [{ config: { cron: '45 16 * * *' } }],
    });
    expect(spec.capabilities).toEqual({});
    expect(spec.id).toBeUndefined();
    expect(spec.playbook.nodes[1]!.config).toEqual({ prompt: 'Short notes' });
  });

  it('shows the default model, routes a different model and locks every exit while generating', async () => {
    const ctrl = createMockController();
    const state = {
      clients: { nomi: { models: { main: 'demo/one' } } },
      providers: [
        {
          id: 'demo',
          name: 'Demo',
          enabled: true,
          urls: {},
          models: [
            { id: 'one', label: 'First Model', enabled: true },
            { id: 'two', label: 'Second Model', enabled: true },
          ],
        },
      ],
    };
    const gateway = vi
      .spyOn(nomiModel, 'useGatewayState')
      .mockReturnValue(state as unknown as ReturnType<typeof nomiModel.useGatewayState>);
    let finish!: (value: null) => void;
    ctrl.generateFromPrompt = vi.fn(
      () =>
        new Promise<null>((resolve) => {
          finish = resolve;
        }),
    );
    try {
      render(<BotsPage active controller={ctrl} initialMode="create" />);
      fireEvent.click(screen.getByTestId('bot-create-workflow'));
      const dialog = within(screen.getByTestId('workflow-dialog'));
      fireEvent.change(dialog.getByRole('textbox'), { target: { value: 'Write notes' } });
      expect(dialog.queryByRole('button', { name: /取消|Cancel/i })).toBeNull();
      const model = dialog.getByTestId('workflow-model-picker');
      expect(model.textContent).toMatch(/Demo.*First Model/);
      fireEvent.click(model);
      expect(screen.getByTestId('runner-picker-nomi').getAttribute('aria-pressed')).toBe('true');
      fireEvent.click(screen.getByTestId('runner-picker-nomi-demo/two'));
      fireEvent.click(screen.getByTestId('runner-picker-cli-cursor'));
      fireEvent.click(screen.getByTestId('runner-picker-nomi'));
      expect(screen.getByTestId('runner-picker-summary').textContent).toContain('Second Model');
      fireEvent.click(screen.getByTestId('runner-picker-confirm'));
      fireEvent.click(dialog.getByTestId('workflow-generate'));
      expect(ctrl.generateFromPrompt).toHaveBeenCalledWith('Write notes', 'demo/two');
      expect(dialog.getByRole('progressbar')).toBeTruthy();
      expect(dialog.getByRole('timer').textContent).toContain('0');
      expect((model as HTMLButtonElement).disabled).toBe(true);
      expect(dialog.queryByRole('button', { name: /取消|Cancel/i })).toBeNull();
      const close = dialog.getByRole('button', { name: /关闭|Close/i }) as HTMLButtonElement;
      expect(close.disabled).toBe(true);
      fireEvent.click(close);
      fireEvent.keyDown(document, { key: 'Escape' });
      fireEvent.click(screen.getByTestId('workflow-dialog-overlay'));
      fireEvent.keyDown(dialog.getByRole('textbox'), { key: 'Enter', ctrlKey: true });
      expect(ctrl.generateFromPrompt).toHaveBeenCalledTimes(1);
      expect(screen.getByTestId('workflow-dialog')).toBeTruthy();
      finish(null);
      await dialog.findByRole('alert');
      expect(dialog.queryByRole('progressbar')).toBeNull();
      expect(model.textContent).toContain('Second Model');
      fireEvent.keyDown(document, { key: 'Escape' });
      expect(screen.queryByTestId('workflow-dialog')).toBeNull();
    } finally {
      gateway.mockRestore();
    }
  });

  it('inherits the selected CLI, retains input on failure and lets the user retry with the built-in model', async () => {
    const ctrl = createMockController();
    ctrl.generateFromPrompt = vi
      .fn()
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue(null);
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.change(screen.getByTestId('bot-create-role'), { target: { value: 'Collect notes' } });
    fireEvent.click(screen.getByTestId('bot-create-advanced'));
    fireEvent.click(screen.getByTestId('bot-runtime-picker-trigger'));
    fireEvent.click(screen.getByTestId('runner-picker-cli-cursor'));
    fireEvent.click(screen.getByTestId('runner-picker-confirm'));
    fireEvent.click(screen.getByTestId('bot-create-workflow'));
    const dialog = within(screen.getByTestId('workflow-dialog'));
    fireEvent.click(dialog.getByTestId('workflow-generate'));
    await dialog.findByRole('alert');
    expect(ctrl.generateFromPrompt).toHaveBeenCalledWith(
      'Collect notes',
      undefined,
      expect.objectContaining({ cli: 'cursor', source: 'local' }),
    );
    fireEvent.click(dialog.getByTestId('workflow-model-picker'));
    fireEvent.click(screen.getByTestId('runner-picker-nomi'));
    fireEvent.click(screen.getByTestId('runner-picker-confirm'));
    fireEvent.click(dialog.getByTestId('workflow-generate'));
    await dialog.findByRole('alert');
    expect(ctrl.generateFromPrompt).toHaveBeenLastCalledWith('Collect notes');
    expect(screen.getByTestId('bot-runtime-picker-trigger').textContent).toContain('Cursor');
  });

  it('keeps the original request on invalid generation and allows another attempt', async () => {
    const ctrl = createMockController();
    ctrl.generateFromPrompt = vi.fn(async () => null);
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getByTestId('bot-create-workflow'));
    const dialog = within(await screen.findByRole('dialog'));
    fireEvent.click(dialog.getByRole('button', { name: /GitHub Issues/i }));
    fireEvent.click(dialog.getByTestId('workflow-generate'));
    expect(await dialog.findByRole('alert')).toBeTruthy();
    expect((dialog.getByRole('textbox') as HTMLTextAreaElement).value).toMatch(/GitHub Issues/i);
    expect(ctrl.createBot).not.toHaveBeenCalled();
  });

  it('opens the relevant recovery actions from chat without replaying runs', async () => {
    const ctrl = createMockController();
    ctrl.runs = [
      'LLM runner not configured',
      'connector gh is disabled',
      'action denied by safe output policy',
    ].map((error, i) => ({ ...ctrl.runs[0]!, id: 'run' + i, error, status: 'failed' }));
    const open = vi.fn();
    window.addEventListener('cd:onboarding-open-models', open, { once: true });
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: /配置模型|Configure model/i }));
    expect(open).toHaveBeenCalledOnce();
    expect(
      screen.getByRole('button', { name: /检查工作流权限|Review workflow access/i }),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /前往配置连接器|Configure connectors/i }));
    expect(await screen.findByRole('dialog')).toBeTruthy();
    expect(screen.getByTestId('bot-chat-input')).toBeTruthy();
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
  });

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
    fireEvent.click(screen.getByRole('button', { name: /Templates|场景模板/ }));
    expect(screen.getByText(/协作研究小组|Research team/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Use template|使用此模板/ }));
    await waitFor(() => {
      expect(ctrl.instantiateTemplate).toHaveBeenCalledWith('intel-blackboard-team');
    });
  });

  it('only cancels the selected workflow and hides stale runs from the previous Bot', async () => {
    const ctrl = createMockController();
    const run = ctrl.runs[0]!;
    ctrl.runs = [
      { ...run, id: 'old', botId: 'other', workflowName: 'Previous Bot', status: 'running' },
      { ...run, id: 'first', workflowName: 'Build', status: 'running' },
      { ...run, id: 'second', workflowName: 'Report', status: 'queued' },
    ];
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'runs', nonce: 1 }}
      />,
    );
    expect(screen.queryByText('Previous Bot')).toBeNull();
    expect(screen.getAllByRole('button', { name: '中止运行' })).toHaveLength(2);
    const row = screen.getByText('Report').closest('tr')!;
    fireEvent.click(within(row).getByRole('button', { name: '中止运行' }));
    await waitFor(() => expect(ctrl.cancelRun).toHaveBeenCalledWith('second'));
    expect(ctrl.cancelRun).toHaveBeenCalledTimes(1);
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

    fireEvent.click(screen.getByRole('button', { name: /查看运行详情|View run details/i }));
    await waitFor(
      () => {
        expect(screen.getByRole('button', { name: /Exit X-Ray|退出 X-Ray/ })).toBeTruthy();
      },
      { timeout: 10000 },
    );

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

  it('shows verified steps and sends feedback instead of approving the old choice', () => {
    const onResolve = vi.fn();
    render(
      <InboxPanel
        onResolve={onResolve}
        items={[
          {
            id: 'decision',
            botId: 'b',
            runId: 'r',
            nodeId: 'reply',
            title: 'Choose',
            status: 'pending',
            targetAction: 'bot.decision',
            provenance: { triggerKind: 'manual', summary: 'Use A?', tainted: false },
            impactDiff: { completed: 1, plan: ['Collect sources', 'Pick format'] },
            allowedActions: ['approve', 'reject_with_feedback', 'abort'],
            createdAt: 1,
          },
        ]}
      />,
    );
    expect(screen.getByText('Collect sources').tagName).toBe('S');
    expect(screen.getByText('Pick format').getAttribute('aria-current')).toBe('step');
    fireEvent.change(screen.getByRole('textbox'), { target: { value: 'Use B' } });
    fireEvent.click(screen.getByRole('button', { name: /按反馈继续|Continue with feedback/ }));
    expect(onResolve).toHaveBeenCalledWith('decision', {
      action: 'reject_with_feedback',
      feedback: 'Use B',
    });
  });

  it.each([
    ['deadline exceeded', 'timeout'],
    ['bot is disabled', 'disabled'],
    ['invalid schema', 'validation'],
    ['user_denied', 'stopped'],
    ['browser_load_failed', 'browser'],
    ['unknown node', 'node'],
    ['permission denied', 'permission'],
    ['connector not found', 'connector'],
    ['model not configured', 'model'],
    ['上下文超时', 'timeout'],
  ])('explains %s', (message, kind) => expect(recoveryFor(message!)).toBe(kind));

  it('approves only the displayed connector params and restores the original values', () => {
    const onResolve = vi.fn();
    const original = { to: 'one@example.com', subject: 'Demo' };
    render(
      <InboxPanel
        items={[
          {
            id: 'mail',
            botId: 'b',
            runId: 'r',
            nodeId: 'send',
            title: 'Send',
            status: 'pending',
            targetAction: 'email.send',
            provenance: { triggerKind: 'email', summary: 'Check recipient', tainted: true },
            impactDiff: { connectionId: 'work-mail', action: 'email.send', params: original },
            allowedActions: ['approve', 'edit_payload'],
            createdAt: 1,
          },
        ]}
        onResolve={onResolve}
      />,
    );
    const field = screen.getByRole('textbox') as HTMLTextAreaElement;
    expect(JSON.parse(field.value)).toEqual(original);
    expect(screen.getByText('email.send')).toBeTruthy();
    expect(screen.getByText(/work-mail/)).toBeTruthy();
    fireEvent.change(field, { target: { value: '{}' } });
    expect(screen.queryByRole('button', { name: /^(Approve|批准执行)$/ })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /Edit & Approve|按修改参数批准/ }));
    expect(onResolve).not.toHaveBeenCalled();
    expect(screen.getByRole('alert')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /Restore original|恢复原值/ }));
    expect(JSON.parse(field.value)).toEqual(original);
    expect(screen.queryByRole('alert')).toBeNull();
    const edited = { ...original, to: 'two@example.com' };
    fireEvent.change(field, { target: { value: JSON.stringify(edited) } });
    fireEvent.click(screen.getByRole('button', { name: /Edit & Approve|按修改参数批准/ }));
    expect(onResolve).toHaveBeenCalledWith('mail', { action: 'edit_payload', payload: edited });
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

  it.each([true, false])(
    'links the active gh account in workflow preview without a second token (saved: %s)',
    async (saved) => {
      const ctrl = createMockController();
      mockApi.hasTransport.mockReturnValue(true);
      const account = {
        id: 'app-id',
        provider: 'github',
        status: 'ok',
        auth: { kind: 'cli-login', host: 'github.com' },
        account: { login: 'alice', host: 'github.com' },
      };
      mockApi.connections.list.mockResolvedValue(saved ? [account] : []);
      mockApi.connections.detect.mockResolvedValue({
        gh: {
          installed: true,
          accounts: [{ login: 'alice', host: 'github.com', active: true, state: 'success' }],
        },
      });
      mockApi.connections.addGithub.mockResolvedValue(account);
      mockApi.connections.githubRepos
        .mockResolvedValueOnce({ names: ['org/other'], hasMore: true })
        .mockResolvedValueOnce({ names: ['acme/demo'], hasMore: false });
      ctrl.connectors = [];
      ctrl.generateFromPrompt = vi.fn(async () => ({
        bot: ctrl.bots[0]!,
        validation: { valid: true, issues: [] },
      }));
      ctrl.createConnector = vi.fn(async (input) => {
        const connector = { ...input, id: 'new-gh', hasSecret: false };
        ctrl.connectors.push(connector);
        return connector;
      });
      render(<BotsPage active controller={ctrl} initialMode="create" />);
      fireEvent.click(screen.getByTestId('bot-create-workflow'));
      fireEvent.click(screen.getByRole('button', { name: /GitHub Issues/i }));
      fireEvent.click(screen.getByTestId('workflow-generate'));
      fireEvent.click(
        await screen.findByRole('button', { name: /前往配置连接器|Configure connectors/i }),
      );
      expect(
        (await screen.findByRole('combobox', { name: /授权账号|Authorization/ })).textContent,
      ).toContain('gh · @alice');
      expect(screen.queryByPlaceholderText(/Token/i)).toBeNull();
      expect(mockApi.connections.addGithub).not.toHaveBeenCalled();
      const more = await screen.findByRole('button', {
        name: /加载更多仓库|Load more repositories/,
      });
      if (saved) {
        fireEvent.click(more);
        await waitFor(() =>
          expect(mockApi.connections.githubRepos).toHaveBeenCalledWith({
            id: 'app-id',
            host: 'github.com',
            login: 'alice',
            page: 2,
          }),
        );
        fireEvent.click(screen.getByRole('combobox', { name: /owner\/repo/ }));
        fireEvent.click(await screen.findByRole('option', { name: 'acme/demo' }));
      } else {
        fireEvent.click(
          screen.getByRole('button', { name: /输入其他仓库|Enter another repository/ }),
        );
        fireEvent.change(screen.getByPlaceholderText(/owner\/repo/), {
          target: { value: 'https://github.com/acme/demo.git' },
        });
      }
      fireEvent.click(screen.getByRole('button', { name: /保存连接器|Save Connector/i }));
      await waitFor(() => expect(ctrl.createConnector).toHaveBeenCalledTimes(1));
      expect(mockApi.connections.addGithub).toHaveBeenCalledTimes(saved ? 0 : 1);
      expect(vi.mocked(ctrl.createConnector).mock.calls[0]![0]).toEqual({
        provider: 'github',
        name: 'GitHub · acme/demo',
        enabled: true,
        settings: {
          repo: 'acme/demo',
          watch: 'issues',
          mode: 'poll',
          appConnectionId: 'app-id',
          appHost: 'github.com',
          appLogin: 'alice',
        },
      });
      await waitFor(() =>
        expect((screen.getByTestId('workflow-confirm') as HTMLButtonElement).disabled).toBe(false),
      );
      fireEvent.click(screen.getByTestId('workflow-confirm'));
      await waitFor(() =>
        expect(ctrl.createBot).toHaveBeenCalledWith(
          expect.objectContaining({
            triggers: [expect.objectContaining({ config: { connectorId: 'new-gh' } })],
          }),
        ),
      );
    },
  );

  it('scopes generated email and webhook actions to explicitly selected connectors', async () => {
    const ctrl = createMockController();
    const bot = ctrl.bots[0]!;
    ctrl.connectors = ['email', 'webhook'].map((provider) => ({
      provider,
      id: provider,
      name: 'Saved ' + provider,
      hasSecret: true,
      enabled: true,
      settings: {},
    }));
    ctrl.generateFromPrompt = vi.fn(async () => ({
      bot: {
        ...bot,
        triggers: [{ id: 'm', kind: 'manual', enabled: true }],
        playbook: {
          ...bot.playbook,
          nodes: [
            ...bot.playbook.nodes,
            ...['email.read', 'email.send', 'webhook.send'].map((action, i) => ({
              id: 'step' + i,
              type: 'connector_action' as const,
              label: action,
              position: { x: 1, y: i },
              config: { action, connectionId: 'guessed' },
            })),
          ],
        },
      },
      validation: { valid: true, issues: [] },
    }));
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getByTestId('bot-create-workflow'));
    fireEvent.click(screen.getByRole('button', { name: /GitHub Issues/i }));
    fireEvent.click(screen.getByTestId('workflow-generate'));
    const submit = (await screen.findByTestId('workflow-confirm')) as HTMLButtonElement;
    for (const [label, name] of [
      [/发送邮件|Send mail/i, 'Saved email'],
      [/推送消息|Send messages/i, 'Saved webhook'],
    ] as const) {
      expect(submit.disabled).toBe(true);
      fireEvent.click(screen.getByRole('combobox', { name: label }));
      fireEvent.click(screen.getByRole('option', { name }));
    }
    fireEvent.click(submit);
    await waitFor(() => expect(ctrl.createBot).toHaveBeenCalledTimes(1));
    const spec = vi.mocked(ctrl.createBot).mock.calls[0]![0];
    expect(spec.capabilities.connections).toEqual([
      { connectionId: 'email', capabilities: ['email.read', 'email.send'], resources: [] },
      { connectionId: 'webhook', capabilities: ['webhook.send'], resources: [] },
    ]);
    expect(spec.playbook.nodes.slice(1).map((n) => n.config?.connectionId)).toEqual([
      'email',
      'email',
      'webhook',
    ]);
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
    fireEvent.click(
      await screen.findByRole('button', { name: /确定性转换|Transform/i }, {}, { timeout: 10000 }),
    );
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

  it('creates a manual bot from just a role and keeps drafts separate across presets', async () => {
    const ctrl = createMockController();
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    expect(screen.queryByTestId('bot-runtime-picker-trigger')).toBeNull();
    const name = screen.getByTestId('bot-create-name') as HTMLInputElement;
    const role = screen.getByTestId('bot-create-role') as HTMLTextAreaElement;
    fireEvent.change(role, { target: { value: 'Summarize meeting notes' } });
    fireEvent.click(screen.getByTestId('bot-create-example-digest'));
    expect(name.value).toMatch(/日报助手|Daily digest/);
    fireEvent.change(role, { target: { value: 'My digest' } });
    fireEvent.click(screen.getByTestId('bot-create-example-dev'));
    expect(name.value).toMatch(/代码助手|Code assistant/);
    fireEvent.click(screen.getByTestId('bot-create-example-digest'));
    expect(role.value).toBe('My digest');
    fireEvent.click(screen.getByRole('button', { name: /自定义|Custom/ }));
    expect(role.value).toBe('Summarize meeting notes');
    fireEvent.click(screen.getByTestId('bot-create-submit'));
    await waitFor(() =>
      expect(ctrl.createBot).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Bot 3',
          description: 'Summarize meeting notes',
          enabled: true,
          capabilities: {},
          triggers: [{ id: 'tr1', kind: 'manual', enabled: true }],
        }),
      ),
    );
  });

  it('requires an explicit matching connector and opens settings without activating the automation', async () => {
    const ctrl = createMockController();
    ctrl.connectors = [
      {
        id: 'gh',
        provider: 'github',
        enabled: true,
        name: 'Team repo',
        settings: {},
        hasSecret: true,
      },
    ];
    ctrl.createBot = vi.fn(async (b) => {
      const bot = { ...b, id: 'bot-event' };
      ctrl.bots = [...ctrl.bots, bot];
      return bot;
    });
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getByTestId('bot-create-example-dev'));
    fireEvent.click(screen.getByTestId('bot-create-advanced'));
    fireEvent.click(screen.getByRole('combobox', { name: /触发类型|Trigger Kind/ }));
    fireEvent.click(screen.getByRole('option', { name: /GitHub/ }));
    const submit = screen.getByTestId('bot-create-submit') as HTMLButtonElement;
    expect(submit.textContent).toMatch(/保存并配置|Save and configure/);
    fireEvent.click(screen.getByRole('combobox', { name: /绑定连接器|Bind connector/ }));
    fireEvent.click(screen.getByRole('option', { name: 'Team repo' }));
    fireEvent.click(submit);
    expect(await screen.findByTestId('bot-details-drawer')).toBeTruthy();
    expect(ctrl.createBot).toHaveBeenCalledWith(
      expect.objectContaining({
        enabled: false,
        triggers: [expect.objectContaining({ kind: 'github', config: { connectorId: 'gh' } })],
        capabilities: {
          connections: [{ connectionId: 'gh', capabilities: ['read'], resources: ['*'] }],
        },
      }),
    );
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
    expect(ctrl.setBotEnabled).not.toHaveBeenCalled();
  });

  it('creates a paused schedule with a real interval', async () => {
    const ctrl = createMockController();
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getByTestId('bot-create-example-digest'));
    fireEvent.click(screen.getByTestId('bot-create-advanced'));
    fireEvent.click(screen.getByRole('combobox', { name: /触发类型|Trigger Kind/ }));
    fireEvent.click(screen.getByRole('option', { name: /定时触发|Schedule/ }));
    fireEvent.click(screen.getByRole('combobox', { name: /运行间隔|Run interval/ }));
    fireEvent.click(screen.getByRole('option', { name: /24/ }));
    fireEvent.click(screen.getByTestId('bot-create-submit'));
    await waitFor(() =>
      expect(ctrl.createBot).toHaveBeenCalledWith(
        expect.objectContaining({
          enabled: false,
          triggers: [expect.objectContaining({ kind: 'schedule', config: { everyMinutes: 1440 } })],
        }),
      ),
    );
  });

  it('disables project access and enables office_create for General Assistant preset while keeping Dev preset open', async () => {
    const ctrl = createMockController();
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getByTestId('bot-create-example-assistant'));
    fireEvent.click(screen.getByTestId('bot-create-submit'));
    await waitFor(() =>
      expect(ctrl.createBot).toHaveBeenCalledWith(
        expect.objectContaining({
          capabilities: expect.objectContaining({
            projectOps: false,
            delegation: false,
            allowedTools: expect.arrayContaining(['office_create']),
          }),
        }),
      ),
    );

    vi.mocked(ctrl.createBot).mockClear();
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getAllByTestId('bot-create-example-dev')[0]);
    fireEvent.click(screen.getAllByTestId('bot-create-submit')[0]);
    await waitFor(() => {
      const spec = vi.mocked(ctrl.createBot).mock.calls[0]?.[0];
      expect(spec?.capabilities.projectOps).toBeUndefined();
      expect(spec?.capabilities.delegation).toBeUndefined();
    });
  });

  it('lets users edit a starter and retains the message after a rejected send', async () => {
    const ctrl = createMockController();
    ctrl.runs = [];
    vi.mocked(ctrl.triggerManual).mockRejectedValueOnce(new Error('offline'));
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-2', tab: 'chat', nonce: 1 }}
      />,
    );
    const input = screen.getByTestId('bot-chat-input') as HTMLTextAreaElement;
    fireEvent.click(
      screen.getByRole('button', { name: /介绍一下你能做什么|Tell me what you can do/ }),
    );
    expect(document.activeElement).toBe(input);
    expect(input.value).not.toBe('');
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
    fireEvent.change(input, { target: { value: 'Edited message' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(input.value).toBe('Edited message');
    expect(ctrl.triggerManual).toHaveBeenCalledWith('bot-2', {
      message: 'Edited message',
      text: 'Edited message',
    });
    expect(screen.queryByText(/正在执行流程|Running workflow/)).toBeNull();
  });

  it('shows a real failure instead of a prior successful step and lets the user edit before retrying', async () => {
    const ctrl = createMockController();
    const run = {
      ...ctrl.runs[0]!,
      status: 'dead_lettered',
      triggerKind: 'manual',
      triggerPayload: { message: 'Draft' },
      error: 'Step failed',
    };
    ctrl.runs = [run];
    ctrl.getRunDetail = vi.fn(async () => ({
      run,
      checkpoints: [
        {
          runId: run.id,
          nodeId: 'first',
          attempt: 1,
          status: 'completed',
          output: 'Wrong answer',
          startedAt: 1,
          durationMs: 2,
          tokensUsed: 0,
        },
      ],
    }));
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    expect(await screen.findByText('Step failed')).toBeTruthy();
    expect(screen.queryByText('Wrong answer')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /编辑后重试|Edit and retry/ }));
    expect((screen.getByTestId('bot-chat-input') as HTMLTextAreaElement).value).toBe('Draft');
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
  });

  it('saves an unbound external bot paused and prevents sending or enabling it by mistake', async () => {
    const ctrl = createMockController();
    ctrl.connectors = [];
    ctrl.createBot = vi.fn(async (b) => {
      const bot = { ...b, id: 'paused' };
      ctrl.bots = [...ctrl.bots, bot];
      return bot;
    });
    render(<BotsPage active controller={ctrl} initialMode="create" />);
    fireEvent.click(screen.getByTestId('bot-create-example-dev'));
    fireEvent.click(screen.getByTestId('bot-create-advanced'));
    fireEvent.click(screen.getByRole('combobox', { name: /触发类型|Trigger Kind/ }));
    fireEvent.click(screen.getByRole('option', { name: /GitHub/ }));
    fireEvent.click(screen.getByTestId('bot-create-submit'));
    expect(await screen.findByTestId('bot-details-drawer')).toBeTruthy();
    expect(ctrl.createBot).toHaveBeenCalledWith(
      expect.objectContaining({
        enabled: false,
        capabilities: {},
        triggers: [{ id: 'tr1', kind: 'github', enabled: true }],
      }),
    );
    fireEvent.click(screen.getByRole('switch', { name: /启用 Bot|Enabled/ }));
    expect(screen.getByTestId('bot-details-enable-error')).toBeTruthy();
    const input = screen.getByTestId('bot-chat-input');
    fireEvent.change(input, { target: { value: 'Do not run' } });
    fireEvent.keyDown(input, { key: 'Enter' });
    expect(ctrl.triggerManual).not.toHaveBeenCalled();
    expect(ctrl.setBotEnabled).not.toHaveBeenCalled();
  });

  it('saves a revised interval when enabling a paused schedule', async () => {
    const ctrl = createMockController();
    ctrl.bots = [
      {
        ...ctrl.bots[0]!,
        enabled: false,
        triggers: [{ id: 'timer', kind: 'schedule', enabled: true, config: { everyMinutes: 60 } }],
      },
    ];
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    fireEvent.click(screen.getByRole('combobox', { name: /运行间隔|Run interval/ }));
    fireEvent.click(screen.getByRole('option', { name: /24/ }));
    fireEvent.click(screen.getByRole('switch', { name: /启用 Bot|Enabled/ }));
    await waitFor(() =>
      expect(ctrl.updateBot).toHaveBeenCalledWith(
        expect.objectContaining({
          enabled: true,
          triggers: [expect.objectContaining({ config: { everyMinutes: 1440 } })],
        }),
      ),
    );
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

    // Pick a BoopFace 3D robot avatar
    const chosenPreset = BOOPFACE_AVATAR_PRESETS[0]!;
    fireEvent.click(screen.getByTestId('bot-avatar-picker-trigger'));
    expect(screen.getByTestId('bot-avatar-picker-popover')).toBeTruthy();
    expect(screen.queryByTestId('avatar-preset-cartoon:owl')).toBeNull();
    expect(screen.queryByTestId('avatar-preset-nomi:0')).toBeNull();
    fireEvent.click(screen.getByTestId(`avatar-preset-${chosenPreset.id}`));

    // Fill name & role freely
    fireEvent.change(screen.getByTestId('bot-create-name'), {
      target: { value: 'Daily Research Bot' },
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
    expect(createdArg.name).toBe('Daily Research Bot');
    expect(createdArg.icon).toBe(chosenPreset.id);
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
    fireEvent.click(screen.getByTestId('bot-create-advanced'));
    fireEvent.click(screen.getByTestId('bot-runtime-picker-trigger'));
    const list = within(screen.getByTestId('runner-picker-clis'));
    expect(list.getByTestId('runner-picker-nomi')).toBeTruthy();
    expect(list.getByTestId('runner-picker-cli-claude')).toBeTruthy();
    fireEvent.click(list.getByTestId('runner-picker-cli-cursor'));
    fireEvent.click(screen.getByTestId('runner-picker-cancel'));
    const trigger = screen.getByTestId('bot-runtime-picker-trigger');
    expect(trigger.textContent).not.toContain('Cursor');
    fireEvent.click(trigger);
    expect(screen.getByTestId('runner-picker-nomi').getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(screen.getByTestId('runner-picker-cli-cursor'));
    fireEvent.click(screen.getByTestId('runner-picker-confirm'));
    expect(trigger.textContent).toContain('Cursor');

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
    expect(createdArg.playbook.nodes[1].config.agentId).toBe('cursor');
    expect(createdArg.capabilities.allowedCustomAgents).toEqual(['cursor']);
  });

  it('offers BoopFace 3D presets and every bundled CLI pet, removing legacy groups', () => {
    const onChange = vi.fn();
    const initial = BOOPFACE_AVATAR_PRESETS[2]!.id;
    render(<BotAvatarPicker seed="test" value={initial} onChange={onChange} />);
    const trigger = screen.getByTestId('bot-avatar-picker-trigger');
    trigger.focus();
    fireEvent.click(trigger);
    expect(screen.queryByTestId('avatar-preset-cartoon:owl')).toBeNull();
    expect(screen.queryByTestId('avatar-preset-nomi:0')).toBeNull();
    for (const preset of BOOPFACE_AVATAR_PRESETS) {
      expect(screen.getByTestId('avatar-preset-' + preset.id)).toBeTruthy();
    }
    for (const cli of BUILTIN_CLI_IDS)
      expect(screen.getByTestId('avatar-preset-pet:' + cli)).toBeTruthy();
    expect(screen.getByTestId('avatar-preset-pet:dsh').textContent).toBe('DeepSeek Harness');
    expect(screen.getByTestId('avatar-preset-' + initial).getAttribute('aria-pressed')).toBe(
      'true',
    );
    fireEvent.click(screen.getByTestId('avatar-preset-pet:codex'));
    expect(onChange).toHaveBeenCalledWith('pet:codex');
    expect(screen.queryByTestId('bot-avatar-picker-popover')).toBeNull();
    expect(document.activeElement).toBe(trigger);
  });

  it('supports customizing BoopFace head shape and skin in BotAvatarPicker', () => {
    const onChange = vi.fn();
    render(
      <BotAvatarPicker
        seed="custom-boop"
        value={BOOPFACE_AVATAR_PRESETS[0]!.id}
        onChange={onChange}
      />,
    );
    fireEvent.click(screen.getByTestId('bot-avatar-picker-trigger'));
    fireEvent.click(screen.getByTestId('bot-avatar-boop-customize-toggle'));
    expect(screen.getByTestId('bot-avatar-boop-customizer')).toBeTruthy();
    fireEvent.click(screen.getByTestId('boop-shape-cat'));
    fireEvent.click(screen.getByTestId('boop-skin-305'));
    fireEvent.click(screen.getByTestId('bot-avatar-boop-apply'));
    expect(onChange).toHaveBeenCalledWith('boop:cat:305');
    expect(screen.queryByTestId('bot-avatar-picker-popover')).toBeNull();
  });

  it('encodes, parses, and falls back legacy icons cleanly to BoopFace avatars', () => {
    expect(encodeBoopAvatar({ headShape: 'ghost', skin: '1301' })).toBe('boop:ghost:1301');
    expect(parseBoopAvatar('boop:ghost:1301')).toEqual({ headShape: 'ghost', skin: '1301' });
    expect(parseBoopAvatar('boop:unknown-shape:301')).toEqual({
      headShape: 'original',
      skin: '301',
    });
    expect(parseBoopAvatar('cartoon:owl')).toBeNull();
    expect(parseBoopAvatar('nomi:0')).toBeNull();

    const expected = defaultBoopAvatarForSeed('legacy-seed');
    const { container } = render(<BotAvatar seed="legacy-seed" icon="nomi:0" size="md" />);
    const host = container.querySelector('[data-boop-head]');
    expect(host?.getAttribute('data-boop-head')).toBe(expected.headShape);
    expect(host?.getAttribute('data-boop-skin')).toBe(expected.skin ?? '');
  });

  it('supports uploading custom image file in BotAvatarPicker', async () => {
    const onChange = vi.fn();
    render(
      <BotAvatarPicker
        seed="bot-custom"
        value={BOOPFACE_AVATAR_PRESETS[0]!.id}
        onChange={onChange}
      />,
    );

    fireEvent.click(screen.getByTestId('bot-avatar-picker-trigger'));
    const fileInput = screen.getByTestId('bot-avatar-file-input') as HTMLInputElement;
    const pngBytes = new Uint8Array([137, 80, 78, 71, 13, 10, 26, 10]);
    const file = new File([pngBytes], 'avatar.png', { type: 'image/png' });
    fireEvent.change(fileInput, { target: { files: [file] } });

    await waitFor(() => {
      expect(onChange).toHaveBeenCalledWith(expect.stringMatching(/^data:image\//));
    });
  });

  it('persists avatar changes from BotSettingsDrawer immediately without leaving dirty state', async () => {
    const ctrl = createMockController();
    const chosen = BOOPFACE_AVATAR_PRESETS[3]!.id;
    ctrl.updateBot = vi.fn(async (next) => {
      ctrl.bots = ctrl.bots.map((b) => (b.id === next.id ? next : b));
      return next;
    });
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );

    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    fireEvent.click(screen.getByTestId('bot-avatar-picker-trigger'));
    fireEvent.click(screen.getByTestId(`avatar-preset-${chosen}`));

    await waitFor(() => {
      expect(ctrl.updateBot).toHaveBeenCalledTimes(1);
    });
    expect((ctrl.updateBot as ReturnType<typeof vi.fn>).mock.calls[0][0].icon).toBe(chosen);
    expect((screen.getByTestId('bot-details-save') as HTMLButtonElement).disabled).toBe(true);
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

  it('keeps pasted and dropped files in the Bot composer that received them', async () => {
    const bot = (id: string) => ({
      id,
      name: id,
      enabled: true,
      triggers: [],
      schedulePolicy: { mode: 'serial' as const },
      playbook: { schemaVersion: 1, nodes: [], edges: [] },
      capabilities: {},
      budget: {},
    });
    const panelProps = (id: string) => ({
      bot: bot(id),
      runs: [],
      inbox: [],
      busy: false,
      onSendMessage: vi.fn(async () => null),
      onGetRunDetail: vi.fn(async () => null),
      onCancelRun: vi.fn(async () => {}),
      onResolveInbox: vi.fn(async () => {}),
      onInspectXRay: vi.fn(),
      onSwitchToDag: vi.fn(),
    });

    render(
      <>
        <BotChatPanel {...panelProps('first-bot')} />
        <BotChatPanel {...panelProps('second-bot')} />
      </>,
    );

    const inputs = screen.getAllByTestId('bot-chat-input');
    const firstComposer = inputs[0]!.closest('[data-file-drop-target]') as HTMLElement;
    const secondComposer = inputs[1]!.closest('[data-file-drop-target]') as HTMLElement;
    const pasted = new File(['pasted'], 'pasted.txt', { type: 'text/plain' });
    const dropped = new File(['dropped'], 'dropped.txt', { type: 'text/plain' });

    fireEvent.paste(inputs[1], { clipboardData: { files: [pasted] } });
    await waitFor(() => expect(within(secondComposer).getByText('pasted.txt')).toBeTruthy());
    expect(within(firstComposer).queryByText('pasted.txt')).toBeNull();

    fireEvent.drop(inputs[1], {
      dataTransfer: { types: ['Files'], files: [dropped] },
    });
    await waitFor(() => expect(within(secondComposer).getByText('dropped.txt')).toBeTruthy());
    expect(within(firstComposer).queryByText('dropped.txt')).toBeNull();
  });

  it('renders Bot attachment chips instead of raw XML, previews with Bot owner id, and restores attachments on edit-retry', async () => {
    const rawMsg =
      '帮我分析有没有调整的地方\n\n<attached-file name="report.docx" path="attachment:85a901a1fe6c80403b57571b" />';
    const bot = {
      id: 'bot-att',
      name: '小熊饼干',
      enabled: true,
      triggers: [],
      schedulePolicy: { mode: 'serial' as const },
      playbook: { schemaVersion: 1, nodes: [], edges: [] },
      capabilities: {},
      budget: {},
    };
    const failedRun = {
      id: 'run-att-1',
      botId: 'bot-att',
      status: 'failed' as const,
      triggerKind: 'manual',
      triggerPayload: { message: rawMsg },
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
      startedAt: Date.now() - 1_000,
      error: 'boom',
    };
    const { extractRunPreviewText } = await import('../src/components/Bots/botDefaults');
    expect(extractRunPreviewText({ ...failedRun, status: 'completed', error: undefined })).toBe(
      '帮我分析有没有调整的地方',
    );
    expect(
      extractRunPreviewText({
        ...failedRun,
        status: 'completed',
        error: undefined,
        triggerPayload: {
          message:
            '<attached-file name="report.docx" path="attachment:85a901a1fe6c80403b57571b" />',
        },
      }),
    ).toBe('report.docx');

    const { container } = render(
      <BotChatPanel
        bot={bot}
        runs={[failedRun]}
        inbox={[]}
        busy={false}
        onSendMessage={vi.fn(async () => null)}
        onGetRunDetail={vi.fn(async () => null)}
        onCancelRun={vi.fn(async () => {})}
        onResolveInbox={vi.fn(async () => {})}
        onInspectXRay={vi.fn()}
        onSwitchToDag={vi.fn()}
      />,
    );

    expect(container.textContent).not.toContain('<attached-file');
    expect(container.textContent).not.toContain('path="attachment:');
    expect(screen.getByText('帮我分析有没有调整的地方')).toBeTruthy();
    const chip = screen.getByTestId('file-chip');
    expect(chip.textContent).toContain('report.docx');

    fireEvent.click(within(chip).getByRole('button', { name: /report\.docx/ }));
    await waitFor(() =>
      expect(mockApi.conversations.attachmentRead).toHaveBeenCalledWith({
        id: 'bot_manual_bot-att',
        attachmentId: '85a901a1fe6c80403b57571b',
      }),
    );

    fireEvent.click(screen.getByRole('button', { name: /关闭|Close/ }));
    fireEvent.click(screen.getByRole('button', { name: /编辑后重试|Edit|Retry/ }));
    const input = screen.getByTestId('bot-chat-input') as HTMLTextAreaElement;
    expect(input.value).toBe('帮我分析有没有调整的地方');
    expect(screen.getByTestId('bot-chat-attachments').textContent).toContain('report.docx');
  });

  it('keeps native host-dropped images in Bot composer attachments', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(new Uint8Array([0x89, 0x50, 0x4e, 0x47]), {
        status: 200,
        headers: { 'content-type': 'image/png' },
      }),
    );
    try {
      const ctrl = createMockController();
      ctrl.runs = [];
      mockApi.hasTransport.mockReturnValue(true);
      render(
        <BotsPage
          active
          controller={ctrl}
          routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
        />,
      );
      await waitFor(() => expect(mockApi.hostOnlyListeners.size).toBeGreaterThan(0));
      await act(async () => {
        for (const fn of [...mockApi.hostOnlyListeners]) {
          fn([{ path: '/tmp/shot.png', name: 'shot.png', url: '/__nomi/drop/shot', size: 4 }]);
        }
      });
      expect(await screen.findByText('shot.png')).toBeTruthy();
      expect(fetchSpy).toHaveBeenCalledWith('/__nomi/drop/shot');
    } finally {
      fetchSpy.mockRestore();
    }
  });

  it('rehydrates a live Bot stream when a delta offset creates a gap', async () => {
    const prevTransport = mockApi.hasTransport.getMockImplementation();
    const prevOn = mockApi.on.getMockImplementation();
    const listeners = new Map<string, (ev: unknown) => void>();
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.on.mockImplementation(((event: string, cb: (ev: unknown) => void) => {
      listeners.set(event, cb);
      return () => {
        listeners.delete(event);
      };
    }) as typeof mockApi.on);

    try {
      const now = Date.now();
      const bot = {
        id: 'bot-gap',
        name: '缺口测试',
        enabled: true,
        triggers: [],
        schedulePolicy: { mode: 'serial' },
        budget: { maxStepsPerRun: 10, maxLoopIterations: 3, maxHops: 3 },
        capabilities: { allowedTools: [] },
        playbook: {
          schemaVersion: 1,
          nodes: [
            { id: 'n_trigger', type: 'trigger', label: '触发器', position: { x: 0, y: 0 } },
            { id: 'n_reply', type: 'llm', label: '智能回复', position: { x: 200, y: 0 } },
          ],
          edges: [{ id: 'e1', source: 'n_trigger', target: 'n_reply' }],
        },
      } as unknown as React.ComponentProps<typeof BotChatPanel>['bot'];

      const runningRun = {
        id: 'run-gap-1',
        botId: 'bot-gap',
        status: 'running',
        triggerKind: 'manual',
        triggerPayload: { message: '你好' },
        hopCount: 0,
        taintedFromExternal: false,
        usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
        startedAt: now - 2_000,
      } as unknown as React.ComponentProps<typeof BotChatPanel>['runs'][number];

      let callCount = 0;
      const onGetRunDetail = vi.fn(async () => {
        callCount += 1;
        return {
          run: runningRun,
          checkpoints: [],
          live: {
            nodeId: 'n_reply',
            seq: callCount === 1 ? 1 : 2,
            text: callCount === 1 ? '甲' : '甲乙',
            thinking: false,
            startedAt: now - 2_000,
            trace: [{ type: 'thinking', text: '思考中', at: now - 1_500, textAt: 0 }],
          },
        };
      });

      const { container } = render(
        <BotChatPanel
          bot={bot}
          runs={[runningRun]}
          inbox={[]}
          busy={false}
          onSendMessage={vi.fn(async () => null)}
          onGetRunDetail={
            onGetRunDetail as unknown as React.ComponentProps<typeof BotChatPanel>['onGetRunDetail']
          }
          onCancelRun={vi.fn(async () => {})}
          onResolveInbox={vi.fn(async () => {})}
          onInspectXRay={vi.fn()}
          onSwitchToDag={vi.fn()}
        />,
      );

      await waitFor(() => expect(container.textContent).toContain('甲'));
      // Gap: current text length is 1 ("甲"), seq 3 arrives at offset 2 ("丙").
      act(() => {
        listeners.get('bots.runStream')?.({
          runId: 'run-gap-1',
          botId: 'bot-gap',
          nodeId: 'n_reply',
          seq: 3,
          kind: 'delta',
          offset: 2,
          text: '丙',
        });
      });

      await waitFor(() => expect(onGetRunDetail).toHaveBeenCalledTimes(2));
      await waitFor(() => expect(container.textContent).toContain('甲乙丙'));
      expect(container.textContent).not.toContain('甲丙');
    } finally {
      if (prevTransport) mockApi.hasTransport.mockImplementation(prevTransport);
      else mockApi.hasTransport.mockReturnValue(false);
      if (prevOn) mockApi.on.mockImplementation(prevOn);
      else mockApi.on.mockImplementation(() => () => {});
    }
  });

  it('shows a workflow in the sidebar only while enabled', () => {
    const onOpenChat = vi.fn();
    const onCreate = vi.fn();
    const sidebar = (enabled: boolean) => (
      <SidebarBots
        items={[{ id: 'notes', name: 'Meeting notes', enabled, pendingCount: 1 }]}
        activeId="notes"
        onCreate={onCreate}
        onOpenChat={onOpenChat}
      />
    );
    const list = render(sidebar(false));
    expect(screen.queryByTestId('sidebar-bot-item-notes')).toBeNull();
    expect(
      within(screen.getByTestId('sidebar-bots-list')).getByTestId('sidebar-quick-bots-new'),
    ).toBeTruthy();
    list.rerender(sidebar(true));
    const row = screen.getByTestId('sidebar-bot-item-notes');
    expect(row.getAttribute('aria-current')).toBe('page');
    expect(within(row).getByText('1')).toBeTruthy();
    expect(
      within(screen.getByTestId('sidebar-bots-list')).queryByTestId('sidebar-quick-bots-new'),
    ).toBeNull();
    fireEvent.click(row);
    expect(onOpenChat).toHaveBeenCalledWith('notes');
    list.rerender(sidebar(false));
    expect(screen.queryByTestId('sidebar-bot-item-notes')).toBeNull();
  });

  it('opens creation without inserting a form or changing sidebar expansion', () => {
    const onOpenBotChat = vi.fn();
    const onCreateBot = vi.fn();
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
    expect(screen.queryByTestId('sidebar-bot-item-bot-disabled')).toBeNull();
    expect(screen.queryByText('已停用 Bot')).toBeNull();
    // Dual-line session row: latest preview text is shown below the bot name
    expect(screen.getByText('Sent 1 spreadsheet')).toBeTruthy();

    fireEvent.click(screen.getByTestId('sidebar-bot-item-bot-2'));
    expect(onOpenBotChat).toHaveBeenCalledWith('bot-2');

    fireEvent.click(screen.getByTestId('sidebar-quick-bots-new'));
    expect(onCreateBot).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('sidebar-bot-form')).toBeNull();
    expect(screen.getByTestId('sidebar-bots-list')).toBeTruthy();
    fireEvent.click(screen.getByTestId('sidebar-bots-toggle'));
    fireEvent.click(screen.getByTestId('sidebar-quick-bots-new'));
    expect(onCreateBot).toHaveBeenCalledTimes(2);
    expect(screen.queryByTestId('sidebar-bots-list')).toBeNull();
  });

  it('focuses the task and keeps the draft on repeated creation requests and failed saves', async () => {
    const ctrl = createMockController();
    vi.mocked(ctrl.createBot).mockRejectedValueOnce(new Error('offline'));
    const onBack = vi.fn();
    const page = (nonce: number) => (
      <BotsPage
        active
        controller={ctrl}
        onBack={onBack}
        routeTarget={{ mode: 'create', returnToChat: nonce === 1, nonce }}
      />
    );
    const { rerender } = render(page(1));
    const role = screen.getByTestId('bot-create-role') as HTMLTextAreaElement;
    expect(document.activeElement).toBe(role);
    fireEvent.change(role, { target: { value: 'Check acceptance criteria' } });
    const name = screen.getByTestId('bot-create-name') as HTMLInputElement;
    name.focus();
    fireEvent.change(name, { target: { value: 'PRD review' } });
    rerender(page(2));
    expect(document.activeElement).toBe(role);
    fireEvent.keyDown(role, { key: 'Escape', isComposing: true });
    fireEvent.keyDown(role, { key: 'Enter', ctrlKey: true, isComposing: true });
    expect(onBack).not.toHaveBeenCalled();
    expect(ctrl.createBot).not.toHaveBeenCalled();
    fireEvent.keyDown(role, { key: 'Enter', ctrlKey: true });
    expect((await screen.findByRole('alert')).textContent).toContain('offline');
    expect(name.value).toBe('PRD review');
    expect(role.value).toBe('Check acceptance criteria');
    fireEvent.click(screen.getByTestId('bot-create-submit'));
    await screen.findByTestId('bot-chat-panel');
    expect(ctrl.createBot).toHaveBeenCalledTimes(2);
  });

  it('returns to the original conversation when cancelling from the sidebar', () => {
    const ctrl = createMockController();
    const onBack = vi.fn();
    const onActiveBotChange = vi.fn();
    const props = { active: true, controller: ctrl, onBack, onActiveBotChange };
    const { rerender } = render(
      <BotsPage {...props} routeTarget={{ mode: 'create', returnToChat: true, nonce: 1 }} />,
    );
    fireEvent.keyDown(screen.getByTestId('bot-create-role'), { key: 'Escape' });
    expect(onBack).toHaveBeenCalledTimes(1);
    rerender(
      <BotsPage
        {...props}
        routeTarget={{ mode: 'studio', botId: 'bot-2', tab: 'chat', nonce: 2 }}
      />,
    );
    rerender(<BotsPage {...props} routeTarget={{ mode: 'create', nonce: 3 }} />);
    fireEvent.click(screen.getByRole('button', { name: /取消|Cancel/ }));
    expect(screen.getByTestId('bot-chat-panel')).toBeTruthy();
    expect(onActiveBotChange).toHaveBeenLastCalledWith('bot-2');
    expect(onBack).toHaveBeenCalledTimes(1);
    expect(ctrl.createBot).not.toHaveBeenCalled();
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

  it('does not lose terminal run replies when orderedRuns refreshes mid-batch', async () => {
    const ctrl = createMockController();
    const bot = ctrl.bots[0]!;
    const makeRun = (id: string, startedAt: number) => ({
      id,
      botId: bot.id!,
      status: 'completed' as const,
      triggerKind: 'manual' as const,
      triggerPayload: { kind: 'manual', payload: { message: `prompt ${id}` } },
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
      startedAt,
    });
    const makeDetail = (run: ReturnType<typeof makeRun>, reply: string) => ({
      run,
      checkpoints: [
        {
          runId: run.id,
          nodeId: 'n_reply',
          attempt: 1,
          status: 'completed' as const,
          output: { reply },
          startedAt: run.startedAt,
          durationMs: 10,
          tokensUsed: 5,
        },
      ],
    });
    const r1 = makeRun('run-1', 1000);
    const r2 = makeRun('run-2', 2000);
    const r3 = makeRun('run-3', 3000);

    let resolveSecond!: (d: ReturnType<typeof makeDetail>) => void;
    let r2Calls = 0;
    const onGetRunDetail = vi.fn((runId: string) => {
      if (runId === 'run-1') return Promise.resolve(makeDetail(r1, 'First reply preserved'));
      if (runId === 'run-2') {
        r2Calls += 1;
        if (r2Calls === 1) {
          return new Promise<ReturnType<typeof makeDetail>>((resolve) => {
            resolveSecond = resolve;
          });
        }
        return Promise.resolve(makeDetail(r2, 'Second reply'));
      }
      return Promise.resolve(makeDetail(r3, 'Third reply'));
    });

    const baseProps = {
      bot,
      inbox: [],
      busy: false,
      onSendMessage: vi.fn(async () => null),
      onGetRunDetail,
      onCancelRun: vi.fn(async () => {}),
      onResolveInbox: vi.fn(async () => {}),
      onInspectXRay: vi.fn(),
      onSwitchToDag: vi.fn(),
    };

    const { rerender } = render(<BotChatPanel {...baseProps} runs={[r1, r2]} />);

    // Wait until run-1 resolved and the first batch is awaiting run-2
    await waitFor(() => {
      expect(r2Calls).toBe(1);
    });

    // Trigger list refresh before run-2 resolves, tearing down the first batch effect
    rerender(<BotChatPanel {...baseProps} runs={[r1, r2, r3]} />);
    resolveSecond(makeDetail(r2, 'Second reply'));

    await waitFor(() => {
      expect(screen.getByText('First reply preserved')).toBeTruthy();
      expect(screen.getByText('Second reply')).toBeTruthy();
      expect(screen.getByText('Third reply')).toBeTruthy();
    });
  });

  it('allows switching between auto-discover and pinned project in Bot Details drawer', async () => {
    __setProjectsForTest([
      {
        id: 'p_nomi',
        name: 'nomi-ai',
        primary: '/Users/dev/self/nomi-ai',
        folders: [],
        createdAt: 1,
        updatedAt: 1,
      },
    ]);
    try {
      const ctrl = createMockController();
      render(
        <BotsPage
          active
          controller={ctrl}
          routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
        />,
      );

      fireEvent.click(screen.getByTestId('bot-details-toggle'));
      const sel = screen.getByTestId('bot-details-project-select') as HTMLSelectElement;
      expect(sel.value).toBe('');
      expect(screen.getByTestId('bot-details-project-hint').textContent).toContain('1');

      fireEvent.change(sel, { target: { value: 'p_nomi' } });
      expect(screen.getByTestId('bot-details-project-hint').textContent).toBe(
        '/Users/dev/self/nomi-ai',
      );
      fireEvent.click(screen.getByTestId('bot-details-save'));

      await waitFor(() => {
        expect(ctrl.updateBot).toHaveBeenCalledWith(
          expect.objectContaining({
            id: 'bot-1',
            capabilities: expect.objectContaining({ projectId: 'p_nomi' }),
          }),
        );
      });

      // 切换回自动发现全部项目
      fireEvent.change(screen.getByTestId('bot-details-project-select'), {
        target: { value: '' },
      });
      fireEvent.click(screen.getByTestId('bot-details-save'));

      await waitFor(() => {
        const lastCall = (ctrl.updateBot as ReturnType<typeof vi.fn>).mock.calls.at(-1)?.[0];
        expect(lastCall.capabilities.projectId).toBeUndefined();
      });
    } finally {
      __setProjectsForTest([]);
    }
  });

  it('tracks BotRunsPanel browser activity and phase badges from assist events and clears on close', () => {
    const listeners = new Map<string, (event: unknown) => void>();
    const prevTransport = mockApi.hasTransport.getMockImplementation();
    const prevOn = mockApi.on.getMockImplementation();
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.on.mockImplementation((name: string, fn: (event: unknown) => void) => {
      listeners.set(name, fn);
      return () => listeners.delete(name);
    });
    try {
      const { container, unmount } = render(
        <BotRunsPanel
          runs={[
            {
              id: 'run-browser-1',
              botId: 'bot-1',
              status: 'running',
              triggerKind: 'manual',
              startedAt: 1,
            },
          ]}
          busy={false}
          onOpenConnectors={vi.fn()}
          onOpenSettings={vi.fn()}
          onSwitchToDag={vi.fn()}
          onInspectXRay={vi.fn()}
          onCancelRun={vi.fn()}
        />,
      );
      const emit = (payload: Record<string, unknown>) =>
        act(() => {
          listeners.get('browserWindow.assist')?.(payload);
        });

      emit({ id: 'tab-1', action: 'state', phase: 'reading', runId: 'run-browser-1' });
      expect(container.querySelector('[data-agent-phase="reading"]')).toBeTruthy();
      expect(screen.getByRole('status').textContent).toMatch(
        /browser-agent-active|background|后台/,
      );

      emit({
        id: 'tab-1',
        action: 'handoff',
        request: '11111111-1111-4111-8111-111111111111',
        runId: 'run-browser-1',
        site: 'example.com',
      });
      expect(container.querySelector('[data-agent-phase="handoff"]')).toBeTruthy();

      emit({ id: 'tab-1', action: 'close', runId: 'run-browser-1' });
      expect(container.querySelector('[data-agent-phase]')).toBeNull();
      expect(screen.queryByRole('status')).toBeNull();
      unmount();
    } finally {
      if (prevTransport) mockApi.hasTransport.mockImplementation(prevTransport);
      else mockApi.hasTransport.mockReturnValue(false);
      if (prevOn) mockApi.on.mockImplementation(prevOn);
      else mockApi.on.mockImplementation(() => () => {});
    }
  });

  it('renders live bots.runStream tool trace and settled checkpoint trace + Markdown in BotChatPanel', async () => {
    const listeners = new Map<string, (event: unknown) => void>();
    const prevTransport = mockApi.hasTransport.getMockImplementation();
    const prevOn = mockApi.on.getMockImplementation();
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.on.mockImplementation((name: string, fn: (event: unknown) => void) => {
      listeners.set(name, fn);
      return () => listeners.delete(name);
    });
    try {
      const bot = {
        id: 'bot-stream-1',
        name: 'Stream Bot',
        enabled: true,
        triggers: [],
        schedulePolicy: { mode: 'serial' },
        playbook: {
          schemaVersion: 1,
          nodes: [
            { id: 'n_reply', type: 'llm' as const, label: 'Reply', position: { x: 0, y: 0 } },
          ],
          edges: [],
        },
        capabilities: {},
        budget: {},
      };
      const runningRun = {
        id: 'run-stream-1',
        botId: 'bot-stream-1',
        status: 'running',
        triggerKind: 'manual',
        triggerPayload: { message: 'Check release readiness' },
        hopCount: 0,
        taintedFromExternal: false,
        usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
        startedAt: 1000,
      };
      const completedRun = { ...runningRun, status: 'completed', finishedAt: 2000 };
      const onGetDetail = vi.fn(async () => ({
        run: completedRun,
        checkpoints: [
          {
            runId: 'run-stream-1',
            nodeId: 'n_reply',
            attempt: 1,
            status: 'completed',
            output: 'Release is **ready**.',
            trace: [
              {
                type: 'tool',
                id: 'tc-1',
                name: 'workspace_run',
                status: 'start',
                input: '{"command":"pnpm test"}',
                at: 1100,
                textAt: 0,
              },
              {
                type: 'tool',
                id: 'tc-1',
                name: 'workspace_run',
                status: 'done',
                input: '{"command":"pnpm test"}',
                output: 'PASS',
                at: 1500,
                textAt: 0,
              },
            ],
            startedAt: 1000,
            finishedAt: 2000,
            durationMs: 1000,
            tokensUsed: 42,
          },
        ],
      }));
      const baseProps = {
        bot,
        inbox: [],
        busy: false,
        onSendMessage: vi.fn(async () => null),
        onGetRunDetail: onGetDetail,
        onCancelRun: vi.fn(async () => {}),
        onResolveInbox: vi.fn(async () => {}),
        onInspectXRay: vi.fn(),
        onSwitchToDag: vi.fn(),
      };
      const { rerender, container } = render(<BotChatPanel {...baseProps} runs={[runningRun]} />);

      act(() => {
        const emit = listeners.get('bots.runStream');
        emit?.({
          runId: 'run-stream-1',
          botId: 'bot-stream-1',
          nodeId: 'n_reply',
          kind: 'trace',
          event: {
            type: 'tool',
            id: 'tc-live-1',
            name: 'workspace_run',
            status: 'start',
            input: '{"command":"pnpm format:check"}',
            at: 1100,
            textAt: 0,
          },
        });
        emit?.({
          runId: 'run-stream-1',
          botId: 'bot-stream-1',
          nodeId: 'n_reply',
          kind: 'delta',
          text: 'Checking **format**',
        });
      });

      const stepsBar = container.querySelector('[data-testid="minimal-steps"]');
      expect(stepsBar).toBeTruthy();
      const cancelBtn = screen.getByTestId('bot-cancel-run');
      expect(stepsBar?.contains(cancelBtn)).toBe(true);
      expect(cancelBtn.textContent).toBe('');
      expect(cancelBtn.getAttribute('aria-label')).toBeTruthy();
      fireEvent.click(cancelBtn);
      expect(baseProps.onCancelRun).toHaveBeenCalledWith('run-stream-1');
      expect(stepsBar?.getAttribute('data-open')).toBe('false');

      // Finish the live tool call so minimal mode shows the streamed reply segment below steps.
      act(() => {
        listeners.get('bots.runStream')?.({
          runId: 'run-stream-1',
          botId: 'bot-stream-1',
          nodeId: 'n_reply',
          kind: 'trace',
          event: {
            type: 'tool',
            id: 'tc-live-1',
            name: 'workspace_run',
            status: 'done',
            input: '{"command":"pnpm format:check"}',
            output: 'OK',
            at: 1200,
            textAt: 0,
          },
        });
      });

      await waitFor(() => {
        expect(container.querySelector('[data-testid="conv-segment"] strong')?.textContent).toBe(
          'format',
        );
      });

      rerender(<BotChatPanel {...baseProps} runs={[completedRun]} />);
      await waitFor(() => {
        expect(container.querySelector('[data-testid="conv-segment"] strong')?.textContent).toBe(
          'ready',
        );
      });
      expect(container.querySelector('[data-testid="minimal-steps"]')).toBeTruthy();
      expect(screen.queryByTestId('bot-cancel-run')).toBeNull();
    } finally {
      if (prevTransport) mockApi.hasTransport.mockImplementation(prevTransport);
      else mockApi.hasTransport.mockReturnValue(false);
      if (prevOn) mockApi.on.mockImplementation(prevOn);
      else mockApi.on.mockImplementation(() => () => {});
    }
  });

  it('docks DesktopConfirmDock inside BotChatPanel above composer when on chat tab', async () => {
    const listeners = new Map<string, (event: unknown) => void>();
    const prevTransport = mockApi.hasTransport.getMockImplementation();
    const prevOn = mockApi.on.getMockImplementation();
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.on.mockImplementation((name: string, fn: (event: unknown) => void) => {
      listeners.set(name, fn);
      return () => listeners.delete(name);
    });
    try {
      const ctrl = createMockController();
      render(
        <BotsPage
          active
          controller={ctrl}
          routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
        />,
      );

      act(() => {
        listeners.get('desktop.confirmRequest')?.({
          id: 'cfm-bot-1',
          kind: 'tool',
          tool: 'workspace_run',
          danger: 'write',
          summary: 'Run git push?',
          argsJson: '{"command":"git push"}',
          dialog: false,
          rememberable: false,
          reason: 'policy',
          expiresAt: Date.now() + 60_000,
        });
      });

      const chatPanel = await screen.findByTestId('bot-chat-panel');
      const card = await screen.findByTestId('desktop-confirm-card');
      const input = screen.getByTestId('bot-chat-input');
      expect(chatPanel.contains(card)).toBe(true);
      expect(Boolean(card.compareDocumentPosition(input) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(
        true,
      );
    } finally {
      if (prevTransport) mockApi.hasTransport.mockImplementation(prevTransport);
      else mockApi.hasTransport.mockReturnValue(false);
      if (prevOn) mockApi.on.mockImplementation(prevOn);
      else mockApi.on.mockImplementation(() => () => {});
    }
  });

  it('shows running animation and spinner on SidebarBots when bot.running is true', () => {
    const { rerender } = render(
      <SidebarBots
        items={[
          { id: 'b-run', name: 'Release Bot', enabled: true, pendingCount: 0, running: true },
        ]}
        activeId="b-run"
        onCreate={vi.fn()}
      />,
    );
    const row = screen.getByTestId('sidebar-bot-item-b-run');
    expect(row.getAttribute('data-running')).toBe('true');
    expect(screen.getByTestId('sidebar-bot-running-b-run').getAttribute('role')).toBe('status');

    rerender(
      <SidebarBots
        items={[
          { id: 'b-run', name: 'Release Bot', enabled: true, pendingCount: 0, running: false },
        ]}
        activeId="b-run"
        onCreate={vi.fn()}
      />,
    );
    expect(screen.getByTestId('sidebar-bot-item-b-run').getAttribute('data-running')).toBeNull();
    expect(screen.queryByTestId('sidebar-bot-running-b-run')).toBeNull();
  });

  it('renders dual-line subtitle priority, header count, collapsed badges, and hover quick actions', () => {
    const onOpenChat = vi.fn();
    const onOpenWorkflow = vi.fn();
    const onStopRun = vi.fn();
    const items = [
      {
        id: 'b-run',
        name: 'Release Bot',
        enabled: true,
        pendingCount: 0,
        running: true,
        activeRunId: 'run-42',
        preview: 'Old preview',
        description: 'Handles releases',
      },
      {
        id: 'b-wait',
        name: 'Review Bot',
        enabled: true,
        pendingCount: 2,
        running: false,
        preview: 'Waiting review preview',
        description: 'Code reviewer',
      },
      {
        id: 'b-prev',
        name: 'Notes Bot',
        enabled: true,
        pendingCount: 0,
        running: false,
        preview: 'Latest meeting summary',
        description: 'Meeting notes helper',
      },
      {
        id: 'b-desc',
        name: 'Digest Bot',
        enabled: true,
        pendingCount: 0,
        running: false,
        description: 'Daily digest helper',
      },
      {
        id: 'b-empty',
        name: 'Fresh Bot',
        enabled: true,
        pendingCount: 0,
        running: false,
      },
      {
        id: 'b-off',
        name: 'Disabled Bot',
        enabled: false,
        pendingCount: 5,
        running: true,
      },
    ];
    const { rerender } = render(
      <SidebarBots
        items={items}
        activeId="b-prev"
        onOpenChat={onOpenChat}
        onOpenWorkflow={onOpenWorkflow}
        onStopRun={onStopRun}
        onCreate={vi.fn()}
      />,
    );

    expect(screen.getByTestId('sidebar-bots-count').textContent).toBe('5');
    expect(screen.queryByTestId('sidebar-bots-collapsed-pending')).toBeNull();
    expect(screen.queryByTestId('sidebar-bots-collapsed-running')).toBeNull();

    // Subtitle priority: running > awaiting approval > preview > description > fallback
    expect(screen.getByTestId('sidebar-bot-item-b-run').textContent).toContain('正在执行流程...');
    expect(screen.getByTestId('sidebar-bot-item-b-wait').textContent).toContain('待审批');
    expect(screen.getByTestId('sidebar-bot-item-b-prev').textContent).toContain(
      'Latest meeting summary',
    );
    expect(screen.getByTestId('sidebar-bot-item-b-desc').textContent).toContain(
      'Daily digest helper',
    );
    expect(screen.getByTestId('sidebar-bot-item-b-empty').textContent).toContain('点击开始对话...');

    // Avatar inside sidebar row does not render a conflicting corner badge or bounce animation
    const runRow = screen.getByTestId('sidebar-bot-item-b-run');
    expect(runRow.querySelector('[class*="badgeRunning"]')).toBeNull();
    expect(runRow.querySelector('[class*="badgePending"]')).toBeNull();
    expect(runRow.querySelector('[class*="runningAnim"]')).toBeNull();

    // Hover quick actions: sibling buttons, no native title on icon buttons, do not trigger onOpenChat
    const stopBtn = screen.getByTestId('sidebar-bot-stop-b-run');
    const workflowBtn = screen.getByTestId('sidebar-bot-workflow-b-run');
    expect(stopBtn.getAttribute('title')).toBeNull();
    expect(workflowBtn.getAttribute('title')).toBeNull();
    expect(screen.queryByTestId('sidebar-bot-stop-b-wait')).toBeNull();
    expect(runRow.contains(stopBtn)).toBe(false);
    expect(runRow.contains(workflowBtn)).toBe(false);

    fireEvent.click(stopBtn);
    expect(onStopRun).toHaveBeenCalledWith('b-run', 'run-42');
    expect(onOpenChat).not.toHaveBeenCalled();

    fireEvent.click(workflowBtn);
    expect(onOpenWorkflow).toHaveBeenCalledWith('b-run');
    expect(onOpenChat).not.toHaveBeenCalled();

    // Collapsed header shows total pending count (disabled bot's pending is excluded)
    fireEvent.click(screen.getByTestId('sidebar-bots-toggle'));
    expect(screen.queryByTestId('sidebar-bots-list')).toBeNull();
    expect(screen.getByTestId('sidebar-bots-collapsed-pending').textContent).toBe('2');
    expect(screen.queryByTestId('sidebar-bots-collapsed-running')).toBeNull();

    // When no pending approvals remain, collapsed header shows running dot instead
    rerender(
      <SidebarBots
        items={[
          { id: 'b-run', name: 'Release Bot', enabled: true, pendingCount: 0, running: true },
        ]}
        onCreate={vi.fn()}
      />,
    );
    expect(screen.queryByTestId('sidebar-bots-collapsed-pending')).toBeNull();
    expect(screen.getByTestId('sidebar-bots-collapsed-running').getAttribute('role')).toBe(
      'status',
    );
  });

  it('revokes an extra folder for the selected workflow only', async () => {
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.bots.listManualScopes.mockResolvedValueOnce([
      { workflowId: 'primary', path: '/shared' },
      { workflowId: 'report', path: '/shared' },
    ]);
    const ctrl = createMockController();
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    const revoke = await screen.findByRole('button', { name: /撤销.*主流程.*shared/ });
    fireEvent.click(revoke);
    await waitFor(() => expect(screen.getAllByText('/shared')).toHaveLength(1));
    expect(mockApi.bots.revokeManualScope).toHaveBeenCalledWith({
      botId: 'bot-1',
      workflowId: 'primary',
      path: '/shared',
    });
    expect(ctrl.updateBot).not.toHaveBeenCalled();
  });

  it('updates useBotsHost sidebarBots running flag live on bots.runUpdated', async () => {
    const listeners = new Map<string, (event: unknown) => void>();
    const prevTransport = mockApi.hasTransport.getMockImplementation();
    const prevOn = mockApi.on.getMockImplementation();
    const prevList = mockApi.bots.list.getMockImplementation();
    const prevRuns = mockApi.bots.listActiveRuns.getMockImplementation();
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.on.mockImplementation((name: string, fn: (event: unknown) => void) => {
      listeners.set(name, fn);
      return () => listeners.delete(name);
    });
    mockApi.bots.list.mockResolvedValue([
      {
        id: 'b-live',
        name: 'Live Bot',
        enabled: true,
        triggers: [],
        schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
        playbook: { schemaVersion: 1, nodes: [], edges: [] },
        capabilities: {},
        budget: {},
      },
    ]);
    let snapshot!: (rows: unknown[]) => void;
    mockApi.bots.listActiveRuns.mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          snapshot = resolve;
        }),
    );
    try {
      const HostProbe: React.FC = () => {
        const host = useBotsHost(false);
        return (
          <SidebarBots items={host.sidebarBots} onStopRun={host.cancelBotRun} onCreate={vi.fn()} />
        );
      };
      render(<HostProbe />);
      await screen.findByTestId('sidebar-bot-item-b-live');
      expect(screen.queryByTestId('sidebar-bot-running-b-live')).toBeNull();

      act(() => {
        listeners.get('bots.runUpdated')?.({
          id: 'r-live-1',
          botId: 'b-live',
          status: 'running',
        });
      });
      expect(screen.getByTestId('sidebar-bot-running-b-live')).toBeTruthy();
      await act(async () => snapshot([{ id: 'q', botId: 'b-live', status: 'queued' }]));
      const choose = screen.getByTestId('sidebar-bot-stop-b-live');
      expect(choose.getAttribute('aria-label')).toBe('选择要中止的运行');
      fireEvent.click(choose);
      expect(mockApi.bots.cancelRun).not.toHaveBeenCalled();
      act(() =>
        listeners.get('bots.runUpdated')?.({ id: 'q', botId: 'b-live', status: 'cancelled' }),
      );
      fireEvent.click(screen.getByTestId('sidebar-bot-stop-b-live'));
      expect(mockApi.bots.cancelRun).toHaveBeenCalledWith({ id: 'r-live-1', onlyActive: true });

      act(() => {
        listeners.get('bots.runUpdated')?.({
          id: 'r-live-1',
          botId: 'b-live',
          status: 'completed',
        });
      });
      expect(screen.queryByTestId('sidebar-bot-running-b-live')).toBeNull();
    } finally {
      if (prevTransport) mockApi.hasTransport.mockImplementation(prevTransport);
      else mockApi.hasTransport.mockReturnValue(false);
      if (prevOn) mockApi.on.mockImplementation(prevOn);
      else mockApi.on.mockImplementation(() => () => {});
      if (prevList) mockApi.bots.list.mockImplementation(prevList);
      else mockApi.bots.list.mockResolvedValue([]);
      if (prevRuns) mockApi.bots.listActiveRuns.mockImplementation(prevRuns);
      else mockApi.bots.listActiveRuns.mockResolvedValue([]);
    }
  });

  it('expands and collapses Bot details drawer with persisted state', () => {
    window.localStorage.removeItem('nomi.bots.drawer.expanded.v1');
    const ctrl = createMockController();
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-1', tab: 'chat', nonce: 1 }}
      />,
    );

    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    const drawer = screen.getByTestId('bot-details-drawer');
    expect(drawer.getAttribute('data-expanded')).toBeNull();

    fireEvent.click(screen.getByTestId('bot-details-expand-toggle'));
    expect(drawer.getAttribute('data-expanded')).toBe('true');
    expect(window.localStorage.getItem('nomi.bots.drawer.expanded.v1')).toBe('1');

    fireEvent.click(screen.getByTestId('bot-details-expand-toggle'));
    expect(drawer.getAttribute('data-expanded')).toBeNull();
    expect(window.localStorage.getItem('nomi.bots.drawer.expanded.v1')).toBe('0');
  });

  it('reads, applies, and persists CLI runtime base and model in Bot details drawer', async () => {
    const baseBot = {
      id: 'bot-rt',
      name: 'Runtime Bot',
      enabled: true,
      triggers: [{ id: 't1', kind: 'manual', enabled: true }],
      schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
      playbook: {
        schemaVersion: 1,
        nodes: [
          {
            id: 'n_trigger',
            type: 'trigger',
            label: 'Trigger',
            position: { x: 80, y: 140 },
            config: { kind: 'manual' },
          },
          {
            id: 'n_reply',
            type: 'llm',
            label: 'Reply',
            position: { x: 380, y: 140 },
            config: {
              system: 'Be concise.',
              prompt: 'Reply',
              model: 'openai/gpt-5',
            },
          },
        ],
        edges: [{ id: 'e1', from: 'n_trigger', to: 'n_reply' }],
      },
      capabilities: { delegation: false },
      budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
    };

    expect(readBotRuntime(baseBot)).toEqual({ kind: 'nomi', modelRef: 'openai/gpt-5' });

    const cliBot = applyBotRuntime(baseBot, {
      kind: 'cli',
      cli: 'claude',
      source: 'thirdParty',
      model: 'anthropic/claude-sonnet-4-6',
      reasoningEffort: 'high',
    });
    expect(cliBot.playbook.nodes[1].type).toBe('agent');
    expect(cliBot.playbook.nodes[1].config).toMatchObject({
      driver: 'claude',
      agentId: 'claude',
      source: 'thirdParty',
      model: 'anthropic/claude-sonnet-4-6',
      reasoningEffort: 'high',
      brief: 'Be concise.\n\n{{ trigger.payload.message }}',
      worktree: false,
    });
    expect(cliBot.capabilities.allowedCustomAgents).toEqual(['claude']);
    expect(cliBot.capabilities.delegation).toBe(true);
    expect(readBotRuntime(cliBot)).toEqual({
      kind: 'cli',
      cli: 'claude',
      source: 'thirdParty',
      model: 'anthropic/claude-sonnet-4-6',
      reasoningEffort: 'high',
    });

    const backToNomi = applyBotRuntime(cliBot, { kind: 'nomi', modelRef: 'openai/gpt-5-mini' });
    expect(backToNomi.playbook.nodes[1].type).toBe('llm');
    expect(backToNomi.playbook.nodes[1].config).toMatchObject({
      system: 'Be concise.',
      model: 'openai/gpt-5-mini',
    });
    expect(backToNomi.capabilities.allowedCustomAgents).toBeUndefined();

    const ctrl = { ...createMockController(), bots: [baseBot] };
    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-rt', tab: 'chat', nonce: 1 }}
      />,
    );
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    fireEvent.click(screen.getByTestId('bot-details-runtime-picker'));
    const cliList = within(screen.getByTestId('runner-picker-clis'));
    fireEvent.click(cliList.getByTestId('runner-picker-cli-cursor'));
    fireEvent.click(screen.getByTestId('runner-picker-confirm'));
    fireEvent.click(screen.getByTestId('bot-details-save'));

    await waitFor(() => {
      expect(ctrl.updateBot).toHaveBeenCalledWith(
        expect.objectContaining({
          id: 'bot-rt',
          playbook: expect.objectContaining({
            nodes: expect.arrayContaining([
              expect.objectContaining({
                id: 'n_reply',
                type: 'agent',
                config: expect.objectContaining({
                  driver: 'cursor',
                  agentId: 'cursor',
                }),
              }),
            ]),
          }),
          capabilities: expect.objectContaining({
            allowedCustomAgents: ['cursor'],
            delegation: true,
          }),
        }),
      );
    });
  });

  it('hides stale Bot 1 snapshot name, formats duration cleanly, and estimates zero historical tokens', async () => {
    const renamedBot = {
      id: 'bot-pub',
      name: '发布助手',
      enabled: true,
      triggers: [{ id: 't1', kind: 'manual', enabled: true }],
      schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
      playbook: {
        schemaVersion: 1,
        nodes: [
          {
            id: 'n_trigger',
            type: 'trigger',
            label: 'Trigger',
            position: { x: 80, y: 140 },
            config: { kind: 'manual' },
          },
          {
            id: 'n_reply',
            type: 'llm',
            label: 'Reply',
            position: { x: 380, y: 140 },
            config: { prompt: 'Reply' },
          },
        ],
        edges: [{ id: 'e1', from: 'n_trigger', to: 'n_reply' }],
      },
      capabilities: {},
      budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
    };
    const run = {
      id: 'run-meta-1',
      botId: 'bot-pub',
      workflowName: 'Bot 1',
      status: 'completed',
      triggerKind: 'manual',
      triggerPayload: { message: '帮我审查发布能力' },
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
      startedAt: 1000,
      finishedAt: 121016,
    };
    const ctrl = {
      ...createMockController(),
      bots: [renamedBot],
      runs: [run],
      getRunDetail: vi.fn(async () => ({
        run,
        checkpoints: [
          {
            runId: 'run-meta-1',
            nodeId: 'n_trigger',
            attempt: 1,
            status: 'completed',
            startedAt: 1000,
            durationMs: 1,
            tokensUsed: 0,
            input: { message: '帮我审查发布能力' },
            output: { message: '帮我审查发布能力' },
          },
          {
            runId: 'run-meta-1',
            nodeId: 'n_reply',
            attempt: 1,
            status: 'completed',
            startedAt: 1001,
            durationMs: 120015,
            tokensUsed: 0,
            output: '工作区干净，HEAD 与记录一致。',
          },
        ],
      })),
    };

    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-pub', tab: 'chat', nonce: 1 }}
      />,
    );

    const turn = await screen.findByTestId('bot-chat-turn-run-meta-1');
    await waitFor(() => {
      expect(turn.textContent).toContain('2m 0s');
    });
    expect(turn.textContent).not.toContain('Bot 1');
    expect(turn.textContent).not.toContain('2 步');
    expect(turn.textContent).not.toMatch(/\b0 tokens\b/);
    expect(turn.textContent).toMatch(/~[1-9]\d*\s+tokens/);
  });

  it('anchors resumed running timer to activeStartedAt and hydrates live trace with seq replay', async () => {
    const listeners = new Map<string, (event: unknown) => void>();
    const prevTransport = mockApi.hasTransport.getMockImplementation();
    const prevOn = mockApi.on.getMockImplementation();
    mockApi.hasTransport.mockReturnValue(true);
    mockApi.on.mockImplementation((name: string, fn: (event: unknown) => void) => {
      listeners.set(name, fn);
      return () => listeners.delete(name);
    });
    try {
      const now = Date.now();
      const longAgo = now - 645 * 60_000;
      const resumedAt = now - 15_000;

      const settledDur = computeRunDurationMs(
        {
          id: 'run-settled-dur',
          botId: 'bot-resume',
          status: 'completed',
          triggerKind: 'manual',
          hopCount: 0,
          taintedFromExternal: false,
          usage: { inputTokens: 1, outputTokens: 1, totalTokens: 2, costUsd: 0 },
          startedAt: longAgo,
          finishedAt: now,
        },
        [
          {
            runId: 'run-settled-dur',
            nodeId: 'n_reply',
            attempt: 2,
            status: 'completed',
            startedAt: now - 12_000,
            durationMs: 12_000,
            tokensUsed: 2,
          },
        ],
      );
      expect(settledDur).toBe(12_000);

      let resolveDetail: (value: unknown) => void = () => {};
      const detailPromise = new Promise((res) => {
        resolveDetail = res;
      });
      const bot = {
        id: 'bot-resume',
        name: '发布助手',
        enabled: true,
        triggers: [],
        schedulePolicy: { mode: 'serial' },
        budget: { maxStepsPerRun: 10, maxLoopIterations: 3, maxHops: 3 },
        capabilities: { allowedTools: [] },
        playbook: {
          schemaVersion: 1,
          nodes: [
            { id: 'n_trigger', type: 'trigger', label: '触发器', position: { x: 0, y: 0 } },
            { id: 'n_reply', type: 'llm', label: '智能回复', position: { x: 200, y: 0 } },
          ],
          edges: [{ id: 'e1', source: 'n_trigger', target: 'n_reply' }],
        },
      } as unknown as React.ComponentProps<typeof BotChatPanel>['bot'];

      const runningRun = {
        id: 'run-resume-1',
        botId: 'bot-resume',
        status: 'running',
        triggerKind: 'manual',
        triggerPayload: { message: '继续审查' },
        hopCount: 0,
        taintedFromExternal: false,
        usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
        startedAt: longAgo,
        activeStartedAt: resumedAt,
      } as unknown as React.ComponentProps<typeof BotChatPanel>['runs'][number];

      const { container } = render(
        <BotChatPanel
          bot={bot}
          runs={[runningRun]}
          inbox={[]}
          busy={false}
          onSendMessage={vi.fn(async () => null)}
          onGetRunDetail={vi.fn(
            () => detailPromise as ReturnType<BotsDataController['getRunDetail']>,
          )}
          onCancelRun={vi.fn(async () => {})}
          onResolveInbox={vi.fn(async () => {})}
          onInspectXRay={vi.fn()}
          onSwitchToDag={vi.fn()}
        />,
      );

      // WebSocket event seq=11 arrives before initial getRunDetail snapshot (seq=10) resolves.
      act(() => {
        listeners.get('bots.runStream')?.({
          runId: 'run-resume-1',
          botId: 'bot-resume',
          nodeId: 'n_reply',
          seq: 11,
          kind: 'delta',
          offset: '继续按计划推进，'.length,
          text: '已完成版本号核查。',
        });
      });

      act(() => {
        resolveDetail({
          run: runningRun,
          checkpoints: [
            {
              runId: 'run-resume-1',
              nodeId: 'n_trigger',
              attempt: 1,
              status: 'completed',
              startedAt: longAgo,
              durationMs: 1,
              tokensUsed: 0,
            },
            {
              runId: 'run-resume-1',
              nodeId: 'n_reply',
              attempt: 2,
              status: 'running',
              startedAt: resumedAt,
              durationMs: 0,
              tokensUsed: 0,
            },
          ],
          live: {
            nodeId: 'n_reply',
            seq: 10,
            text: '继续按计划推进，',
            thinking: false,
            startedAt: resumedAt,
            trace: [
              {
                type: 'tool',
                id: 'tc-hist-1',
                name: 'workspace_run',
                status: 'done',
                input: '{"command":"git status"}',
                output: 'clean',
                at: resumedAt,
                textAt: 0,
              },
            ],
          },
        });
      });

      await waitFor(() => {
        const text = container.textContent ?? '';
        expect(text).toContain('继续按计划推进，已完成版本号核查。');
      });
      const turn = screen.getByTestId('bot-chat-turn-run-resume-1');
      expect(turn.textContent).not.toContain('645m');
      expect(turn.textContent).toMatch(/\b1[4-9]s\b/);
      expect(container.querySelector('[data-testid="minimal-steps"]')).toBeTruthy();
    } finally {
      if (prevTransport) mockApi.hasTransport.mockImplementation(prevTransport);
      else mockApi.hasTransport.mockReturnValue(false);
      if (prevOn) mockApi.on.mockImplementation(prevOn);
      else mockApi.on.mockImplementation(() => () => {});
    }
  });

  it('shows retry conflict feedback, keep_branch/discard actions, and waiting draft reply', async () => {
    const onResolve = vi.fn(async () => {});
    const conflictItem = {
      id: 'inb-conflict-1',
      botId: 'bot-pub',
      runId: 'run-conflict-1',
      nodeId: 'n_reply',
      title: '隔离工作区修改确认（nomi）',
      targetAction: 'bot.multi_project_review',
      status: 'pending',
      provenance: {
        triggerKind: 'manual',
        summary: '主目录存在未提交改动或未绑定单一项目',
        tainted: false,
      },
      impactDiff: {
        aggregateStatus: 'partially_applied',
        retryAttempts: 3,
        projects: [
          {
            projectId: 'p1',
            projectName: 'nomi',
            baseBranch: 'release/2.6.5',
            branchName: 'bot/956ff450/nomi',
            status: 'conflict_preserved',
            changedFiles: ['.tmpcl.md'],
            changedFileCount: 1,
            conflictMsg: 'main repo HEAD moved (a6654c71 -> 3194d1f6)',
          },
        ],
      },
      allowedActions: ['approve', 'reject_with_feedback', 'abort'],
      createdAt: 1000,
    };

    const bot = {
      id: 'bot-pub',
      name: '发布助手',
      enabled: true,
      triggers: [],
      schedulePolicy: { mode: 'serial' },
      budget: { maxStepsPerRun: 10, maxLoopIterations: 3, maxHops: 3 },
      capabilities: { allowedTools: [] },
      playbook: {
        schemaVersion: 1,
        nodes: [
          { id: 'n_trigger', type: 'trigger', label: '触发器', position: { x: 0, y: 0 } },
          { id: 'n_reply', type: 'llm', label: '智能回复', position: { x: 200, y: 0 } },
        ],
        edges: [{ id: 'e1', source: 'n_trigger', target: 'n_reply' }],
      },
    } as unknown as React.ComponentProps<typeof BotChatPanel>['bot'];

    const waitingRun = {
      id: 'run-conflict-1',
      botId: 'bot-pub',
      status: 'waiting_approval',
      triggerKind: 'manual',
      triggerPayload: { message: '继续审查' },
      hopCount: 0,
      taintedFromExternal: false,
      usage: { inputTokens: 10, outputTokens: 20, totalTokens: 30, costUsd: 0 },
      startedAt: 1000,
    } as unknown as React.ComponentProps<typeof BotChatPanel>['runs'][number];

    render(
      <BotChatPanel
        bot={bot}
        runs={[waitingRun]}
        inbox={[conflictItem]}
        busy={false}
        onSendMessage={vi.fn(async () => null)}
        onGetRunDetail={vi.fn(async () => ({
          run: waitingRun,
          checkpoints: [
            {
              runId: 'run-conflict-1',
              nodeId: 'n_reply',
              attempt: 2,
              status: 'waiting_approval',
              startedAt: 1001,
              durationMs: 4200,
              tokensUsed: 30,
              output: '已完成发布能力审查：暂不建议直接发版。',
            },
          ],
        }))}
        onCancelRun={vi.fn(async () => {})}
        onResolveInbox={onResolve}
        onInspectXRay={vi.fn()}
        onSwitchToDag={vi.fn()}
      />,
    );

    const feedback = await screen.findByTestId('multi-project-retry-feedback');
    expect(feedback.textContent).toBeTruthy();
    if (feedback.textContent !== 'ui.bots.multi-project-retry-still-conflicted') {
      expect(feedback.textContent).toContain('2');
    }
    await waitFor(() => {
      expect(screen.getByTestId('bot-chat-turn-run-conflict-1').textContent).toContain(
        '已完成发布能力审查：暂不建议直接发版。',
      );
    });

    fireEvent.click(screen.getByTestId('multi-project-keep-branch'));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('inb-conflict-1', {
        action: 'approve',
        payload: { mode: 'keep_branch' },
      });
      expect(screen.getByTestId('multi-project-retry-apply').hasAttribute('disabled')).toBe(false);
    });

    fireEvent.click(screen.getByTestId('multi-project-retry-apply'));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('inb-conflict-1', { action: 'approve' });
      expect(screen.getByTestId('multi-project-skip-apply').hasAttribute('disabled')).toBe(false);
    });

    fireEvent.click(screen.getByTestId('multi-project-skip-apply'));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('inb-conflict-1', {
        action: 'approve',
        payload: { mode: 'discard' },
      });
    });
  });

  it('auto-repairs a trigger-only Bot before sending a chat message', async () => {
    const ctrl = createMockController();
    const triggerOnlyBot: BotsDataController['bots'][number] = {
      ...ctrl.bots[0]!,
      id: 'bot-trigger-only',
      name: '小熊饼干',
      enabled: true,
      playbook: {
        schemaVersion: 1,
        nodes: [
          {
            id: 'n_trigger',
            type: 'trigger',
            label: '触发器',
            position: { x: 80, y: 140 },
            config: { kind: 'manual' },
          },
        ],
        edges: [],
      },
    };
    ctrl.bots = [triggerOnlyBot];
    ctrl.updateBot = vi.fn(async (next) => {
      ctrl.bots = [next];
      return next;
    });
    ctrl.triggerManual = vi.fn(async (botId, payload) => ({
      id: 'run-repaired-1',
      botId,
      status: 'queued',
      triggerKind: 'manual',
      triggerPayload: payload,
      startedAt: Date.now(),
      usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
    }));

    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-trigger-only', tab: 'chat', nonce: 1 }}
      />,
    );

    const input = screen.getByTestId('bot-chat-input');
    fireEvent.change(input, { target: { value: '帮我分析文档' } });
    fireEvent.keyDown(input, { key: 'Enter' });

    await waitFor(() => {
      expect(ctrl.updateBot).toHaveBeenCalledTimes(1);
      expect(ctrl.triggerManual).toHaveBeenCalledWith('bot-trigger-only', {
        message: '帮我分析文档',
        text: '帮我分析文档',
      });
    });
    const repaired = (ctrl.updateBot as ReturnType<typeof vi.fn>).mock.calls[0][0];
    expect(hasExecutableSteps(repaired.playbook)).toBe(true);
    expect(repaired.playbook.nodes.some((n: { id: string }) => n.id === 'n_reply')).toBe(true);
    expect(repaired.playbook.edges.some((e: { source: string }) => e.source === 'n_trigger')).toBe(
      true,
    );
  });

  it('shows warning banner and one-click Smart Reply repair for trigger-only DAG', async () => {
    const ctrl = createMockController();
    const triggerOnlyBot: BotsDataController['bots'][number] = {
      ...ctrl.bots[0]!,
      id: 'bot-dag-empty',
      name: 'Empty DAG Bot',
      enabled: true,
      playbook: {
        schemaVersion: 1,
        nodes: [
          {
            id: 'n_trigger',
            type: 'trigger',
            label: 'Trigger',
            position: { x: 80, y: 140 },
            config: { kind: 'manual' },
          },
        ],
        edges: [],
      },
    };
    ctrl.bots = [triggerOnlyBot];
    ctrl.validateDag = vi.fn(async () => ({
      valid: true,
      issues: [
        {
          severity: 'warning',
          nodeId: 'n_trigger',
          code: 'no_executable_steps',
          message: 'playbook has no executable step connected after trigger',
        },
      ],
    }));

    render(
      <BotsPage
        active
        controller={ctrl}
        routeTarget={{ mode: 'studio', botId: 'bot-dag-empty', tab: 'dag', nonce: 1 }}
      />,
    );

    const banner = await screen.findByTestId('dag-no-executable-banner');
    expect(banner).toBeTruthy();
    expect(screen.getByTestId('dag-warnings-toggle')).toBeTruthy();
    expect(screen.queryByText(/校验通过|^Valid$/)).toBeNull();

    fireEvent.click(screen.getByTestId('dag-add-starter-reply'));
    await waitFor(() => {
      expect(screen.queryByTestId('dag-no-executable-banner')).toBeNull();
    });

    fireEvent.click(screen.getByRole('button', { name: /保存 Bot|Save Bot/ }));
    await waitFor(() => expect(ctrl.updateBot).toHaveBeenCalledTimes(1));
    const saved = (ctrl.updateBot as ReturnType<typeof vi.fn>).mock.calls[0][0];
    expect(hasExecutableSteps(saved.playbook)).toBe(true);
    expect(saved.playbook.nodes.some((n: { id: string }) => n.id === 'n_reply')).toBe(true);
  });

  it('repairs missing reply node when switching runtime on a trigger-only Bot', () => {
    const triggerOnly: BotsDataController['bots'][number] = {
      id: 'bot-rt-empty',
      name: 'Trigger Only',
      description: 'Helper',
      enabled: true,
      triggers: [{ id: 'tr1', kind: 'manual', enabled: true }],
      schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
      playbook: {
        schemaVersion: 1,
        nodes: [
          {
            id: 'n_trigger',
            type: 'trigger',
            label: 'Trigger',
            position: { x: 80, y: 140 },
            config: { kind: 'manual' },
          },
        ],
        edges: [],
      },
      capabilities: {},
      budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
    };

    const nextNomi = applyBotRuntime(triggerOnly, { kind: 'nomi', modelRef: 'openai/gpt-4o' });
    expect(hasExecutableSteps(nextNomi.playbook)).toBe(true);
    expect(nextNomi.playbook.nodes[1]?.type).toBe('llm');
    expect(nextNomi.playbook.nodes[1]?.config?.model).toBe('openai/gpt-4o');

    const nextCli = applyBotRuntime(triggerOnly, {
      kind: 'cli',
      cli: 'codex',
      source: 'local',
    });
    expect(hasExecutableSteps(nextCli.playbook)).toBe(true);
    expect(nextCli.playbook.nodes[1]?.type).toBe('agent');
    expect(nextCli.playbook.nodes[1]?.config?.driver).toBe('codex');
    expect(nextCli.capabilities.allowedCustomAgents).toEqual(['codex']);
  });
});
