// @vitest-environment happy-dom
import { setLocaleBackend, setThemeBackend } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React, { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { PluginMarketplaceTab } from '../src/components/ExtensionsPanel/PluginMarketplaceTab';
import { SettingsView } from '../src/components/SettingsView';
import type { SettingsSection } from '../src/components/SettingsView/sections';
import { SettingsModal } from '../src/components/SettingsView/SettingsModal';
import { AgentsTab } from '../src/components/SettingsView/WorkbenchStudio/AgentsTab';
import { BackgroundTab } from '../src/components/SettingsView/WorkbenchStudio/BackgroundTab';
import { HooksTab } from '../src/components/SettingsView/WorkbenchStudio/HooksTab';
import { LayoutTab } from '../src/components/SettingsView/WorkbenchStudio/LayoutTab';
import { resetStudioDraftsForTest } from '../src/components/SettingsView/WorkbenchStudio/useStudioDrafts';
import { WorkbenchRuntime } from '../src/components/WorkbenchRuntime';
import { AiChatContextProvider } from '../src/contexts/AiChatContext';
import { initCustomAgents } from '../src/services/customAgents';
import { initExtAgents } from '../src/services/extAgents';
import { initHooks, refreshHooks, resetHooksCacheForTest } from '../src/services/hooks';
import { installShellBackends } from '../src/services/hostBackends/shell';
import { resetMarketplaceCatalogForTests } from '../src/services/plugins';
import {
  BUILTIN_WORKBENCH_PRESET_MAP,
  DEFAULT_WORKBENCH_STATE,
  getWorkbenchState,
  resetWorkbench,
  saveCssSnippet,
  saveLayoutPreset,
  subscribeWorkbench,
} from '../src/services/workbench';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(async () => {
  cleanup();
  resetFakeApi();
  resetHooksCacheForTest();
  resetStudioDraftsForTest();
  await resetWorkbench();
});

describe('Workbench Studio UX improvements', () => {
  it('syncs message style, translucency, radius scale, and renders/restores hidden-chrome escape pill', async () => {
    await saveLayoutPreset({
      ...BUILTIN_WORKBENCH_PRESET_MAP.default!,
      messageStyle: 'terminal',
      surfaceOpacity: 0.8,
      radiusScale: 1.25,
      hideTitlebar: true,
      hideSidebar: true,
    });

    render(<WorkbenchRuntime />);

    await waitFor(() => {
      expect(document.documentElement.dataset.nomiMessageStyle).toBe('terminal');
      expect(document.documentElement.dataset.nomiSurfaceTranslucent).toBe('true');
      expect(document.documentElement.dataset.nomiRadiusCustom).toBe('true');
      expect(screen.getByTestId('workbench-hidden-chrome-pill')).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId('workbench-restore-nav-btn'));

    await waitFor(() => {
      expect(screen.queryByTestId('workbench-hidden-chrome-pill')).toBeNull();
      expect(document.documentElement.dataset.nomiHideTitlebar).toBeUndefined();
      expect(document.documentElement.dataset.nomiHideSidebar).toBeUndefined();
    });

    // 仅隐藏顶栏时也应提供恢复导航胶囊
    await saveLayoutPreset({
      ...BUILTIN_WORKBENCH_PRESET_MAP.default!,
      hideTitlebar: true,
      hideSidebar: false,
    });
    await waitFor(() => {
      expect(screen.getByTestId('workbench-hidden-chrome-pill')).toBeTruthy();
      expect(document.documentElement.dataset.nomiHideTitlebar).toBe('true');
      expect(document.documentElement.dataset.nomiHideSidebar).toBeUndefined();
    });
    fireEvent.click(screen.getByTestId('workbench-restore-nav-btn'));
    await waitFor(() => {
      expect(screen.queryByTestId('workbench-hidden-chrome-pill')).toBeNull();
      expect(document.documentElement.dataset.nomiHideTitlebar).toBeUndefined();
    });
  });

  it('tracks builtin preset modifications, restores preset without wiping CSS, and avoids 40px width collapse', async () => {
    await saveCssSnippet({
      id: 'keep-css',
      name: 'Keep Me',
      enabled: true,
      scope: 'chat',
      priority: 10,
      code: '[data-nomi-part="sidebar"] { color: red; }',
    });

    const Harness: React.FC = () => {
      const wb = React.useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
      return <LayoutTab wb={wb} />;
    };

    render(<Harness />);

    fireEvent.click(screen.getByRole('radio', { name: /适中 860|Medium 860/ }));

    await waitFor(() => {
      expect(getWorkbenchState().layout.presets[0]?.maxContentWidth).toBe(860);
      expect(screen.getByTestId('workbench-preset-modified-badge')).toBeTruthy();
      expect(screen.getByTestId('workbench-restore-preset')).toBeTruthy();
    });

    const slider = screen.getByTestId('workbench-max-width-slider') as HTMLInputElement;
    expect(Number(slider.min)).toBeGreaterThanOrEqual(480);

    fireEvent.click(screen.getByTestId('workbench-restore-preset'));
    await waitFor(() => {
      expect(getWorkbenchState().layout.presets[0]?.maxContentWidth).toBe(0);
      expect(screen.queryByTestId('workbench-preset-modified-badge')).toBeNull();
      expect(getWorkbenchState().cssSnippets).toHaveLength(1);
    });
  });

  it('allows typing commas and spaces in ExternalAgentCard args without swallowing characters', async () => {
    let currentDrivers = [
      {
        id: 'drv-1',
        name: 'CLI Driver',
        source: 'user',
        enabled: true,
        protocol: 'exec' as const,
        command: 'echo',
        args: ['{{prompt}}'],
        allowLoopback: false,
        timeoutMs: 30000,
        updatedAt: 1,
      },
    ];
    const fake = installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'workbench.reset': () => DEFAULT_WORKBENCH_STATE,
      'customAgents.list': () => [],
      'customAgents.templates': () => [],
      'extAgents.list': () => currentDrivers,
      'extAgents.save': (input: (typeof currentDrivers)[number]) => {
        currentDrivers = [input];
        return input;
      },
      'hooks.list': () => [],
    });

    initCustomAgents();
    initExtAgents();
    initHooks();
    await fake.emit('extAgents.changed', currentDrivers);

    render(<AgentsTab />);

    const argsInput = (await screen.findByTestId('ext-driver-args-drv-1')) as HTMLInputElement;
    fireEvent.change(argsInput, { target: { value: '{{prompt}}, ' } });
    expect(argsInput.value).toBe('{{prompt}}, ');

    fireEvent.change(argsInput, { target: { value: '{{prompt}}, --verbose' } });
    expect(argsInput.value).toBe('{{prompt}}, --verbose');

    fireEvent.click(screen.getByTestId('ext-driver-save-drv-1'));
    await waitFor(() => {
      expect(fake.inputs('extAgents.save')).toContainEqual(
        expect.objectContaining({ id: 'drv-1', args: ['{{prompt}}', '--verbose'] }),
      );
    });
  });

  it('auto-saves dirty hooks before dry-run in HooksTab', async () => {
    let hooksList = [
      {
        id: 'h-1',
        name: 'Prefix',
        source: 'user',
        enabled: true,
        event: 'prompt:beforeBuild' as const,
        runtime: 'declarative' as const,
        priority: 10,
        timeoutMs: 1000,
        allowLoopback: false,
        action: 'prepend' as const,
        value: '[OLD] ',
        updatedAt: 1,
      },
    ];
    const fake = installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'workbench.reset': () => DEFAULT_WORKBENCH_STATE,
      'customAgents.list': () => [],
      'customAgents.templates': () => [],
      'extAgents.list': () => [],
      'hooks.list': () => hooksList,
      'hooks.save': (input: (typeof hooksList)[number]) => {
        hooksList = [input];
        return input;
      },
      'hooks.dispatch': ({
        event,
        payload,
      }: {
        event: string;
        payload?: Record<string, string>;
      }) => ({
        event,
        blocked: false,
        payload: { text: `${hooksList[0]?.value ?? ''}${payload?.text ?? ''}` },
        steps: [
          {
            hookId: 'h-1',
            hookName: 'Prefix',
            runtime: 'declarative',
            status: 'applied',
            output: `${hooksList[0]?.value ?? ''}${payload?.text ?? ''}`,
            durationMs: 2,
          },
        ],
      }),
    });

    initHooks();
    await refreshHooks();

    // 在独立 HooksTab 修改规则未点单卡保存直接点 Dry-Run：自动先保存脏 Hook 再 dispatch
    render(<HooksTab />);
    const hookVal = (await screen.findByTestId('hook-value-h-1')) as HTMLInputElement;
    fireEvent.change(hookVal, { target: { value: '[NEW] ' } });
    fireEvent.click(screen.getByTestId('hook-dryrun-btn'));

    const trace = await screen.findByTestId('hook-dryrun-trace');
    expect(trace.textContent).toContain('[NEW] ');
    expect(fake.inputs('hooks.save')).toContainEqual(
      expect.objectContaining({ id: 'h-1', value: '[NEW] ' }),
    );
  });

  it('renders live background preview stage in BackgroundTab and expands scoped layers editor', async () => {
    const Harness: React.FC = () => {
      const wb = React.useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
      return <BackgroundTab wb={wb} />;
    };
    render(<Harness />);

    expect(screen.queryByTestId('workbench-bg-live-preview')).toBeNull();
    expect(screen.getAllByText(/为指定 Agent 或项目绑定独立背景图层组合/)).toHaveLength(1);

    // 添加渐变图层后顶部出现无文字干扰的实时合成预览窗
    fireEvent.click(screen.getByRole('button', { name: /渐变遮罩|Gradient Layer/ }));
    await waitFor(() => {
      expect(screen.getByTestId('workbench-bg-live-preview')).toBeTruthy();
      expect(screen.getByTestId('workbench-bg-layers-inline')).toBeTruthy();
    });

    fireEvent.click(screen.getByTestId('workbench-scoped-add'));
    await waitFor(() => {
      expect(getWorkbenchState().background.scoped).toHaveLength(1);
    });

    const scId = getWorkbenchState().background.scoped[0]!.id;
    expect(screen.getByTestId(`workbench-scoped-layers-${scId}`)).toBeTruthy();

    fireEvent.click(screen.getByTestId(`workbench-scoped-add-${scId}-gradient`));
    await waitFor(() => {
      expect(getWorkbenchState().background.scoped[0]!.layers).toHaveLength(2);
    });
  });

  it('merges theme and layout in Appearance, routes theme market to unified Plugin Marketplace, and keeps agents/hooks in their own sections', async () => {
    const SettingsHarness = () => {
      const [section, setSection] = useState<SettingsSection>('appearance');
      return (
        <AiChatContextProvider>
          <SettingsView section={section} onSection={setSection} onClose={() => undefined} />
        </AiChatContextProvider>
      );
    };
    render(<SettingsHarness />);

    const appearanceTabs = await screen.findByTestId('settings-appearance-page-tabs');
    expect(appearanceTabs.querySelectorAll('[role="tab"]')).toHaveLength(2);
    expect(screen.getByTestId('theme-settings')).toBeTruthy();
    expect(screen.getByTestId('workbench-preset-card-default')).toBeTruthy();
    expect(screen.queryByTestId('settings-appearance-page-tab-plugins')).toBeNull();
    expect(screen.queryByTestId('settings-appearance-page-tab-css')).toBeNull();

    // 从外观点「主题市场」直接跳到统一「插件市场」
    fireEvent.click(screen.getByTestId('theme-open-market'));
    await waitFor(() => {
      expect(screen.getByTestId('settings-nav-marketplace').getAttribute('aria-current')).toBe(
        'page',
      );
    });

    // 切到「模型与 Agents」可进入「自定义 Agents 与驱动」
    fireEvent.click(screen.getByTestId('settings-nav-ai'));
    const customAgentsTab = await screen.findByTestId('settings-ai-page-tab-custom-agents');
    fireEvent.click(customAgentsTab);
    expect(await screen.findByTestId('custom-agents-tab')).toBeTruthy();
  });

  it('toggles docked live preview mode inside SettingsModal when viewing appearance', async () => {
    const ModalHarness = () => {
      const [section, setSection] = useState<SettingsSection | null>('appearance');
      return (
        <AiChatContextProvider>
          <SettingsModal
            section={section}
            onSection={setSection}
            onClose={() => setSection(null)}
          />
        </AiChatContextProvider>
      );
    };

    render(<ModalHarness />);

    const dockBtn = await screen.findByTestId('workbench-dock-preview-btn', {}, { timeout: 15000 });
    fireEvent.click(dockBtn);

    const dialog = screen.getByTestId('settings-modal');
    expect(dialog.getAttribute('data-docked')).toBe('true');

    fireEvent.click(screen.getByTestId('settings-modal-dock-toggle'));
    expect(dialog.getAttribute('data-docked')).toBeNull();
  });

  it('allows selecting font presets, revealing custom font input, and importing local fonts in compact FontSettingField', async () => {
    let wbState = {
      ...DEFAULT_WORKBENCH_STATE,
      layout: {
        ...DEFAULT_WORKBENCH_STATE.layout,
        presets: DEFAULT_WORKBENCH_STATE.layout.presets.map((p) => ({ ...p })),
      },
      cssSnippets: [...DEFAULT_WORKBENCH_STATE.cssSnippets],
    };

    const fake = installFakeApi({
      'workbench.get': () => wbState,
      'workbench.reset': () => wbState,
      'workbench.pickMedia': () => ({
        name: 'LXGW-WenKai.woff2',
        url: 'workbench-asset://media/LXGW-WenKai.woff2',
      }),
      'workbench.saveLayoutPreset': (preset: (typeof wbState.layout.presets)[number]) => {
        wbState = {
          ...wbState,
          layout: {
            activePresetId: preset.id,
            presets: wbState.layout.presets.map((p) => (p.id === preset.id ? preset : p)),
          },
        };
        return wbState;
      },
      'workbench.saveCssSnippet': (snip: (typeof wbState.cssSnippets)[number]) => {
        wbState = {
          ...wbState,
          cssSnippets: [...wbState.cssSnippets.filter((s) => s.id !== snip.id), snip],
        };
        return wbState;
      },
    });

    const Harness: React.FC = () => {
      const wb = React.useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
      return <LayoutTab wb={wb} />;
    };
    render(<Harness />);

    expect(screen.queryByTestId('workbench-font-input-sans')).toBeNull();

    const sansSelect = screen.getByTestId('workbench-font-select-sans') as HTMLSelectElement;
    fireEvent.change(sansSelect, {
      target: { value: 'Inter, "PingFang SC", "Microsoft YaHei", sans-serif' },
    });
    expect(screen.queryByTestId('workbench-font-input-sans')).toBeNull();

    fireEvent.change(sansSelect, { target: { value: '__import__' } });
    await waitFor(() => {
      expect(fake.inputs('workbench.pickMedia')).toHaveLength(1);
      expect(screen.getByTestId('workbench-font-imported-notice')).toBeTruthy();
      expect(getWorkbenchState().cssSnippets.some((s) => s.id === 'wb-font-sans')).toBe(true);
    });

    fireEvent.change(sansSelect, { target: { value: '__custom__' } });
    const customInput = (await screen.findByTestId(
      'workbench-font-input-sans',
    )) as HTMLInputElement;
    expect(customInput.value).toBe('"LXGW-WenKai", sans-serif');
    fireEvent.change(customInput, { target: { value: '"MyCustomFont", sans-serif' } });

    fireEvent.click(screen.getByTestId('workbench-import-font-sans'));
    await waitFor(() => {
      expect(fake.inputs('workbench.pickMedia')).toHaveLength(2);
      expect((screen.getByTestId('workbench-font-input-sans') as HTMLInputElement).value).toBe(
        '"LXGW-WenKai", sans-serif',
      );
    });
  });

  it('toggles only hideSidebar when clicking workbench-toggle-hide-sidebar without affecting hideTitlebar', async () => {
    const Harness: React.FC = () => {
      const wb = React.useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
      return <LayoutTab wb={wb} />;
    };
    render(<Harness />);

    fireEvent.click(screen.getByTestId('workbench-toggle-hide-sidebar'));

    await waitFor(() => {
      const active = getWorkbenchState().layout.presets[0]!;
      expect(active.hideSidebar).toBe(true);
      expect(active.hideTitlebar).toBe(false);
    });
  });

  it('pre-filters marketplace by character/theme, shows sanitized feed error notice, and applies ambient background preset', async () => {
    installFakeApi({
      'plugins.marketplaceSources': () => [
        {
          id: 'official-characters',
          name: 'Nomi Official Characters',
          url: 'https://github.com/nomi-agents/nomi-characters/releases/download/catalog/catalog.json',
          enabled: true,
          allowLoopback: false,
          builtin: true,
          updatedAt: 1,
        },
      ],
      'plugins.marketplaceCatalog': () => ({
        sources: [
          {
            id: 'official-characters',
            ok: false,
            error:
              'release-assets.githubusercontent.com: connection timed out?jwt=should_not_appear',
          },
        ],
        entries: [
          {
            id: 'char.alpha',
            version: '1.0.0',
            name: { zh: '阿尔法', en: 'Alpha' },
            description: { zh: '测试角色', en: 'Test char' },
            sourceId: 'official-characters',
            kind: 'character',
            characterMode: 'rive',
            downloadUrl: 'https://example.com/a.nomiplugin',
            sha256: 'a'.repeat(64),
          },
          {
            id: 'theme.midnight',
            version: '1.0.0',
            name: { zh: '午夜主题', en: 'Midnight' },
            description: { zh: '测试主题', en: 'Test theme' },
            sourceId: 'official-themes',
            kind: 'theme',
            themeBase: 'dark',
            swatch: ['#09090b', '#111114', '#e6e6eb', '#68a2ff'],
            downloadUrl: 'https://example.com/t.nomiplugin',
            sha256: 'b'.repeat(64),
          },
          {
            id: 'tpl.char-static',
            version: '1.0.0',
            name: { zh: '静态模板', en: 'Static Template' },
            sourceId: 'official-characters',
            kind: 'character-template',
            downloadUrl: 'https://example.com/tpl1.zip',
            sha256: 'c'.repeat(64),
          },
          {
            id: 'tpl.theme-basic',
            version: '1.0.0',
            name: { zh: '配色模板', en: 'Palette Template' },
            sourceId: 'official-themes',
            kind: 'theme-template',
            downloadUrl: 'https://example.com/tpl2.zip',
            sha256: 'd'.repeat(64),
          },
        ],
      }),
      'plugins.refreshMarketplaceCatalog': () => ({
        sources: [],
        entries: [],
      }),
    });

    const { rerender } = render(<PluginMarketplaceTab initialKind="character" />);

    const errNotice = await screen.findByTestId('workbench-market-error-notice');
    expect(errNotice.textContent).toContain('connection timed out');
    expect(errNotice.textContent).not.toContain('should_not_appear');
    expect(screen.getByTestId('market-card-char.alpha')).toBeTruthy();
    expect(screen.queryByTestId('market-card-theme.midnight')).toBeNull();

    rerender(<PluginMarketplaceTab initialKind="theme" initialKindSeq={1} />);
    expect(await screen.findByTestId('market-card-theme.midnight')).toBeTruthy();
    expect(screen.queryByTestId('market-card-char.alpha')).toBeNull();

    // Templates are completely excluded even under "all"
    rerender(<PluginMarketplaceTab initialKind="all" initialKindSeq={2} />);
    expect(await screen.findByTestId('market-card-char.alpha')).toBeTruthy();
    expect(screen.getByTestId('market-card-theme.midnight')).toBeTruthy();
    expect(screen.queryByTestId('market-card-tpl.char-static')).toBeNull();
    expect(screen.queryByTestId('market-card-tpl.theme-basic')).toBeNull();
    expect(screen.queryByTestId('market-filter-template')).toBeNull();

    cleanup();
    resetFakeApi();

    // Verify ambient background preset switches cleanly
    const BgHarness: React.FC = () => {
      const wb = React.useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
      return <BackgroundTab wb={wb} />;
    };
    render(<BgHarness />);
    fireEvent.click(screen.getByTestId('workbench-bg-preset-aurora'));
    await waitFor(() => {
      expect(getWorkbenchState().background.enabled).toBe(true);
      expect(getWorkbenchState().background.layers[0]?.shaderPreset).toBe('aurora');
    });
  });

  it('auto-applies theme immediately after installing a theme pack from marketplace', async () => {
    const themeId = 'p0123456789abcdef0123456789abcd';
    const customTheme = {
      id: themeId,
      format: 1,
      pluginId: 'theme.midnight',
      name: { zh: '午夜主题', en: 'Midnight' },
      base: 'dark' as const,
      seeds: {
        accent: '#68a2ff',
        background: '#09090b',
        surface: '#111114',
        text: '#e6e6eb',
      },
    };
    const fake = installFakeApi({
      'plugins.list': () => [],
      'plugins.marketplaceSources': () => [],
      'plugins.marketplaceCatalog': () => ({
        sources: [],
        entries: [
          {
            id: 'theme.midnight',
            version: '1.0.0',
            name: { zh: '午夜主题', en: 'Midnight' },
            description: { zh: '测试主题', en: 'Test theme' },
            sourceId: 'official-themes',
            kind: 'theme',
            themeBase: 'dark',
            swatch: ['#09090b', '#111114', '#e6e6eb', '#68a2ff'],
            downloadUrl: 'https://example.com/t.nomiplugin',
            sha256: 'b'.repeat(64),
          },
        ],
      }),
      'plugins.installFromMarketplace': () => ({
        id: 'theme.midnight',
        enabled: true,
        tier: 'safe',
        runtimeRevision: 'r1',
        installedAt: 1,
        manifest: {
          schemaVersion: 1,
          id: 'theme.midnight',
          version: '1.0.0',
          name: { zh: '午夜主题', en: 'Midnight' },
          contributes: { themes: ['themes/midnight.json'] },
        },
      }),
      'theme.customList': () => [customTheme],
      'theme.set': () => ({
        pref: `custom:${themeId}`,
        resolved: 'dark',
        custom: customTheme,
      }),
    });
    const { api } = await import('../src/services/api');
    installShellBackends(api);
    try {
      render(<PluginMarketplaceTab initialKind="theme" />);
      const card = await screen.findByTestId('market-card-theme.midnight');
      fireEvent.click(within(card).getByRole('button'));
      await waitFor(() => {
        expect(fake.inputs('theme.set')).toContainEqual({ pref: `custom:${themeId}` });
      });
    } finally {
      setThemeBackend(null);
      setLocaleBackend(null);
    }
  });

  it('renders preview image for workbench extension cards and falls back on error', async () => {
    resetMarketplaceCatalogForTests();
    installFakeApi({
      'plugins.marketplaceSources': () => [
        {
          id: 'official-workbench',
          name: 'Nomi Official Workbench',
          url: 'https://github.com/nomi-agents/nomi-workbench/releases/download/catalog/catalog.json',
          enabled: true,
          allowLoopback: false,
          builtin: true,
          updatedAt: 1,
        },
      ],
      'plugins.marketplaceCatalog': () => ({
        sources: [{ id: 'official-workbench', ok: true }],
        entries: [
          {
            id: 'nomi.studio.canvas',
            version: '1.0.3',
            name: { zh: '空间画板', en: 'Spatial Canvas' },
            description: { zh: '无限点阵白板', en: 'Infinite canvas' },
            sourceId: 'official-workbench',
            kind: 'workbench',
            tier: 'sandboxed',
            previewUrl:
              'https://github.com/nomi-agents/nomi-workbench/releases/download/catalog/nomi.studio.canvas-preview.webp',
            downloadUrl: 'https://example.com/canvas.nomiplugin',
            sha256: 'a'.repeat(64),
          },
          {
            id: 'nomi.plain.ext',
            version: '1.0.0',
            name: { zh: '无图扩展', en: 'Plain Extension' },
            description: { zh: '无预览图回退', en: 'No preview fallback' },
            sourceId: 'official-workbench',
            kind: 'workbench',
            tier: 'sandboxed',
            downloadUrl: 'https://example.com/plain.nomiplugin',
            sha256: 'b'.repeat(64),
          },
        ],
      }),
    });

    try {
      render(<PluginMarketplaceTab initialKind="workbench" />);

      const canvasCard = await screen.findByTestId('market-card-nomi.studio.canvas');
      const previewImg = within(canvasCard).getByRole('img', { name: '空间画板' });
      expect(previewImg.getAttribute('src')).toBe(
        'https://github.com/nomi-agents/nomi-workbench/releases/download/catalog/nomi.studio.canvas-preview.webp',
      );

      const plainCard = screen.getByTestId('market-card-nomi.plain.ext');
      expect(within(plainCard).queryByRole('img')).toBeNull();

      fireEvent.error(previewImg);
      await waitFor(() => {
        expect(within(canvasCard).queryByRole('img')).toBeNull();
      });
    } finally {
      resetMarketplaceCatalogForTests();
    }
  });
});
