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
import { useHarnessTabsCore } from '../../contexts/HarnessTabsContext';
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

export interface PluginPagesHostControl {
  openKey: string | null;
  navActive?: boolean;
  onOpenKey: (key: string) => void;
  onClose: () => void;
}

export function usePluginPagesHost(
  collapsed: boolean,
  control?: PluginPagesHostControl,
  pageContext?: { sessionId?: string | null; projectId?: string | null },
) {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const locale = useLocale();
  const items = useMemo(() => {
    void plugins;
    void locale;
    return getPluginSlots('workbench.page');
  }, [plugins, locale]);

  const [localOpenKey, setLocalOpenKey] = useState<string | null>(null);
  const [mounted, setMounted] = useState<Record<string, true>>({});
  const openKey = control ? control.openKey : localOpenKey;
  const navActive = control?.navActive ?? true;

  useEffect(() => {
    if (!openKey) return;
    queueMicrotask(() => setMounted((m) => (m[openKey] ? m : { ...m, [openKey]: true })));
  }, [openKey]);

  const onOpenKeyCtrl = control?.onOpenKey;
  const onCloseCtrl = control?.onClose;
  const show = useCallback(
    (key: string) => {
      setMounted((m) => (m[key] ? m : { ...m, [key]: true }));
      if (onOpenKeyCtrl) onOpenKeyCtrl(key);
      else setLocalOpenKey(key);
    },
    [onOpenKeyCtrl],
  );
  const close = useCallback(() => {
    if (onCloseCtrl) onCloseCtrl();
    else setLocalOpenKey(null);
  }, [onCloseCtrl]);

  const first = useAiChatSelector(selectFirstMessageId);
  const tabId = useHarnessTabsCore().activeTabId;
  const last = useRef({ first, tabId });
  useEffect(() => {
    if (!control && (last.current.first !== first || last.current.tabId !== tabId)) {
      setLocalOpenKey(null);
    }
    last.current = { first, tabId };
  }, [control, first, tabId]);

  // Drop open/mounted keys when the contribution disappears or Safe Mode turns on.
  useEffect(() => {
    if (wb.safeMode) {
      if (openKey !== null) queueMicrotask(close);
      return;
    }
    const alive = new Set(items.map(slotKey));
    if (openKey && !alive.has(openKey)) {
      queueMicrotask(close);
    }
    queueMicrotask(() =>
      setMounted((m) => {
        let changed = false;
        const next: Record<string, true> = {};
        for (const k of Object.keys(m)) {
          if (alive.has(k)) next[k] = true;
          else changed = true;
        }
        return changed ? next : m;
      }),
    );
  }, [items, wb.safeMode, openKey, close]);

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
              active={navActive && openKey === key}
              onOpen={() => show(key)}
              plain
              testId={`plugin-page-open-${item.pluginId}-${item.id}`}
            />
          );
        })}
      </>
    );
  }, [available, items, collapsed, navActive, openKey, show]);

  const hasMounted = Object.keys(mounted).length > 0 || (openItem !== null && openKey !== null);
  const pageSessionId = pageContext?.sessionId;
  const pageProjectId = pageContext?.projectId;
  const frameContext = useMemo(() => {
    const ctx: Record<string, unknown> = {};
    if (pageSessionId) ctx.sessionId = pageSessionId;
    if (pageProjectId) ctx.projectId = pageProjectId;
    return Object.keys(ctx).length > 0 ? ctx : undefined;
  }, [pageSessionId, pageProjectId]);

  const page =
    available && hasMounted ? (
      <>
        {items.map((item) => {
          const key = slotKey(item);
          const open = openKey === key;
          if (!mounted[key] && !open) return null;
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
                  <PluginSlotFrame slotItem={item} visible={open} context={frameContext} />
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
