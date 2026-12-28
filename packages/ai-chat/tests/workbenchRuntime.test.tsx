// @vitest-environment happy-dom
import { applyTheme, previewCustomTheme } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { DynamicBackgroundLayers } from '../src/components/ChatBackground/DynamicBackgroundLayers';
import { WorkbenchRuntime, rewriteCssAssetUrls } from '../src/components/WorkbenchRuntime';
import { refreshPlugins, type InstalledPlugin } from '../src/services/plugins';
import {
  DEFAULT_WORKBENCH_STATE,
  resetWorkbench,
  saveCssSnippet,
  saveLayoutPreset,
  setWorkbenchSafeMode,
} from '../src/services/workbench';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(async () => {
  cleanup();
  resetFakeApi();
  await resetWorkbench();
});

describe('WorkbenchRuntime & DynamicBackgroundLayers', () => {
  it('rewrites plugin:// and workbench-asset:// URLs in CSS', () => {
    const css = `
      @font-face { src: url("plugin://demo.pack/fonts/f.woff2"); }
      .bg { background-image: url('workbench-asset://media/wall.png'); }
    `;
    const rewritten = rewriteCssAssetUrls(css);
    expect(rewritten).toContain('plugin://demo.pack/fonts/f.woff2');
    expect(rewritten).toContain('workbench-asset://media/wall.png');
  });

  it('syncs layout attributes, injects CSS snippets, and strips them in Safe Mode', async () => {
    await saveLayoutPreset({
      ...DEFAULT_WORKBENCH_STATE.layout.presets[0]!,
      id: 'deck',
      name: 'Deck',
      density: 'compact',
      sidebarPosition: 'right',
      glassBlur: 16,
      hideSideWorkspace: true,
    });
    await saveCssSnippet({
      id: 's1',
      name: 'Sidebar Glow',
      enabled: true,
      scope: 'chat',
      priority: 1,
      code: `[data-nomi-part="sidebar"] { opacity: 0.9; }`,
    });

    render(<WorkbenchRuntime />);

    await waitFor(() => {
      expect(document.documentElement.dataset.nomiDensity).toBe('compact');
      expect(document.documentElement.dataset.nomiSidebarPos).toBe('right');
      expect(document.documentElement.dataset.nomiHideSideWorkspace).toBe('true');
      expect(document.documentElement.style.getPropertyValue('--wb-glass-blur')).toBe('16px');
      const styleEl = document.head.querySelector('style[data-nomi-snippet="user:s1"]');
      expect(styleEl?.textContent).toContain('[data-nomi-part="sidebar"]');
    });

    // Trigger Safe Mode via hotkey Ctrl+Shift+Alt+0
    fireEvent.keyDown(window, {
      key: '0',
      code: 'Digit0',
      ctrlKey: true,
      shiftKey: true,
      altKey: true,
    });

    await waitFor(() => {
      expect(document.documentElement.dataset.nomiSafeMode).toBe('true');
      expect(document.head.querySelector('style[data-nomi-snippet]')).toBeNull();
      expect(screen.getByTestId('workbench-safe-mode-banner')).toBeTruthy();
    });

    await setWorkbenchSafeMode(false);
    await waitFor(() => {
      expect(document.documentElement.dataset.nomiSafeMode).toBeUndefined();
      expect(document.head.querySelector('style[data-nomi-snippet="user:s1"]')).not.toBeNull();
    });
  });

  it('renders gradient, shader fallback, and sandboxed HTML background layers safely', () => {
    render(
      <DynamicBackgroundLayers
        layers={[
          {
            id: 'l-grad',
            name: 'Grad',
            kind: 'gradient',
            enabled: true,
            gradient: 'linear-gradient(#000, #111)',
            opacity: 0.8,
            blur: 0,
            speed: 1,
            interactive: false,
            playbackRate: 1,
          },
          {
            id: 'l-shader',
            name: 'Aurora',
            kind: 'shader',
            enabled: true,
            shaderPreset: 'aurora',
            opacity: 1,
            blur: 0,
            speed: 1,
            interactive: false,
            playbackRate: 1,
          },
          {
            id: 'l-html',
            name: 'HTML Scene',
            kind: 'html',
            enabled: true,
            htmlCode: '<!doctype html><body><div>hi</div></body>',
            opacity: 1,
            blur: 0,
            speed: 1,
            interactive: false,
            playbackRate: 1,
          },
        ]}
      />,
    );

    const root = screen.getByTestId('workbench-bg-layers');
    expect(root.querySelectorAll('[data-bg-kind]').length).toBe(3);
    const iframe = root.querySelector('iframe');
    expect(iframe).toBeTruthy();
    expect(iframe?.getAttribute('sandbox')).toBe('allow-scripts');
    expect(iframe?.getAttribute('sandbox')).not.toContain('allow-same-origin');
  });

  it('scopes theme-suite resolvedStyles to the active theme while keeping standalone plugin styles', async () => {
    const suitePlugin = {
      id: 'pack.aurora',
      enabled: true,
      error: '',
      tier: 'sandboxed',
      runtimeRevision: 'rev-1',
      manifest: {
        schemaVersion: 1,
        id: 'pack.aurora',
        version: '1.0.0',
        name: { en: 'Aurora' },
        contributes: { themes: ['themes/aurora.json'], styles: ['styles/aurora.css'] },
      },
      resolvedStyles: [
        { path: 'styles/aurora.css', code: '[data-nomi-part="sidebar"] { opacity: 0.85; }' },
      ],
    } as unknown as InstalledPlugin;
    const standalonePlugin = {
      id: 'pack.utility',
      enabled: true,
      error: '',
      tier: 'sandboxed',
      runtimeRevision: 'rev-2',
      manifest: {
        schemaVersion: 1,
        id: 'pack.utility',
        version: '1.0.0',
        name: { en: 'Utility' },
        contributes: { styles: ['styles/util.css'] },
      },
      resolvedStyles: [
        { path: 'styles/util.css', code: '[data-nomi-part="composer-box"] { opacity: 0.95; }' },
      ],
    } as unknown as InstalledPlugin;

    installFakeApi({
      'plugins.list': () => [suitePlugin, standalonePlugin],
    });
    await refreshPlugins();

    render(<WorkbenchRuntime />);

    await waitFor(() => {
      expect(
        document.head.querySelector(
          'style[data-nomi-snippet="plugin:pack.aurora:styles/aurora.css"]',
        ),
      ).toBeNull();
      expect(
        document.head.querySelector(
          'style[data-nomi-snippet="plugin:pack.utility:styles/util.css"]',
        ),
      ).not.toBeNull();
    });

    previewCustomTheme({
      id: 'aurora01',
      format: 2,
      name: { en: 'Aurora' },
      base: 'dark',
      seeds: { accent: '#38bdf8' },
      pluginId: 'pack.aurora',
    });

    await waitFor(() => {
      expect(
        document.head.querySelector(
          'style[data-nomi-snippet="plugin:pack.aurora:styles/aurora.css"]',
        ),
      ).not.toBeNull();
      expect(
        document.head.querySelector(
          'style[data-nomi-snippet="plugin:pack.utility:styles/util.css"]',
        ),
      ).not.toBeNull();
    });

    previewCustomTheme(null);
    applyTheme('alabaster');

    await waitFor(() => {
      expect(
        document.head.querySelector(
          'style[data-nomi-snippet="plugin:pack.aurora:styles/aurora.css"]',
        ),
      ).toBeNull();
      expect(
        document.head.querySelector(
          'style[data-nomi-snippet="plugin:pack.utility:styles/util.css"]',
        ),
      ).not.toBeNull();
    });

    installFakeApi({
      'plugins.list': () => [],
    });
    await refreshPlugins();
  });
});
