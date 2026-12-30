// @vitest-environment jsdom
import { readFileSync } from 'node:fs';

import { repoPath } from '@nomi-ai/repo-paths';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { resetVialAutoRefreshMemo } from '../src/components/SessionWorkspace/ContextQuotaPopover';
import { ContextUsageBar } from '../src/components/SessionWorkspace/ContextUsageBar';
import type { ManagedRuntimeContextValue } from '../src/contexts/ManagedRuntimeContext';
import { resetToolQuotaMemo } from '../src/hooks/useToolQuota';
import type { HarnessTabMeta } from '../src/services/harnessClient';

const quotaMock = vi.hoisted(() => vi.fn());
const quotaRefreshMock = vi.hoisted(() => vi.fn());
const stateMock = vi.hoisted(() => vi.fn());
const managedMock = vi.hoisted(() => ({ current: null as ManagedRuntimeContextValue | null }));

vi.mock('../src/contexts/ManagedRuntimeContext', () => ({
  useManagedRuntime: () => managedMock.current,
}));

vi.mock('../src/services/usageClient', () => ({
  USAGE_QUOTA_TOOLS: ['claude', 'codex', 'grok', 'antigravity'],
  USAGE_SOURCE_LABEL: {
    claude: 'ui.foundation.claude-code',
    codex: 'ui.foundation.codex',
    grok: 'ui.foundation.grok',
    antigravity: 'ui.foundation.antigravity',
    nomi: 'ui.usage-tools.nomi-chat',
  },
  usageClient: {
    available: () => true,
    quota: quotaMock,
    quotaRefresh: quotaRefreshMock,
    state: stateMock,
    onChanged: () => () => undefined,
  },
}));

const makeTab = (
  backend: HarnessTabMeta['backend'],
  source?: 'official' | 'thirdParty',
): HarnessTabMeta =>
  ({
    id: `tab-${backend}`,
    backend,
    name: backend,
    cwd: '/tmp',
    running: false,
    ...(source ? { source } : {}),
  }) as unknown as HarnessTabMeta;

describe('ContextUsageBar optical vial & active-backend quota popover', () => {
  afterEach(cleanup);
  beforeEach(() => {
    resetToolQuotaMemo();
    resetVialAutoRefreshMemo();
    managedMock.current = null;
    quotaMock.mockReset();
    quotaRefreshMock.mockReset();
    stateMock.mockReset();

    stateMock.mockResolvedValue({
      settings: { currency: 'USD', cnyPerUsd: 7.2, activeQuotaRefresh: true },
    });
    quotaMock.mockResolvedValue([
      {
        id: 'claude',
        label: 'Claude Code',
        status: 'ok',
        auth: 'subscription',
        plan: 'Max',
        updatedAt: Date.now(),
        windows: [
          { id: 'five_hour', usedPercent: 20, windowMinutes: 300 },
          { id: 'seven_day_sonnet', usedPercent: 55, windowMinutes: 10080 },
          { id: 'seven_day_opus', usedPercent: 100, windowMinutes: 10080 },
        ],
      },
      {
        id: 'codex',
        label: 'Codex',
        status: 'ok',
        auth: 'subscription',
        plan: 'Pro',
        updatedAt: Date.now(),
        windows: [
          { id: 'primary', usedPercent: 15, windowMinutes: 300 },
          { id: 'gpt-5.3-codex-spark:primary', usedPercent: 42, windowMinutes: 300 },
        ],
      },
      {
        id: 'antigravity',
        label: 'Antigravity',
        status: 'ok',
        auth: 'subscription',
        plan: 'Pro',
        updatedAt: Date.now(),
        windows: [
          { id: 'gemini-5h', usedPercent: 18, windowMinutes: 300 },
          { id: '3p-5h', usedPercent: 36, windowMinutes: 300 },
        ],
      },
    ]);
    quotaRefreshMock.mockResolvedValue({
      entries: [],
      tools: { claude: { state: 'ok' } },
    });
  });

  it.each([
    ['codex', 2_215_123, 1_227_915, 0, '55%'],
    ['nomi', 1000, 900, 50, '90%'],
    ['claude', 100, 800, 100, '80%'],
  ] as const)(
    'uses the input accounting of %s for cache hits',
    async (backend, inputTokens, cacheReadTokens, cacheWriteTokens, pct) => {
      render(
        <ContextUsageBar
          tab={backend === 'nomi' ? null : makeTab(backend, 'thirdParty')}
          messages={[
            {
              id: 'a',
              role: 'assistant',
              text: 'ok',
              at: 1,
              usage: {
                contextTokens: 103_730,
                contextWindow: 258_400,
                inputTokens,
                cacheReadTokens,
                cacheWriteTokens,
              },
            },
          ]}
        />,
      );
      fireEvent.click(screen.getByTestId('context-usage-toggle'));
      expect((await screen.findByTestId('context-cache-hit-rate')).textContent).toContain(pct);
    },
  );

  it('always renders vertical vial + percentage capsule even on empty conversation', () => {
    render(<ContextUsageBar messages={[]} />);
    expect(screen.getByTestId('context-usage-bar')).toBeTruthy();
    expect(screen.getByTestId('context-vial-svg')).toBeTruthy();
    expect(screen.getByTestId('context-vial-pct').textContent).toBe('0%');
  });

  it('hides quota section & today usage on Nomi or third-party API tabs while showing left scaled vial', async () => {
    render(<ContextUsageBar messages={[]} />);
    fireEvent.click(screen.getByTestId('context-usage-toggle'));

    const detail = await screen.findByTestId('context-usage-detail');
    expect(detail.getAttribute('role')).toBe('dialog');
    expect(screen.getByTestId('context-popover-vial')).toBeTruthy();
    expect(screen.queryByTestId('vial-quota-section')).toBeNull();
    expect(screen.queryByTestId('vial-endpoint-tabs')).toBeNull();
    expect(screen.queryByTestId('vial-endpoint-today')).toBeNull();
  });

  it('hides quota section when a quota-capable CLI uses a third-party API provider', async () => {
    render(<ContextUsageBar messages={[]} tab={makeTab('claude', 'thirdParty')} />);
    fireEvent.click(screen.getByTestId('context-usage-toggle'));

    await screen.findByTestId('context-usage-detail');
    expect(screen.queryByTestId('vial-quota-section')).toBeNull();
  });

  it('renders only active CLI backend quota (claude / codex / antigravity) without mislabeling API key', async () => {
    const { rerender } = render(<ContextUsageBar messages={[]} tab={makeTab('claude')} />);
    fireEvent.click(screen.getByTestId('context-usage-toggle'));

    await waitFor(() => {
      const txt = screen.getByTestId('vial-quota-section').textContent ?? '';
      expect(txt).toContain('Sonnet');
      expect(txt).toContain('Opus');
      expect(txt).toContain('剩余 45%');
      expect(txt).toContain('剩余 0%');
      expect(txt).not.toContain('gpt-5.3-codex-spark');
    });
    expect(screen.getByTestId('vial-quota-exhausted')).toBeTruthy();

    fireEvent.click(await screen.findByTestId('vial-quota-refresh'));
    await waitFor(() => expect(quotaRefreshMock).toHaveBeenCalledWith('claude'));

    rerender(<ContextUsageBar messages={[]} tab={makeTab('codex')} />);
    await waitFor(() => {
      const txt = screen.getByTestId('vial-quota-section').textContent ?? '';
      expect(txt).toContain('gpt-5.3-codex-spark');
      expect(txt).toContain('剩余 58%');
    });

    rerender(<ContextUsageBar messages={[]} tab={makeTab('antigravity')} />);
    await waitFor(() => {
      const sec = screen.getByTestId('vial-quota-section').textContent ?? '';
      expect(sec).toContain('Gemini');
      expect(sec).toContain('Claude / GPT');
      expect(sec).toContain('剩余 82%');
      expect(sec).toContain('剩余 64%');
      expect(sec).not.toContain('API 密钥');
      expect(sec).not.toContain('账号登录');
      expect(sec).not.toContain('已让官方 CLI');
    });

    // 手动刷新成功后也不展示「已让官方 CLI」底栏干扰文案
    fireEvent.click(screen.getByTestId('vial-quota-refresh'));
    await waitFor(() => expect(quotaRefreshMock).toHaveBeenCalledWith('antigravity'));
    expect(screen.getByTestId('vial-quota-section').textContent ?? '').not.toContain(
      '已让官方 CLI',
    );

    // 刻度标尺不含双横杠
    expect(screen.getByTestId('vial-tick-50').textContent).not.toContain('-');
  });

  it('reuses fresh cache without duplicate auto-refresh, keeps inflight result across unmount, and lights capsule vial ticks', async () => {
    // 先验证新鲜缓存直接秒显且展示更新时间
    const { unmount } = render(
      <ContextUsageBar
        messages={[
          {
            id: 'm1',
            role: 'assistant',
            content: 'ok',
            timestamp: 1,
            usage: {
              contextTokens: 80_000,
              inputTokens: 80_000,
              outputTokens: 1_000,
              contextWindow: 128_000,
            },
          },
        ]}
        tab={makeTab('antigravity')}
      />,
    );
    fireEvent.click(screen.getByTestId('context-usage-toggle'));
    await screen.findByTestId('vial-quota-section');
    expect(screen.getByTestId('capsule-vial-svg')).toBeTruthy();
    expect(screen.getByTestId('vial-quota-updated')).toBeTruthy();
    expect(screen.getByTestId('vial-tick-50').getAttribute('data-lit')).toBe('true');
    expect(screen.getByTestId('vial-tick-25').getAttribute('data-lit')).toBe('true');
    expect(quotaRefreshMock).not.toHaveBeenCalled();

    // 模拟刷新中途卸载浮窗：返回的结果仍需写入前端 memo 缓存
    unmount();
    resetToolQuotaMemo();
    resetVialAutoRefreshMemo();
    quotaMock.mockResolvedValueOnce([]);
    let resolveRefresh!: (v: unknown) => void;
    quotaRefreshMock.mockImplementationOnce(
      () =>
        new Promise((res) => {
          resolveRefresh = res;
        }),
    );

    const view2 = render(<ContextUsageBar messages={[]} tab={makeTab('antigravity')} />);
    fireEvent.click(screen.getByTestId('context-usage-toggle'));
    await waitFor(() => expect(quotaRefreshMock).toHaveBeenCalledWith('antigravity'));
    view2.unmount();

    resolveRefresh({
      entries: [
        {
          id: 'antigravity',
          label: 'Antigravity',
          status: 'ok',
          auth: 'subscription',
          updatedAt: Date.now(),
          windows: [{ id: 'gemini-5h', usedPercent: 12, windowMinutes: 300 }],
        },
      ],
      tools: { antigravity: { state: 'ok' } },
    });
    await Promise.resolve();

    // 重新挂载打开浮窗时，直接从内存缓存展示刚刚落地的剩余 88%（usedPercent=12）
    render(<ContextUsageBar messages={[]} tab={makeTab('antigravity')} />);
    fireEvent.click(screen.getByTestId('context-usage-toggle'));
    await waitFor(() => {
      expect(screen.getByTestId('vial-quota-section').textContent).toContain('剩余 88%');
    });
  });

  it('ignores stale Codex 249K window and tokens after switching managed runtime to Antigravity Gemini 4 Carbon', async () => {
    const makeManaged = (
      overrides: Partial<NonNullable<ManagedRuntimeContextValue['view']>>,
    ): ManagedRuntimeContextValue => ({
      conversationId: 'conv-switch',
      activeBackend: overrides.backend ?? 'antigravity',
      isManagedActive: true,
      isCliBackend: true,
      idle: true,
      hasMessages: true,
      pendingProjectBackend: null,
      refresh: async () => undefined,
      selectBackend: async () => true,
      updateConfig: async () => true,
      bindProjectAndAdopt: async () => true,
      clearPendingProject: () => undefined,
      clearError: () => undefined,
      resolve: async () => undefined,
      approve: async () => undefined,
      view: {
        supported: true,
        managed: true,
        backend: 'antigravity',
        source: 'local',
        phase: 'idle',
        recovery: 'none',
        generation: 1,
        detail: '',
        choices: [],
        busy: false,
        model: 'gemini-4-carbon',
        ...overrides,
      },
    });

    managedMock.current = makeManaged({ backend: 'antigravity', model: 'gemini-4-carbon' });
    const msgsAfterSwitch = [
      { id: 'u1', role: 'user' as const, text: '翻译船长', at: 1 },
      {
        id: 'a1',
        role: 'assistant' as const,
        text: 'capitan',
        at: 2,
        label: 'Codex',
        model: 'maas/deepseek-v4.1-flash',
        raw: { runtimeBackend: 'codex' },
        usage: {
          contextTokens: 14_700,
          contextWindow: 249_036,
          inputTokens: 1000,
          cacheReadTokens: 900,
        },
      },
    ];

    const { rerender } = render(<ContextUsageBar messages={msgsAfterSwitch} />);
    const bar = screen.getByTestId('context-usage-bar');
    expect(bar.getAttribute('data-basis')).toBe('estimate');

    fireEvent.click(screen.getByTestId('context-usage-toggle'));
    const detail = await screen.findByTestId('context-usage-detail');
    // 窗口应切换到 Gemini 4 Carbon 的 1M，而不是沿用 Codex 的 249K，且不再显示 Codex 的 47%/90% 缓存命中率
    expect(detail.textContent).toContain('/ 1M');
    expect(detail.textContent).not.toContain('249K');
    expect(screen.getByTestId('vial-tick-50').textContent).toContain('500K');
    expect(detail.textContent).not.toContain('90%');

    // Antigravity 新回复落地后切换为 actual 与真实 1M 上报值
    rerender(
      <ContextUsageBar
        messages={[
          ...msgsAfterSwitch,
          { id: 'u2', role: 'user', text: '继续', at: 3 },
          {
            id: 'a2',
            role: 'assistant',
            text: '好的',
            at: 4,
            label: 'Antigravity',
            model: 'gemini-4-carbon-high',
            raw: { runtimeBackend: 'antigravity' },
            usage: { contextTokens: 20_000, contextWindow: 1_048_576 },
          },
        ]}
      />,
    );
    expect(screen.getByTestId('context-usage-bar').getAttribute('data-basis')).toBe('actual');
    expect(screen.getByTestId('context-usage-detail').textContent).toContain('20K / 1M');

    // 托管 CLI 若显式设置了 contextLimit（例如滑杆设为 524288），浮窗应尊重该上限（formatTokens 按千进制展示为 524K）
    managedMock.current = makeManaged({
      backend: 'codex',
      source: 'local',
      model: 'gpt-5-codex',
      contextLimit: 524_288,
    });
    rerender(<ContextUsageBar messages={msgsAfterSwitch} />);
    expect(screen.getByTestId('context-usage-detail').textContent).toContain('/ 524K');
  });

  it('悬停后点击固定并再次点击触发按钮时立即收起浮层，同时保留悬停预览能力 (#495)', async () => {
    render(<ContextUsageBar messages={[]} />);
    const bar = screen.getByTestId('context-usage-bar');
    const toggle = screen.getByTestId('context-usage-toggle');

    // 鼠标移入触发悬停预览
    fireEvent.mouseEnter(bar);
    const hoverPopover = await screen.findByTestId('context-usage-detail');
    expect(hoverPopover.getAttribute('role')).toBe('tooltip');
    expect(toggle.getAttribute('aria-expanded')).toBe('false');

    // 第一次点击：锁定浮层
    fireEvent.click(toggle);
    expect(screen.getByTestId('context-usage-detail').getAttribute('role')).toBe('dialog');
    expect(toggle.getAttribute('aria-expanded')).toBe('true');

    // 鼠标仍停留在按钮上时再次点击：立即收起（不能被 hover 态留住）
    fireEvent.click(toggle);
    expect(screen.queryByTestId('context-usage-detail')).toBeNull();
    expect(toggle.getAttribute('aria-expanded')).toBe('false');

    // 移出再移入仍可触发悬停预览；固定后移出再取消固定也不会残留 hover
    fireEvent.mouseLeave(bar);
    fireEvent.mouseEnter(bar);
    expect((await screen.findByTestId('context-usage-detail')).getAttribute('role')).toBe(
      'tooltip',
    );

    fireEvent.click(toggle);
    expect(toggle.getAttribute('aria-expanded')).toBe('true');
    fireEvent.mouseLeave(bar);
    expect(screen.getByTestId('context-usage-detail').getAttribute('role')).toBe('dialog');
    fireEvent.click(toggle);
    expect(screen.queryByTestId('context-usage-detail')).toBeNull();
  });

  it('通过 Portal 渲染且无假滚动 ::after，1%/28% 精准点亮刻度，3 项补齐为 2x2 对称四宫格', async () => {
    const css = readFileSync(
      repoPath('packages/ai-chat/src/components/SessionWorkspace/ContextVial.module.css'),
      'utf8',
    );
    expect(css).not.toMatch(/\.popover::after\s*\{/);
    expect(css).toMatch(/\.sectionTitleLabel\s*\{[^}]*white-space:\s*nowrap;/);

    const { rerender } = render(
      <ContextUsageBar
        messages={[
          { id: 'u1', role: 'user', text: 'hi', at: 1 },
          {
            id: 'a1',
            role: 'assistant',
            text: 'ok',
            at: 2,
            usage: { contextTokens: 2_720, contextWindow: 272_000 },
          },
        ]}
      />,
    );
    fireEvent.click(screen.getByTestId('context-usage-toggle'));
    const detail = await screen.findByTestId('context-usage-detail');
    expect(detail.closest('[class*="popoverPortal"]')?.parentElement).toBe(document.body);
    // 1% 低液位下不能误点亮 12.5% 次刻度或 25% 主刻度
    expect(screen.getByTestId('vial-minor-tick-125').getAttribute('data-lit')).toBe('false');
    expect(screen.getByTestId('vial-tick-25').getAttribute('data-lit')).toBe('false');
    // 无 breakdown 且仅有非零项时补齐 2x2 四宫格
    for (const key of ['user', 'assistant', 'tools', 'thinking']) {
      expect(screen.getByTestId(`context-cat-${key}`)).toBeTruthy();
    }

    // 28% 液位下精准点亮 25% 主刻度而不误点亮 50% 主刻度
    rerender(
      <ContextUsageBar
        messages={[
          { id: 'u1', role: 'user', text: 'hi', at: 1 },
          {
            id: 'a1',
            role: 'assistant',
            text: 'ok',
            at: 2,
            usage: {
              contextTokens: 74_900,
              contextWindow: 272_000,
              inputTokens: 10_000,
              cacheReadTokens: 9_400,
              breakdown: {
                system: 1_330,
                toolDefs: 9_510,
                memory: 120,
                user: 5,
                assistant: 213,
                tools: 62_900,
              },
            },
          },
        ]}
      />,
    );
    expect(screen.getByTestId('vial-tick-25').getAttribute('data-lit')).toBe('true');
    expect(screen.getByTestId('vial-tick-50').getAttribute('data-lit')).toBe('false');

    for (const key of ['system', 'toolDefs', 'memory', 'user', 'assistant', 'tools']) {
      expect(screen.getByTestId(`context-cat-${key}`)).toBeTruthy();
    }
    const toolDefsFill = screen
      .getByTestId('context-cat-toolDefs')
      .querySelector('i[style*="background"]') as HTMLElement | null;
    const memoryFill = screen
      .getByTestId('context-cat-memory')
      .querySelector('i[style*="background"]') as HTMLElement | null;
    expect(toolDefsFill?.style.background).toBeTruthy();
    expect(memoryFill?.style.background).toBeTruthy();
    expect(toolDefsFill?.style.background).not.toBe(memoryFill?.style.background);
    expect(detail.querySelector('[class*="ctxSpectrumTrack"]')).toBeNull();
  });
});
