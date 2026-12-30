/**
 * Plugin workbench.page contributions as main views (peer of tasks / assets / fleet).
 * Sandboxed iframes via PluginSlotFrame; Safe Mode and empty contributions add no nav.
 */
import { Icon, t, useLocale } from '@nomi-ai/ui';
import { IconChevronDown, IconChevronUp, IconPuzzle } from '@tabler/icons-react';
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

const MAX_VISIBLE_EXT_TILES = 6;

const ExtensionsTileSection: React.FC<{
  items: ActivePluginUISlot[];
  collapsed: boolean;
  navActive: boolean;
  openKey: string | null;
  onShow: (key: string) => void;
  onOpenMarket?: () => void;
}> = ({ items, collapsed, navActive, openKey, onShow, onOpenMarket }) => {
  const [expanded, setExpanded] = useState(false);
  const locale = useLocale();
  const chromeVer = useSyncExternalStore(subscribePluginChromeState, getPluginChromeStateVersion);
  void chromeVer;
  const canCollapse = items.length > MAX_VISIBLE_EXT_TILES;
  const shown = canCollapse && !expanded ? items.slice(0, MAX_VISIBLE_EXT_TILES) : items;

  return (
    <div className={styles.extSection} data-testid="user-menu-extensions">
      <div className={styles.extHead}>
        <span className={styles.extTitle}>{t('ui.workbench.market-cat-extensions')}</span>
        <span className={styles.extCount}>{items.length}</span>
        <span className={styles.extGrow} />
        {onOpenMarket && (
          <button
            type="button"
            className={styles.extAction}
            onClick={onOpenMarket}
            data-testid="user-menu-ext-market"
          >
            {t('ui.foundation.plugin-marketplace')}
          </button>
        )}
      </div>
      <div className={styles.extGrid}>
        {shown.map((item) => {
          const key = slotKey(item);
          const st = getPluginChromeState(item.pluginId, item.id);
          const label = st?.label?.trim() || resolvePluginSlotTitle(item, locale);
          const badge = typeof st?.badge === 'number' && st.badge > 0 ? st.badge : undefined;
          const iconSrc = item.iconUrl
            ? hostAssetUrl(withPluginRevision(item.iconUrl, item.runtimeRevision))
            : '';
          const CustomIcon = iconSrc
            ? ((({ size = 16 }: { size?: number }) => (
                <img
                  src={iconSrc}
                  alt=""
                  aria-hidden="true"
                  style={{ width: size, height: size, objectFit: 'contain' }}
                />
              )) as unknown as typeof IconPuzzle)
            : IconPuzzle;
          return (
            <SideNavItem
              key={key}
              icon={CustomIcon}
              label={label}
              title={label}
              badge={badge}
              collapsed={collapsed}
              active={navActive && openKey === key}
              onOpen={() => onShow(key)}
              plain
              variant="tile"
              testId={`plugin-page-open-${item.pluginId}-${item.id}`}
            />
          );
        })}
      </div>
      {canCollapse && (
        <button
          type="button"
          className={styles.extToggle}
          data-keep-open="true"
          aria-expanded={expanded}
          onClick={() => setExpanded((v) => !v)}
          data-testid="user-menu-ext-toggle"
        >
          <span>
            {expanded
              ? t('ui.knowledge-local.collapse')
              : t('ui.usage-tools.extensions-show-all', items.length)}
          </span>
          {expanded ? (
            <Icon icon={IconChevronUp} size={13} />
          ) : (
            <Icon icon={IconChevronDown} size={13} />
          )}
        </button>
      )}
    </div>
  );
};

export function usePluginPagesHost(
  collapsed: boolean,
  control?: PluginPagesHostControl,
  pageContext?: { sessionId?: string | null; projectId?: string | null },
  onOpenMarket?: () => void,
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
      <ExtensionsTileSection
        items={items}
        collapsed={collapsed}
        navActive={navActive}
        openKey={openKey}
        onShow={show}
        onOpenMarket={onOpenMarket}
      />
    );
  }, [available, items, collapsed, navActive, openKey, show, onOpenMarket]);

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
                  <span className={styles.title}>{resolvePluginSlotTitle(item, locale)}</span>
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
    count: available ? items.length : 0,
  };
}
