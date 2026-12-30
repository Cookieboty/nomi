/**
 * sidebar.section 原生折叠分组宿主：
 * - 宿主渲染与侧栏一致的折叠分组头（箭头、自定义 SVG 图标、多语言标题、未读角标）；
 * - 折叠态零 iframe 创建；展开态按内容上报高度动态伸缩（48..1200 px）。
 */
import { Icon, t, useLocale } from '@nomi-ai/ui';
import { IconChevronDown, IconChevronRight, IconPuzzle } from '@tabler/icons-react';
import React, { useMemo, useState, useSyncExternalStore } from 'react';

import { hostAssetUrl } from '../../services/api';
import {
  getPluginChromeState,
  getPluginChromeStateVersion,
  subscribePluginChromeState,
} from '../../services/pluginBridge';
import {
  getInstalledPlugins,
  getPluginSlots,
  resolvePluginSlotTitle,
  subscribePlugins,
  withPluginRevision,
} from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import { PluginSlotFrame } from './PluginSlotFrame';
import styles from './PluginSlots.module.css';

const STORAGE_KEY = 'nomi:sidebar-plugin-collapsed';

function readCollapsedMap(): Record<string, boolean> {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    return parsed && typeof parsed === 'object' ? (parsed as Record<string, boolean>) : {};
  } catch {
    return {};
  }
}

function writeCollapsedMap(next: Record<string, boolean>): void {
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  } catch {
    // Ignore storage quota errors.
  }
}

export const PluginSidebarSections: React.FC<{
  context?: Record<string, unknown>;
}> = ({ context }) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const chromeVer = useSyncExternalStore(subscribePluginChromeState, getPluginChromeStateVersion);
  const locale = useLocale();
  const [collapsedMap, setCollapsedMap] = useState<Record<string, boolean>>(readCollapsedMap);
  const [heights, setHeights] = useState<Record<string, number>>({});
  const [warmedKeys, setWarmedKeys] = useState<string[]>(() => {
    const map = readCollapsedMap();
    return getPluginSlots('sidebar.section')
      .map((item) => `${item.pluginId}:${item.id}`)
      .filter((key) => !map[key]);
  });

  const items = useMemo(() => {
    void plugins;
    return getPluginSlots('sidebar.section');
  }, [plugins]);

  if (wb.safeMode || items.length === 0) return null;

  void chromeVer;
  const toggle = (key: string) => {
    const nextCollapsed = !collapsedMap[key];
    if (!nextCollapsed) {
      setWarmedKeys((wk) => (wk.includes(key) ? wk : [...wk, key]));
    }
    setCollapsedMap((prev) => {
      const next = { ...prev, [key]: nextCollapsed };
      writeCollapsedMap(next);
      return next;
    });
  };

  return (
    <div
      className={styles.sidebarSections}
      data-testid="plugin-slot-sidebar.section"
      data-plugin-slot="sidebar.section"
    >
      {items.map((item) => {
        const key = `${item.pluginId}:${item.id}`;
        const collapsed = Boolean(collapsedMap[key]);
        const st = getPluginChromeState(item.pluginId, item.id);
        const title = st?.label?.trim() || resolvePluginSlotTitle(item, locale);
        const badge = st?.badge;
        const badgeText =
          badge === null || badge === undefined || badge === '' || badge === 0
            ? ''
            : typeof badge === 'number' && badge > 99
              ? '99+'
              : String(badge);
        const iconSrc = item.iconUrl
          ? hostAssetUrl(withPluginRevision(item.iconUrl, item.runtimeRevision))
          : '';
        const height = heights[key] ?? Math.max(80, Math.min(600, item.defaultSize?.height ?? 200));

        return (
          <div key={key} data-testid={`plugin-sidebar-section-${item.pluginId}-${item.id}`}>
            <button
              type="button"
              className={styles.sidebarSectionHead}
              aria-expanded={!collapsed}
              aria-label={`${title} ${t(collapsed ? 'ui.workbench.plugin-sidebar-expand' : 'ui.workbench.plugin-sidebar-collapse')}`}
              onClick={() => toggle(key)}
              data-testid={`plugin-sidebar-toggle-${item.pluginId}-${item.id}`}
            >
              <Icon icon={collapsed ? IconChevronRight : IconChevronDown} size={13} />
              {iconSrc ? (
                <img className={styles.chromePillIcon} src={iconSrc} alt="" aria-hidden="true" />
              ) : (
                <Icon icon={IconPuzzle} size={13} />
              )}
              <span className={styles.sidebarSectionTitle}>{title}</span>
              {badgeText && <span className={styles.chromePillBadge}>{badgeText}</span>}
            </button>
            {(!collapsed || warmedKeys.includes(key)) && (
              <div
                className={styles.sidebarSectionBody}
                style={collapsed ? { display: 'none' } : undefined}
                aria-hidden={collapsed}
              >
                <PluginSlotFrame
                  slotItem={item}
                  height={height}
                  visible={!collapsed}
                  context={context}
                  onIntrinsicHeight={(h) =>
                    setHeights((prev) => (prev[key] === h ? prev : { ...prev, [key]: h }))
                  }
                />
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
};
