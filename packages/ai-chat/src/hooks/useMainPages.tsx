/**
 * 主区整页（任务 / Agent 看板 / Bot / 插件 workbench.page）：入口在左侧导航栏或用户菜单，
 * 打开后替换对话区（对话区只隐藏不卸载），通过单一受控状态机保证互斥；
 * 切到别的会话 / 标签、点侧栏会话或新建时回到对话。
 */
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { ImageViewer } from '../components/AssetLibrary/ImageViewer';
import { useAssets } from '../components/AssetLibrary/useAssets';
import { useBotsHost } from '../components/Bots';
import { useFleetHost } from '../components/Fleet';
import { usePluginPagesHost } from '../components/PluginPages';
import { useChangesUi } from '../components/SessionWorkspace/ChangesUiContext';
import { useTasksHost } from '../components/Tasks';
import { selectFirstMessageId, useAiChatSelector } from '../contexts/aiChatStore';
import { useLibraryPlugin } from '../contexts/ArtifactLibrary';
import { useHarnessTabsCore } from '../contexts/HarnessTabsContext';
import type { SubagentPaneActions } from '../contexts/subagentPaneActions';

export type MainPage = 'tasks' | 'fleet' | 'bots' | `plugin:${string}`;

function AssetLightbox({ file, onClose }: { file: string; onClose: () => void }) {
  const { items, reload } = useAssets(true);
  const { fillComposer } = useChangesUi();
  const current = items?.find((x) => x.file === file) ?? null;
  if (!current) return null;
  return (
    <ImageViewer
      item={current}
      items={items ?? [current]}
      onNavigate={(next) => {
        if (!next) onClose();
      }}
      onClose={onClose}
      onChange={() => reload()}
      onCompose={(text) => {
        onClose();
        fillComposer(text);
      }}
    />
  );
}

export function useMainPages(
  onOpenSchedule: () => void,
  onNavigate?: () => void,
  inactive = false,
  paneActions?: SubagentPaneActions,
  onOpenMarket?: () => void,
  pageContext?: { sessionId?: string | null; projectId?: string | null },
) {
  const [activePage, setActivePage] = useState<MainPage | null>(null);
  const [lightboxFile, setLightboxFile] = useState<string | null>(null);
  const { slotKey: librarySlotKey } = useLibraryPlugin();

  const openLibrary = useCallback(() => {
    onNavigate?.();
    if (librarySlotKey) {
      setActivePage(`plugin:${librarySlotKey}`);
    } else {
      onOpenMarket?.();
    }
  }, [onNavigate, librarySlotKey, onOpenMarket]);
  const openPluginPage = useCallback(
    (slotKey: string) => {
      onNavigate?.();
      setActivePage(`plugin:${slotKey}`);
    },
    [onNavigate],
  );

  const openAsset = useCallback((file: string) => {
    setLightboxFile(file);
  }, []);

  // 切到别的会话 / 标签时回到对话（统一收敛于单一状态机）
  const first = useAiChatSelector(selectFirstMessageId);
  const tabId = useHarnessTabsCore().activeTabId;
  const lastRef = useRef({ first, tabId });
  useEffect(() => {
    if (lastRef.current.first !== first || lastRef.current.tabId !== tabId) {
      setActivePage(null);
    }
    lastRef.current = { first, tabId };
  }, [first, tabId]);

  const leave = useCallback(() => setActivePage(null), []);
  const navActive = !inactive;

  const tasksControl = useMemo(
    () => ({
      open: activePage === 'tasks',
      navActive: navActive && activePage === 'tasks',
      onOpen: () => setActivePage('tasks'),
      onClose: leave,
    }),
    [activePage, navActive, leave],
  );
  const fleetControl = useMemo(
    () => ({
      open: activePage === 'fleet',
      navActive: navActive && activePage === 'fleet',
      onOpen: () => setActivePage('fleet'),
      onClose: leave,
    }),
    [activePage, navActive, leave],
  );
  const botsControl = useMemo(
    () => ({
      open: activePage === 'bots',
      navActive: navActive && activePage === 'bots',
      onOpen: () => setActivePage('bots'),
      onClose: leave,
    }),
    [activePage, navActive, leave],
  );
  const pluginOpenKey =
    activePage && activePage.startsWith('plugin:') ? activePage.slice('plugin:'.length) : null;
  const pluginsControl = useMemo(
    () => ({
      openKey: pluginOpenKey,
      navActive,
      onOpenKey: (key: string) => setActivePage(`plugin:${key}`),
      onClose: leave,
    }),
    [pluginOpenKey, navActive, leave],
  );

  // 任务页：旧的提醒 / 定时点开进日程面板
  const tasks = useTasksHost(true, onOpenSchedule, paneActions, tasksControl);
  // Agent 看板：导航栏一项 + 标题栏负载指示（docs/development/agent-board.md）
  const fleet = useFleetHost(true, tasks.summary, fleetControl);
  // 持久 Bot 工作台（侧栏原生折叠分组直达对话，控制入口收拢进个人中心菜单 topNav）
  const bots = useBotsHost(true, botsControl, paneActions);
  // 插件一级主视图（docs/design/plugin-system.md §4.2 workbench.page）
  const plugins = usePluginPagesHost(true, pluginsControl, pageContext, onOpenMarket);

  // 若激活的插件主页面已卸载或被安全模式关闭，同步归零 activePage
  const openPage: MainPage | null =
    activePage && activePage.startsWith('plugin:') && !plugins.openKey ? null : activePage;

  const tasksNav = tasks.nav;
  const fleetNav = fleet.nav;
  const botsNav = bots.nav;
  const pluginNav = plugins.nav;
  const topNav = useMemo(() => {
    const hasCore = Boolean(tasksNav || fleetNav || botsNav);
    return hasCore || pluginNav ? (
      <div className="side-top-nav" onClickCapture={onNavigate}>
        {hasCore && (
          <div className="side-top-nav-grid">
            {tasksNav}
            {fleetNav}
            {botsNav}
          </div>
        )}
        {pluginNav}
      </div>
    ) : null;
  }, [tasksNav, fleetNav, botsNav, pluginNav, onNavigate]);

  const pages = (
    <>
      {tasks.page}
      {fleet.page}
      {bots.page}
      {plugins.page}
      {lightboxFile && <AssetLightbox file={lightboxFile} onClose={() => setLightboxFile(null)} />}
    </>
  );

  const tasksSummary = tasks.summary;
  const fleetSummary = fleet.summary;
  const fleetShow = fleetSummary.show;
  const openFleet = useCallback(() => {
    fleetShow();
  }, [fleetShow]);
  const botsOpenHub = bots.openHub;
  const botsOpenChat = bots.openBotChat;
  const openBots = useCallback(() => {
    botsOpenHub();
  }, [botsOpenHub]);
  const openBot = useCallback(
    (botId: string) => {
      if (botId) botsOpenChat(botId);
      else botsOpenHub();
    },
    [botsOpenChat, botsOpenHub],
  );
  const quickNav = useMemo(
    () => ({
      openPage,
      tasksNeedsYou: tasksSummary.needsYou,
      tasksRunning: tasksSummary.running,
      agentsNeedsYou: fleetSummary.needsYou,
      agentsRunning: fleetSummary.running,
      botsInboxCount: bots.inboxCount,
      botsList: bots.sidebarBots,
      activeBotId: bots.activeBotId,
      onOpenTasks: tasksSummary.show,
      onOpenFleet: openFleet,
      onOpenBots: openBots,
      onOpenBotChat: bots.openCreateBot ? bots.openBotChat : undefined,
      onOpenBotWorkflow: bots.openCreateBot ? bots.openBotWorkflow : undefined,
      onOpenBotSettings: bots.openCreateBot ? bots.openBotSettings : undefined,
      onOpenBotRuns: bots.openCreateBot ? bots.openBotRuns : undefined,
      onStopBotRun: bots.openCreateBot ? bots.cancelBotRun : undefined,
      onCreateBot: bots.openCreateBot,
    }),
    [
      openPage,
      tasksSummary.needsYou,
      tasksSummary.running,
      tasksSummary.show,
      fleetSummary.needsYou,
      fleetSummary.running,
      bots.inboxCount,
      bots.sidebarBots,
      bots.activeBotId,
      bots.openBotChat,
      bots.openBotWorkflow,
      bots.openBotSettings,
      bots.openBotRuns,
      bots.cancelBotRun,
      bots.openCreateBot,
      openFleet,
      openBots,
    ],
  );

  return {
    openPage,
    pageTitle: openPage === 'bots' ? bots.titlebarTitle : null,
    topNav,
    quickNav,
    leave,
    pages,
    fleetIndicator: fleet.indicator,
    openTask: tasks.openTask,
    openBot,
    openAsset,
    openLibrary,
    openPluginPage,
  };
}
