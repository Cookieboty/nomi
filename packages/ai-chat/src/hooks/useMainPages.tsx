/**
 * 主区整页（任务 / Agent 看板 / 素材库 / 插件 workbench.page）：入口在左侧导航栏或用户菜单，
 * 打开后替换对话区（对话区只隐藏不卸载），通过单一受控状态机保证互斥；
 * 切到别的会话 / 标签、点侧栏会话或新建时回到对话。
 */
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { useAssetLibraryHost } from '../components/AssetLibrary';
import { useBotsHost } from '../components/Bots';
import { useFleetHost } from '../components/Fleet';
import { usePluginPagesHost } from '../components/PluginPages';
import type { SubagentPaneActions } from '../components/SubagentPane';
import { useTasksHost } from '../components/Tasks';
import { selectFirstMessageId, useAiChatSelector } from '../contexts/aiChatStore';
import { useLibraryPlugin } from '../contexts/ArtifactLibrary';
import { useHarnessTabsCore } from '../contexts/HarnessTabsContext';
import { useSubagentPane } from '../contexts/SubagentPaneContext';
import { findPluginForStudioType, type StudioDocIndexEntry } from '../services/studio';

export type MainPage = 'tasks' | 'assets' | 'fleet' | 'bots' | `plugin:${string}`;

export function useMainPages(
  onOpenSchedule: () => void,
  onNavigate?: () => void,
  inactive = false,
  paneActions?: SubagentPaneActions,
) {
  const [activePage, setActivePage] = useState<MainPage | null>(null);
  const { enabled, plugin, safeMode } = useLibraryPlugin();
  const pane = useSubagentPane();
  const onOpenStudioDoc = useCallback(
    (doc: StudioDocIndexEntry) => {
      const editor = !safeMode && findPluginForStudioType(doc.studioType);
      if (editor && pane?.openPluginStudio) {
        pane.openPluginStudio({
          pluginId: editor.pluginId,
          studioType: doc.studioType,
          docId: doc.id,
          title: doc.title,
        });
      } else pane?.openArtifacts({ docId: doc.id });
    },
    [safeMode, pane],
  );
  if (!enabled && activePage === 'assets') setActivePage(null);
  const openLibrary = useCallback(() => {
    onNavigate?.();
    setActivePage('assets');
  }, [onNavigate]);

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

  const assetsControl = useMemo(
    () => ({
      open: activePage === 'assets',
      navActive: navActive && activePage === 'assets',
      onOpen: openLibrary,
      onClose: leave,
    }),
    [activePage, navActive, leave, openLibrary],
  );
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

  const assets = useAssetLibraryHost(true, assetsControl, onOpenStudioDoc, enabled);
  // 任务页：旧的提醒 / 定时点开进日程面板
  const tasks = useTasksHost(true, onOpenSchedule, paneActions, tasksControl);
  // Agent 看板：导航栏一项 + 标题栏负载指示（docs/development/agent-board.md）
  const fleet = useFleetHost(true, tasks.summary, fleetControl);
  // 持久 Bot 工作台（侧栏原生折叠分组直达对话，控制入口收拢进个人中心菜单 topNav）
  const bots = useBotsHost(true, botsControl, paneActions);
  // 插件一级主视图（docs/design/plugin-system.md §4.2 workbench.page）
  const plugins = usePluginPagesHost(true, pluginsControl);

  // 若激活的插件主页面已卸载或被安全模式关闭，同步归零 activePage
  const openPage: MainPage | null =
    activePage && activePage.startsWith('plugin:') && !plugins.openKey ? null : activePage;

  // 侧栏 / 用户菜单入口直接复用受控状态，无需 cloneElement 或 Children.map
  const tasksNav = tasks.nav;
  const assetNav = assets.nav;
  const fleetNav = fleet.nav;
  const botsNav = bots.nav;
  const pluginNav = plugins.nav;
  const topNav = useMemo(() => {
    return assetNav || tasksNav || fleetNav || botsNav || pluginNav ? (
      <div className="side-top-nav" onClickCapture={onNavigate}>
        {tasksNav}
        {fleetNav}
        {botsNav}
        {assetNav}
        {pluginNav}
      </div>
    ) : null;
  }, [tasksNav, fleetNav, botsNav, assetNav, pluginNav, onNavigate]);

  const pages = (
    <>
      {assets.page}
      {tasks.page}
      {fleet.page}
      {bots.page}
      {plugins.page}
    </>
  );

  const tasksSummary = tasks.summary;
  const fleetSummary = fleet.summary;
  const fleetShow = fleetSummary.show;
  const openFleet = useCallback(() => {
    fleetShow();
  }, [fleetShow]);
  const botsOpenHub = bots.openHub;
  const openBots = useCallback(() => {
    botsOpenHub();
  }, [botsOpenHub]);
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
      onOpenLibrary: enabled ? assetsControl.onOpen : undefined,
      libraryPinned: plugin?.settings?.pinned !== false,
      onOpenFleet: openFleet,
      onOpenBots: openBots,
      onOpenBotChat: bots.openCreateBot ? bots.openBotChat : undefined,
      onOpenBotWorkflow: bots.openCreateBot ? bots.openBotWorkflow : undefined,
      onStopBotRun: bots.openCreateBot ? bots.cancelBotRun : undefined,
      onCreateBot: bots.openCreateBot,
    }),
    [
      openPage,
      assetsControl,
      enabled,
      plugin,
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
      bots.cancelBotRun,
      bots.openCreateBot,
      openFleet,
      openBots,
    ],
  );

  return {
    openPage,
    topNav,
    quickNav,
    leave,
    pages,
    fleetIndicator: fleet.indicator,
    openTask: tasks.openTask,
    openAsset: assets.openAsset,
    openLibrary,
  };
}
