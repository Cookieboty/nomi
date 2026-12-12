// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { RunnerModelPicker, type RunnerSpecValue } from '../src/components/RunnerModelPicker';
import { resetAutoRefreshedAccounts } from '../src/hooks/useCliAccounts';
import { resetAccountLabelCache } from '../src/services/cliAccountClient';
import type { GatewayState, ProviderView } from '../src/services/gatewayClient';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

beforeEach(() => {
  resetAccountLabelCache();
  resetAutoRefreshedAccounts();
  installFakeApi({
    'cliAccount.list': () => [],
    'cli.launcherGet': () => ({}),
    'harness.modelCatalog': () => null,
  });
});

afterEach(() => {
  resetAccountLabelCache();
  resetAutoRefreshedAccounts();
  cleanup();
  resetFakeApi();
});

function makeProvider(
  id: string,
  name: string,
  models: Array<{ id: string; label?: string; reasoning?: boolean; toolCalling?: boolean }>,
  enabled = true,
): ProviderView {
  return {
    id,
    name,
    presetId: 'openai',
    enabled,
    urls: { responses: `https://${id}.example.test/v1` },
    source: 'user',
    keys: [{ id: 'k1', mask: 'sk-***', enabled: true }],
    models: models.map((m) => ({
      id: m.id,
      label: m.label ?? m.id,
      enabled: true,
      reasoning: m.reasoning ?? false,
      toolCalling: m.toolCalling ?? true,
      effective: {
        ctx: 272000,
        maxOutput: 128000,
        reasoning: m.reasoning ?? false,
        source: 'catalog',
        maxOutputSource: 'catalog',
        ...(m.reasoning
          ? {
              thinking: {
                control: 'effort',
                levels: ['low', 'medium', 'high'],
                default: 'medium',
              },
            }
          : {}),
      },
    })),
    createdAt: 0,
    updatedAt: 0,
  } as unknown as ProviderView;
}

function makeGateway(providers: ProviderView[]): GatewayState {
  return {
    status: { state: 'running', port: 6129, url: 'http://127.0.0.1:6129' },
    providers,
    clients: {},
  } as unknown as GatewayState;
}

describe('RunnerModelPicker (#507 先选第三方供应商，再显示其模型列表)', () => {
  it('本机、单供应商、多供应商三种配置下，未选第三方时绝不展开模型长列表或搜索/思考深度', async () => {
    const provA = makeProvider('prov-a', '供应商 A', [{ id: 'gpt-6.2-sol', reasoning: true }]);
    const provB = makeProvider('prov-b', '供应商 B', [{ id: 'gpt-6.2-sol', reasoning: true }]);

    for (const providers of [[], [provA], [provA, provB]]) {
      const r = render(
        <RunnerModelPicker
          open
          value={{ cli: 'codex', source: 'local', accountId: null, model: null }}
          installed={['codex']}
          localAvailable={{ codex: true }}
          gateway={makeGateway(providers)}
          onConfirm={vi.fn()}
          onClose={vi.fn()}
        />,
      );
      await r.findByTestId('runner-model-picker');
      expect(r.queryByTestId('runner-picker-nomi')).toBeNull();
      expect(r.getByTestId('runner-picker-local').getAttribute('data-selected')).toBe('true');
      expect(r.queryByTestId('runner-picker-tp-panel')).toBeNull();
      expect(r.queryByTestId('runner-picker-tp-picker-menu')).toBeNull();
      expect(r.queryByTestId('runner-picker-tp-picker-search')).toBeNull();
      cleanup();
    }
  });

  it('无本机账号的 CLI 切到第三方时仅配置过供应商不自动选用，需先点供应商才展开其模型与搜索', async () => {
    const provA = makeProvider('prov-a', 'Relay A', [
      { id: 'gpt-6.2-sol', reasoning: true },
      { id: 'alpha-only' },
    ]);
    const provB = makeProvider('prov-b', 'Relay B', [
      { id: 'gpt-6.2-sol', reasoning: true },
      { id: 'beta-only' },
    ]);

    const onConfirm = vi.fn();
    const r = render(
      <RunnerModelPicker
        open
        value={{ cli: 'codex', source: 'local', accountId: null, model: null }}
        installed={['codex']}
        localAvailable={{ codex: false }}
        gateway={makeGateway([provA, provB])}
        onConfirm={onConfirm}
        onClose={vi.fn()}
      />,
    );

    await r.findByTestId('runner-model-picker');
    expect(await r.findByTestId('runner-picker-tp-hint')).toBeTruthy();
    expect(r.queryByTestId('runner-picker-tp-panel')).toBeNull();
    expect(r.queryByTestId('runner-picker-tp-picker-menu')).toBeNull();
    expect((r.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);

    // 选供应商 A：只显示和搜索 A 的模型，标题持续显示 Relay A；未选模型前不显示思考深度
    fireEvent.click(r.getByTestId('runner-picker-tp-provider-prov-a'));
    expect(r.getByTestId('runner-picker-tp-panel-header').textContent).toContain('Relay A');
    expect(r.getByTestId('runner-picker-tp-prov-a/gpt-6.2-sol')).toBeTruthy();
    expect(r.getByTestId('runner-picker-tp-prov-a/alpha-only')).toBeTruthy();
    expect(r.queryByTestId('runner-picker-tp-prov-b/gpt-6.2-sol')).toBeNull();
    expect(r.queryByTestId('runner-picker-tp-prov-b/beta-only')).toBeNull();
    expect(r.queryByTestId('runner-picker-effort-group')).toBeNull();

    // 搜索仅作用于 A
    const searchA = r.getByTestId('runner-picker-tp-picker-search') as HTMLInputElement;
    fireEvent.change(searchA, { target: { value: 'beta' } });
    expect(r.queryByTestId('runner-picker-tp-prov-a/alpha-only')).toBeNull();
    fireEvent.change(searchA, { target: { value: '' } });

    // 选定 A 的模型与思考深度 low
    fireEvent.click(r.getByTestId('runner-picker-tp-prov-a/gpt-6.2-sol'));
    fireEvent.click(await r.findByTestId('runner-picker-effort-low'));
    expect(r.getByTestId('runner-picker-summary').textContent).toContain('Relay A');
    expect(r.getByTestId('runner-picker-summary').textContent).toContain('gpt-6.2-sol');

    // 切换到供应商 B：不沿用 A 的模型与思考档位，重新提示选择模型并禁用确认
    fireEvent.click(r.getByTestId('runner-picker-tp-provider-prov-b'));
    expect(r.getByTestId('runner-picker-tp-panel-header').textContent).toContain('Relay B');
    expect(r.queryByTestId('runner-picker-tp-selected')).toBeNull();
    expect(r.queryByTestId('runner-picker-effort-group')).toBeNull();
    expect((r.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);
    expect(r.getByTestId('runner-picker-tp-prov-b/gpt-6.2-sol')).toBeTruthy();
    expect(r.queryByTestId('runner-picker-tp-prov-a/gpt-6.2-sol')).toBeNull();

    // 选 B 的同名模型，确认后实际提交 B 的配置（且未带入 A 的 low 思考深度）
    fireEvent.click(r.getByTestId('runner-picker-tp-prov-b/gpt-6.2-sol'));
    await waitFor(() => expect(r.getByTestId('runner-picker-effort-group')).toBeTruthy());
    fireEvent.click(r.getByTestId('runner-picker-confirm'));

    expect(onConfirm).toHaveBeenCalledWith({
      cli: 'codex',
      source: 'thirdParty',
      accountId: null,
      model: 'prov-b/gpt-6.2-sol',
      reasoningEffort: null,
    });
  });

  it('重开弹窗自动恢复有效组合；供应商失效/模型移除/无可用模型/加载失败有明确提示且取消保留旧选择', async () => {
    const provA = makeProvider('prov-a', 'Relay A', [{ id: 'gpt-6.1-sol', reasoning: true }]);
    const provB = makeProvider('prov-b', 'Relay B', [{ id: 'gpt-6.2-sol', reasoning: true }]);
    const provEmpty = makeProvider('prov-empty', 'Empty Relay', [
      { id: 'embed-model', toolCalling: false },
    ]);

    // 1. 有效组合重开直接恢复并展开对应供应商，取消不触发 onConfirm
    const saved: RunnerSpecValue = {
      cli: 'codex',
      source: 'thirdParty',
      accountId: null,
      model: 'prov-b/gpt-6.2-sol',
      reasoningEffort: 'high',
    };
    const onConfirm = vi.fn();
    const onClose = vi.fn();
    const r1 = render(
      <RunnerModelPicker
        open
        value={saved}
        installed={['codex']}
        localAvailable={{ codex: false }}
        gateway={makeGateway([provA, provB])}
        onConfirm={onConfirm}
        onClose={onClose}
      />,
    );
    await r1.findByTestId('runner-model-picker');
    expect(r1.getByTestId('runner-picker-tp-provider-prov-b').getAttribute('data-selected')).toBe(
      'true',
    );
    expect(r1.getByTestId('runner-picker-tp-panel-header').textContent).toContain('Relay B');
    expect(r1.getByTestId('runner-picker-tp-selected').textContent).toContain('gpt-6.2-sol');
    expect(r1.getByTestId('runner-picker-effort-high').getAttribute('aria-pressed')).toBe('true');

    fireEvent.click(r1.getByTestId('runner-picker-tp-provider-prov-a'));
    fireEvent.click(r1.getByTestId('runner-picker-cancel'));
    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();
    cleanup();

    // 2. 原供应商已移除：明确提示不静默切到 prov-a，确认禁用
    const r2 = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'codex',
          source: 'thirdParty',
          accountId: null,
          model: 'prov-gone/gpt-6.2-sol',
        }}
        installed={['codex']}
        localAvailable={{ codex: false }}
        gateway={makeGateway([provA])}
        onConfirm={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect((await r2.findByTestId('runner-picker-tp-invalid')).textContent).toContain('prov-gone');
    expect(r2.queryByTestId('runner-picker-tp-panel')).toBeNull();
    expect((r2.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);
    cleanup();

    // 3. 原供应商存在但原模型被移除：展开该供应商并给出模型失效提示，不混入另一家
    const r3 = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'codex',
          source: 'thirdParty',
          accountId: null,
          model: 'prov-a/removed-model',
        }}
        installed={['codex']}
        localAvailable={{ codex: false }}
        gateway={makeGateway([provA, provB])}
        onConfirm={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect((await r3.findByTestId('runner-picker-tp-invalid')).textContent).toContain(
      'removed-model',
    );
    expect(r3.getByTestId('runner-picker-tp-panel-header').textContent).toContain('Relay A');
    expect(r3.getByTestId('runner-picker-tp-prov-a/gpt-6.1-sol')).toBeTruthy();
    expect(r3.queryByTestId('runner-picker-tp-prov-b/gpt-6.2-sol')).toBeNull();
    expect((r3.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);
    cleanup();

    // 4. 选择无可用 coding 模型的供应商：展开明确提示「暂无可用模型」
    const r4 = render(
      <RunnerModelPicker
        open
        value={{ cli: 'codex', source: 'local', accountId: null, model: null }}
        installed={['codex']}
        localAvailable={{ codex: false }}
        gateway={makeGateway([provEmpty])}
        onConfirm={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    fireEvent.click(await r4.findByTestId('runner-picker-tp-provider-prov-empty'));
    expect(r4.getByTestId('runner-picker-tp-empty')).toBeTruthy();
    expect((r4.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);
    cleanup();

    // 5. gateway === null 加载失败：明确错误提示且不展示任何模型
    const r5 = render(
      <RunnerModelPicker
        open
        value={{ cli: 'codex', source: 'thirdParty', accountId: null, model: null }}
        installed={['codex']}
        localAvailable={{ codex: false }}
        gateway={null}
        onConfirm={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect(await r5.findByTestId('runner-picker-tp-error')).toBeTruthy();
    expect(r5.queryByTestId('runner-picker-tp-panel')).toBeNull();
    expect((r5.getByTestId('runner-picker-confirm') as HTMLButtonElement).disabled).toBe(true);
    cleanup();

    // 6. gateway === null 且 draft.model 已含供应商前缀时，不应误报 staleProviderRef
    const r6 = render(
      <RunnerModelPicker
        open
        value={{
          cli: 'codex',
          source: 'thirdParty',
          accountId: null,
          model: 'prov-a/gpt-6.2-sol',
        }}
        installed={['codex']}
        localAvailable={{ codex: false }}
        gateway={null}
        onConfirm={vi.fn()}
        onClose={vi.fn()}
      />,
    );
    expect(await r6.findByTestId('runner-picker-tp-error')).toBeTruthy();
    expect(r6.queryByTestId('runner-picker-tp-invalid')).toBeNull();
  });
});
