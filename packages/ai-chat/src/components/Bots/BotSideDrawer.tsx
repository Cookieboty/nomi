/**
 * Bot 对话右侧的并列工作抽屉：
 * - 在 BotChatPanel 内局部隔离的 SubagentPaneProvider 下注册宿主，使 DelegateCard / ToolTimeline
 *   可以直接在 Bot 对话旁并列打开子 CLI、侧边聊天与运行轨迹，不污染外层主对话的工作区；
 * - 切走的标签只隐藏保活，支持宽屏展开与 Esc 分层关闭（宽屏先退宽屏，否则关闭当前激活标签）。
 */
import { Icon, IconButton, t, useLocale, type Locale } from '@nomi-ai/ui';
import {
  IconSubtask as Bot,
  IconArrowsMaximize as Maximize2,
  IconMessageCirclePlus as MessageCirclePlus,
  IconArrowsMinimize as Minimize2,
  IconRoute as RouteIcon,
  IconWorld as WorldIcon,
  IconX as X,
} from '@tabler/icons-react';
import React, { Suspense, lazy, useEffect, useMemo } from 'react';

import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { useSubagentPane, type SideTabMeta } from '../../contexts/SubagentPaneContext';
import { isNomiDelegated, type HarnessTabMeta } from '../../services/harnessClient';
import type { ConvMessage } from '../../types/conversation';
import { agentTargetBackend } from '../../utils/agentIdentity';
import { delegateAlias } from '../../utils/delegateAlias';
import { resolveDelegateTarget } from '../../utils/delegateTarget';
import { ENDPOINT_NAME } from '../../utils/endpointBadge';
import { shouldIgnoreEscape } from '../../utils/keyboard';
import { pageKey, sideTabItems, type SideTabItem, type SubagentTarget } from '../../utils/sideTabs';
import { EndpointIcon } from '../EndpointIcon';
import { SideChatPane } from '../SideChat';
import { SubagentPane, type SubagentPaneActions } from '../SubagentPane';
import { InTabStripProvider } from '../SubagentPane/chrome';

import styles from './BotChatPanel.module.css';

const LazyTraceTab = lazy(() => import('../SideWorkspace/TraceTab'));
const LazyBrowserTab = lazy(() =>
  import('../SideWorkspace/BrowserTab').then((m) => ({ default: m.BrowserTab })),
);

function fallbackAgentLabel(
  target: SubagentTarget | undefined,
  backend: string | null,
  tabs: readonly HarnessTabMeta[] | undefined,
  locale: Locale,
): string {
  if (target?.kind === 'harness') {
    const tab = tabs?.find((x) => x.id === target.tabId);
    if (tab && isNomiDelegated(tab)) return delegateAlias(tab.id, { peers: tabs, locale });
    if (backend && backend in ENDPOINT_NAME)
      return t(ENDPOINT_NAME[backend as keyof typeof ENDPOINT_NAME]);
  }
  if (target?.kind === 'side-chat') return t('ui.session-workspace.side-chat-title');
  return t('ui.usage-tools.subagent');
}

const SideTabIcon: React.FC<{
  item: SideTabItem;
  backendOf: (t: SubagentTarget) => string | null;
}> = ({ item, backendOf }) => {
  if (item.kind === 'browser') return <Icon icon={WorldIcon} size={14} />;
  if (item.kind === 'trace') return <Icon icon={RouteIcon} size={14} />;
  if (item.kind === 'side-chat' || item.target?.kind === 'side-chat')
    return <Icon icon={MessageCirclePlus} size={14} />;
  const backend = item.target ? backendOf(item.target) : null;
  if (backend && backend in ENDPOINT_NAME)
    return <EndpointIcon backend={backend as keyof typeof ENDPOINT_NAME} size={14} decorative />;
  return <Icon icon={Bot} size={14} />;
};

export const BotSideDrawer: React.FC<{
  active?: boolean;
  columnMessages: readonly ConvMessage[];
  paneActions?: SubagentPaneActions;
  wide: boolean;
  onToggleWide: () => void;
}> = ({ active = true, columnMessages, paneActions, wide, onToggleWide }) => {
  const locale = useLocale();
  const harness = useHarnessTabs();
  const pane = useSubagentPane();
  const registerHost = pane?.registerHost;

  useEffect(() => registerHost?.(), [registerHost]);

  const items = useMemo(() => (pane ? sideTabItems(pane.tabs) : []), [pane]);

  useEffect(() => {
    if (!active || !pane || items.length === 0) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || shouldIgnoreEscape(e)) return;
      if (document.querySelector('[role="dialog"], [role="alertdialog"]')) return;
      e.preventDefault();
      e.stopPropagation();
      if (wide) {
        onToggleWide();
        return;
      }
      if (pane.active) pane.closeTab(pane.active);
      else if (items[0]) pane.closeTab(items[0].key);
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [active, pane, items, wide, onToggleWide]);

  const tabs = harness.state?.tabs;
  const resolveTarget = (target: SubagentTarget) =>
    resolveDelegateTarget(target, tabs, columnMessages);
  const backendOf = (target: SubagentTarget): string | null =>
    agentTargetBackend(resolveTarget(target), tabs, columnMessages);

  if (!pane || items.length === 0) return null;

  const labelOf = (item: SideTabItem): string => {
    if (item.kind === 'browser') {
      const page = item.page?.kind === 'browser' ? item.page : undefined;
      if (page?.title) return page.title;
      if (page?.url) {
        try {
          return new URL(page.url).hostname || page.url;
        } catch {
          return page.url;
        }
      }
      return t('ui.session-workspace.open-browser');
    }
    if (item.kind === 'trace') {
      const page = item.page?.kind === 'trace' ? item.page : undefined;
      return page?.title || t('ui.devtools.session-trace');
    }
    if (item.kind === 'side-chat') return t('ui.session-workspace.side-chat-title');
    const meta: SideTabMeta | undefined = pane.meta[item.key];
    return (
      meta?.name ||
      fallbackAgentLabel(
        item.target && resolveTarget(item.target),
        item.target ? backendOf(item.target) : null,
        tabs,
        locale,
      )
    );
  };

  const activeKind = pane.active?.startsWith('browser:')
    ? 'browser'
    : pane.active?.startsWith('trace:')
      ? 'trace'
      : 'agent';

  return (
    <aside
      className={styles.sideDrawer}
      data-testid="bot-side-drawer"
      data-active-kind={activeKind}
      aria-label={t('ui.providers-schedule.task-side-drawer')}
    >
      <header className={styles.sideDrawerHead}>
        <div
          className={styles.sideTabs}
          role="tablist"
          aria-label={t('ui.providers-schedule.task-side-drawer')}
        >
          {items.map((item) => {
            const isActive = pane.active === item.key;
            const state =
              item.kind === 'agent' || item.kind === 'side-chat'
                ? pane.meta[item.key]?.state
                : undefined;
            const label = labelOf(item);
            return (
              <div
                key={item.key}
                className={styles.sideTab}
                data-active={isActive ? 'true' : undefined}
                data-testid="bot-side-tab"
                data-tab-key={item.key}
              >
                <button
                  type="button"
                  role="tab"
                  aria-selected={isActive}
                  className={styles.sideTabBtn}
                  onClick={() => pane.activate(item.key)}
                >
                  <SideTabIcon item={item} backendOf={backendOf} />
                  {(state === 'running' || state === 'waiting') && (
                    <span className={styles.sideTabDot} data-state={state} aria-hidden />
                  )}
                  <span className={styles.sideTabLabel} title={label}>
                    {label}
                  </span>
                </button>
                <button
                  type="button"
                  className={styles.sideTabClose}
                  aria-label={t('ui.cli-monitor.fleet-close-tab', label)}
                  data-testid="bot-side-tab-close"
                  onClick={() => pane.closeTab(item.key)}
                >
                  <Icon icon={X} size={12} />
                </button>
              </div>
            );
          })}
        </div>
        <div className={styles.sideDrawerActions}>
          <IconButton
            icon={<Icon icon={wide ? Minimize2 : Maximize2} size={14} />}
            label={t(
              wide
                ? 'ui.providers-schedule.task-drawer-collapse'
                : 'ui.providers-schedule.task-drawer-expand',
            )}
            size="sm"
            variant="ghost"
            onClick={onToggleWide}
            data-testid="bot-side-drawer-expand"
          />
          <IconButton
            icon={<Icon icon={X} size={14} />}
            label={t('ui.providers-schedule.close')}
            size="sm"
            variant="ghost"
            onClick={() => {
              for (const item of items) pane.closeTab(item.key);
            }}
            data-testid="bot-side-drawer-close"
          />
        </div>
      </header>
      <div className={styles.sideDrawerBody}>
        <InTabStripProvider>
          <SubagentPane
            columnMessages={columnMessages}
            actions={paneActions}
            tabbed
            disableEscape={!active}
          />
          {pane.pages.map((page) => {
            const key = pageKey(page);
            const scopedKey = `${pane.scope}\0${key}`;
            const hidden = pane.active !== key;
            if (page.kind === 'browser') {
              return (
                <Suspense key={scopedKey} fallback={null}>
                  <LazyBrowserTab
                    tabKey={key}
                    url={page.url}
                    title={page.title}
                    hidden={hidden || !active}
                    onNavigate={(nextUrl, nextTitle) => pane.setBrowserUrl(key, nextUrl, nextTitle)}
                  />
                </Suspense>
              );
            }
            if (page.kind === 'trace') {
              return (
                <Suspense key={scopedKey} fallback={null}>
                  <LazyTraceTab
                    pageId={page.id}
                    title={page.title}
                    hidden={hidden}
                    messages={columnMessages}
                  />
                </Suspense>
              );
            }
            if (page.kind === 'side-chat') {
              return (
                <SideChatPane
                  key={scopedKey}
                  chatId={page.id}
                  slot={{ tabKey: key, active: !hidden }}
                  onClose={() => pane.closeTab(key)}
                />
              );
            }
            return null;
          })}
        </InTabStripProvider>
      </div>
    </aside>
  );
};
