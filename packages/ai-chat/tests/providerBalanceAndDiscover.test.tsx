// @vitest-environment happy-dom
/**
 * 三方服务商新版列表、自动/手动余额拉取、详情弹窗余额配置测试、外部配置文件发现与本机转发状态测试。
 */
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { ModelsPage } from '../src/components/ModelsPage';
import type {
  BalanceResult,
  DiscoveredProvider,
  GatewayState,
  ProviderInput,
  ProviderView,
} from '../src/services/gatewayClient';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/components/ConfirmDialog', () => import('./helpers/confirmViaWindow'));

const DEEPSEEK: ProviderView = {
  id: 'deepseek',
  name: 'DeepSeek',
  presetId: 'deepseek',
  enabled: true,
  urls: {
    messages: 'https://api.deepseek.com/anthropic',
    chat: 'https://api.deepseek.com/v1',
  },
  keys: [{ id: 'k1', masked: 'sk-…1111', enabled: true, decryptable: true }],
  models: [
    { id: 'deepseek-chat', enabled: true },
    { id: 'deepseek-reasoner', enabled: true },
  ],
  source: 'user',
  balanceSupported: true,
  balanceSource: 'preset',
  createdAt: 0,
  updatedAt: 0,
};

const CUSTOM_GW: ProviderView = {
  id: 'corp-gw',
  name: '公司网关',
  enabled: true,
  urls: { responses: 'https://llm.corp.example.com/v1' },
  keys: [{ id: 'k2', masked: 'sk-…2222', enabled: true, decryptable: true }],
  models: [{ id: 'gpt-5', enabled: true }],
  source: 'user',
  balanceSupported: false,
  createdAt: 0,
  updatedAt: 0,
};

function setupFake(opts: {
  providers?: ProviderView[];
  discovered?: DiscoveredProvider[];
  todayRequests?: number;
  refreshMap?: Record<string, BalanceResult>;
  forcedRefreshMap?: Record<string, BalanceResult>;
  testResult?: BalanceResult;
}) {
  const state: GatewayState = {
    status: { state: 'running', port: 19001, url: 'http://127.0.0.1:19001' },
    providers: opts.providers ?? [DEEPSEEK, CUSTOM_GW],
    clients: {
      nomi: { models: { main: 'deepseek/deepseek-chat' } },
      claude: { models: { main: 'deepseek/deepseek-chat' } },
      codex: { models: { main: 'corp-gw/gpt-5' } },
    },
    allowedPrivateHosts: [],
    port: 19001,
    todayRequests: opts.todayRequests ?? 1284,
  };
  let discoveredList = opts.discovered ?? [];
  const calls: Array<[string, unknown]> = [];

  const fake = installFakeApi(
    vi.fn(async (ch: string, input?: unknown) => {
      calls.push([ch, input]);
      switch (ch) {
        case 'gateway.state':
          return state;
        case 'gateway.catalogModels':
          return [];
        case 'provider.presets':
          return [];
        case 'cli.state':
          return { available: [], missing: [], installing: null, logs: [] };
        case 'gateway.terminalState':
          return {
            enabled: false,
            binDir: '/tmp/.nomi/bin',
            inPath: false,
            platform: 'darwin',
            rcFiles: [],
            commands: [],
          };
        case 'gateway.refreshBalances': {
          const force = Boolean((input as { force?: boolean } | undefined)?.force);
          return force && opts.forcedRefreshMap ? opts.forcedRefreshMap : (opts.refreshMap ?? {});
        }
        case 'gateway.testBalance':
          return (
            opts.testResult ?? {
              providerId: 'corp-gw',
              status: 'ok',
              amount: 18.5,
              currency: 'USD',
              checkedAt: 1000,
            }
          );
        case 'gateway.discoverProviders':
          return discoveredList;
        case 'gateway.importDiscovered': {
          const id = (input as { id: string }).id;
          const imported: ProviderView = {
            id: 'imported-zhipu',
            name: '智谱 GLM',
            presetId: 'zhipu',
            enabled: true,
            urls: { messages: 'https://open.bigmodel.cn/api/anthropic' },
            keys: [{ id: 'k9', masked: 'sk-…9999', enabled: true, decryptable: true }],
            models: [{ id: 'glm-4.5', enabled: true }],
            source: 'user',
            createdAt: 0,
            updatedAt: 0,
          };
          discoveredList = discoveredList.filter((d) => d.id !== id);
          state.providers = [...state.providers, imported];
          fake.publish('gateway.changed', null);
          return imported;
        }
        case 'gateway.upsertProvider': {
          const p = input as ProviderInput;
          const idx = state.providers.findIndex((x) => x.id === p.id);
          const updated: ProviderView = {
            ...(idx >= 0 ? state.providers[idx]! : CUSTOM_GW),
            name: p.name,
            ...(p.balance !== undefined
              ? p.balance
                ? { balance: p.balance, balanceSupported: true, balanceSource: 'custom' }
                : { balance: undefined, balanceSupported: false, balanceSource: undefined }
              : {}),
          };
          if (idx >= 0) state.providers[idx] = updated;
          fake.publish('gateway.changed', null);
          return updated;
        }
        default:
          return undefined;
      }
    }),
  );

  return { state, calls };
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  resetFakeApi();
});

describe('ModelsPage new layout, balances, discovery & relay', () => {
  it('renders provider subtitles, balances, auto refresh, manual refresh and local relay status', async () => {
    const m = setupFake({
      todayRequests: 1284,
      refreshMap: {
        deepseek: {
          providerId: 'deepseek',
          status: 'ok',
          amount: 42.1,
          currency: 'CNY',
          checkedAt: 1000,
        },
        'corp-gw': {
          providerId: 'corp-gw',
          status: 'unsupported',
          checkedAt: 1000,
        },
      },
      forcedRefreshMap: {
        deepseek: {
          providerId: 'deepseek',
          status: 'ok',
          amount: 55.25,
          currency: 'CNY',
          checkedAt: 2000,
        },
      },
    });

    render(<ModelsPage hideAssignments />);

    const dsRow = await screen.findByTestId('provider-deepseek');
    await waitFor(() => {
      expect(screen.getByTestId('provider-balance-deepseek').textContent).toContain('¥42.10');
    });
    expect(screen.getByTestId('provider-balance-corp-gw').textContent).toBe('—');
    expect(dsRow.textContent).toContain('Anthropic');
    expect(dsRow.textContent).toContain('Chat');
    expect(dsRow.textContent).toContain('2 个模型');
    expect(dsRow.textContent).toContain('用在 Nomi、Claude Code');

    const corpRow = screen.getByTestId('provider-corp-gw');
    expect(corpRow.textContent).toContain('自定义 · Responses');
    expect(corpRow.textContent).toContain('用在 Codex');

    // 页面首次加载静默自动刷新（force 不为 true）
    const firstRefresh = m.calls.find(([c]) => c === 'gateway.refreshBalances');
    expect(firstRefresh).toBeTruthy();
    expect((firstRefresh![1] as { force?: boolean } | undefined)?.force).not.toBe(true);

    // 本机转发与今日请求数
    const relay = screen.getByTestId('gateway-relay-card');
    expect(relay.textContent).toContain('本机转发');
    expect(relay.textContent).toContain('运行中');
    expect(screen.getByTestId('gateway-today-requests').textContent).toContain('1,284');

    // 点击「刷新余额」触发 force: true 并更新金额
    fireEvent.click(screen.getByTestId('refresh-balances'));
    await waitFor(() => {
      expect(screen.getByTestId('provider-balance-deepseek').textContent).toContain('¥55.25');
    });
    const forcedCall = m.calls
      .filter(([c]) => c === 'gateway.refreshBalances')
      .find(([, arg]) => (arg as { force?: boolean } | undefined)?.force === true);
    expect(forcedCall).toBeTruthy();
  });

  it('discovers providers from external configs and imports one into gateway', async () => {
    const m = setupFake({
      discovered: [
        {
          id: 'claude:env:zhipu',
          displayName: 'open.bigmodel.cn/api/anthropic',
          client: 'claude',
          sourceFile: '~/.claude/settings.json',
          sourceDetail: 'env',
          matchedPreset: 'zhipu',
          matchedName: '智谱 GLM',
          urls: { messages: 'https://open.bigmodel.cn/api/anthropic' },
          keyMasked: 'sk-…9999',
        },
      ],
    });

    render(<ModelsPage hideAssignments />);

    const section = await screen.findByTestId('discovered-providers-section');
    const row = within(section).getByTestId('discovered-claude:env:zhipu');
    expect(row.textContent).toContain('open.bigmodel.cn/api/anthropic');
    expect(row.textContent).toContain('Claude Code');
    expect(row.textContent).toContain('~/.claude/settings.json');
    expect(row.textContent).toContain('认出是 智谱 GLM');

    fireEvent.click(screen.getByTestId('discovered-import-claude:env:zhipu'));

    await waitFor(() => {
      expect(m.calls.some(([c]) => c === 'gateway.importDiscovered')).toBe(true);
    });
    await waitFor(() => {
      expect(screen.queryByTestId('discovered-claude:env:zhipu')).toBeNull();
    });
    expect(await screen.findByTestId('provider-imported-zhipu')).toBeTruthy();
  });

  it('configures custom balance endpoint in ProviderDetailDialog, tests it and saves payload', async () => {
    const m = setupFake({
      providers: [CUSTOM_GW],
      testResult: {
        providerId: 'corp-gw',
        status: 'ok',
        amount: 8.3,
        currency: 'USD',
        checkedAt: 1000,
      },
    });

    render(<ModelsPage hideAssignments />);

    fireEvent.click(await screen.findByTestId('provider-open-corp-gw'));
    const dlg = await screen.findByTestId('provider-detail');

    fireEvent.click(within(dlg).getByTestId('pd-balance-toggle'));
    fireEvent.change(within(dlg).getByTestId('pd-balance-url'), {
      target: { value: 'https://llm.corp.example.com/v1/credits' },
    });
    fireEvent.change(within(dlg).getByTestId('pd-balance-value-path'), {
      target: { value: 'data.balance' },
    });
    fireEvent.change(within(dlg).getByTestId('pd-balance-currency'), {
      target: { value: 'USD' },
    });

    fireEvent.click(within(dlg).getByTestId('pd-balance-test'));
    await waitFor(() => {
      expect(within(dlg).getByTestId('pd-balance-test-result').textContent).toContain('$8.30');
    });

    fireEvent.click(within(dlg).getByTestId('provider-detail-save'));
    await waitFor(() => {
      expect(m.calls.some(([c]) => c === 'gateway.upsertProvider')).toBe(true);
    });
    const upsertArg = m.calls.find(([c]) => c === 'gateway.upsertProvider')![1] as ProviderInput;
    expect(upsertArg.balance).toEqual({
      url: 'https://llm.corp.example.com/v1/credits',
      method: 'GET',
      auth: 'bearer',
      mode: 'field',
      valuePath: 'data.balance',
      currency: 'USD',
    });
  });
});
