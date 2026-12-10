/**
 * 主区整页（任务 / Agent 看板 / 素材库 / 插件 workbench.page）：入口在左侧导航栏，
 * 打开后替换对话区（对话区只隐藏不卸载），互斥；切到别的会话 / 标签、点侧栏会话或新建时回到对话。
 */
import React, { useCallback, useEffect, useMemo } from 'react';

import { useAssetLibraryHost } from '../components/AssetLibrary';
import { useBotsHost } from '../components/Bots';
import { useFleetHost } from '../components/Fleet';
import { usePluginPagesHost } from '../components/PluginPages';
import type { SubagentPaneActions } from '../components/SubagentPane';
import { useTasksHost } from '../components/Tasks';

export type MainPage = 'tasks' | 'assets' | 'fleet' | 'bots' | `plugin:${string}`;

export function useMainPages(
  onOpenSchedule: () => void,
  onNavigate?: () => void,
  inactive = false,
  paneActions?: SubagentPaneActions,
) {
  const assets = useAssetLibraryHost(true);
  // 任务页：旧的提醒 / 定时点开进日程面板
  const tasks = useTasksHost(true, onOpenSchedule, paneActions);
  // Agent 看板：导航栏一项 + 标题栏负载指示（docs/development/agent-board.md）
  const fleet = useFleetHost(true, tasks.summary);
  // 持久 Bot 工作台
  const bots = useBotsHost(true);
  // 插件一级主视图（docs/design/plugin-system.md §4.2 workbench.page）
  const plugins = usePluginPagesHost(true);
  const closeAssets = assets.close;
  const closeTasks = tasks.close;
  const closeFleet = fleet.close;
  const closeBots = bots.close;
  const closePlugins = plugins.close;

  useEffect(() => {
    if (!tasks.chatHidden) return;
    closeAssets();
    closeFleet();
    closeBots();
    closePlugins();
  }, [tasks.chatHidden, closeAssets, closeFleet, closeBots, closePlugins]);
  useEffect(() => {
    if (!assets.chatHidden) return;
    closeTasks();
    closeFleet();
    closeBots();
    closePlugins();
  }, [assets.chatHidden, closeTasks, closeFleet, closeBots, closePlugins]);
  useEffect(() => {
    if (!fleet.chatHidden) return;
    closeTasks();
    closeAssets();
    closeBots();
    closePlugins();
  }, [fleet.chatHidden, closeTasks, closeAssets, closeBots, closePlugins]);
  useEffect(() => {
    if (!bots.chatHidden) return;
    closeTasks();
    closeAssets();
    closeFleet();
    closePlugins();
  }, [bots.chatHidden, closeTasks, closeAssets, closeFleet, closePlugins]);
  useEffect(() => {
    if (!plugins.chatHidden) return;
    closeTasks();
    closeAssets();
    closeFleet();
    closeBots();
  }, [plugins.chatHidden, closeTasks, closeAssets, closeFleet, closeBots]);

  const openPage: MainPage | null = tasks.chatHidden
    ? 'tasks'
    : assets.chatHidden
      ? 'assets'
      : fleet.chatHidden
        ? 'fleet'
        : bots.chatHidden
          ? 'bots'
          : plugins.chatHidden && plugins.openKey
            ? `plugin:${plugins.openKey}`
            : null;

  // 侧栏是 React.memo：入口元素记住，流式生成时根组件重渲染不带着侧栏重渲染
  const tasksNav = tasks.nav;
  const assetNav = assets.nav;
  const fleetNav = fleet.nav;
  const botsNav = bots.nav;
  const pluginNav = plugins.nav;
  const topNav = useMemo(() => {
    const nav = (item: React.ReactElement<{ active: boolean }> | null) =>
      item && React.cloneElement(item, { active: !inactive && item.props.active });
    const hasPlugin = !!pluginNav;
    return assetNav || tasksNav || fleetNav || botsNav || hasPlugin ? (
      <div className="side-top-nav" onClickCapture={onNavigate}>
        {nav(tasksNav)}
        {nav(fleetNav)}
        {nav(botsNav)}
        {nav(assetNav)}
        {pluginNav &&
          React.Children.map(pluginNav.props.children, (child) => {
            if (!React.isValidElement<{ active: boolean }>(child)) return child;
            return React.cloneElement(child, {
              active: !inactive && child.props.active,
            });
          })}
      </div>
    ) : null;
  }, [tasksNav, assetNav, fleetNav, botsNav, pluginNav, inactive, onNavigate]);

  // 侧栏里点会话 / 新建 / 打开历史：关掉整页，直接回到对话
  const leave = useCallback(() => {
    closeAssets();
    closeTasks();
    closeFleet();
    closeBots();
    closePlugins();
  }, [closeAssets, closeTasks, closeFleet, closeBots, closePlugins]);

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
  const botsShow = bots.show;
  const openBots = useCallback(() => {
    botsShow();
  }, [botsShow]);
  const quickNav = useMemo(
    () => ({
      openPage,
      tasksNeedsYou: tasksSummary.needsYou,
      tasksRunning: tasksSummary.running,
      agentsNeedsYou: fleetSummary.needsYou,
      agentsRunning: fleetSummary.running,
      botsInboxCount: bots.inboxCount,
      onOpenTasks: tasksSummary.show,
      onOpenFleet: openFleet,
      onOpenBots: openBots,
    }),
    [
      openPage,
      tasksSummary.needsYou,
      tasksSummary.running,
      tasksSummary.show,
      fleetSummary.needsYou,
      fleetSummary.running,
      bots.inboxCount,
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
  };
}
