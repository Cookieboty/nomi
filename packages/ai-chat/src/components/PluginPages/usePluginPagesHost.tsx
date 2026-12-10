/**
 * Plugin workbench.page contributions as main views (peer of tasks / assets / fleet).
 * Sandboxed iframes via PluginSlotFrame; Safe Mode and empty contributions add no nav.
 */
import { useLocale } from '@nomi-ai/ui';
import { IconPuzzle } from '@tabler/icons-react';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';

import { selectFirstMessageId, useAiChatSelector } from '../../contexts/aiChatStore';
import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import {
  getInstalledPlugins,
  getPluginSlots,
  subscribePlugins,
  type ActivePluginUISlot,
} from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import { PluginSlotFrame } from '../PluginSlots/PluginSlotFrame';
import { SideNavItem } from '../Sidebar/SideNavItem';

import styles from './PluginPages.module.css';

function slotKey(item: ActivePluginUISlot): string {
  return `${item.pluginId}:${item.id}`;
}

export function usePluginPagesHost(collapsed: boolean) {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const locale = useLocale();
  const items = useMemo(() => {
    void plugins;
    void locale;
    return getPluginSlots('workbench.page');
  }, [plugins, locale]);

  const [openKey, setOpenKey] = useState<string | null>(null);
  const [mounted, setMounted] = useState<Record<string, true>>({});

  const show = useCallback((key: string) => {
    setOpenKey(key);
    setMounted((m) => (m[key] ? m : { ...m, [key]: true }));
  }, []);
  const close = useCallback(() => setOpenKey(null), []);

  const first = useAiChatSelector(selectFirstMessageId);
  const tabId = useHarnessTabs().state?.activeTabId;
  const last = useRef({ first, tabId });
  useEffect(() => {
    if (last.current.first !== first || last.current.tabId !== tabId) setOpenKey(null);
    last.current = { first, tabId };
  }, [first, tabId]);

  // Drop open/mounted keys when the contribution disappears or Safe Mode turns on.
  useEffect(() => {
    if (wb.safeMode) {
      setOpenKey(null);
      return;
    }
    const alive = new Set(items.map(slotKey));
    setOpenKey((k) => (k && !alive.has(k) ? null : k));
    setMounted((m) => {
      let changed = false;
      const next: Record<string, true> = {};
      for (const k of Object.keys(m)) {
        if (alive.has(k)) next[k] = true;
        else changed = true;
      }
      return changed ? next : m;
    });
  }, [items, wb.safeMode]);

  const available = !wb.safeMode && items.length > 0;
  const openItem = available ? (items.find((i) => slotKey(i) === openKey) ?? null) : null;

  const nav = useMemo(() => {
    if (!available) return null;
    return (
      <>
        {items.map((item) => {
          const key = slotKey(item);
          const label = item.title || item.id;
          return (
            <SideNavItem
              key={key}
              icon={IconPuzzle}
              label={label}
              title={label}
              collapsed={collapsed}
              active={openKey === key}
              onOpen={() => show(key)}
              plain
              testId={`plugin-page-open-${item.pluginId}-${item.id}`}
            />
          );
        })}
      </>
    );
  }, [available, items, collapsed, openKey, show]);

  const page =
    available && Object.keys(mounted).length > 0 ? (
      <>
        {items.map((item) => {
          const key = slotKey(item);
          if (!mounted[key]) return null;
          const open = openKey === key;
          return (
            <div
              key={key}
              className={styles.main}
              hidden={!open}
              data-testid={`plugin-page-main-${item.pluginId}-${item.id}`}
            >
              <div className={styles.page}>
                <div className={styles.head}>
                  <span className={styles.title}>{item.title || item.id}</span>
                  <span className={styles.pluginId}>{item.pluginId}</span>
                </div>
                <div className={styles.frameWrap}>
                  <PluginSlotFrame slotItem={item} visible={open} />
                </div>
              </div>
            </div>
          );
        })}
      </>
    ) : null;

  return {
    nav,
    page,
    chatHidden: openItem !== null,
    close,
    openKey: openItem ? openKey : null,
  };
}
