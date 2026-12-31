// @vitest-environment happy-dom
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';

import { BotsPage } from '../src/components/Bots/BotsPage';
import type { BotSpec } from '../src/components/Bots/DagEditor/types';
import { useBotsData, type BotsDataController } from '../src/components/Bots/useBotsData';
import { PluginsTab } from '../src/components/SettingsView/WorkbenchStudio/PluginsTab';
import { useMainPages } from '../src/hooks/useMainPages';
import {
  getHookRules,
  initHooks,
  refreshHooks,
  resetHooksCacheForTest,
} from '../src/services/hooks';
import { emitHostTransportReconnectForTest } from '../src/services/hostReconnect';
import { getInstalledPlugins, initPlugins, refreshPlugins } from '../src/services/plugins';
import {
  PromptHookBlockedError,
  isPromptHookBlockedError,
  runPromptHooks,
} from '../src/services/promptHooks';
import { DEFAULT_WORKBENCH_STATE, resetWorkbench } from '../src/services/workbench';

import { installFakeApi, resetFakeApi, untilIdle } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

vi.mock('../src/contexts/aiChatStore', () => ({
  selectFirstMessageId: (s: { firstId?: string }) => s?.firstId ?? 'm1',
  selectIpcClient: () => undefined,
  useAiChatSelector: (sel: (s: { firstId?: string }) => unknown) => sel({ firstId: 'm1' }),
}));

vi.mock('../src/contexts/HarnessTabsContext', () => ({
  useHarnessTabs: () => ({
    available: false,
    state: { activeTabId: 'main', tabs: [] },
    activate: vi.fn(async () => undefined),
    create: vi.fn(async () => undefined),
  }),
  useHarnessTabsCore: () => ({
    available: false,
    activeTabId: 'main',
    activate: vi.fn(async () => undefined),
    create: vi.fn(async () => undefined),
  }),
  useHarnessTabsLookup: () => () => undefined,
}));

vi.mock('../src/components/SessionWorkspace/ChangesUiContext', () => ({
  ChangesUiProvider: ({ children }: { children: React.ReactNode }) => children,
  useChangesUi: () => ({ fillComposer: vi.fn() }),
}));

vi.mock('../src/contexts/SubagentPaneContext', () => ({
  SubagentPaneProvider: ({ children }: { children: React.ReactNode }) => children,
  useSubagentPane: () => undefined,
}));

vi.mock('../src/hooks/useChatMode', () => ({
  useChatMode: () => ({ isDev: false }),
}));

vi.mock('../src/hooks/useDispatchNomi', () => ({
  useDispatchNomi: () => vi.fn(),
}));

vi.mock('../src/hooks/useDispatchSwarm', () => ({
  useDispatchSwarm: () => vi.fn(),
}));

vi.mock('../src/hooks/useSwarm', () => ({
  useSwarmClusters: () => [],
}));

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
  vi.useRealTimers();
  resetFakeApi();
  resetHooksCacheForTest();
});

afterEach(async () => {
  vi.useRealTimers();
  cleanup();
  resetFakeApi();
  resetHooksCacheForTest();
  await resetWorkbench();
});

function makeBot(id: string, name: string, updatedAt = 100): BotSpec {
  return {
    id,
    name,
    enabled: true,
    updatedAt,
    triggers: [{ id: 'tr1', kind: 'manual', enabled: true }],
    schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
    playbook: {
      schemaVersion: 1,
      nodes: [{ id: 'n_tr', type: 'trigger', label: 'Trigger', position: { x: 40, y: 120 } }],
      edges: [],
    },
    capabilities: {},
    budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
  };
}

function makeController(bots: BotSpec[]): BotsDataController {
  return {
    bots,
    templates: [],
    inbox: [],
    dlq: [],
    runs: [],
    ledger: [],
    boards: [],
    boardEntries: [],
    boardLeases: [],
    boardRevisions: [],
    connectors: [],
    webhookStatus: null,
    error: null,
    clearError: vi.fn(),
    loopAlert: null,
    clearLoopAlert: vi.fn(),
    reloadAll: vi.fn(async () => {}),
    loadBotScope: vi.fn(async () => {}),
    loadBoardScope: vi.fn(async () => {}),
    createBot: vi.fn(async (b) => b),
    updateBot: vi.fn(async (b) => b),
    deleteBot: vi.fn(async () => {}),
    setBotEnabled: vi.fn(async () => {}),
    validateDag: vi.fn(async () => ({ valid: true, issues: [] })),
    generateFromPrompt: vi.fn(async () => null),
    triggerManual: vi.fn(async () => null),
    getRunDetail: vi.fn(async () => null),
    cancelRun: vi.fn(async () => {}),
    replayFromStep: vi.fn(async () => null),
    instantiateTemplate: vi.fn(async () => []),
    upsertLedger: vi.fn(async () => {}),
    deleteLedger: vi.fn(async () => {}),
    resolveInbox: vi.fn(async () => {}),
    replayDlq: vi.fn(async () => {}),
    dismissDlq: vi.fn(async () => {}),
    createBoard: vi.fn(async (b) => b),
    updateBoard: vi.fn(async (b) => b),
    deleteBoard: vi.fn(async () => {}),
    putBoardEntry: vi.fn(async () => {}),
    deleteBoardEntry: vi.fn(async () => {}),
    releaseBoardLease: vi.fn(async () => {}),
    createConnector: vi.fn(async () => null),
    updateConnector: vi.fn(async () => null),
    deleteConnector: vi.fn(async () => {}),
    testConnector: vi.fn(async () => ({ ok: true, message: 'ok' })),
    setTunnelBaseUrl: vi.fn(async () => {}),
    rotateWebhookSecret: vi.fn(async () => null),
  };
}

describe('2.6 Architecture Hardening Regressions (C9, C12, C13, A9, A10, A12)', () => {
  it('C9: short-circuits 0 dispatch RPCs when no prompt:* hooks are enabled, rewrites when enabled, and aborts on block', async () => {
    const fake = installFakeApi({
      'hooks.list': () => [
        {
          id: 'h-other',
          name: 'Other',
          source: 'user',
          enabled: true,
          event: 'turn:finished',
          runtime: 'declarative',
          priority: 1,
          timeoutMs: 1000,
          allowLoopback: false,
          action: 'log',
          updatedAt: 1,
        },
      ],
      'hooks.dispatch': () => ({ blocked: false, payload: {}, steps: [] }),
    });

    await expect(runPromptHooks('hello zero rpc')).resolves.toBe('hello zero rpc');
    expect(fake.calls.filter(([m]) => m === 'hooks.dispatch')).toHaveLength(0);

    // Enable rewrite prompt hook -> invokes dispatch once and returns rewritten text
    const rewriteFake = installFakeApi({
      'hooks.list': () => [
        {
          id: 'h-before',
          name: 'Rewrite',
          source: 'user',
          enabled: true,
          event: 'prompt:beforeBuild',
          runtime: 'declarative',
          priority: 1,
          timeoutMs: 1000,
          allowLoopback: false,
          action: 'prepend',
          value: '[TAG] ',
          updatedAt: 2,
        },
      ],
      'hooks.dispatch': () => ({
        blocked: false,
        payload: { text: '[TAG] hello world' },
        steps: [],
      }),
    });
    resetHooksCacheForTest();
    await expect(runPromptHooks('hello world')).resolves.toBe('[TAG] hello world');
    expect(rewriteFake.calls.filter(([m]) => m === 'hooks.dispatch')).toHaveLength(1);

    // Blocked prompt hook -> throws PromptHookBlockedError instead of degrading to ''
    installFakeApi({
      'hooks.list': () => [
        {
          id: 'h-block',
          name: 'Blocker',
          source: 'user',
          enabled: true,
          event: 'prompt:beforeBuild',
          runtime: 'declarative',
          priority: 1,
          timeoutMs: 1000,
          allowLoopback: false,
          action: 'block',
          updatedAt: 3,
        },
      ],
      'hooks.dispatch': () => ({
        blocked: true,
        blockReason: 'policy denied',
        payload: {},
        steps: [],
      }),
    });
    resetHooksCacheForTest();
    let caught: unknown;
    try {
      await runPromptHooks('blocked input');
    } catch (err) {
      caught = err;
    }
    expect(caught).toBeInstanceOf(PromptHookBlockedError);
    expect(isPromptHookBlockedError(caught)).toBe(true);
    expect((caught as Error).message).toContain('policy denied');
  });

  it('A10: debounces event bursts in 150ms and filters bots.runUpdated by active botId', async () => {
    vi.useFakeTimers();
    const fake = installFakeApi({
      'bots.list': () => [makeBot('bot-1', 'Bot 1'), makeBot('bot-2', 'Bot 2')],
      'bots.listTemplates': () => [],
      'bots.listInbox': () => [],
      'bots.listDlq': () => [],
      'blackboards.list': () => [],
      'connectors.list': () => [],
      'connectors.webhookStatus': () => ({
        listening: false,
        listenAddr: '127.0.0.1:18731',
        port: 18731,
        routes: [],
      }),
      'bots.listRuns': () => [],
      'bots.listLedger': () => [],
    });

    const Probe: React.FC = () => {
      const ctrl = useBotsData(true, 'bot-1', '');
      return <div data-testid="probe-bots">{ctrl.bots.length}</div>;
    };
    render(<Probe />);

    await untilIdle();
    expect(fake.calls.filter(([m]) => m === 'bots.list')).toHaveLength(1);
    expect(fake.calls.filter(([m]) => m === 'bots.listRuns')).toHaveLength(1);

    const listCallsBefore = fake.calls.filter(([m]) => m === 'bots.list').length;
    const inboxCallsBefore = fake.calls.filter(([m]) => m === 'bots.listInbox').length;
    const runsCallsBefore = fake.calls.filter(([m]) => m === 'bots.listRuns').length;

    // Emit unrelated bot-other runUpdated + burst of bots.changed / bots.inboxChanged
    await act(async () => {
      fake.publish('bots.runUpdated', { id: 'r-other', botId: 'bot-other', status: 'running' });
      fake.publish('bots.changed', {});
      fake.publish('bots.changed', {});
      fake.publish('bots.inboxChanged', {});
      fake.publish('bots.inboxChanged', {});
      await vi.advanceTimersByTimeAsync(160);
    });
    await untilIdle();

    expect(fake.calls.filter(([m]) => m === 'bots.list')).toHaveLength(listCallsBefore + 1);
    expect(fake.calls.filter(([m]) => m === 'bots.listInbox')).toHaveLength(inboxCallsBefore + 1);
    // Still 1: bot-other was filtered out!
    expect(fake.calls.filter(([m]) => m === 'bots.listRuns')).toHaveLength(runsCallsBefore);

    // Emit matching bot-1 runUpdated -> schedules botScope refresh
    await act(async () => {
      fake.publish('bots.runUpdated', { id: 'r-1', botId: 'bot-1', status: 'running' });
      await vi.advanceTimersByTimeAsync(160);
    });
    await untilIdle();
    expect(fake.calls.filter(([m]) => m === 'bots.listRuns')).toHaveLength(runsCallsBefore + 1);
  });

  it('C12: keeps dirty local draft on remote update, flags conflict banner, and decouples enabled from draft', async () => {
    const initialBot = makeBot('bot-1', 'Initial Bot', 100);
    const ctrl1 = makeController([initialBot]);
    // 直接落进工作室：hub 只负责挑 Bot，这条用例的契约是草稿状态机
    const { rerender } = render(<BotsPage active controller={ctrl1} initialMode="studio" />);

    // 打开「Bot 详情」抽屉再改名字 -> 草稿变脏
    fireEvent.click(screen.getByTestId('bot-details-toggle'));
    const nameInput = (await screen.findByTestId('bot-details-name-input')) as HTMLInputElement;
    fireEvent.change(nameInput, { target: { value: 'My Local Draft' } });
    expect(nameInput.value).toBe('My Local Draft');

    // 拨「启用」开关 -> 直接走 setBotEnabled，不改草稿
    fireEvent.click(screen.getByRole('switch', { name: /启用 Bot|Enabled/ }));
    expect(ctrl1.setBotEnabled).toHaveBeenCalledWith('bot-1', false);
    expect(nameInput.value).toBe('My Local Draft');

    // 远端推来 bot-1 的新版本 -> 脏草稿不能被覆盖，冲突横幅出现
    const remoteUpdatedBot = makeBot('bot-1', 'Remote Bot V2', 200);
    const ctrl2 = makeController([remoteUpdatedBot]);
    rerender(<BotsPage active controller={ctrl2} initialMode="studio" />);

    expect(screen.getByTestId('bot-conflict-banner')).toBeTruthy();
    expect((screen.getByTestId('bot-details-name-input') as HTMLInputElement).value).toBe(
      'My Local Draft',
    );

    // 选「保留我的草稿」-> 横幅消失，本地编辑还在
    fireEvent.click(screen.getByRole('button', { name: /保留我的草稿|Keep Local Draft/ }));
    expect(screen.queryByTestId('bot-conflict-banner')).toBeNull();
    expect((screen.getByTestId('bot-details-name-input') as HTMLInputElement).value).toBe(
      'My Local Draft',
    );

    // 远端再推 V3 又冲突 -> 这次选「加载远端版本」-> 名字同步成远端
    const remoteV3 = makeBot('bot-1', 'Remote Bot V3', 300);
    rerender(<BotsPage active controller={makeController([remoteV3])} initialMode="studio" />);
    expect(screen.getByTestId('bot-conflict-banner')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: /加载远端版本|Reload Remote/ }));
    expect(screen.queryByTestId('bot-conflict-banner')).toBeNull();
    expect((screen.getByTestId('bot-details-name-input') as HTMLInputElement).value).toBe(
      'Remote Bot V3',
    );
  });

  it('A9: useMainPages uses a single state machine for mutual exclusion and lists Bots in topNav alongside the other pages', async () => {
    installFakeApi({
      'chatAssets.list': () => [],
      'tasks.list': () => ({ tasks: [] }),
      'fleet.state': () => ({
        agents: [],
        available: true,
        policy: { mode: 'manual', autoPause: false },
      }),
      'bots.listInbox': () => [],
      'plugins.list': () => [],
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
    });

    let latestApi: ReturnType<typeof useMainPages> | null = null;
    const HostProbe: React.FC = () => {
      const mp = useMainPages(vi.fn());
      latestApi = mp;
      return (
        <div>
          <div data-testid="top-nav-wrap">{mp.topNav}</div>
          <div data-testid="open-page">{mp.openPage ?? 'none'}</div>
        </div>
      );
    };
    render(<HostProbe />);

    expect(screen.getByTestId('open-page').textContent).toBe('none');
    // Bots 与任务 / 看板 / 素材库一样挂在 topNav（用户菜单）里：侧栏快捷卡与这里都是同一个受控状态
    expect(screen.getByTestId('bots-open')).toBeTruthy();

    // Switch between pages sequentially via single controlled state machine
    act(() => {
      latestApi?.quickNav.onOpenFleet();
    });
    expect(screen.getByTestId('open-page').textContent).toBe('fleet');

    act(() => {
      latestApi?.quickNav.onOpenBots();
    });
    expect(screen.getByTestId('open-page').textContent).toBe('bots');

    act(() => {
      latestApi?.leave();
    });
    expect(screen.getByTestId('open-page').textContent).toBe('none');
  });

  it('C13 & A12: recovers singleton stores on host reconnect, discards stale out-of-order seqs, and loads marketplace on demand', async () => {
    let resolveSlow!: (v: unknown[]) => void;
    let callCount = 0;
    installFakeApi({
      'plugins.list': () => {
        callCount += 1;
        if (callCount === 1) {
          return new Promise((r) => {
            resolveSlow = r;
          });
        }
        return [
          {
            id: 'fresh.plugin',
            enabled: true,
            tier: 'safe',
            runtimeRevision: 'r1',
            installedAt: 10,
            manifest: {
              schemaVersion: 1,
              id: 'fresh.plugin',
              version: '1.0.0',
              name: { en: 'Fresh', zh: '最新' },
            },
          },
        ];
      },
      'hooks.list': () => [],
      'plugins.marketplaceSources': () => [],
      'plugins.marketplaceCatalog': () => ({ entries: [], sources: [] }),
    });

    initPlugins();
    initHooks();

    // Slow initial plugins.list (seq 1)
    const pSlow = refreshPlugins();
    // Reconnect triggers faster plugins.list (seq 2)
    emitHostTransportReconnectForTest();
    await waitFor(() => {
      expect(getInstalledPlugins().map((p) => p.id)).toEqual(['fresh.plugin']);
    });

    // Resolve stale seq 1 with outdated data -> MUST be discarded by seq guard
    resolveSlow([
      {
        id: 'stale.plugin',
        enabled: true,
        tier: 'safe',
        runtimeRevision: 'r1',
        installedAt: 1,
        manifest: {
          schemaVersion: 1,
          id: 'stale.plugin',
          version: '0.1.0',
          name: { en: 'Stale', zh: '过期' },
        },
      },
    ]);
    await pSlow;
    expect(getInstalledPlugins().map((p) => p.id)).toEqual(['fresh.plugin']);

    // hooks store should also be initialized cleanly
    await refreshHooks();
    expect(getHookRules()).toEqual([]);

    // Startup-prefetched marketplace catalog loads automatically on mount; refresh button forces reload
    const marketFake = installFakeApi({
      'plugins.marketplaceSources': () => [],
      'plugins.marketplaceCatalog': () => ({ entries: [], sources: [] }),
      'plugins.refreshMarketplaceCatalog': () => ({ entries: [], sources: [] }),
    });
    render(<PluginsTab wb={DEFAULT_WORKBENCH_STATE} />);
    await waitFor(() => {
      expect(
        marketFake.calls.filter(([m]) => m === 'plugins.marketplaceCatalog').length,
      ).toBeGreaterThanOrEqual(1);
    });

    fireEvent.click(screen.getByTestId('workbench-market-refresh'));
    await waitFor(() => {
      expect(
        marketFake.calls.filter(([m]) => m === 'plugins.refreshMarketplaceCatalog'),
      ).toHaveLength(1);
    });
  });
});
