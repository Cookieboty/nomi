import { t } from '@nomi-ai/ui';
import React, { useSyncExternalStore } from 'react';
import { List } from 'react-window';

import type { ConvoOutcome } from '../../contexts/aiChatState';
import { useLibraryPlugin } from '../../contexts/ArtifactLibrary';
import type { HarnessTabMeta } from '../../services/harnessClient';
import type { HistorySession } from '../../services/historyClient';
import { getInstalledPlugins, getPluginStudios, subscribePlugins } from '../../services/plugins';
import { useStudioSummary } from '../../services/studio';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import styles from './index.module.css';
import { LocalHistorySection, SECTION_LOCAL_HISTORY } from './LocalHistorySection';
import { PinnedSection, ProjectGroups, SECTION_PINNED } from './ProjectGroups';
import { SectionHeader } from './SectionHeader';
import { ThreadItem, VirtualRow, type VirtualProps } from './SidebarRows';
import type { Meta } from './types';

type Groups = React.ComponentProps<typeof ProjectGroups>;

interface SidebarThreadsProps {
  grouped: boolean;
  wsGroups: Pick<Groups, 'groups' | 'rest'> & { pinned: readonly Meta[] };
  collapsedWorkspaces: readonly string[];
  onToggleCollapsed: Groups['onToggleCollapsed'];
  onNewIn: Groups['onNewIn'];
  onEdit: Groups['onEdit'];
  activeId?: string;
  rows: VirtualProps;
  headerActions: React.ReactNode;
  newChatAction: React.ReactNode;
  botsSection?: React.ReactNode;
  isDev: boolean;
  bins: Record<string, string | null>;
  onProjectPeek?: Groups['onProjectPeek'];
  onHideProjectPeek?: Groups['onHideProjectPeek'];
  onImportArchive?: Groups['onImportArchive'];
  importing?: Groups['importing'];
  listLabel: string;
  listOpen: boolean;
  onToggleList: () => void;
  ordered: Meta[];
  tabById: Map<string, HarnessTabMeta>;
  runningIds: Set<string>;
  /** 刚跑完一轮、还没点进去看的 Nomi 会话 id */
  doneIds: Set<string>;
  /** Nomi 会话最近一轮结束状态 */
  outcomes?: Readonly<Record<string, ConvoOutcome>>;
  renamingId: string | null;
  histVisible: boolean;
  histItems: HistorySession[];
  histScanning: boolean;
  openingKey: string | null;
  onOpenHistory: (h: HistorySession) => void;
  onHistMenu: (h: HistorySession, x: number, y: number, anchor?: HTMLElement) => void;
  hasMore: boolean;
  historyLoading: boolean;
  onLoadMore: () => void;
  onRefreshHistory: () => void;
}

/** 会话列表正文：项目分组 / 平铺列表 / 虚拟列表 / 本机历史分页 */
export const SidebarThreads: React.FC<SidebarThreadsProps> = ({
  grouped,
  wsGroups,
  collapsedWorkspaces,
  onToggleCollapsed,
  onNewIn,
  onEdit,
  activeId,
  rows,
  headerActions,
  newChatAction,
  botsSection,
  isDev,
  bins,
  onProjectPeek,
  onHideProjectPeek,
  onImportArchive,
  importing,
  listLabel,
  listOpen,
  onToggleList,
  ordered,
  tabById,
  runningIds,
  doneIds,
  outcomes,
  renamingId,
  histVisible,
  histItems,
  histScanning,
  openingKey,
  onOpenHistory,
  onHistMenu,
  hasMore,
  historyLoading,
  onLoadMore,
  onRefreshHistory,
}) => {
  const studioSummary = useStudioSummary();
  const { enabled: libraryEnabled, safeMode } = useLibraryPlugin();
  const installedPlugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const hasStudioPlugins = React.useMemo(() => {
    void installedPlugins;
    return !safeMode && !wb.safeMode && getPluginStudios().length > 0;
  }, [installedPlugins, safeMode, wb.safeMode]);
  const showStudioBadges = !safeMode && !wb.safeMode && (libraryEnabled || hasStudioPlugins);
  const emptyStudioBySession = React.useMemo<
    Readonly<Record<string, { itemCount: number; docCount: number }>>
  >(() => ({}), []);
  const rowsWithStudio = React.useMemo(
    () =>
      rows.studioBySession
        ? showStudioBadges
          ? rows
          : { ...rows, studioBySession: emptyStudioBySession }
        : {
            ...rows,
            studioBySession: showStudioBadges ? studioSummary.bySession : emptyStudioBySession,
          },
    [rows, showStudioBadges, studioSummary.bySession, emptyStudioBySession],
  );
  const histOpen = !collapsedWorkspaces.includes(SECTION_LOCAL_HISTORY);
  // 顶部「已置顶」：两种布局（按项目 / 合并列表）都在最上面，按 pinnedAt 倒序集中列出
  const pinnedOpen = !collapsedWorkspaces.includes(SECTION_PINNED);
  const pinnedSection = (
    <PinnedSection
      pinned={wsGroups.pinned ?? []}
      open={pinnedOpen}
      activeId={activeId}
      rows={rowsWithStudio}
    />
  );
  const pinnedCount = wsGroups.pinned?.length ?? 0;
  const pinnedToggle =
    pinnedCount > 0 ? (
      <SectionHeader
        label={t('ui.knowledge-local.pinned-state')}
        open={pinnedOpen}
        onToggle={() => onToggleCollapsed(SECTION_PINNED, pinnedOpen)}
        testId="pinned-section-toggle"
      />
    ) : null;
  // 合并列表：置顶的会话已经在顶部「已置顶」里列过，不再在下面的平铺列表里重复
  const pinnedIds = React.useMemo(
    () => new Set(pinnedOpen ? (wsGroups.pinned ?? []).map((c) => c.id) : []),
    [pinnedOpen, wsGroups.pinned],
  );
  const flatRows = React.useMemo(
    () => (pinnedIds.size ? ordered.filter((c) => !pinnedIds.has(c.id)) : ordered),
    [pinnedIds, ordered],
  );
  const flatRowProps = React.useMemo(
    () =>
      pinnedIds.size ? { ...rowsWithStudio, items: flatRows, current: activeId } : rowsWithStudio,
    [rowsWithStudio, pinnedIds.size, flatRows, activeId],
  );
  return (
    <>
      {pinnedToggle}
      {pinnedSection}
      {grouped && (
        <ProjectGroups
          groups={wsGroups.groups}
          rest={wsGroups.rest}
          collapsed={collapsedWorkspaces}
          onToggleCollapsed={onToggleCollapsed}
          onNewIn={onNewIn}
          onEdit={onEdit}
          activeId={activeId}
          rows={rowsWithStudio}
          headerActions={headerActions}
          recentActions={newChatAction}
          canPickBackend={isDev}
          bins={bins}
          onProjectPeek={onProjectPeek}
          onHideProjectPeek={onHideProjectPeek}
          onImportArchive={onImportArchive}
          importing={importing}
        />
      )}
      {!grouped && (
        <SectionHeader
          label={listLabel}
          open={listOpen}
          onToggle={onToggleList}
          testId="list-section-toggle"
          actions={
            <>
              {headerActions}
              {newChatAction}
            </>
          }
          showActions
        />
      )}
      {!grouped && listOpen && flatRows.length === 0 && !isDev && (
        <div className={styles.empty} data-testid="conversation-list-empty">
          {t('ui.chat-settings.no-past-conversations')}
        </div>
      )}
      {!grouped &&
        listOpen &&
        flatRows.length > 0 &&
        flatRows.length <= 100 &&
        flatRows.map((c) => {
          const studioBucket = rowsWithStudio.studioBySession?.[c.id];
          const studioCount = studioBucket ? studioBucket.itemCount : 0;
          return (
            <ThreadItem
              key={c.id}
              c={c}
              active={c.id === activeId}
              tab={c.tabId ? tabById.get(c.tabId) : undefined}
              running={c.tabId ? undefined : runningIds.has(c.id)}
              done={c.tabId ? undefined : doneIds.has(c.id)}
              outcome={c.tabId ? undefined : outcomes?.[c.id]}
              onOpen={rows.open}
              onCtx={rows.onCtx}
              renaming={renamingId === c.id}
              onRename={rows.onRename}
              onPinToggle={rows.onPinToggle}
              onMore={rows.onMore}
              onPeek={rows.onPeek}
              onDragPointerDown={rows.onDragPointerDown}
              backend={rows.backends?.get(c.id)}
              swarm={c.tabId ? undefined : rows.swarms?.get(c.id)}
              joinable={c.tabId ? false : Boolean(rows.swarmJoinables?.has(c.id))}
              joinableRolePrompt={c.tabId ? undefined : rows.swarmJoinables?.get(c.id)?.rolePrompt}
              unreadSwarmNotifyCount={c.tabId ? 0 : (rows.swarmInboxCounts?.get(c.id) ?? 0)}
              studioCount={studioCount}
            />
          );
        })}
      {!grouped && listOpen && flatRows.length > 100 && (
        /*
         * 超长列表（> 100）交给 react-window 只渲染可视行。
         * 容器取「剩余高度」而不是 height:100%：上面还有分区标题等兄弟节点，
         * 写 100% 会连它们的高度一起算进来，把内容顶出可视区；
         * 外层 .threads 此时是 overflow: hidden（滚动交给内部 List），溢出的部分既滚不到也点不到。
         */
        <div className={styles.virtualHost} data-testid="conversation-list-virtual">
          <List
            rowCount={flatRows.length}
            rowHeight={34}
            className={styles.virtualList}
            rowComponent={VirtualRow}
            rowProps={flatRowProps}
            style={{ height: '100%', width: '100%' }}
          />
        </div>
      )}
      {histVisible && (histItems.length > 0 || histScanning) && (
        <LocalHistorySection
          items={histItems}
          scanning={histScanning}
          openingKey={openingKey}
          onOpen={onOpenHistory}
          onMenu={onHistMenu}
          hasMore={hasMore}
          loading={historyLoading}
          onLoadMore={onLoadMore}
          onRefresh={onRefreshHistory}
          open={histOpen}
          onToggle={() => onToggleCollapsed(SECTION_LOCAL_HISTORY, histOpen)}
        />
      )}
      {botsSection}
    </>
  );
};
