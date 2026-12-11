// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { RunnerModelPicker, type RunnerSpecValue } from '../src/components/RunnerModelPicker';
import { resetAutoRefreshedAccounts } from '../src/hooks/useCliAccounts';
import { resetAccountLabelCache } from '../src/services/cliAccountClient';
import type { GatewayState } from '../src/services/gatewayClient';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

beforeEach(() => {
  resetAccountLabelCache();
  resetAutoRefreshedAccounts();
});
afterEach(() => {
  resetAccountLabelCache();
  resetAutoRefreshedAccounts();
  cleanup();
  resetFakeApi();
});

const gateway = {
  status: { state: 'running', port: 6129, url: 'http://127.0.0.1:6129' },
  providers: [],
  clients: {},
} as unknown as GatewayState;

const officialAccount = {
  id: 'acct-work',
  kind: 'claude',
  label: 'Work Pro',
  loggedIn: true,
  identity: { key: 'work@example.com', email: 'work@example.com', plan: 'Pro' },
  active: true,
  inUse: 0,
  createdAt: 0,
};

const initial: RunnerSpecValue = {
  cli: 'claude',
  source: 'official',
  accountId: 'acct-work',
  model: null,
  reasoningEffort: null,
};

type CatalogCall = { backend: string; source?: string };

/** 两个登录都在：本机登录与官方账号的模型目录不同 */
function installLocalOnly(
  modelCatalog: (in_: { backend: string; source?: string }) => unknown,
  calls: CatalogCall[],
) {
  installFakeApi({
    'cliAccount.list': () => [],
    'cli.launcherGet': () => ({
      claude: { accountSource: 'local', enabled: false, command: '', hasLocalLogin: true },
    }),
    'harness.modelCatalog': (in_: { backend: string; source?: string }) => {
      calls.push({ backend: in_.backend, source: in_.source });
      return modelCatalog(in_);
    },
  });
}

function installOfficialOnly(
  modelCatalog: (in_: { backend: string; source?: string }) => unknown,
  calls: CatalogCall[],
) {
  installFakeApi({
    'cliAccount.list': () => [officialAccount],
    'cli.launcherGet': () => ({
      claude: { accountSource: 'nomi', enabled: false, command: '', hasLocalLogin: false },
    }),
    'harness.modelCatalog': (in_: { backend: string; source?: string }) => {
      calls.push({ backend: in_.backend, source: in_.source });
      return modelCatalog(in_);
    },
  });
}

function installBothLogins(
  modelCatalog: (in_: { backend: string; source?: string }) => unknown,
  calls: CatalogCall[],
) {
  installFakeApi({
    'cliAccount.list': () => [officialAccount],
    'cli.launcherGet': () => ({
      claude: { accountSource: 'nomi', enabled: false, command: '', hasLocalLogin: true },
    }),
    'cli.launcherTest': () => ({ ok: true, version: '1.0.0' }),
    'harness.modelCatalog': (in_: { backend: string; source?: string }) => {
      calls.push({ backend: in_.backend, source: in_.source });
      return modelCatalog(in_);
    },
  });
}

function mountPicker(value: RunnerSpecValue = initial) {
  return render(
    <RunnerModelPicker
      open
      value={value}
      installed={['claude']}
      localAvailable={{ claude: true }}
      gateway={gateway}
      onConfirm={() => undefined}
      onClose={() => undefined}
      onOpenProviders={() => undefined}
    />,
  );
}

const payload = (source: string | undefined, label?: string) => ({
  backend: 'claude',
  models: [{ id: `${source}-only-model`, label, efforts: [], contextWindow: 200000 }],
  defaultModel: null,
});

/** 官方/本机模型下拉里的选项文字（透明原生 <select> 带 aria-hidden，按作用域取） */
function optionTexts(r: ReturnType<typeof mountPicker>): string[] {
  const select = r.queryByTestId('runner-picker-official-model') as HTMLSelectElement | null;
  const opts = select?.options as ArrayLike<HTMLOptionElement> | undefined;
  return opts
    ? (Array.prototype.map.call(opts, (o: HTMLOptionElement) => o.textContent ?? '') as string[])
    : [];
}

/** 让挂起的 Promise 回调跑完（不去等那条故意挂住的请求） */
const drain = () => new Promise<void>((resolve) => setTimeout(resolve, 0));

describe('RunnerModelPicker model catalog by source', () => {
  it('local-only sign-in requests the local catalog', async () => {
    const calls: CatalogCall[] = [];
    installLocalOnly((in_) => payload(in_.source, 'Local Only'), calls);
    const r = mountPicker({ ...initial, source: 'local', accountId: null });
    await waitFor(() => expect(optionTexts(r)).toContain('Local Only'));
    expect(calls.every((c) => c.source === 'local')).toBe(true);
    // 没有官方账号时不出官方账号行
    expect(r.queryByTestId('runner-picker-official-acct-work')).toBeNull();
  });

  it('official-only sign-in requests the official catalog', async () => {
    const calls: CatalogCall[] = [];
    installOfficialOnly((in_) => payload(in_.source, 'Official Only'), calls);
    const r = mountPicker();
    await waitFor(() => expect(optionTexts(r)).toContain('Official Only'));
    expect(calls).toContainEqual({ backend: 'claude', source: 'official' });
    expect(calls.every((c) => c.source === 'official' || c.source === undefined)).toBe(true);
  });

  it('drops a late local catalog response after switching CLI before switching back', async () => {
    const calls: CatalogCall[] = [];
    let releaseLocal: (() => void) | null = null;
    installBothLogins((in_) => {
      const data = payload(in_.source, in_.backend === 'claude' ? 'Claude Local' : 'Other Local');
      if (!(in_.source === 'local' && in_.backend === 'claude')) return data;
      return new Promise((resolve) => {
        releaseLocal = () => resolve(data);
      });
    }, calls);
    const r = mountPicker({ ...initial, source: 'local', accountId: null });
    await waitFor(() => expect(r.getByTestId('runner-picker-official-acct-work')).toBeTruthy());
    fireEvent.click(r.getByTestId('runner-picker-local'));
    await waitFor(() => expect(calls).toContainEqual({ backend: 'claude', source: 'local' }));
    // 切走 CLI 再切回来：claude 的旧请求晚到，不能覆盖当前（新一次）的目录
    await waitFor(() => expect(r.getByTestId('runner-picker-cli-codex')).toBeTruthy());
    fireEvent.click(r.getByTestId('runner-picker-cli-codex'));
    await drain();
    const late = releaseLocal as unknown as (() => void) | null;
    if (late) late();
    await drain();
    await drain();
    const before = optionTexts(r);
    fireEvent.click(r.getByTestId('runner-picker-cli-claude'));
    await waitFor(() => expect(optionTexts(r)).toContain('Claude Local'));
    expect(before).not.toContain('Claude Local');
  });

  it('asks for the draft source: local and official catalogs stay separate with both logins', async () => {
    const calls: CatalogCall[] = [];
    installBothLogins(
      (in_) =>
        in_.source === 'local'
          ? payload('local', 'Local Only')
          : payload('official', 'Official Only'),
      calls,
    );
    const r = mountPicker();
    await waitFor(() => expect(r.getByTestId('runner-picker-official-acct-work')).toBeTruthy());
    await waitFor(() => expect(r.getByTestId('runner-picker-local')).toBeTruthy());
    fireEvent.click(r.getByTestId('runner-picker-local'));
    await waitFor(() => expect(calls).toContainEqual({ backend: 'claude', source: 'local' }));
    await waitFor(() => expect(optionTexts(r)).toContain('Local Only'));
    // 官方目录不能漏到本机登录下面
    expect(optionTexts(r)).not.toContain('Official Only');

    await waitFor(() => expect(r.getByTestId('runner-picker-official-acct-work')).toBeTruthy());
    fireEvent.click(r.getByTestId('runner-picker-official-acct-work'));
    await waitFor(() => expect(calls).toContainEqual({ backend: 'claude', source: 'official' }));
    await waitFor(() => expect(optionTexts(r)).toContain('Official Only'));
    expect(optionTexts(r)).not.toContain('Local Only');
  });

  it('drops a late local catalog response after switching to the official account', async () => {
    const calls: CatalogCall[] = [];
    let releaseLocal: (() => void) | null = null;
    installBothLogins((in_) => {
      const data =
        in_.source === 'local'
          ? payload('local', 'Local Only')
          : payload('official', 'Official Only');
      if (in_.source !== 'local') return data;
      return new Promise((resolve) => {
        releaseLocal = () => resolve(data);
      });
    }, calls);
    const r = mountPicker();
    await waitFor(() => expect(r.getByTestId('runner-picker-official-acct-work')).toBeTruthy());
    await waitFor(() => expect(r.getByTestId('runner-picker-local')).toBeTruthy());
    fireEvent.click(r.getByTestId('runner-picker-local'));
    await waitFor(() => expect(calls).toContainEqual({ backend: 'claude', source: 'local' }));
    await waitFor(() => expect(r.getByTestId('runner-picker-official-acct-work')).toBeTruthy());
    fireEvent.click(r.getByTestId('runner-picker-official-acct-work'));
    await waitFor(() => expect(optionTexts(r)).toContain('Official Only'));
    await drain();
    expect(releaseLocal).not.toBeNull();
    (releaseLocal as unknown as () => void)();
    await drain();
    await drain();
    expect(optionTexts(r)).not.toContain('Local Only');
    expect(optionTexts(r)).toContain('Official Only');
  });
});

describe('Issue #507: 三列隔离与先选第三方供应商再展示模型', () => {
  const twoProvidersGateway = {
    status: { state: 'running', port: 6129, url: 'http://127.0.0.1:6129' },
    providers: [
      {
        id: 'prov-a',
        name: 'Provider Alpha',
        enabled: true,
        urls: { chat: 'https://alpha.example.com' },
        keys: [],
        models: [
          { id: 'claude-sonnet-4-6', label: 'Claude Sonnet 4.6', enabled: true, toolCalling: true },
          { id: 'alpha-only', label: 'Alpha Unique', enabled: true, toolCalling: true },
        ],
        source: 'user',
        createdAt: 0,
        updatedAt: 0,
      },
      {
        id: 'prov-b',
        name: 'Provider Beta',
        enabled: true,
        urls: { chat: 'https://beta.example.com' },
        keys: [],
        models: [
          { id: 'claude-sonnet-4-6', label: 'Claude Sonnet 4.6', enabled: true, toolCalling: true },
          { id: 'beta-only', label: 'Beta Unique', enabled: true, toolCalling: true },
        ],
        source: 'user',
        createdAt: 0,
        updatedAt: 0,
      },
    ],
    clients: {},
  } as unknown as GatewayState;

  const oneProviderGateway = {
    ...twoProvidersGateway,
    providers: [twoProvidersGateway.providers[0]!],
  } as unknown as GatewayState;

  it('验收 1：本机、单供应商、多供应商三种配置下，未选第三方时绝不出现第三方模型长列表', async () => {
    for (const gw of [gateway, oneProviderGateway, twoProvidersGateway]) {
      cleanup();
      installBothLogins(() => payload('official', 'Official Only'), []);
      const r = render(
        <RunnerModelPicker
          open
          value={initial}
          installed={['claude']}
          localAvailable={{ claude: true }}
          gateway={gw}
          onConfirm={() => undefined}
          onClose={() => undefined}
          onOpenProviders={() => undefined}
        />,
      );
      await waitFor(() => expect(r.getByTestId('runner-picker-official-acct-work')).toBeTruthy());
      expect(r.queryByTestId('runner-picker-tp-picker')).toBeNull();
      expect(r.queryByTestId('runner-picker-tp-panel')).toBeNull();
    }
  });

  it('验收 2：同名模型跨供应商严格隔离；切 B 时清空选择且提交 B 的配置', async () => {
    installBothLogins(() => payload('official', 'Official Only'), []);
    const onConfirm = vi.fn();
    const r = render(
      <RunnerModelPicker
        open
        value={initial}
        installed={['claude']}
        localAvailable={{ claude: true }}
        gateway={twoProvidersGateway}
        onConfirm={onConfirm}
        onClose={() => undefined}
        onOpenProviders={() => undefined}
      />,
    );

    // 选 A：只列出 A 的模型，不混排 B 的模型
    fireEvent.click(r.getByTestId('runner-picker-tp-provider-prov-a'));
    await waitFor(() => expect(r.getByTestId('runner-picker-tp-panel')).toBeTruthy());
    expect(r.getByTestId('runner-picker-tp-prov-a/claude-sonnet-4-6')).toBeTruthy();
    expect(r.getByTestId('runner-picker-tp-prov-a/alpha-only')).toBeTruthy();
    expect(r.queryByTestId('runner-picker-tp-prov-b/claude-sonnet-4-6')).toBeNull();
    expect(r.queryByTestId('runner-picker-tp-prov-b/beta-only')).toBeNull();

    // 在 A 下选中同名模型
    fireEvent.click(r.getByTestId('runner-picker-tp-prov-a/claude-sonnet-4-6'));
    expect(r.getByTestId('runner-picker-tp-selected').textContent).toContain('claude-sonnet-4-6');
    expect((r.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(false);

    // 切到 B：不沿用 A 的选中模型，确认按钮置灰
    fireEvent.click(r.getByTestId('runner-picker-tp-provider-prov-b'));
    await waitFor(() => expect(r.queryByTestId('runner-picker-tp-selected')).toBeNull());
    expect((r.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);
    expect(r.getByTestId('runner-picker-tp-prov-b/claude-sonnet-4-6')).toBeTruthy();
    expect(r.getByTestId('runner-picker-tp-prov-b/beta-only')).toBeTruthy();
    expect(r.queryByTestId('runner-picker-tp-prov-a/alpha-only')).toBeNull();

    // 在 B 下选中同名模型并确认：保存为 prov-b/claude-sonnet-4-6
    fireEvent.click(r.getByTestId('runner-picker-tp-prov-b/claude-sonnet-4-6'));
    expect(r.getByTestId('runner-picker-summary').textContent).toContain('Provider Beta');
    fireEvent.click(r.getByTestId('runner-picker-confirm'));
    expect(onConfirm).toHaveBeenCalledWith(
      expect.objectContaining({
        cli: 'claude',
        source: 'thirdParty',
        model: 'prov-b/claude-sonnet-4-6',
      }),
    );
  });

  it('验收 3 & 4：重开可恢复；原供应商移除/模型下线/网关不可用有清晰提示；取消保留旧选择', async () => {
    installBothLogins(() => payload('official', 'Official Only'), []);
    const onConfirm = vi.fn();
    const onClose = vi.fn();

    // 3a. 重开旧组合直接恢复定位到 B 与 B 的模型，点取消不提交
    const r1 = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'claude',
          source: 'thirdParty',
          accountId: null,
          model: 'prov-b/claude-sonnet-4-6',
          reasoningEffort: null,
        }}
        installed={['claude']}
        localAvailable={{ claude: true }}
        gateway={twoProvidersGateway}
        onConfirm={onConfirm}
        onClose={onClose}
      />,
    );
    expect(r1.getByTestId('runner-picker-tp-provider-prov-b').getAttribute('data-selected')).toBe(
      'true',
    );
    expect(r1.getByTestId('runner-picker-tp-selected').textContent).toContain('claude-sonnet-4-6');
    fireEvent.click(r1.getByTestId('runner-picker-cancel'));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();

    // 3b. 原供应商已被移除：给出失效提示且不混入另一家模型
    cleanup();
    const r2 = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'claude',
          source: 'thirdParty',
          accountId: null,
          model: 'prov-removed/claude-sonnet-4-6',
          reasoningEffort: null,
        }}
        installed={['claude']}
        localAvailable={{ claude: true }}
        gateway={oneProviderGateway}
        onConfirm={onConfirm}
        onClose={() => undefined}
      />,
    );
    expect(r2.getByTestId('runner-picker-tp-invalid')).toBeTruthy();
    expect(r2.queryByTestId('runner-picker-tp-picker')).toBeNull();
    expect((r2.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);

    // 3c. 供应商存在但原模型被下线：给出模型不可用提示，仍仅限该供应商列表
    cleanup();
    const r3 = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'claude',
          source: 'thirdParty',
          accountId: null,
          model: 'prov-a/gone-model',
          reasoningEffort: null,
        }}
        installed={['claude']}
        localAvailable={{ claude: true }}
        gateway={twoProvidersGateway}
        onConfirm={onConfirm}
        onClose={() => undefined}
      />,
    );
    expect(r3.getByTestId('runner-picker-tp-invalid')).toBeTruthy();
    expect(r3.getByTestId('runner-picker-tp-prov-a/alpha-only')).toBeTruthy();
    expect(r3.queryByTestId('runner-picker-tp-prov-b/beta-only')).toBeNull();

    // 3d. gateway 为 null 时清晰报错，不崩也不误选
    cleanup();
    const r4 = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'claude',
          source: 'thirdParty',
          accountId: null,
          model: 'prov-a/alpha-only',
          reasoningEffort: null,
        }}
        installed={['claude']}
        localAvailable={{ claude: true }}
        gateway={null}
        onConfirm={onConfirm}
        onClose={() => undefined}
      />,
    );
    expect(r4.getByTestId('runner-picker-tp-error')).toBeTruthy();
    expect((r4.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);
  });

  it('4. 左栏搜索过滤 Agents 并把未安装 CLI 收进折叠组', () => {
    installFakeApi(async () => []);
    const r = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'claude',
          source: 'official',
          accountId: null,
          model: null,
          reasoningEffort: null,
        }}
        installed={['claude', 'codex']}
        localAvailable={{ claude: true, codex: true }}
        gateway={gateway}
        onConfirm={() => undefined}
        onClose={() => undefined}
      />,
    );

    const clisCol = r.getByTestId('runner-picker-clis');
    const fold = r.getByTestId('runner-picker-uninstalled-fold') as HTMLDetailsElement;
    // 默认收起未安装组（当前选中 claude 在已安装列表中）
    expect(fold.open).toBe(false);
    // 已安装行直接呈现于列顶，不再附带重复小字
    const claudeBtn = r.getByTestId('runner-picker-cli-claude');
    expect(claudeBtn.textContent).not.toContain('已安装');
    expect(fold.querySelector('[data-testid="runner-picker-cli-gemini"]')).toBeTruthy();

    // 输入关键词检索「gemini」：过滤已安装列表并自动展开未安装组
    const filter = r.getByTestId('runner-picker-cli-filter') as HTMLInputElement;
    fireEvent.change(filter, { target: { value: 'gemini' } });
    expect(clisCol.querySelector('[data-testid="runner-picker-cli-claude"]')).toBeNull();
    expect((r.getByTestId('runner-picker-uninstalled-fold') as HTMLDetailsElement).open).toBe(true);
    expect(r.getByTestId('runner-picker-cli-gemini')).toBeTruthy();
  });
});
