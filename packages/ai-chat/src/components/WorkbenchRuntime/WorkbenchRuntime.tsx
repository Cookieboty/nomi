import { Button, t } from '@nomi-ai/ui';
import React, { useEffect, useSyncExternalStore } from 'react';
import { createPortal } from 'react-dom';

import { hostAssetUrl } from '../../services/api';
import { getInstalledPlugins, subscribePlugins } from '../../services/plugins';
import {
  activeWorkbenchPreset,
  getWorkbenchState,
  setWorkbenchSafeMode,
  subscribeWorkbench,
} from '../../services/workbench';

import './WorkbenchRuntime.css';
import styles from './WorkbenchRuntime.module.css';

const SNIPPET_ATTR = 'data-nomi-snippet';

/** 把插件/工作台 CSS 里的 plugin:// 和 workbench-asset:// 地址转为当前宿主的网关 URL */
export function rewriteCssAssetUrls(css: string): string {
  return css.replace(
    /url\(\s*(['"]?)((?:plugin|workbench-asset):\/\/[^)'"\s]+)\1\s*\)/gi,
    (_m, _q, rawUrl: string) => `url("${hostAssetUrl(rawUrl).replace(/"/g, '\\"')}")`,
  );
}

function clearInjectedStyles(): void {
  if (typeof document === 'undefined') return;
  for (const el of document.head.querySelectorAll(`style[${SNIPPET_ATTR}]`)) {
    el.remove();
  }
}

export const WorkbenchRuntime: React.FC = () => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const preset = activeWorkbenchPreset(wb);

  // 全局紧急安全模式热键：Ctrl+Shift+Alt+0（macOS Cmd+Shift+Alt+0）
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (
        (e.ctrlKey || e.metaKey) &&
        e.shiftKey &&
        e.altKey &&
        (e.code === 'Digit0' || e.key === '0')
      ) {
        e.preventDefault();
        void setWorkbenchSafeMode(!getWorkbenchState().safeMode);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  // 同步布局预设属性与 CSS 变量到 <html>
  useEffect(() => {
    const root = document.documentElement;
    if (wb.safeMode) {
      root.dataset.nomiSafeMode = 'true';
      delete root.dataset.nomiWorkbench;
      delete root.dataset.nomiMessageStyle;
      delete root.dataset.nomiDensity;
      delete root.dataset.nomiSidebarPos;
      delete root.dataset.nomiComposerPos;
      delete root.dataset.nomiHideTitlebar;
      delete root.dataset.nomiHideSidebar;
      delete root.dataset.nomiHideRail;
      delete root.dataset.nomiHideSideWorkspace;
      delete root.dataset.nomiMaxWidth;
      root.style.removeProperty('--wb-glass-blur');
      root.style.removeProperty('--wb-surface-opacity');
      root.style.removeProperty('--wb-radius-scale');
      root.style.removeProperty('--wb-font-sans');
      root.style.removeProperty('--wb-font-mono');
      root.style.removeProperty('--wb-max-width');
      return;
    }

    delete root.dataset.nomiSafeMode;
    root.dataset.nomiWorkbench = 'custom';
    root.dataset.nomiMessageStyle = preset.messageStyle;
    root.dataset.nomiDensity = preset.density;
    root.dataset.nomiSidebarPos = preset.sidebarPosition;
    root.dataset.nomiComposerPos = preset.composerPosition;

    const setBoolAttr = (key: string, flag: boolean) => {
      if (flag) root.dataset[key] = 'true';
      else delete root.dataset[key];
    };
    setBoolAttr('nomiHideTitlebar', preset.hideTitlebar);
    setBoolAttr('nomiHideSidebar', preset.hideSidebar);
    setBoolAttr('nomiHideRail', preset.hideRail);
    setBoolAttr('nomiHideSideWorkspace', preset.hideSideWorkspace);
    setBoolAttr('nomiMaxWidth', preset.maxContentWidth > 0);

    root.style.setProperty('--wb-glass-blur', `${preset.glassBlur}px`);
    root.style.setProperty('--wb-surface-opacity', String(preset.surfaceOpacity));
    root.style.setProperty('--wb-radius-scale', String(preset.radiusScale));
    if (preset.fontFamily?.trim())
      root.style.setProperty('--wb-font-sans', preset.fontFamily.trim());
    else root.style.removeProperty('--wb-font-sans');
    if (preset.monoFontFamily?.trim()) {
      root.style.setProperty('--wb-font-mono', preset.monoFontFamily.trim());
    } else {
      root.style.removeProperty('--wb-font-mono');
    }
    if (preset.maxContentWidth > 0) {
      root.style.setProperty('--wb-max-width', `${preset.maxContentWidth}px`);
    } else {
      root.style.removeProperty('--wb-max-width');
    }

    return () => {
      delete root.dataset.nomiSafeMode;
      delete root.dataset.nomiWorkbench;
    };
  }, [wb.safeMode, preset]);

  // 注入启用中的用户 CSS Snippets 与启用中插件的样式表
  useEffect(() => {
    clearInjectedStyles();
    if (wb.safeMode) return;

    const entries: Array<{ key: string; code: string; priority: number }> = [];
    for (const snip of wb.cssSnippets) {
      if (!snip.enabled || (snip.scope !== 'global' && snip.scope !== 'chat')) continue;
      if (!snip.code.trim()) continue;
      entries.push({
        key: `user:${snip.id}`,
        code: snip.code,
        priority: snip.priority,
      });
    }
    for (const p of plugins) {
      if (!p.enabled || !p.resolvedStyles?.length) continue;
      for (const st of p.resolvedStyles) {
        if (!st.code.trim()) continue;
        entries.push({
          key: `plugin:${p.id}:${st.path}`,
          code: st.code,
          priority: 1000,
        });
      }
    }
    entries.sort((a, b) => a.priority - b.priority);
    for (const item of entries) {
      const styleEl = document.createElement('style');
      styleEl.setAttribute(SNIPPET_ATTR, item.key);
      styleEl.textContent = rewriteCssAssetUrls(item.code);
      document.head.appendChild(styleEl);
    }

    return clearInjectedStyles;
  }, [wb.safeMode, wb.cssSnippets, plugins]);

  if (!wb.safeMode || typeof document === 'undefined') return null;
  return createPortal(
    <div className={styles.safeBanner} data-testid="workbench-safe-mode-banner" role="status">
      <span>{t('ui.chat-settings.workbench-safe-mode-active')}</span>
      <Button
        size="sm"
        variant="secondary"
        onClick={() => void setWorkbenchSafeMode(false)}
        data-testid="workbench-exit-safe-mode"
      >
        {t('ui.chat-settings.workbench-exit-safe-mode')}
      </Button>
    </div>,
    document.body,
  );
};
