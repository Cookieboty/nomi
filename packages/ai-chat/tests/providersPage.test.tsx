// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { ProvidersPage } from '../src/components/ProvidersPage';
import { resetToolQuotaMemo } from '../src/hooks/useToolQuota';
import { cliLauncherClient } from '../src/services/cliLauncherClient';
import { cliUpdateClient } from '../src/services/cliUpdateClient';
import { resetGatewayStateCache } from '../src/services/nomiModel';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const AGENTS = {
  settings: {
    enabled: true,
    stallMs: 1,
    cooldownMs: 1,
    summaryEnabled: false,
    tools: {
      codex: true,
      claude: true,
      dsh: true,
      grok: false,
      gemini: false,
    },
  },
  sessions: [],
  detected: ['claude'],
  lastRemindAt: 0,
};

function setup() {
  const calls: Array<[string, unknown]> = [];
  const invoke = vi.fn(async (ch: string, input?: unknown) => {
    calls.push([ch, input]);
    if (ch === 'agents.state' || ch === 'agents.scan') return AGENTS;
    if (ch === 'cliAccount.list') return [];
    if (ch === 'cliAccount.networkGet' || ch === 'cliAccount.networkSet')
      return { useShellProxy: ch === 'cliAccount.networkSet', shellProxy: 'http://127.0.0.1:7890' };
    if (ch === 'cliUpdate.inspect')
      return [
        { kind: 'claude', path: '/usr/bin/claude', version: '2.1.0' },
        { kind: 'codex', path: null, version: null },
      ];
    if (ch === 'cliUpdate.environment')
      return {
        nodeVersion: '22.12.0',
        nodePath: '/usr/bin/node',
        npmPath: '/usr/bin/npm',
        requirements: [{ kind: 'claude', minNode: 18, ok: true }],
      };
    return {};
  });
  installFakeApi(invoke);
  return calls;
}

beforeEach(() => localStorage.clear());
afterEach(() => {
  cleanup();
  cliUpdateClient.resetCache();
  cliLauncherClient.resetCache();
  resetToolQuotaMemo();
  resetGatewayStateCache();
  resetFakeApi();
});

describe('ProvidersPage', () => {
  it('无内层左栏：全宽拆分已安装与可安装目录，未报告的端点不猜测状态', async () => {
    setup();
    const r = render(<ProvidersPage />);
    expect(r.queryByTestId('providers-endpoint-tabs')).toBeNull();
    await waitFor(() =>
      expect(r.getByTestId('providers-endpoint-status-claude').textContent).toBe('已安装 2.1.0'),
    );
    expect(
      r
        .getByTestId('providers-installed-list')
        .querySelector('[data-testid="providers-endpoint-claude"]'),
    ).toBeTruthy();
    expect(
      r
        .getByTestId('providers-catalog')
        .querySelector('[data-testid="providers-catalog-item-codex"]'),
    ).toBeTruthy();
    expect(r.getByTestId('providers-endpoint-status-codex').textContent).toBe('未安装');
    expect(r.queryByTestId('providers-endpoint-status-grok')).toBeNull();
  });

  it('搜索框即时过滤 Agents，支持目录折叠与空搜索态清空', async () => {
    setup();
    const r = render(<ProvidersPage />);
    await waitFor(() => expect(r.getByTestId('providers-endpoint-status-claude')).toBeTruthy());

    const search = r.getByTestId('providers-search') as HTMLInputElement;
    fireEvent.change(search, { target: { value: 'codex' } });
    expect(r.queryByTestId('providers-installed-list')).toBeNull();
    expect(r.getByTestId('providers-catalog-item-codex')).toBeTruthy();

    fireEvent.change(search, { target: { value: 'not-exist-xyz' } });
    expect(r.getByTestId('providers-search-empty')).toBeTruthy();

    fireEvent.change(search, { target: { value: '' } });
    await waitFor(() => expect(r.getByTestId('providers-catalog')).toBeTruthy());

    fireEvent.click(r.getByTestId('providers-catalog-toggle'));
    expect(r.queryByTestId('providers-catalog-item-codex')).toBeNull();
    fireEvent.click(r.getByTestId('providers-catalog-toggle'));
    expect(r.getByTestId('providers-catalog-item-codex')).toBeTruthy();
  });

  it('共用一次检测；点击列表行弹出单焦点 AgentConfigModal 并复用缓存状态', async () => {
    const calls = setup();
    const r = render(<ProvidersPage onOpenModels={() => undefined} />);
    await waitFor(() => expect(r.getByTestId('providers-endpoint-status-claude')).toBeTruthy());
    expect(calls.filter(([c]) => c === 'cliUpdate.inspect')).toHaveLength(1);

    fireEvent.click(r.getByTestId('providers-endpoint-claude'));
    const modal = await waitFor(() => r.getByTestId('agent-config-modal-claude'));
    expect(modal).toBeTruthy();
    expect(r.getByTestId('cli-version-installed-claude').textContent).toBe('2.1.0');

    fireEvent.click(r.getByTestId('providers-endpoint-codex'));
    await waitFor(() => expect(r.getByTestId('agent-config-modal-codex')).toBeTruthy());
    expect(r.getByTestId('cli-version-state-codex').getAttribute('data-state')).toBe('missing');
    expect(r.getByTestId('cli-version-state-codex').textContent).not.toContain('检测中');
  });

  it('全局运行环境与代理收口至 RuntimeEnvModal，异常时亮警示横幅并可直达', async () => {
    const calls: Array<[string, unknown]> = [];
    installFakeApi(async (ch: string, input?: unknown) => {
      calls.push([ch, input]);
      if (ch === 'cliAccount.list') return [];
      if (ch === 'cliAccount.networkGet' || ch === 'cliAccount.networkSet')
        return {
          useShellProxy: ch === 'cliAccount.networkSet',
          shellProxy: 'http://127.0.0.1:7890',
        };
      if (ch === 'cliUpdate.inspect')
        return [{ kind: 'claude', path: '/usr/bin/claude', version: '2.1.0' }];
      if (ch === 'cliUpdate.environment')
        return { nodeVersion: null, nodePath: null, npmPath: null, requirements: [] };
      return {};
    });

    const r = render(<ProvidersPage onOpenModels={() => undefined} />);
    await waitFor(() => r.getByTestId('providers-runtime-warning'));
    expect(r.getByTestId('providers-env-alert-badge').textContent).toBe('运行环境需要处理');
    expect(r.queryByTestId('cli-runtime-environment')).toBeNull();
    expect(r.queryByTestId('cli-network-shell-proxy')).toBeNull();

    fireEvent.click(r.getByTestId('providers-open-env'));
    await waitFor(() => r.getByTestId('runtime-env-modal'));
    expect(r.getByTestId('cli-runtime-notice')).toBeTruthy();
    expect(r.queryByTestId('cli-network-shell-proxy')).toBeNull();
    expect(r.queryByTestId('cli-network-shell-proxy-switch')).toBeNull();
    expect(
      calls.some(([ch]) => ch === 'cliAccount.networkGet' || ch === 'cliAccount.networkSet'),
    ).toBe(false);
  });

  it('不再有「外部 CLI」：旧版本存下的选中值不会强行弹异常弹窗，正常展示列表', async () => {
    setup();
    localStorage.setItem('ai-chat:providerEndpoint', 'external');
    const r = render(<ProvidersPage onOpenModels={() => undefined} />);
    expect(r.queryByTestId('providers-endpoint-external')).toBeNull();
    await waitFor(() => expect(r.getByTestId('providers-installed-list')).toBeTruthy());
    expect(r.queryByTestId('agent-config-modal')).toBeNull();
    expect(r.queryByTestId('external-clis')).toBeNull();
  });

  it.each(['claude', 'codex', 'grok', 'kimi', 'minimax'] as const)(
    '%s：AgentConfigModal 支持三选一单焦点切换与更多菜单打开自定义启动命令弹窗',
    async (kind) => {
      installFakeApi(async (ch: string) => {
        if (ch === 'cli.launcherGet') {
          return {
            [kind]: { enabled: false, command: '', accountSource: 'nomi', hasLocalLogin: true },
          };
        }
        if (ch === 'cliAccount.list') return [];
        if (ch === 'cliUpdate.inspect')
          return [{ kind, path: `/usr/bin/${kind}`, version: '1.0.0' }];
        if (ch === 'cliUpdate.environment')
          return { nodeVersion: '22.12.0', nodePath: '/node', npmPath: '/npm', requirements: [] };
        return {};
      });

      localStorage.setItem('ai-chat:providerEndpoint', kind);
      const r = render(<ProvidersPage hideViewTabs onOpenModels={vi.fn()} />);
      expect(r.queryByTestId('providers-endpoint-monitor')).toBeNull();

      await waitFor(() => expect(r.getByTestId(`agent-config-modal-${kind}`)).toBeTruthy());
      // 单焦点：当前为官方账号视图，官方账号列表呈精简空态；本机终端未渲染到 DOM 中
      expect(r.getByTestId(`cli-accounts-${kind}`)).toBeTruthy();
      expect(r.getByTestId('cli-accounts-empty')).toBeTruthy();
      expect(r.queryByTestId(`cli-source-local-${kind}`)).toBeNull();

      // 切到本机终端模式卡：本机状态卡出现、官方账号列表收起
      fireEvent.click(r.getByTestId(`cli-mode-local-${kind}`));
      const localBadge = await waitFor(() => r.getByTestId(`cli-local-status-${kind}`));
      expect(localBadge.textContent).toBe('已检测到本机登录');
      expect(r.queryByTestId(`cli-accounts-${kind}`)).toBeNull();

      // 右上角「⋯」菜单打开自定义启动命令弹窗
      fireEvent.click(r.getByTestId(`agent-modal-more-${kind}`));
      fireEvent.click(r.getByTestId(`cli-launcher-open-${kind}`));
      expect(await waitFor(() => r.getByTestId(`cli-launcher-modal-${kind}`))).toBeTruthy();
      expect(r.getByTestId('cli-launcher-enable')).toBeTruthy();
    },
  );

  it('先选第三方供应商再显示该供应商模型列表，选中即设为默认；Gemini / dsh 省略三选一直接展示第三方', async () => {
    const calls: Array<[string, unknown]> = [];
    const gw = {
      status: { state: 'running', port: 6129, url: 'http://127.0.0.1:6129' },
      providers: [
        {
          id: 'amux',
          name: 'Amux AI',
          enabled: true,
          urls: { chat: 'https://amux.ai' },
          keys: [],
          models: [
            { id: 'gpt-6.1-sol', enabled: true, toolCalling: true },
            { id: 'gpt-haiku', enabled: true, toolCalling: true },
          ],
          source: 'user',
          createdAt: 0,
          updatedAt: 0,
        },
        {
          id: 'deep',
          name: 'DeepSeek',
          enabled: true,
          urls: { chat: 'https://api.deepseek.com' },
          keys: [],
          models: [{ id: 'deepseek-chat', enabled: true, toolCalling: true }],
          source: 'user',
          createdAt: 0,
          updatedAt: 0,
        },
      ],
      clients: {
        claude: { models: {}, newTabSource: 'official' },
        gemini: { models: {}, newTabSource: 'thirdParty' },
      },
      allowedPrivateHosts: [],
      port: 6129,
    };
    installFakeApi(async (ch: string, input?: unknown) => {
      calls.push([ch, input]);
      if (ch === 'gateway.state') return gw;
      if (ch === 'cli.launcherGet') return {};
      if (ch === 'cliAccount.list') return [];
      if (ch === 'cliUpdate.inspect')
        return [
          { kind: 'claude', path: '/usr/bin/claude', version: '2.1.0' },
          { kind: 'gemini', path: '/usr/bin/gemini', version: '1.0.0' },
        ];
      if (ch === 'cliUpdate.environment')
        return {
          nodeVersion: '22.12.0',
          nodePath: '/usr/bin/node',
          npmPath: '/npm',
          requirements: [],
        };
      return {};
    });

    const onOpenModels = vi.fn();
    const r = render(<ProvidersPage hideViewTabs onOpenModels={onOpenModels} />);
    await waitFor(() => expect(r.getByTestId('providers-endpoint-claude')).toBeTruthy());

    // 点击 Claude 行弹出配置窗口并切换到「第三方模型」模式卡
    fireEvent.click(r.getByTestId('providers-endpoint-claude'));
    await waitFor(() => expect(r.getByTestId('agent-config-modal-claude')).toBeTruthy());
    fireEvent.click(r.getByTestId('cli-mode-thirdParty-claude'));

    // 多个第三方供应商且尚未配置第三方模型时：只列出供应商，不提前展开模型选择器
    await waitFor(() => expect(r.getByTestId('cli-tp-providers-claude')).toBeTruthy());
    expect(r.getByTestId('cli-tp-provider-claude-amux')).toBeTruthy();
    expect(r.getByTestId('cli-tp-provider-claude-deep')).toBeTruthy();
    expect(r.queryByTestId('cli-main-claude')).toBeNull();
    expect(r.getByTestId('cli-tp-choose-hint-claude')).toBeTruthy();

    // 先点选 Amux AI，再显示并只显示 Amux AI 的模型；选中具体模型时同时设第三方为新会话默认
    fireEvent.click(r.getByTestId('cli-tp-provider-claude-amux'));
    const mainPicker = (await waitFor(() => r.getByTestId('cli-main-claude'))) as HTMLSelectElement;
    const optionValues = [...mainPicker.options].map((o) => o.value);
    expect(optionValues).toContain('amux/gpt-6.1-sol');
    expect(optionValues).not.toContain('deep/deepseek-chat');

    fireEvent.change(mainPicker, { target: { value: 'amux/gpt-6.1-sol' } });
    await waitFor(() =>
      expect(calls).toContainEqual([
        'gateway.setAssignment',
        {
          client: 'claude',
          patch: {
            models: { main: 'amux/gpt-6.1-sol' },
            newTabSource: 'thirdParty',
            newTabAccountId: null,
          },
        },
      ]),
    );

    // 展开各档模型（Opus/Sonnet/Haiku/Fable、子代理、辅助模型）
    fireEvent.click(r.getByTestId('cli-tiers-toggle'));
    expect(r.getByTestId('cli-tier-opus')).toBeTruthy();
    expect(r.getByTestId('cli-tier-haiku')).toBeTruthy();
    expect(r.getByTestId('cli-subagent')).toBeTruthy();
    expect(r.getByTestId('cli-helper-claude')).toBeTruthy();

    // 切换到 Gemini（仅第三方）：不渲染三选一模式卡、不出现本机或官方区；选供应商即自动设默认模型
    fireEvent.click(r.getByTestId('providers-endpoint-gemini'));
    await waitFor(() => expect(r.getByTestId('agent-config-modal-gemini')).toBeTruthy());
    expect(r.queryByTestId('cli-mode-official-gemini')).toBeNull();
    expect(r.queryByTestId('cli-accounts-gemini')).toBeNull();
    expect(r.queryByTestId('cli-source-local-gemini')).toBeNull();
    fireEvent.click(r.getByTestId('cli-tp-provider-gemini-amux'));
    const geminiPicker = await waitFor(() => r.getByTestId('cli-main-gemini'));
    fireEvent.change(geminiPicker, { target: { value: 'amux/gpt-6.1-sol' } });
    await waitFor(() =>
      expect(calls).toContainEqual([
        'gateway.setAssignment',
        {
          client: 'gemini',
          patch: {
            models: { main: 'amux/gpt-6.1-sol' },
            newTabSource: 'thirdParty',
            newTabAccountId: null,
          },
        },
      ]),
    );

    // 「管理供应商」入口正常工作
    fireEvent.click(r.getByTestId('cli-open-models'));
    expect(onOpenModels).toHaveBeenCalledTimes(1);
  });

  it('antigravity（仅本机登录且支持一键安装）：在 AgentConfigModal 呈现本机授权面板与一键安装', async () => {
    const calls: string[] = [];
    installFakeApi(async (ch: string) => {
      calls.push(ch);
      if (ch === 'cliAccount.list') return [];
      if (ch === 'cliUpdate.inspect')
        return [
          {
            kind: 'antigravity',
            path: null,
            version: null,
            latest: null,
            installMethod: 'unknown',
            updateAvailable: false,
            updateSupported: true,
            installSupported: true,
          },
        ];
      if (ch === 'cliUpdate.preview')
        return {
          kind: 'antigravity',
          mode: 'install',
          scope: 'global',
          argv: ['bash', '-c', 'curl -fsSL https://antigravity.google/cli/install.sh | bash'],
          command: 'curl -fsSL https://antigravity.google/cli/install.sh | bash',
          requirements: [{ id: 'curl', ok: true, label: 'curl', detail: '/usr/bin/curl' }],
          blockers: [],
        };
      if (ch === 'cliUpdate.run')
        return { ok: true, log: '', version: '1.5.0', path: '/Users/test/.local/bin/agy' };
      if (ch === 'cliUpdate.environment')
        return {
          nodeVersion: '22.12.0',
          nodePath: '/usr/bin/node',
          npmPath: '/usr/bin/npm',
          requirements: [],
        };
      return {};
    });

    localStorage.setItem('ai-chat:providerEndpoint', 'antigravity');
    const r = render(<ProvidersPage hideViewTabs onOpenModels={vi.fn()} />);
    await waitFor(() => expect(r.getByTestId('agent-config-modal-antigravity')).toBeTruthy());
    expect(r.getByTestId('cli-local-only-antigravity')).toBeTruthy();
    expect(r.queryByTestId('cli-accounts-antigravity')).toBeNull();
    expect(r.queryByTestId('cli-third-party-antigravity')).toBeNull();
    const actionBtn = await waitFor(() => r.getByTestId('cli-version-action-antigravity'));
    expect(actionBtn.textContent).toBe('一键安装');

    fireEvent.click(actionBtn);
    await waitFor(() => expect(calls).toContain('cliUpdate.preview'));
    await waitFor(() => expect(calls).toContain('cliUpdate.run'));
  });

  it('可安装目录点击「安装」后，安装成功会由主进程事件热晋升进入「已安装」分组', async () => {
    const calls: string[] = [];
    let inspectedRows = [
      { kind: 'claude', path: '/usr/bin/claude', version: '2.1.0' },
      { kind: 'codex', path: null as string | null, version: null as string | null },
    ];
    const fake = installFakeApi(async (ch: string) => {
      calls.push(ch);
      if (ch === 'cliAccount.list') return [];
      if (ch === 'cliUpdate.inspect') return inspectedRows;
      if (ch === 'cliUpdate.preview')
        return {
          kind: 'codex',
          mode: 'install',
          scope: 'global',
          argv: ['npm', 'install', '-g', '@openai/codex'],
          command: 'npm install -g @openai/codex',
          requirements: [{ id: 'npm', ok: true, label: 'npm', detail: '10.0.0' }],
          blockers: [],
        };
      if (ch === 'cliUpdate.run') {
        inspectedRows = [
          { kind: 'claude', path: '/usr/bin/claude', version: '2.1.0' },
          { kind: 'codex', path: '/usr/bin/codex', version: '0.5.0' },
        ];
        return { ok: true, log: '', version: '0.5.0', path: '/usr/bin/codex' };
      }
      if (ch === 'cliUpdate.environment')
        return { nodeVersion: '22.12.0', nodePath: '/node', npmPath: '/npm', requirements: [] };
      return {};
    });

    const r = render(<ProvidersPage onOpenModels={vi.fn()} />);
    const installBtn = await waitFor(() => r.getByTestId('providers-install-codex'));
    fireEvent.click(installBtn);

    await waitFor(() => expect(calls).toContain('cliUpdate.preview'));
    await waitFor(() => expect(calls).toContain('cliUpdate.run'));

    await fake.emit('cliUpdate.event', {
      kind: 'inspect',
      phase: 'updated',
      rows: inspectedRows,
    });

    await waitFor(() => {
      const inst = r.getByTestId('providers-installed-list');
      expect(inst.querySelector('[data-testid="providers-endpoint-codex"]')).toBeTruthy();
    });
    expect(r.queryByTestId('providers-catalog-item-codex')).toBeNull();
  });

  it('「监视与会话」：活跃会话超过 20 条时分页', async () => {
    const sessions = Array.from({ length: 25 }, (_, i) => ({
      id: `s${i}`,
      kind: 'codex',
      title: `会话 ${i}`,
      status: 'running',
      mtime: Date.now() - i * 1000,
      path: `/tmp/s${i}.jsonl`,
      source: 'file',
    }));
    installFakeApi(async (ch: string) => {
      if (ch === 'agents.state' || ch === 'agents.scan') return { ...AGENTS, sessions };
      return {};
    });
    localStorage.setItem('ai-chat:providerEndpoint', 'monitor');
    const r = render(<ProvidersPage />);
    await waitFor(() => r.getByTestId('agents-sessions-pager'));
    const rows = () =>
      r.getByTestId('agents-sessions').querySelectorAll('[data-testid="agents-session-file"]');
    expect(rows().length).toBe(20);
    expect(r.getByTestId('agents-sessions-page').textContent).toContain('25');
    fireEvent.click(r.getByTestId('agents-sessions-page-next'));
    await waitFor(() => expect(rows().length).toBe(5));
  });

  it('「监视与会话」标签：监视开关、检测到的工具、立即扫描；与提醒设置分开', async () => {
    const calls = setup();
    localStorage.setItem('ai-chat:providerEndpoint', 'monitor');
    const onNotify = vi.fn();
    const r = render(<ProvidersPage onOpenNotify={onNotify} />);
    await waitFor(() => r.getByTestId('coding-monitor'));
    await waitFor(() => r.getByTestId('agents-enabled'));
    expect(r.queryByTestId('agents-os-notify')).toBeNull();
    fireEvent.click(r.getByTestId('agents-summary'));
    await waitFor(() =>
      expect(
        calls.some(
          ([c, p]) =>
            c === 'agents.setSettings' &&
            (p as { summaryEnabled?: boolean } | undefined)?.summaryEnabled === true,
        ),
      ).toBe(true),
    );
    expect(r.getByTestId('agents-tool-claude')).toBeTruthy();
    fireEvent.click(r.getByTestId('agents-scan'));
    await waitFor(() => expect(calls.some(([c]) => c === 'agents.scan')).toBe(true));
    fireEvent.click(r.getByTestId('agents-open-notify'));
    expect(onNotify).toHaveBeenCalled();
    expect(r.queryByTestId('sched-panel')).toBeNull();
  });

  it('过滤视频/向量等非文本模型，且未设置模型时不盲取唯一供应商第 1 个模型而显示「未设置」', async () => {
    const calls: Array<[string, unknown]> = [];
    const gw = {
      status: { state: 'running', port: 6129, url: 'http://127.0.0.1:6129' },
      providers: [
        {
          id: 'maas',
          name: 'MAAS',
          enabled: true,
          urls: { chat: 'https://maas.example.com' },
          keys: [],
          models: [
            { id: 'happyhorse-1.0', enabled: true },
            { id: 'bge-embed', enabled: true },
            { id: 'deepseek-v4.1-flash', enabled: true, toolCalling: true },
          ],
          source: 'user',
          createdAt: 0,
          updatedAt: 0,
        },
      ],
      clients: {
        claude: { models: { main: 'maas/deepseek-v4.1-flash' }, newTabSource: 'thirdParty' },
        gemini: { models: {} },
        grok: { models: {} },
        kimi: { models: {} },
        minimax: { models: {} },
      },
      allowedPrivateHosts: [],
      port: 6129,
    };
    installFakeApi(async (ch: string, input?: unknown) => {
      calls.push([ch, input]);
      if (ch === 'gateway.state') return gw;
      if (ch === 'cli.launcherGet') return {};
      if (ch === 'cliAccount.list') return [];
      if (ch === 'cliUpdate.inspect')
        return [
          { kind: 'claude', path: '/usr/bin/claude', version: '2.1.337' },
          { kind: 'gemini', path: '/usr/bin/gemini', version: '0.73.0' },
          { kind: 'grok', path: '/usr/bin/grok', version: '1.0.106' },
          { kind: 'kimi', path: '/usr/bin/kimi', version: '2.9.1' },
          { kind: 'minimax', path: '/usr/bin/mcode', version: '0.8.5' },
        ];
      if (ch === 'cliUpdate.environment')
        return { nodeVersion: '22.12.0', nodePath: '/node', npmPath: '/npm', requirements: [] };
      return {};
    });

    const r = render(<ProvidersPage hideViewTabs onOpenModels={vi.fn()} />);

    await waitFor(() =>
      expect(r.getByTestId('providers-endpoint-default-claude').textContent).toBe(
        'MAAS / deepseek-v4.1-flash',
      ),
    );

    for (const kind of ['gemini', 'grok', 'kimi', 'minimax'] as const) {
      expect(r.queryByTestId(`providers-endpoint-default-${kind}`)).toBeNull();
      const unsetSlot = r.getByTestId(`providers-endpoint-unset-${kind}`);
      expect(unsetSlot.textContent).toBe('未设置');
      expect(unsetSlot.textContent).not.toContain('happyhorse-1.0');
    }

    // 打开未配置的 Gemini 弹窗并点选 MAAS：绝不静默提交写入，且选择器已剔除非文本模型
    fireEvent.click(r.getByTestId('providers-endpoint-gemini'));
    await waitFor(() => expect(r.getByTestId('cli-tp-provider-gemini-maas')).toBeTruthy());
    const writesBefore = calls.filter(([c]) => c === 'gateway.setAssignment').length;
    fireEvent.click(r.getByTestId('cli-tp-provider-gemini-maas'));
    expect(calls.filter(([c]) => c === 'gateway.setAssignment').length).toBe(writesBefore);

    const picker = (await waitFor(() => r.getByTestId('cli-main-gemini'))) as HTMLSelectElement;
    const optionValues = [...picker.options].map((o) => o.value);
    expect(optionValues).toContain('maas/deepseek-v4.1-flash');
    expect(optionValues).not.toContain('maas/happyhorse-1.0');
    expect(optionValues).not.toContain('maas/bge-embed');
  });

  it('配置了官方账号或本机登录的 Agent 靠前排序，卡片直出套餐与实时额度且支持独立刷新', async () => {
    const calls: Array<[string, unknown]> = [];
    const gw = {
      status: { state: 'running', port: 6129, url: 'http://127.0.0.1:6129' },
      providers: [
        {
          id: 'maas',
          name: 'MAAS',
          enabled: true,
          urls: { chat: 'https://maas.example.com' },
          keys: [],
          models: [{ id: 'deepseek-v4.1-flash', enabled: true, toolCalling: true }],
          source: 'user',
          createdAt: 0,
          updatedAt: 0,
        },
      ],
      clients: {
        claude: { models: {} },
        codex: { models: { main: 'maas/deepseek-v4.1-flash' }, newTabSource: 'thirdParty' },
        grok: { models: {}, newTabSource: 'official', newTabAccountId: 'acc-grok' },
        kimi: { models: {} },
        gemini: { models: {} },
        antigravity: { models: {} },
      },
      allowedPrivateHosts: [],
      port: 6129,
    };

    const quotaEntries = [
      {
        id: 'grok',
        label: 'Grok',
        status: 'ok',
        auth: 'subscription',
        plan: 'SuperGrok Heavy',
        windows: [
          {
            id: 'weekly',
            windowMinutes: 10080,
            usedPercent: 11,
            resetAt: Date.now() + 86_400_000,
          },
        ],
        updatedAt: Date.now(),
      },
      {
        id: 'antigravity',
        label: 'Antigravity CLI',
        status: 'ok',
        auth: 'subscription',
        windows: [
          {
            id: 'gemini-5h',
            windowMinutes: 300,
            usedPercent: 20,
            resetAt: Date.now() + 3_600_000,
          },
        ],
        updatedAt: Date.now(),
      },
    ];

    installFakeApi(async (ch: string, input?: unknown) => {
      calls.push([ch, input]);
      if (ch === 'gateway.state') return gw;
      if (ch === 'cli.launcherGet') {
        return {
          codex: { enabled: false, command: '', accountSource: 'nomi', hasLocalLogin: false },
          kimi: { enabled: false, command: '', accountSource: 'local', hasLocalLogin: true },
          antigravity: { enabled: false, command: '', accountSource: 'local', hasLocalLogin: true },
        };
      }
      if (ch === 'cliAccount.list') {
        const kind = (input as { kind?: string } | undefined)?.kind;
        if (kind === 'grok') {
          return [
            {
              id: 'acc-grok',
              kind: 'grok',
              label: 'cookieboty',
              active: true,
              loggedIn: true,
              needsLogin: false,
              identity: { name: 'cookieboty', plan: 'SuperGrok Heavy' },
            },
          ];
        }
        return [];
      }
      if (ch === 'cli.localAuthStatus') {
        return {
          kind: 'antigravity',
          loggedIn: true,
          state: 'official',
          canLogin: true,
          canLogout: true,
        };
      }
      if (ch === 'cliUpdate.inspect') {
        return [
          { kind: 'claude', path: '/usr/bin/claude', version: '2.1.337' },
          { kind: 'codex', path: '/usr/bin/codex', version: '0.175.0' },
          { kind: 'grok', path: '/usr/bin/grok', version: '1.0.106' },
          { kind: 'kimi', path: '/usr/bin/kimi', version: '2.9.1' },
          { kind: 'gemini', path: '/usr/bin/gemini', version: '0.73.0' },
          { kind: 'antigravity', path: '/usr/bin/agy', version: '1.5.27' },
        ];
      }
      if (ch === 'cliUpdate.environment') {
        return { nodeVersion: '22.12.0', nodePath: '/node', npmPath: '/npm', requirements: [] };
      }
      if (ch === 'usage.state') {
        return { settings: { activeQuotaRefresh: true } };
      }
      if (ch === 'usage.quota') {
        return quotaEntries;
      }
      if (ch === 'usage.quotaRefresh') {
        return { entries: quotaEntries };
      }
      return {};
    });

    const r = render(<ProvidersPage hideViewTabs onOpenModels={vi.fn()} />);

    await waitFor(() => {
      expect(r.getByTestId('providers-card-quota-grok')).toBeTruthy();
      expect(r.getByTestId('providers-card-quota-antigravity')).toBeTruthy();
      expect(r.getByTestId('providers-card-account-kimi')).toBeTruthy();
    });

    // 排序断言：有官方/本机账号且带实时额度（grok、antigravity）> 仅本机登录无额度（kimi）> 第三方模型（codex）> 未设置（claude、gemini）
    const listEl = r.getByTestId('providers-installed-list');
    const cardKinds = Array.from(listEl.querySelectorAll('[data-testid^="providers-row-"]')).map(
      (el) => el.getAttribute('data-testid')?.replace('providers-row-', ''),
    );
    expect(cardKinds).toEqual(['grok', 'antigravity', 'kimi', 'codex', 'claude', 'gemini']);

    // 主力账号卡组（providers-account-grid）独立承载已连账号卡，不与常规网格混拉行高
    const accountGrid = r.getByTestId('providers-account-grid');
    const accountKinds = Array.from(
      accountGrid.querySelectorAll('[data-testid^="providers-row-"]'),
    ).map((el) => el.getAttribute('data-testid')?.replace('providers-row-', ''));
    expect(accountKinds).toEqual(['grok', 'antigravity', 'kimi']);

    // 卡片直出套餐、账号身份与剩余百分比
    expect(r.getByTestId('providers-card-plan-grok').textContent).toBe('SuperGrok Heavy');
    expect(r.getByTestId('providers-card-account-grok').textContent).toContain('cookieboty');
    expect(r.getByTestId('providers-card-quota-grok').textContent).toContain('剩余 89%');
    expect(r.getByTestId('providers-card-quota-antigravity').textContent).toContain('剩余 80%');
    expect(r.getByTestId('providers-endpoint-default-codex').textContent).toBe(
      'MAAS / deepseek-v4.1-flash',
    );
    expect(r.getByTestId('providers-endpoint-unset-claude').textContent).toBe('未设置');

    // 点击卡片右上角独立刷新按钮：只触发 usage.quotaRefresh，不打开配置弹窗
    fireEvent.click(r.getByTestId('providers-card-quota-refresh-grok'));
    await waitFor(() => expect(calls).toContainEqual(['usage.quotaRefresh', { tool: 'grok' }]));
    expect(r.queryByTestId('agent-config-modal')).toBeNull();
  });

  it('同时配置了官方账号和第三方默认模型时，仍置顶并双通道直观展示而不污染默认文案', async () => {
    const gw = {
      status: { state: 'running', port: 6129, url: 'http://127.0.0.1:6129' },
      providers: [
        {
          id: 'maas',
          name: 'MAAS',
          enabled: true,
          urls: { chat: 'https://maas.example.com' },
          keys: [],
          models: [{ id: 'deepseek-v4.1-flash', enabled: true, toolCalling: true }],
          source: 'user',
          createdAt: 0,
          updatedAt: 0,
        },
      ],
      clients: {
        claude: { models: { main: 'maas/deepseek-v4.1-flash' }, newTabSource: 'thirdParty' },
        codex: { models: { main: 'maas/deepseek-v4.1-flash' }, newTabSource: 'thirdParty' },
      },
      allowedPrivateHosts: [],
      port: 6129,
    };

    installFakeApi(async (ch: string, input?: unknown) => {
      if (ch === 'gateway.state') return gw;
      if (ch === 'cli.launcherGet') return {};
      if (ch === 'cliAccount.list') {
        const kind = (input as { kind?: string } | undefined)?.kind;
        if (kind === 'codex') {
          return [
            {
              id: 'acc-codex',
              kind: 'codex',
              label: 'work@studio.dev',
              active: true,
              loggedIn: true,
              needsLogin: false,
              identity: { email: 'work@studio.dev', plan: 'Pro' },
            },
          ];
        }
        return [];
      }
      if (ch === 'cliUpdate.inspect') {
        return [
          { kind: 'claude', path: '/usr/bin/claude', version: '2.1.337' },
          { kind: 'codex', path: '/usr/bin/codex', version: '0.175.0' },
        ];
      }
      if (ch === 'cliUpdate.environment') {
        return { nodeVersion: '22.12.0', nodePath: '/node', npmPath: '/npm', requirements: [] };
      }
      if (ch === 'usage.state') return { settings: { activeQuotaRefresh: true } };
      if (ch === 'usage.quota') {
        return [
          {
            id: 'codex',
            label: 'Codex',
            status: 'ok',
            auth: 'subscription',
            plan: 'Pro',
            windows: [
              { id: '5h', windowMinutes: 300, usedPercent: 15, resetAt: Date.now() + 600_000 },
            ],
            updatedAt: Date.now(),
          },
        ];
      }
      return {};
    });

    const r = render(<ProvidersPage hideViewTabs onOpenModels={vi.fn()} />);

    await waitFor(() => {
      expect(r.getByTestId('providers-card-account-codex')).toBeTruthy();
      expect(r.getByTestId('providers-card-quota-codex')).toBeTruthy();
    });

    // codex 虽然默认走第三方，但因配置了官方账号且带实时额度，排在只有第三方的 claude 前面
    const listEl = r.getByTestId('providers-installed-list');
    const cardKinds = Array.from(listEl.querySelectorAll('[data-testid^="providers-row-"]')).map(
      (el) => el.getAttribute('data-testid')?.replace('providers-row-', ''),
    );
    expect(cardKinds).toEqual(['codex', 'claude']);

    expect(r.getByTestId('providers-card-account-codex').textContent).toContain('work@studio.dev');
    expect(r.getByTestId('providers-card-plan-codex').textContent).toBe('Pro');
    expect(r.getByTestId('providers-card-quota-codex').textContent).toContain('剩余 85%');
    // 严格保持默认接入源节点文本纯净
    expect(r.getByTestId('providers-endpoint-default-codex').textContent).toBe(
      'MAAS / deepseek-v4.1-flash',
    );
  });

  it('可安装目录与已安装更新支持多个 CLI 同时进行，且初始恢复 cliUpdate.busy 状态', async () => {
    const deferred = () => {
      let resolve!: (v: unknown) => void;
      const promise = new Promise<unknown>((res) => {
        resolve = res;
      });
      return { promise, resolve };
    };
    const runs = new Map<string, ReturnType<typeof deferred>>();
    let busyInitial = ['antigravity'];
    const inspectedRows = [
      {
        kind: 'claude',
        path: '/usr/bin/claude',
        version: '2.1.0',
        latest: '2.2.0',
        updateAvailable: true,
        updateSupported: true,
      },
      { kind: 'antigravity', path: null, version: null, updateSupported: true },
      { kind: 'cursor', path: null, version: null, updateSupported: true },
    ];

    installFakeApi(async (ch: string, input?: unknown) => {
      if (ch === 'cliAccount.list') return [];
      if (ch === 'cliUpdate.inspect') return inspectedRows;
      if (ch === 'cliUpdate.busy') return busyInitial;
      if (ch === 'cliUpdate.environment')
        return { nodeVersion: '22.12.0', nodePath: '/node', npmPath: '/npm', requirements: [] };
      if (ch === 'cliUpdate.preview') {
        const kind = (input as { kind?: string } | undefined)?.kind ?? '';
        return {
          kind,
          mode: kind === 'claude' ? 'update' : 'install',
          scope: 'global',
          argv: [kind],
          command: kind,
          requirements: [],
          blockers: [],
        };
      }
      if (ch === 'cliUpdate.run') {
        const kind = (input as { kind?: string } | undefined)?.kind ?? '';
        const d = deferred();
        runs.set(kind, d);
        return d.promise;
      }
      return {};
    });

    // 1. 挂载时从 cliUpdate.busy 恢复进行中状态：antigravity 置为「安装中…」，cursor 仍可点
    const r = render(<ProvidersPage hideViewTabs onOpenModels={vi.fn()} />);
    const agyBtn = await waitFor(() => r.getByTestId('providers-install-antigravity'));
    const curBtn = r.getByTestId('providers-install-cursor');
    const claudeUpdateBtn = r.getByTestId('providers-quick-update-claude');
    await waitFor(() => expect((agyBtn as HTMLButtonElement).disabled).toBe(true));
    expect((curBtn as HTMLButtonElement).disabled).toBe(false);
    expect((claudeUpdateBtn as HTMLButtonElement).disabled).toBe(false);

    // 重新挂载且初始空闲，测试同时发起 antigravity、cursor 安装与 claude 更新
    cleanup();
    busyInitial = [];
    const fake = installFakeApi(async (ch: string, input?: unknown) => {
      if (ch === 'cliAccount.list') return [];
      if (ch === 'cliUpdate.inspect') return inspectedRows;
      if (ch === 'cliUpdate.busy') return busyInitial;
      if (ch === 'cliUpdate.environment')
        return { nodeVersion: '22.12.0', nodePath: '/node', npmPath: '/npm', requirements: [] };
      if (ch === 'cliUpdate.preview') {
        const kind = (input as { kind?: string } | undefined)?.kind ?? '';
        return {
          kind,
          mode: kind === 'claude' ? 'update' : 'install',
          scope: 'global',
          argv: [kind],
          command: kind,
          requirements: [],
          blockers: [],
        };
      }
      if (ch === 'cliUpdate.run') {
        const kind = (input as { kind?: string } | undefined)?.kind ?? '';
        const d = deferred();
        runs.set(kind, d);
        return d.promise;
      }
      return {};
    });

    const r2 = render(<ProvidersPage hideViewTabs onOpenModels={vi.fn()} />);
    const agyBtn2 = (await waitFor(() =>
      r2.getByTestId('providers-install-antigravity'),
    )) as HTMLButtonElement;
    const curBtn2 = r2.getByTestId('providers-install-cursor') as HTMLButtonElement;
    const claudeBtn2 = r2.getByTestId('providers-quick-update-claude') as HTMLButtonElement;

    fireEvent.click(agyBtn2);
    fireEvent.click(curBtn2);
    fireEvent.click(claudeBtn2);

    await waitFor(() => {
      expect(runs.has('antigravity')).toBe(true);
      expect(runs.has('cursor')).toBe(true);
      expect(runs.has('claude')).toBe(true);
    });
    expect(agyBtn2.disabled).toBe(true);
    expect(curBtn2.disabled).toBe(true);
    expect(claudeBtn2.disabled).toBe(true);

    // 2. cursor 先完成：不能清掉 antigravity 与 claude 的进行中状态
    runs.get('cursor')!.resolve({ ok: true, log: 'ok', version: '1.0.0', path: '/bin/cursor' });
    await waitFor(() => expect(curBtn2.disabled).toBe(false));
    expect(agyBtn2.disabled).toBe(true);
    expect(claudeBtn2.disabled).toBe(true);

    // 3. antigravity 失败且报错独立展示，不干扰仍在更新的 claude
    runs.get('antigravity')!.resolve({ ok: false, log: 'network error', version: null });
    await waitFor(() =>
      expect(r2.getAllByTestId('providers-install-error').length).toBeGreaterThan(0),
    );
    expect(agyBtn2.disabled).toBe(false);
    expect(claudeBtn2.disabled).toBe(true);

    // 4. 外部（如配置弹窗）发出的事件也能同步状态
    runs
      .get('claude')!
      .resolve({ ok: true, log: 'updated', version: '2.2.0', path: '/usr/bin/claude' });
    await waitFor(() => expect(claudeBtn2.disabled).toBe(false));
    await fake.emit('cliUpdate.event', {
      kind: 'cursor',
      mode: 'install',
      phase: 'start',
      argv: [],
    });
    await waitFor(() => expect(curBtn2.disabled).toBe(true));
    await fake.emit('cliUpdate.event', {
      kind: 'cursor',
      mode: 'install',
      phase: 'done',
      version: '1.0.0',
    });
    await waitFor(() => expect(curBtn2.disabled).toBe(false));
  });
});
