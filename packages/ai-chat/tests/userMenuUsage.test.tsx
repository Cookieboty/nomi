// @vitest-environment happy-dom
import { cleanup, configure, fireEvent, render, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { usePluginPagesHost } from '../src/components/PluginPages';
import { resetUserMenuAutoRefreshMemo, UserMenu } from '../src/components/UserMenu';
import { resetActiveCliAccountsMemo } from '../src/hooks/useActiveCliAccounts';
import { resetTodayUsageMemo } from '../src/hooks/useTodayUsage';
import { resetToolQuotaMemo } from '../src/hooks/useToolQuota';
import { initPlugins, refreshPlugins } from '../src/services/plugins';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/contexts/HarnessTabsContext', () => ({
  useHarnessTabs: () => ({ state: { activeTabId: null } }),
  useHarnessTabsCore: () => ({ activeTabId: null }),
}));
vi.mock('../src/contexts/aiChatStore', () => ({
  selectFirstMessageId: (s: { firstMessageId?: string }) => s.firstMessageId ?? null,
  useAiChatSelector: (sel: (s: Record<string, unknown>) => unknown) => sel({}),
}));

configure({ asyncUtilTimeout: 10_000 });

const NOW = Date.now();

const makeTodayQuery = (over = {}) => ({
  range: { id: 'today', from: NOW - 3_600_000, to: NOW, bucket: 'hour' },
  summary: {
    costUsd: 2.45,
    input: 1_200_000,
    output: 150_000,
    total: 1_350_000,
    cacheRead: 600_000,
    cacheWrite: 0,
    calls: 18,
    estimatedCalls: 0,
    unpriced: [],
    cacheHitRate: 0.5,
  },
  prev: {
    costUsd: 2.0,
    input: 1_000_000,
    output: 100_000,
    total: 1_100_000,
    cacheRead: 0,
    cacheWrite: 0,
    calls: 12,
    estimatedCalls: 0,
    unpriced: [],
  },
  series: [
    {
      t: NOW - 7_200_000,
      input: 400_000,
      output: 50_000,
      tokens: 450_000,
      costUsd: 0.85,
      calls: 6,
    },
    {
      t: NOW - 3_600_000,
      input: 800_000,
      output: 100_000,
      tokens: 900_000,
      costUsd: 1.6,
      calls: 12,
    },
  ],
  bySource: [
    {
      key: 'claude',
      tokens: 900_000,
      input: 800_000,
      output: 100_000,
      costUsd: 1.8,
      calls: 12,
      hasUnpriced: false,
    },
    {
      key: 'nomi',
      tokens: 450_000,
      input: 400_000,
      output: 50_000,
      costUsd: 0.65,
      calls: 6,
      hasUnpriced: false,
    },
  ],
  byProvider: [
    {
      key: 'Anthropic',
      tokens: 1_350_000,
      input: 1_200_000,
      output: 150_000,
      costUsd: 2.45,
      calls: 18,
      hasUnpriced: false,
    },
  ],
  byModel: [
    {
      key: 'claude-sonnet-4-5',
      tokens: 1_350_000,
      input: 1_200_000,
      output: 150_000,
      costUsd: 2.45,
      calls: 18,
      hasUnpriced: false,
    },
  ],
  ...over,
});

describe('UserMenu 今日消耗、详情弹窗与账号订阅额度', () => {
  let calls: Array<[string, unknown]>;
  let state: {
    settings: {
      enabled: boolean;
      readToolLogs: boolean;
      activeQuotaRefresh: boolean;
      retention: '1y';
      currency: 'USD' | 'CNY';
      cnyPerUsd: number;
      customPrices: [];
      clearedAt: number;
      dailyBudget: number;
      monthlyBudget: number;
      taskAlert: number;
    };
    detected: string[];
    records: number;
    lastScanAt: number;
    pricing: { date: string; builtin: [] };
  };
  let quota: Array<Record<string, unknown>>;
  let todayQuery: ReturnType<typeof makeTodayQuery>;

  beforeEach(() => {
    resetToolQuotaMemo();
    resetTodayUsageMemo();
    resetActiveCliAccountsMemo();
    resetUserMenuAutoRefreshMemo();
    calls = [];
    state = {
      settings: {
        enabled: true,
        readToolLogs: true,
        activeQuotaRefresh: true,
        retention: '1y',
        currency: 'USD',
        cnyPerUsd: 7.2,
        customPrices: [],
        clearedAt: 0,
        dailyBudget: 5,
        monthlyBudget: 0,
        taskAlert: 0,
      },
      detected: ['claude', 'codex', 'grok'],
      records: 18,
      lastScanAt: NOW,
      pricing: { date: '2026-10-01', builtin: [] },
    };
    todayQuery = makeTodayQuery();
    quota = [
      {
        id: 'claude',
        label: 'Claude Code',
        status: 'ok',
        auth: 'subscription',
        plan: 'Max',
        updatedAt: NOW - 30_000,
        windows: [
          { id: 'five_hour', usedPercent: 30, windowMinutes: 300, resetAt: NOW + 3_600_000 },
        ],
      },
      {
        id: 'grok',
        label: 'Grok',
        status: 'ok',
        auth: 'subscription',
        plan: 'SuperGrok Heavy',
        updatedAt: NOW - 30_000,
        windows: [
          { id: 'weekly', usedPercent: 45, windowMinutes: 10080, resetAt: NOW + 86_400_000 },
        ],
      },
      {
        id: 'antigravity',
        label: 'Antigravity CLI',
        status: 'ok',
        auth: 'subscription',
        updatedAt: NOW - 30_000,
        windows: [
          { id: 'gemini-5h', usedPercent: 1, windowMinutes: 300 },
          { id: 'gemini-weekly', usedPercent: 16, windowMinutes: 10080 },
          { id: '3p-5h', usedPercent: 0, windowMinutes: 300 },
          { id: '3p-weekly', usedPercent: 50, windowMinutes: 10080 },
        ],
      },
      {
        id: 'codex',
        label: 'Codex',
        status: 'api',
        auth: 'api',
        windows: [],
      },
    ];

    installFakeApi({
      'cliAccount.list': () => [
        {
          id: 'acc-claude-1',
          kind: 'claude',
          label: '主号 Alice',
          identity: { key: 'alice', name: 'Alice', email: 'alice@example.com', plan: 'Max' },
          active: true,
          loggedIn: true,
          inUse: 1,
          createdAt: NOW,
        },
        {
          id: 'acc-grok-1',
          kind: 'grok',
          label: '官方账号',
          identity: { key: 'xuser', name: 'GrokUser', email: 'grok@x.ai' },
          active: true,
          loggedIn: true,
          inUse: 0,
          createdAt: NOW,
        },
      ],
      'usage.state': (input) => {
        calls.push(['usage.state', input]);
        return state;
      },
      'usage.query': (input) => {
        calls.push(['usage.query', input]);
        return todayQuery;
      },
      'usage.quota': (input) => {
        calls.push(['usage.quota', input]);
        return quota;
      },
      'usage.quotaRefresh': (input) => {
        calls.push(['usage.quotaRefresh', input]);
        return {
          entries: quota,
          tools: { claude: { state: 'ok' }, grok: { state: 'ok' } },
        };
      },
      'usage.scan': (input) => {
        calls.push(['usage.scan', input]);
        return { ...state, added: 0, files: 0 };
      },
    });
  });

  afterEach(() => {
    cleanup();
    resetFakeApi();
    resetToolQuotaMemo();
    resetTodayUsageMemo();
    resetActiveCliAccountsMemo();
    resetUserMenuAutoRefreshMemo();
  });

  it('Antigravity 折叠时显示 Gemini 周额度，展开后保留 Claude / GPT 额度', async () => {
    const r = render(<UserMenu />);
    fireEvent.click(r.getByTestId('user-menu-toggle'));
    const toggle = await r.findByTestId('user-menu-quota-toggle-antigravity');
    expect(toggle.textContent).toContain('剩余 84%');
    expect(toggle.textContent).not.toContain('剩余 50%');

    fireEvent.click(toggle);
    const card = within(r.getByTestId('user-menu-quota-antigravity'));
    expect(card.getAllByRole('listitem')).toHaveLength(4);
    expect(card.getByText('剩余 50%')).toBeTruthy();
  });

  it.each([
    { expired: false, expected: '剩余 84%' },
    { expired: true, expected: '剩余 65%' },
  ])(
    'Antigravity 仅在 Gemini 周额度失效时回退到 5 小时额度（expired=$expired）',
    async ({ expired, expected }) => {
      const agy = quota.find((entry) => entry.id === 'antigravity')!;
      agy.windows = [
        { id: '3p-weekly', usedPercent: 50, windowMinutes: 10080 },
        { id: 'gemini-5h', usedPercent: 35, windowMinutes: 300 },
        { id: 'gemini-weekly', usedPercent: 16, windowMinutes: 10080, expired },
      ];
      const r = render(<UserMenu />);
      fireEvent.click(r.getByTestId('user-menu-toggle'));
      const toggle = await r.findByTestId('user-menu-quota-toggle-antigravity');
      expect(toggle.textContent).toContain(expected);
    },
  );

  it('展开个人菜单显示今日消耗（金额/Token/日预算/较昨日）与多 CLI 默认折叠并支持原地展开', async () => {
    const r = render(<UserMenu onOpenUsage={() => undefined} />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.query')).toBe(true));
    fireEvent.click(r.getByTestId('user-menu-toggle'));

    const todayCard = await r.findByTestId('user-menu-today-usage');
    expect(r.getByTestId('user-menu-today-cost').textContent).toBe('$2.45');
    expect(r.getByTestId('user-menu-today-tokens').textContent).toBe('1.35M Token');
    expect(r.getByTestId('user-menu-today-delta').textContent).toBe('较昨日 +22.5%');
    expect(within(todayCard).getByTestId('user-menu-today-budget').textContent).toContain('$2.45');

    // 3 个已登录订阅账号默认折叠为单行摘要；不展示 API 计费的 Codex
    const quotas = r.getByTestId('user-menu-quotas');
    expect(within(quotas).queryByTestId('user-menu-quota-codex')).toBeNull();
    const claudeCard = within(quotas).getByTestId('user-menu-quota-claude');
    expect(claudeCard.getAttribute('data-collapsed')).toBe('true');
    expect(claudeCard.textContent).toContain('剩余 70%');
    expect(within(claudeCard).queryByTestId('user-menu-quota-account-claude')).toBeNull();

    // 点击卡片头部原地展开且菜单不关闭
    fireEvent.click(within(quotas).getByTestId('user-menu-quota-toggle-claude'));
    expect(claudeCard.getAttribute('data-collapsed')).toBeNull();
    expect(within(claudeCard).getByTestId('user-menu-quota-account-claude').textContent).toBe(
      '主号 Alice',
    );
    fireEvent.click(within(quotas).getByTestId('user-menu-quota-toggle-grok'));
    expect(within(quotas).getByTestId('user-menu-quota-account-grok').textContent).toBe('GrokUser');
    expect(within(quotas).getByTestId('user-menu-quota-local-antigravity').textContent).toBe(
      '本机登录',
    );
    expect(r.getByTestId('user-menu')).toBeTruthy();
  });

  it('今日消费为 $0.00 时隐藏较昨日环比，不再显示 -100%', async () => {
    todayQuery = makeTodayQuery({
      summary: {
        costUsd: 0,
        input: 0,
        output: 0,
        total: 0,
        cacheRead: 0,
        cacheWrite: 0,
        calls: 0,
        estimatedCalls: 0,
        unpriced: [],
      },
    });
    const r = render(<UserMenu />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.query')).toBe(true));
    fireEvent.click(r.getByTestId('user-menu-toggle'));
    expect((await r.findByTestId('user-menu-today-cost')).textContent).toBe('$0.00');
    expect(r.queryByTestId('user-menu-today-delta')).toBeNull();
  });

  it('点开个人菜单时对无缓存或过期缓存的订阅账号自动静默同步，新鲜缓存不重复拉取', async () => {
    quota = [
      {
        id: 'claude',
        label: 'Claude Code',
        status: 'ok',
        auth: 'subscription',
        updatedAt: NOW - 30_000,
        windows: [{ id: 'five_hour', usedPercent: 20, windowMinutes: 300 }],
      },
      {
        id: 'grok',
        label: 'Grok',
        status: 'unavailable',
        auth: 'subscription',
        windows: [],
      },
    ];
    const r = render(<UserMenu />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.quota')).toBe(true));
    expect(calls.some((c) => c[0] === 'usage.quotaRefresh')).toBe(false);

    fireEvent.click(r.getByTestId('user-menu-toggle'));
    await waitFor(() => expect(calls).toContainEqual(['usage.quotaRefresh', { tool: 'grok' }]));
    expect(calls).not.toContainEqual(['usage.quotaRefresh', { tool: 'claude' }]);
  });

  it('币种为 CNY 时今日金额按汇率换算', async () => {
    state.settings.currency = 'CNY';
    state.settings.cnyPerUsd = 7.2;
    const r = render(<UserMenu />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.query')).toBe(true));
    fireEvent.click(r.getByTestId('user-menu-toggle'));
    expect((await r.findByTestId('user-menu-today-cost')).textContent).toBe('¥17.64');
  });

  it('点击今日消耗卡片关闭菜单并从右侧打开今日用量详情抽屉，头部「在设置中打开」跳转完整用量页', async () => {
    const onOpenUsage = vi.fn();
    const r = render(<UserMenu onOpenUsage={onOpenUsage} />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.query')).toBe(true));

    fireEvent.click(r.getByTestId('user-menu-toggle'));
    fireEvent.click(await r.findByTestId('user-menu-today-usage'));

    expect(r.queryByTestId('user-menu')).toBeNull();
    const drawer = await r.findByTestId('today-usage-modal');
    expect(drawer.className).toContain('cd-modal--drawer');
    expect(within(drawer).getByTestId('today-kpi-cost').textContent).toContain('$2.45');
    expect(within(drawer).getByTestId('today-kpi-total').textContent).toContain('1.35M');
    expect(within(drawer).getByTestId('today-usage-trend')).toBeTruthy();
    expect(within(drawer).getByTestId('today-usage-sources').textContent).toContain('Claude Code');
    expect(within(drawer).getByTestId('today-usage-models').textContent).toContain(
      'claude-sonnet-4-5',
    );

    fireEvent.click(within(drawer).getByTestId('open-in-settings'));
    expect(onOpenUsage).toHaveBeenCalledWith('overview');
  });

  it('在个人菜单内点击刷新额度不关闭菜单且调用对应工具刷新', async () => {
    const r = render(<UserMenu onOpenUsage={() => undefined} />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.quota')).toBe(true));

    fireEvent.click(r.getByTestId('user-menu-toggle'));
    const refreshClaude = await r.findByTestId('user-menu-quota-refresh-claude');
    fireEvent.click(refreshClaude);

    await waitFor(() => expect(calls).toContainEqual(['usage.quotaRefresh', { tool: 'claude' }]));
    expect(r.getByTestId('user-menu')).toBeTruthy();
  });

  it('低额度预警圆点：余量 ≤ 20% 出现 mid，≤ 10% 出现 high，正常余量不出现', async () => {
    const r1 = render(<UserMenu />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.quota')).toBe(true));
    expect(r1.queryByTestId('user-menu-quota-dot')).toBeNull();
    r1.unmount();

    resetToolQuotaMemo();
    quota = [
      {
        id: 'claude',
        label: 'Claude Code',
        status: 'ok',
        auth: 'subscription',
        windows: [{ id: 'five_hour', usedPercent: 85, windowMinutes: 300 }],
      },
    ];
    const r2 = render(<UserMenu />);
    const dotMid = await r2.findByTestId('user-menu-quota-dot');
    expect(dotMid.getAttribute('data-level')).toBe('mid');
    r2.unmount();

    resetToolQuotaMemo();
    quota = [
      {
        id: 'claude',
        label: 'Claude Code',
        status: 'ok',
        auth: 'subscription',
        windows: [{ id: 'five_hour', usedPercent: 95, windowMinutes: 300 }],
      },
    ];
    const r3 = render(<UserMenu />);
    const dotHigh = await r3.findByTestId('user-menu-quota-dot');
    expect(dotHigh.getAttribute('data-level')).toBe('high');
  });

  it('非桌面环境无 transport 时只展示传入的导航入口且不再显示设置、用量和额度区块', () => {
    resetFakeApi();
    const r = render(<UserMenu nav={<div data-testid="user-menu-nav-slot">nav</div>} />);
    fireEvent.click(r.getByTestId('user-menu-toggle'));
    expect(r.queryByTestId('user-menu-today-usage')).toBeNull();
    expect(r.queryByTestId('user-menu-quotas')).toBeNull();
    expect(r.queryByTestId('user-menu-settings')).toBeNull();
    expect(r.getByTestId('user-menu-nav-slot')).toBeTruthy();
  });

  it('底部 footer 形态支持鼠标移入展示浮层且移出延迟收起', async () => {
    resetFakeApi();
    const r = render(
      <UserMenu
        variant="footer"
        placement="top"
        hoverOpen
        nav={<div data-testid="user-menu-footer-nav">tasks-agents-bots</div>}
      />,
    );

    const toggle = r.getByTestId('user-menu-toggle');
    expect(toggle.textContent).toContain('本地');
    expect(r.queryByTestId('user-menu')).toBeNull();

    fireEvent.mouseEnter(toggle);
    expect(r.getByTestId('user-menu')).toBeTruthy();
    expect(r.getByTestId('user-menu-footer-nav')).toBeTruthy();

    fireEvent.mouseLeave(toggle);
    await waitFor(() => expect(r.queryByTestId('user-menu')).toBeNull(), { timeout: 1000 });
  });

  it('聚合三方 Coding Plan（含配额窗口与未配接口套餐）与 API 余额，支持分类筛选、单卡刷新与管理跳转', async () => {
    const onOpenModels = vi.fn();
    const onOpenUsage = vi.fn();
    const gatewayState = {
      status: { state: 'running', port: 12345, url: 'http://127.0.0.1:12345' },
      port: 12345,
      allowedPrivateHosts: [],
      clients: { nomi: { models: { main: 'glm-coding/glm-5.3' } } },
      providers: [
        {
          id: 'glm-coding',
          name: 'GLM Coding Plan',
          presetId: 'zhipu-coding',
          codingPlan: true,
          enabled: true,
          urls: { messages: 'https://open.bigmodel.cn/api/anthropic' },
          keys: [{ id: 'k1', masked: 'sk-***1', enabled: true, decryptable: true }],
          models: [{ id: 'glm-5.3', enabled: true }],
          balanceSupported: true,
          balanceCache: {
            providerId: 'glm-coding',
            status: 'ok',
            plan: 'GLM Pro',
            unit: 'req',
            checkedAt: NOW - 10_000,
            windows: [
              {
                id: '5h',
                label: '5 小时',
                usedPercent: 25,
                used: 125,
                total: 500,
                resetAt: NOW + 3_600_000,
              },
            ],
          },
        },
        {
          id: 'qwen-coding',
          name: 'Bailian Coding Plan',
          presetId: 'qwen-coding',
          codingPlan: true,
          enabled: true,
          urls: { messages: 'https://coding.dashscope.aliyuncs.com/apps/anthropic' },
          keys: [{ id: 'k2', masked: 'sk-***2', enabled: true, decryptable: true }],
          models: [{ id: 'qwen3.7-plus', enabled: true }],
          balanceSupported: false,
        },
        {
          id: 'deepseek',
          name: 'DeepSeek',
          presetId: 'deepseek',
          enabled: true,
          urls: { chat: 'https://api.deepseek.com/v1' },
          keys: [{ id: 'k3', masked: 'sk-***3', enabled: true, decryptable: true }],
          models: [{ id: 'deepseek-chat', enabled: true }],
          balanceSupported: true,
          balanceCache: {
            providerId: 'deepseek',
            status: 'ok',
            amount: 42.5,
            currency: 'CNY',
            checkedAt: NOW - 10_000,
          },
        },
      ],
    };

    installFakeApi({
      'usage.state': () => state,
      'usage.query': () => todayQuery,
      'usage.quota': (input) => {
        calls.push(['usage.quota', input]);
        return quota;
      },
      'usage.quotaRefresh': (input) => {
        calls.push(['usage.quotaRefresh', input]);
        return { entries: quota, tools: {} };
      },
      'usage.scan': () => ({ ...state, added: 0, files: 0 }),
      'gateway.state': () => gatewayState,
      'gateway.refreshBalances': (input) => {
        calls.push(['gateway.refreshBalances', input]);
        return {};
      },
      'providers.presets': () => [],
    });

    const r = render(<UserMenu onOpenUsage={onOpenUsage} onOpenModels={onOpenModels} />);
    await waitFor(() => expect(calls.some((c) => c[0] === 'usage.quota')).toBe(true));
    fireEvent.click(r.getByTestId('user-menu-toggle'));

    const filter = await r.findByTestId('user-menu-quota-filter');
    expect(within(filter).getByTestId('user-menu-quota-filter-cli')).toBeTruthy();
    expect(within(filter).getByTestId('user-menu-quota-filter-coding-plan')).toBeTruthy();
    expect(within(filter).getByTestId('user-menu-quota-filter-balance')).toBeTruthy();

    // 切到 Coding Plan 筛选，菜单保持打开，展示两家 Coding Plan 供应商
    fireEvent.click(within(filter).getByTestId('user-menu-quota-filter-coding-plan'));
    expect(r.getByTestId('user-menu')).toBeTruthy();
    expect(r.queryByTestId('user-menu-quota-claude')).toBeNull();
    const glmCard = r.getByTestId('user-menu-sub-glm-coding');
    expect(glmCard.textContent).toContain('GLM Pro');
    expect(glmCard.textContent).toContain('125/500 req');
    expect(glmCard.textContent).toContain('剩余 75%');
    const qwenCard = r.getByTestId('user-menu-sub-qwen-coding');
    expect(qwenCard.textContent).toContain('已接入编程套餐');
    expect(qwenCard.textContent).toContain('配置额度查询');

    // 单卡刷新不关闭菜单且只刷新指定供应商
    fireEvent.click(within(glmCard).getByTestId('user-menu-sub-refresh-glm-coding'));
    await waitFor(() =>
      expect(calls).toContainEqual([
        'gateway.refreshBalances',
        { providerId: 'glm-coding', force: true },
      ]),
    );
    expect(r.getByTestId('user-menu')).toBeTruthy();

    // 当前筛选在 Coding Plan 时点击「管理」跳转到模型设置
    fireEvent.click(r.getByTestId('user-menu-quota-manage'));
    expect(onOpenModels).toHaveBeenCalledTimes(1);
    expect(onOpenUsage).not.toHaveBeenCalled();
  });

  it('三方 Coding Plan 剩余额度 ≤ 10% 时同样触发低额度预警圆点（high）', async () => {
    installFakeApi({
      'usage.state': () => state,
      'usage.query': () => todayQuery,
      'usage.quota': () => quota,
      'usage.scan': () => ({ ...state, added: 0, files: 0 }),
      'gateway.state': () => ({
        status: { state: 'running', port: 12345, url: 'http://127.0.0.1:12345' },
        port: 12345,
        allowedPrivateHosts: [],
        clients: {},
        providers: [
          {
            id: 'glm-low',
            name: 'GLM Coding Low',
            codingPlan: true,
            enabled: true,
            urls: { messages: 'https://open.bigmodel.cn/api/anthropic' },
            keys: [{ id: 'k1', masked: 'sk-***1', enabled: true, decryptable: true }],
            models: [{ id: 'glm-5.3', enabled: true }],
            balanceSupported: true,
            balanceCache: {
              providerId: 'glm-low',
              status: 'ok',
              checkedAt: NOW,
              windows: [{ id: '5h', usedPercent: 92 }],
            },
          },
        ],
      }),
      'providers.presets': () => [],
    });

    const r = render(<UserMenu />);
    const dot = await r.findByTestId('user-menu-quota-dot');
    expect(dot.getAttribute('data-level')).toBe('high');
  });

  it('工作台扩展超过 6 项时默认折叠，点击展开按钮原地展示全部且不关闭菜单', async () => {
    const slots = Array.from({ length: 8 }, (_, idx) => ({
      slot: 'workbench.page',
      id: `p${idx + 1}`,
      title: `扩展 ${idx + 1}`,
      entry: `slots/p${idx + 1}.html`,
      url: `plugin://ext-pack/slots/p${idx + 1}.html`,
    }));
    installFakeApi({
      'plugins.list': () => [
        {
          id: 'ext-pack',
          enabled: true,
          tier: 'sandboxed',
          runtimeRevision: 'r1',
          installedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'ext-pack',
            version: '1.0.0',
            name: { en: 'Ext Pack', zh: '扩展包' },
          },
          resolvedUISlots: slots,
        },
      ],
      'usage.state': () => state,
      'usage.query': () => todayQuery,
      'usage.quota': () => quota,
    });
    initPlugins();
    await refreshPlugins();

    try {
      const HostDemo: React.FC = () => {
        const plugins = usePluginPagesHost(true, undefined, undefined, () => undefined);
        return <UserMenu nav={plugins.nav} />;
      };
      const r = render(<HostDemo />);
      fireEvent.click(r.getByTestId('user-menu-toggle'));
      const extSection = await r.findByTestId('user-menu-extensions');
      expect(within(extSection).getByTestId('plugin-page-open-ext-pack-p1')).toBeTruthy();
      expect(within(extSection).queryByTestId('plugin-page-open-ext-pack-p7')).toBeNull();

      const toggle = within(extSection).getByTestId('user-menu-ext-toggle');
      expect(toggle.textContent).toContain('展开全部 (8)');
      fireEvent.click(toggle);
      expect(r.getByTestId('user-menu')).toBeTruthy();
      expect(within(extSection).getByTestId('plugin-page-open-ext-pack-p8')).toBeTruthy();
      expect(toggle.textContent).toContain('收起');
    } finally {
      installFakeApi({ 'plugins.list': () => [] });
      await refreshPlugins();
    }
  });
});
