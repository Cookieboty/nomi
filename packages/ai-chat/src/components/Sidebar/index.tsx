import { Icon, t, useLocale, usePresence } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';

import { resolveTabId } from '../../app/useSessionPanes';
import type { ConvoOutcome } from '../../contexts/aiChatState';
import {
  selectBusyConvos,
  selectConvoOutcomes,
  selectDoneConvos,
  selectIpcClient,
  selectIsLoading,
  selectMessageCount,
  selectUnreadConvos,
  useAiChatActions,
  useAiChatSelector,
} from '../../contexts/aiChatStore';
import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { useSessionPanes } from '../../contexts/SessionPanesContext';
import { useChatMode } from '../../hooks/useChatMode';
import { useCliTabSync } from '../../hooks/useCliTabSync';
import { useConversationListView } from '../../hooks/useConversationListView';
import { useNewProject } from '../../hooks/useNewProject';
import { useSwarmIndex, useSwarmJoinables, useSwarmUnreadInboxCounts } from '../../hooks/useSwarm';
import { api, hasTransport } from '../../services/api';
import { cliUpdateClient } from '../../services/cliUpdateClient';
import {
  CONVERSATIONS_CHANGED_EVENT,
  OPEN_CONVERSATION_EVENT,
} from '../../services/conversationStore';
import { MAIN_TAB_ID, harnessClient, type HarnessTabMeta } from '../../services/harnessClient';
import type { HistorySession } from '../../services/historyClient';
import {
  importConversationArchive,
  importedConversationNotice,
} from '../../services/importConversation';
import { projectTitle, useProjects, type Project } from '../../services/projects';
import { formatCombo, useShortcutBindings } from '../../services/shortcuts';
import { type ConversationBackend } from '../../types/chat';
import { CLI_BACKENDS } from '../../utils/endpointBadge';
import { isSessionPaneDragging } from '../../utils/sessionPaneDrag';
import { parseSessionKey, type SessionPaneSide } from '../../utils/sessionPanes';
import type { SidebarBotItem } from '../Bots/botDefaults';
import { GettingStarted } from '../GettingStarted';
import { PluginSidebarSections, PluginSlotHost } from '../PluginSlots';
import type { SettingsSectionInput, SettingsTab } from '../SettingsView/sections';

import { AgentFilterRail } from './AgentFilterRail';
import {
  agentLive,
  agentMenuOrder,
  resolveAgentStrip,
  toggleAgentInStrip,
  type AgentLive,
} from './agentStrip';
import { ConversationCleanupNotice } from './ConversationCleanupNotice';
import { SIDEBAR_ICONS } from './icons';
import styles from './index.module.css';
import { sameMetaList } from './listEquality';
import { NewChatButton } from './NewChatButton';
import { useProjectGrouping, pinnedFirst } from './projectGrouping';
import {
  NewProjectButton,
  OrganizeMenu,
  SECTION_PINNED,
  SECTION_WORKSPACES,
} from './ProjectGroups';
import { useProjectPeekController } from './ProjectPeek';
import rowsStyles from './rows.module.css';
import { SearchIcon } from './searchSupport';
import { useSessionPeekController } from './SessionPeek';
import { SidebarBots } from './SidebarBots';
import { SidebarOverlays } from './SidebarOverlays';
import { SidebarThreads } from './SidebarThreads';
import type { Meta } from './types';
import {
  isPointerEnteringFloatingPortal,
  SidebarFloatContext,
  useFloatingPanel,
  useLinkedFloatPeek,
} from './useFloatingPanel';
import { useRowBackends } from './useRowBackends';
import { useSessionActions } from './useSessionActions';
import { useModeRedirect } from './useSidebarEndpoints';
import { useSidebarHistory } from './useSidebarHistory';
import { useSidebarRename } from './useSidebarRename';
import { useSidebarResize } from './useSidebarResize';
import { useSidebarSearch } from './useSidebarSearch';
import { useSidebarSessions } from './useSidebarSessions';

const EMPTY_UNREAD: readonly string[] = [];

interface SidebarProps {
  collapsed: boolean;
  /** 设置在内容区打开时，保留应用导航，隐藏并保活会话列表。 */
  panelHidden?: boolean;
  onToggle: () => void;
  /** projectId：新 Nomi 对话放进哪个项目（null = 不放进项目；不给 = 沿用当前对话的） */
  onNewChat: (opts?: { projectId?: string | null }) => void | Promise<void>;
  /** 打开分叉弹窗（新会话或其他端在弹窗里选） */
  onForkRequest?: (id: string) => void;
  /** 打开导出弹窗 */
  onExportRequest?: (id: string) => void;
  /** 打开历史会话失败 / 有提示时 */
  onNotice?: (message: string) => void;
  /** 跳到设置的某个分区 / 标签：「按端」信息卡、「开始使用」清单、底部设置按钮 */
  onOpenSettings?: (section: SettingsSectionInput, tab?: SettingsTab) => void;
  settingsActive?: boolean;
  /**
   * 侧栏顶部的椭圆毛玻璃胶囊（小房子 / 用户菜单 / 模式切换 / 负载监控）。
   * 放在会话栏内部而不是应用顶栏：展开时与会话栏同宽、跟随拖动；收起时悬浮在左上角固定位置。
   */
  pill?: React.ReactNode;
  /** 会话列表上方的固定入口（素材库），由 App 传入 */
  /** topNav 里的整页（任务 / 素材库）正打开着：会话行不再显示选中，免得侧栏同时亮两处 */
  pageOpen?: boolean;
  /** 点会话、新建会话、打开历史会话：先关掉 topNav 的整页，回到对话（点的就是当前会话也回去） */
  onLeavePage?: () => void;
  /** 搜索窗里打开某个任务 / 素材（任务页 / 素材库） */
  onOpenTask?: (id: string) => void;
  onOpenAsset?: (file: string) => void;
  /**
   * 「向右打开」：把这个会话放到右边面板（已拆分时换右面板的会话），左边保持不动。
   * 由 App 经主区的会话面板状态给出；没给时不显示这一项。
   */
  onOpenToSide?: (sessionKey: string | null) => void;
  /**
   * 拖放分屏：把会话放到主区左半或右半（未拆分时挤开另一边，已拆分时换对应边）。
   */
  onOpenOnSide?: (sessionKey: string | null, side: SessionPaneSide) => void;
  /**
   * 单击会话：让主区的焦点面板指向它（已开在某个面板里就只聚焦那个面板），另一个面板不动。
   * 由 App 经主区的会话面板状态给出；没给时整块不动（独立渲染侧栏）。
   */
  onOpenInFocus?: (sessionKey: string | null) => void;
  /** 侧栏顶部一级工作台数据（Bots 直达列表与新建回调） */
  quickNav?: {
    openPage: 'tasks' | 'fleet' | 'bots' | `plugin:${string}` | null;
    tasksNeedsYou: number;
    tasksRunning: number;
    agentsNeedsYou: number;
    agentsRunning: number;
    botsInboxCount?: number;
    botsList?: SidebarBotItem[];
    activeBotId?: string | null;
    onOpenTasks: () => void;
    onOpenFleet: () => void;
    onOpenBots?: () => void;
    onOpenBotChat?: (botId: string) => void;
    onOpenBotWorkflow?: (botId: string) => void;
    onOpenBotSettings?: (botId: string) => void;
    onOpenBotRuns?: (botId: string) => void;
    onStopBotRun?: (botId: string, runId?: string) => void;
    onCreateBot?: () => void;
  };
  /** 底栏左侧自定义入口（个人中心） */
  footerLeading?: React.ReactNode;
  /** 底栏右侧扩展工具（多端二维码入口等，紧邻设置图标左侧） */
  footerTrailing?: React.ReactNode;
}

const UPDATE_BADGE_STATUSES = new Set(['available', 'downloading', 'installing', 'downloaded']);

function useSidebarUpdateBadge(): boolean {
  const [hasUpdate, setHasUpdate] = useState(false);
  useEffect(() => {
    if (!hasTransport() || typeof api.updates?.get !== 'function') return undefined;
    let alive = true;
    const apply = (s: unknown) => {
      if (!alive || !s || typeof s !== 'object') return;
      const status = (s as { status?: string }).status;
      setHasUpdate(Boolean(status && UPDATE_BADGE_STATUSES.has(status)));
    };
    void api.updates
      .get()
      .then(apply)
      .catch(() => undefined);
    const unsub = typeof api.on === 'function' ? api.on('updates.changed', apply) : () => undefined;
    return () => {
      alive = false;
      unsub();
    };
  }, []);
  return hasUpdate;
}

/** 侧栏：全部 / 按端 + 端点徽标；点击按后端路由到主对话或 CLI 标签 */
/** 会话菜单的位置；从「更多」按钮打开时带上按钮（再点它关掉菜单） */
type MenuAt = { x: number; y: number; anchor?: HTMLElement };

const SidebarImpl: React.FC<SidebarProps> = ({
  collapsed,
  panelHidden = false,
  onToggle,
  onNewChat,
  onForkRequest,
  onExportRequest,
  onNotice,
  onOpenSettings,
  settingsActive,
  pill,
  pageOpen,
  onLeavePage,
  onOpenTask,
  onOpenAsset,
  onOpenToSide,
  onOpenOnSide,
  onOpenInFocus,
  quickNav,
  footerLeading,
  footerTrailing,
}) => {
  // Sidebar 是 React.memo，props 稳定时不随根组件重渲染：自己订阅语言，切换后文案才会刷新
  useLocale();
  const hasUpdateBadge = useSidebarUpdateBadge();
  const { actions } = useAiChatActions();
  const ipc = useAiChatSelector(selectIpcClient);
  const messageCount = useAiChatSelector(selectMessageCount);
  const isLoading = useAiChatSelector(selectIsLoading);
  // Nomi 对话没有 CLI 标签，行首的状态点只能从「正在回复的会话」里取（与 agent 的 running 一致）
  const busyConvos = useAiChatSelector(selectBusyConvos);
  const runningIds = useMemo(
    () => new Set((busyConvos ?? []).filter((id) => id !== '')),
    [busyConvos],
  );
  // 刚跑完一轮、还没点进去看过的 Nomi 会话：只有 outcome === 'done' 才亮绿点，失败 / 停止显示各自状态
  const doneConvos = useAiChatSelector(selectDoneConvos);
  const convoOutcomes = useAiChatSelector(selectConvoOutcomes);
  // 手动「标记为未读」的会话：与刚跑完的完成点合起来就是行上的「未读」
  const unreadConvos = useAiChatSelector(selectUnreadConvos) ?? EMPTY_UNREAD;
  const unreadSet = useMemo(
    () => new Set((unreadConvos ?? []).filter((id) => id !== '')),
    [unreadConvos],
  );
  const doneIds = useMemo(
    () => new Set([...(doneConvos ?? []), ...(unreadConvos ?? [])].filter((id) => id !== '')),
    [doneConvos, unreadConvos],
  );
  /*
   * 行的「最近一轮结果」：手动标未读的会话行改走未读（标题加粗 + 未读角标），
   * 不再显示上一次的完成 / 出错 / 停止结果。
   */
  const outcomes = useMemo(() => {
    const out: Record<string, ConvoOutcome> = {};
    for (const id of doneIds) out[id] = 'done';
    if (convoOutcomes) {
      for (const [id, v] of Object.entries(convoOutcomes)) {
        if (id !== '') out[id] = v;
      }
    }
    if (unreadSet.size) {
      for (const [id, v] of Object.entries(out))
        if (unreadSet.has(id) && v !== 'done') delete out[id];
    }
    return out;
  }, [doneIds, convoOutcomes, unreadSet]);
  const tabs = useHarnessTabs();
  const sessionPanes = useSessionPanes();
  const swarmIndex = useSwarmIndex();
  const swarmJoinables = useSwarmJoinables();
  const swarmInboxCounts = useSwarmUnreadInboxCounts();
  const { isDev, isNormal } = useChatMode();
  const {
    groupByWorkspace,
    setGroupByWorkspace,
    collapsedWorkspaces,
    setWorkspaceCollapsed,
    pinnedProjects,
    toggleProjectPin,
    agentFilter,
    setAgentFilter,
    agentOrder,
    setAgentOrder,
  } = useConversationListView();
  // CLI 模式：会话列表与项目树始终挂在「当前 agent」上（默认 Nomi），没有「全部」视图；
  // 切回 Agents 模式不保留筛选（回到 Nomi 视图），偏好仍留着下次进 CLI 模式用
  const activeAgent: ConversationBackend = !isDev ? 'nomi' : (agentFilter ?? 'nomi');
  const agentFilterOn = useCallback(
    (b: ConversationBackend) => setAgentFilter(isDev ? b : null),
    [isDev, setAgentFilter],
  );
  const bindings = useShortcutBindings();
  const [list, setList] = useState<Meta[]>([]);
  const [current, setCurrent] = useState<string | undefined>();
  const [bins, setBins] = useState<Record<string, string | null>>({});
  // 条上/菜单里只放已装的 CLI（未安装的不展示也不可排序）；若当前视图恰好停在
  // 一个已卸载的 agent（旧偏好），仍给它留一枚图标，否则没法切走
  const installedClis = useMemo(
    () => CLI_BACKENDS.filter((b) => typeof bins[b] === 'string'),
    [bins],
  );
  const stripAgents = useMemo<readonly ConversationBackend[]>(() => {
    const base: ConversationBackend[] = ['nomi', ...installedClis];
    return base.includes(activeAgent) ? base : [...base, activeAgent];
  }, [installedClis, activeAgent]);
  const [newMenu, setNewMenu] = useState(false);
  // anchor：从行内「更多」按钮打开时是那个按钮（再点它关掉菜单）；右键打开时没有
  const [ctx, setCtx] = useState<(MenuAt & { id: string }) | null>(null);
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [histMenu, setHistMenu] = useState<(MenuAt & { h: HistorySession }) | null>(null);
  // 菜单收起时先放完淡出动画再卸载
  const ctxP = usePresence(ctx);
  const histMenuP = usePresence(histMenu);
  const ws = useNewProject();
  const projects = useProjects();
  // 创建 / 编辑项目的弹窗：'new' = 新建
  const [projectDialog, setProjectDialog] = useState<Project | 'new' | null>(null);
  const menuRef = useRef<HTMLSpanElement>(null);
  const newBtnRef = useRef<HTMLButtonElement>(null);
  const newPopRef = useRef<HTMLDivElement | null>(null);

  const refresh = useCallback(() => {
    if (!ipc?.listConversations) return;
    void ipc
      .listConversations()
      .then((l) => {
        const next = [...l].sort((a, b) => b.updatedAt - a.updatedAt);
        // 内容没变就保留旧引用：否则每次刷新都让依赖 list 的 memo 与所有行重算
        setList((prev) => (sameMetaList(prev, next) ? prev : next));
        setCurrent(ipc.currentConversationId?.());
      })
      .catch(() => undefined);
  }, [ipc]);

  useCliTabSync(refresh);
  // 分叉等外部操作改了会话列表：立即刷新（否则要等下一次消息数 / 加载状态变化）
  useEffect(() => {
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, refresh);
    return () => window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, refresh);
  }, [refresh]);
  // loading 变化时也刷新：首个会话在第一条消息保存时才创建，发送结束后需要让它出现在列表里
  useEffect(refresh, [refresh, messageCount, isLoading]);

  // 本机装了哪些 CLI：打开时取一次；在 Nomi 里装 / 更新完、或回到窗口时（可能刚在终端里装了）再取
  useEffect(() => {
    if (!harnessClient.available()) return;
    const load = () =>
      void harnessClient
        .state()
        .then((s) => setBins(s.bins))
        .catch(() => undefined);
    load();
    const off = cliUpdateClient.onEvent((e) => {
      if (e.phase === 'done') load();
    });
    window.addEventListener('focus', load);
    return () => {
      off();
      window.removeEventListener('focus', load);
    };
  }, [isDev]);

  useEffect(() => {
    if (!newMenu) return;
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent && e.key !== 'Escape') return;
      const target = e instanceof MouseEvent ? (e.target as Node) : null;
      if (target && (menuRef.current?.contains(target) || newPopRef.current?.contains(target)))
        return;
      setNewMenu(false);
    };
    window.addEventListener('mousedown', close);
    window.addEventListener('keydown', close);
    return () => {
      window.removeEventListener('mousedown', close);
      window.removeEventListener('keydown', close);
    };
  }, [newMenu]);

  const activeTabId = tabs.state?.activeTabId;
  const chatVisible = !pageOpen && !settingsActive;
  const visibleTabIds = useMemo(() => {
    const out = new Set<string>();
    if (!chatVisible) return out;
    if (isDev && activeTabId && activeTabId !== MAIN_TAB_ID) out.add(activeTabId);
    for (const p of sessionPanes?.panes ?? []) {
      const tid = resolveTabId(tabs.state?.tabs, p.sessionKey);
      if (tid && tid !== MAIN_TAB_ID) out.add(tid);
    }
    return out;
  }, [chatVisible, isDev, activeTabId, sessionPanes?.panes, tabs.state?.tabs]);

  const tabById = useMemo(() => {
    const m = new Map<string, HarnessTabMeta>();
    // Nomi 主对话正在回复时也算「进行中」（主标签自身的状态不反映 Nomi 的生成）；
    // 正在屏幕上查看中的 CLI 标签不保留自动完成点（手动标记未读 unreadAt 除外）
    for (const x of tabs.state?.tabs ?? []) {
      let next = x.id === MAIN_TAB_ID && isLoading ? { ...x, status: 'running' as const } : x;
      if (visibleTabIds.has(x.id) && !x.unreadAt && (x.finished || x.unread > 0)) {
        next = { ...next, finished: false, unread: 0 };
      }
      m.set(x.id, next);
    }
    return m;
  }, [tabs.state, isLoading, visibleTabIds]);

  // 高亮项：工作台模式下当前在 CLI 标签时以标签为准。新建标签不会切换 Nomi 当前会话，
  // 只看 currentConversationId 会让高亮停在之前打开的那一项上
  const highlightId =
    isDev && activeTabId && activeTabId !== MAIN_TAB_ID
      ? list.find((x) => x.tabId === activeTabId)?.id
      : current;
  const rowActiveId = chatVisible ? highlightId : undefined;
  // 当前正在查看中的会话（单栏当前项或并排可见面板）跑完一轮不亮「完成」点；
  // 手动「标记为未读」的仍按未读显示。
  const viewingAutoDoneIds = useMemo(() => {
    const out = new Set<string>();
    if (!chatVisible) return out;
    const addIfAutoDone = (id: string | undefined) => {
      if (!id || unreadSet.has(id)) return;
      if (doneIds.has(id) || convoOutcomes?.[id] === 'done') out.add(id);
    };
    addIfAutoDone(rowActiveId);
    for (const p of sessionPanes?.panes ?? []) {
      const parsed = parseSessionKey(p.sessionKey);
      if (parsed?.kind === 'nomi') addIfAutoDone(parsed.id);
    }
    return out;
  }, [chatVisible, rowActiveId, sessionPanes?.panes, unreadSet, doneIds, convoOutcomes]);
  const rowDoneIds = useMemo(
    () =>
      viewingAutoDoneIds.size
        ? new Set([...doneIds].filter((id) => !viewingAutoDoneIds.has(id)))
        : doneIds,
    [doneIds, viewingAutoDoneIds],
  );
  const rowOutcomes = useMemo(() => {
    if (!viewingAutoDoneIds.size) return outcomes;
    let next: Record<string, ConvoOutcome> | null = null;
    for (const id of viewingAutoDoneIds) {
      if (outcomes[id] === 'done') {
        next ??= { ...outcomes };
        delete next[id];
      }
    }
    return next ?? outcomes;
  }, [outcomes, viewingAutoDoneIds]);
  // 每一行实际使用的 agent 底座（Nomi 对话可能被托管成 Claude Code / Codex…）：行标题左边常驻的图标
  const store = ipc?.conversationStore?.();
  // 会话面板左边缘拖到底（比最小宽度还窄）直接收起：与小房子 / 顶栏开关同一个状态
  const resize = useSidebarResize(!collapsed, onToggle);
  // 侧栏收起时鼠标移到左边缘自动浮现菜单栏
  const canFloat = collapsed && !panelHidden;
  const float = useFloatingPanel(canFloat);
  const panelMode = panelHidden
    ? null
    : collapsed
      ? float.floating
        ? 'floating'
        : null
      : 'docked';
  // 会话面板收起时先放完收回动画再卸载
  const panelP = usePresence(panelMode, panelMode === 'floating' ? 160 : 220);
  const isFloating = panelP.value === 'floating';
  const sidebarActive = !collapsed || isFloating;
  if (!sidebarActive && newMenu) setNewMenu(false);
  const newMenuP = usePresence(newMenu && sidebarActive);
  const floatHoldValue = useMemo(
    () => ({ hold: float.cancelHide, release: float.scheduleHide }),
    [float.cancelHide, float.scheduleHide],
  );
  // 普通模式：侧栏只列 Nomi 会话（CLI 标签仍在后台运行，切回开发模式即可看到）
  const navList = useMemo(() => {
    // 归档的对话不在侧栏显示（设置 → Nomi → 已归档的对话 里找回）
    const shown = list.filter((x) => !x.archivedAt);
    const source = isNormal ? shown.filter((x) => x.backend === 'nomi') : shown;
    // 标签状态是 CLI 标题的即时来源。同步落盘在 useCliTabSync 的 effect 中完成，
    // 这里先直接使用最新标签标题，避免侧栏短暂继续显示 Grok 1 / Codex 2。
    return source.map((c) => {
      const title = c.tabId ? tabById.get(c.tabId)?.title : undefined;
      return title && title !== c.name ? { ...c, name: title } : c;
    });
  }, [list, isNormal, tabById]);

  const startRename = useSidebarRename(collapsed, onToggle, highlightId, setRenamingId);

  // 全项目唯一：会话列表按当前 agent 隔离（CLI 模式没有「全部」，Agents 模式本来就是 Nomi）
  const visible = useMemo(
    () => navList.filter((m) => m.backend === activeAgent),
    [navList, activeAgent],
  );

  // 当前在看的那条会话属于哪个 agent：左下角信息卡与图标条的选中项都跟着它走
  const highlightBackend = useMemo(
    () => navList.find((x) => x.id === highlightId)?.backend,
    [navList, highlightId],
  );
  // 视图始终跟着当前在看的会话：打开 / 切到别的 agent 的会话时图标条自动选中它。
  // 点图标只是换视图、不动会话，所以用「会话变了才同步」避开两边互相拉扯；
  // 首次挂载也不覆盖存下来的偏好（不然每次开应用都被当前会话抢过去）。
  const followedRef = useRef<string | null | undefined>(undefined);
  useEffect(() => {
    if (!isDev || !highlightId || !highlightBackend) return;
    if (followedRef.current === undefined) {
      followedRef.current = highlightId;
      return;
    }
    if (followedRef.current === highlightId) return;
    followedRef.current = highlightId;
    if (highlightBackend !== activeAgent) agentFilterOn(highlightBackend);
  }, [isDev, highlightId, highlightBackend, activeAgent, agentFilterOn]);

  // 置顶的会话统一收进顶部「已置顶」分区（projectGrouping 里按 pinnedAt 倒序、并从项目组去重）；
  // 其余仍按最近更新排。「已置顶」分区收起时置顶的会话回到各组最前面，全折起来也能找到。
  const pinnedOpen = !collapsedWorkspaces.includes(SECTION_PINNED);
  const ordered = useMemo(() => pinnedFirst(visible), [visible]);
  // 行标题左侧常驻的底座图标：整张列表一次算好，行组件只读自己那一条
  const backends = useRowBackends(ordered, store);
  const wsGroups = useProjectGrouping(
    ordered,
    projects,
    tabById,
    groupByWorkspace,
    // 项目头上的会话数、空分组的更新时间全用本视图的会话（不混别的 agent 的数字）
    visible,
    pinnedProjects,
    // 每个 agent 的项目视图各自独立：名下没会话的项目不在这个视图里出现
    isDev,
    // 去重：置顶的会话只出现在顶部「已置顶」里，不在项目组 /「其他对话」重复
    pinnedOpen,
  );
  // 「已置顶」分区行上的项目名角标：会话自己 / 它的标签指向的项目（已移除的项目不标）
  const { projectNames, projectColors } = useMemo(() => {
    const byId = new Map(projects.map((p) => [p.id, p]));
    const names = new Map<string, string>();
    const colors = new Map<string, NonNullable<(typeof projects)[number]['color']>>();
    for (const m of wsGroups.pinned) {
      const pid = m.projectId ?? (m.tabId ? tabById.get(m.tabId)?.projectId : undefined);
      const p = pid ? byId.get(pid) : undefined;
      // 角标只要项目名本身（悬停提示里才带文件夹）
      if (p) {
        names.set(m.id, p.name || projectTitle(p).split('\n')[0]!);
        if (p.color) colors.set(m.id, p.color);
      }
    }
    return { projectNames: names, projectColors: colors };
  }, [projects, wsGroups.pinned, tabById]);

  // 这一行当前算不算未读（菜单里切换「标记为未读 / 已读」）：手动标未读、刚跑完待看、或标签上还留着完成点
  const isUnread = useCallback(
    (id: string) => {
      if (unreadSet.has(id) || rowDoneIds.has(id) || rowOutcomes[id] === 'done') return true;
      const tabId = list.find((c) => c.id === id)?.tabId;
      return Boolean(tabId && tabById.get(tabId)?.finished);
    },
    [unreadSet, rowDoneIds, rowOutcomes, list, tabById],
  );
  // 图标条上每一枚的会话数（用过滤前的全量算，切视图时数字不跳）
  const agentCounts = useMemo(() => {
    const out: Partial<Record<ConversationBackend, number>> = {};
    for (const m of navList) out[m.backend] = (out[m.backend] ?? 0) + 1;
    return out;
  }, [navList]);
  // 图标正下方的小提示灯：这个 agent 的会话活动（多个在跑时以最后有更新的那个为准）
  const agentLives = useMemo(() => {
    const out: Partial<Record<ConversationBackend, AgentLive>> = {};
    const tabsNow = Array.from(tabById.values());
    const nomiConvs = navList.filter((m) => m.backend === 'nomi');
    for (const b of stripAgents)
      out[b] = agentLive(b, tabsNow, {
        running: runningIds,
        outcomes: rowOutcomes,
        convs: nomiConvs,
      });
    return out;
  }, [stripAgents, tabById, runningIds, rowOutcomes, navList]);
  // 条上显示哪几枚（Nomi 常驻第一枚 + 最多 4 个已装 CLI）与设置菜单的行顺序
  const agentStrip = useMemo(
    () => resolveAgentStrip(stripAgents, agentOrder, agentCounts, activeAgent),
    [stripAgents, agentOrder, agentCounts, activeAgent],
  );
  // 菜单只列已装的（当前视图恰好停在已卸载的 agent 时只在条上留一枚，不进菜单）
  const agentMenu = useMemo(
    () => agentMenuOrder(['nomi', ...installedClis], agentStrip),
    [installedClis, agentStrip],
  );

  const {
    histBackends,
    tabsKey,
    history,
    openSessionKeys,
    historyItems,
    histItems,
    histVisible,
    histScanning,
    histHasMore,
    histLoadMore,
  } = useSidebarHistory({
    isDev,
    list,
    bins,
    tabs,
    // 本机历史 / 搜索结果也跟着顶部选中的 agent 隔离
    activeAgent,
  });

  const {
    openingKey,
    openHistory: openHistoryRaw,
    deleteHistory,
    deleteTab,
  } = useSessionActions({
    onNotice,
    refresh,
    refreshHistory: history.refresh,
  });

  const hideSessionPeekRef = useRef<() => void>(() => undefined);
  const handleDragActivate = useCallback(() => {
    hideSessionPeekRef.current();
  }, []);

  const {
    leaveRef,
    open,
    createFor,
    removeItem,
    closeItem,
    commitRename,
    archiveItem,
    togglePin,
    setUnread,
    openMore,
    onCtx,
    openToSide,
    onDragPointerDown,
    canOpenToSide,
  } = useSidebarSessions({
    ipc,
    onOpenToSide,
    onOpenOnSide,
    // 单击走「只换焦点面板」，与「向右打开」互不串用
    onOpenInFocus,
    onDragActivate: handleDragActivate,
    actions,
    list,
    current,
    tabs,
    isDev,
    refresh,
    onNewChat,
    onNotice,
    onLeavePage,
    chosenProject: ws.chosen ?? null,
    resetChosenProject: ws.reset,
    deleteTab,
    tabStatusOf: (tabId) => tabById.get(tabId)?.status,
    setCtx,
    setNewMenu,
    setHistMenu,
    setRenamingId,
  });

  // 别处请求打开会话（Agent 看板里正在回答的 Nomi 对话）
  useEffect(() => {
    const on = (e: Event) => {
      const id = (e as CustomEvent<string>).detail;
      if (typeof id === 'string' && id) void open(id);
    };
    window.addEventListener(OPEN_CONVERSATION_EVENT, on);
    return () => window.removeEventListener(OPEN_CONVERSATION_EVENT, on);
  }, [open]);

  const listPeek = useSessionPeekController(400);
  const projectPeek = useProjectPeekController(220);
  const { onPeek: onSessionPeek, hide: hideSessionPeek } = listPeek;
  useLayoutEffect(() => {
    hideSessionPeekRef.current = hideSessionPeek;
  }, [hideSessionPeek]);
  const { onPeek: onProjectPeek, hide: hideProjectPeek } = projectPeek;
  useEffect(() => {
    if (sidebarActive) return;
    hideSessionPeek();
    hideProjectPeek();
  }, [sidebarActive, hideSessionPeek, hideProjectPeek]);
  const linkedListPeek = useLinkedFloatPeek(
    listPeek,
    isFloating,
    float.cancelHide,
    float.scheduleHide,
  );
  const linkedProjectPeek = useLinkedFloatPeek(
    projectPeek,
    isFloating,
    float.cancelHide,
    float.scheduleHide,
  );
  const handleSessionPeek = useCallback(
    (id: string, el: HTMLElement | null) => {
      if (el && isSessionPaneDragging()) {
        hideSessionPeek();
        return;
      }
      if (el) hideProjectPeek();
      onSessionPeek(id, el);
    },
    [hideProjectPeek, hideSessionPeek, onSessionPeek],
  );
  const handleProjectPeek = useCallback(
    (projectId: string, el: HTMLElement | null) => {
      if (el && isSessionPaneDragging()) {
        hideProjectPeek();
        return;
      }
      if (el) hideSessionPeek();
      onProjectPeek(projectId, el);
    },
    [hideProjectPeek, hideSessionPeek, onProjectPeek],
  );

  const openWithFloatClose = useCallback(
    (id: string) => {
      if (isFloating) float.hide();
      return open(id);
    },
    [isFloating, float, open],
  );

  const handleNewClick = () => {
    hideProjectPeek();
    if (isNormal) {
      if (isFloating) float.hide();
      void createFor('nomi');
      return;
    }
    setNewMenu((v) => !v);
  };

  // 导入会话（ZIP）：Agents / CLI 两种模式同一个按钮。CLI 归档会建一个同端点的标签接上历史，
  // 导完直接打开这条会话（落在对应端点视图）。
  const [importing, setImporting] = useState(false);
  const handleImportArchive = useCallback(
    async (projectId?: string | null) => {
      if (importing) return;
      const store = ipc?.conversationStore?.();
      if (!store) return;
      setImporting(true);
      try {
        const result = await importConversationArchive({
          store,
          projectId: projectId === undefined ? (ws.chosen ?? null) : projectId,
        });
        ws.reset();
        if (!result) return;
        refresh();
        void open(result.id);
        const notice = importedConversationNotice(result);
        if (notice) onNotice?.(notice);
      } catch (error) {
        onNotice?.(
          `${t('ui.attachments.import-archive')}: ${error instanceof Error ? error.message : String(error)}`,
        );
      } finally {
        setImporting(false);
      }
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps -- ws 每次渲染都是新对象，只取其中的值
    [importing, ipc, ws.chosen, open, refresh, onNotice],
  );

  const cliMissing = (b: ConversationBackend) => b !== 'nomi' && !bins[b];

  const openHistory = useCallback(
    (h: Parameters<typeof openHistoryRaw>[0]) => {
      leaveRef.current?.();
      return openHistoryRaw(h);
    },
    [openHistoryRaw, leaveRef],
  );

  useModeRedirect({ isDev, list, current, open, createFor });

  // ── 搜索：图标按钮 → 原位展开为搜索框；Mod+F 聚焦；Esc 清空 / 收起；150ms 防抖
  const {
    searchOpen,
    setSearchOpen,
    query,
    setQuery,
    inputRef,
    searching,
    searchIndex,
    results,
    shown,
    closeSearch,
    canSearchMore,
  } = useSidebarSearch({
    isDev,
    visible,
    tabById,
    ipc,
    histBackends,
    tabsKey,
    historyItems,
    openSessionKeys,
  });

  const searchLabel = quickNav?.onOpenBotChat
    ? t('ui.bots.sidebar-search')
    : t('ui.cli-monitor.search-conversations');
  const newLabel = t('ui.cli-monitor.new-conversation');

  const newBtn = (
    <NewChatButton
      label={newLabel}
      onClick={handleNewClick}
      hasMenu={isDev}
      menuOpen={newMenu && sidebarActive}
      menuP={newMenuP}
      menuRef={menuRef}
      newBtnRef={newBtnRef}
      newPopRef={newPopRef}
      bins={bins}
      project={ws}
      onPick={(b) => {
        if (isFloating) float.hide();
        void createFor(b);
      }}
      onPickPreset={(p) => {
        if (isFloating) float.hide();
        void createFor(p.cli, undefined, p);
      }}
      onImportArchive={(projectId) => {
        if (isFloating) float.hide();
        void handleImportArchive(projectId);
      }}
    />
  );

  // 新建项目（「+」）：打开「创建项目」弹窗，建好后在这个项目里开一个会话（onSaved）
  const newProjectBtn = (
    <NewProjectButton
      onClick={() => {
        hideProjectPeek();
        setProjectDialog('new');
      }}
    />
  );
  // 「项目」标题右侧：整理「…」+ 新建项目（「+」），悬停标题时才显示；不分组时（「对话」）只有整理。
  const listOpen = !collapsedWorkspaces.includes(SECTION_WORKSPACES);
  const organize = <OrganizeMenu grouped={groupByWorkspace} onChange={setGroupByWorkspace} />;
  const listActions = wsGroups.grouped ? (
    <>
      {organize}
      {newProjectBtn}
    </>
  ) : (
    organize
  );

  // react-window 按浅比较 rowProps 决定是否重渲染行：对象本身也要稳定
  const rowProps = useMemo(
    () => ({
      items: ordered,
      current: highlightId,
      tabById,
      runningIds,
      doneIds: rowDoneIds,
      outcomes: rowOutcomes,
      open: openWithFloatClose,
      onCtx,
      renamingId,
      onRename: commitRename,
      onPinToggle: togglePin,
      onMore: openMore,
      onPeek: handleSessionPeek,
      onDragPointerDown,
      backends,
      swarms: swarmIndex,
      swarmJoinables,
      swarmInboxCounts,
      projectNames,
      projectColors,
    }),
    [
      ordered,
      highlightId,
      tabById,
      runningIds,
      rowDoneIds,
      rowOutcomes,
      openWithFloatClose,
      onCtx,
      renamingId,
      commitRename,
      togglePin,
      openMore,
      handleSessionPeek,
      onDragPointerDown,
      backends,
      swarmIndex,
      swarmJoinables,
      swarmInboxCounts,
      projectNames,
      projectColors,
    ],
  );
  const hasFloatingOverlayOpen =
    newMenu || Boolean(ctx) || Boolean(histMenu) || searchOpen || projectDialog !== null;
  // 收起退场动画（panelP.closing）期间，停靠面板保持宽位放推拉退场；浮层保持收起宽度。
  const collapsedOnly = collapsed || !panelP.value || panelHidden;
  // 打开设置时整页占满内容区、会话面板隐藏；但顶部胶囊必须留着（它是返回对话的唯一入口）
  if (panelHidden && !pill) return null;
  return (
    <SidebarFloatContext.Provider value={floatHoldValue}>
      <aside
        className={`${styles.sidebar} ${collapsedOnly ? styles.collapsed : ''}`}
        data-testid="chat-sidebar"
        data-nomi-part="sidebar"
        // 有胶囊才给会话列表让出顶部那一行（桌面端胶囊在顶栏里，这里就不让了）
        data-pill={pill ? '' : undefined}
        data-panel={collapsed || panelHidden ? undefined : 'open'} // 展开：与右边对话卡片拼成一张（App.css）
      >
        <PluginSlotHost slot="sidebar.railItem" />
        <PluginSlotHost slot="sidebar.panel" />

        {canFloat && (
          <div
            className={styles.hoverEdge}
            data-testid="sidebar-hover-edge"
            aria-hidden="true"
            onMouseEnter={float.show}
            onMouseLeave={float.scheduleHide}
          />
        )}

        {/* 顶部胶囊：展开时与会话栏同宽、跟着拖动；收起时悬浮在左上角固定位置 */}
        {pill && (
          <div
            className={rowsStyles.topPill}
            data-testid="sidebar-top-pill"
            data-collapsed={collapsedOnly || undefined}
          >
            {pill}
          </div>
        )}
        {!panelHidden && !collapsed && resize.splitter}
        {!panelHidden && panelP.value && (
          <div
            className={`${styles.panel} ${isFloating ? styles.panelFloating : ''}`}
            data-testid="sidebar-panel"
            data-floating={isFloating ? 'true' : undefined}
            style={
              isFloating
                ? ({ '--sb-float-w': `${resize.preferredWidth}px` } as React.CSSProperties)
                : undefined
            }
            hidden={panelHidden}
            data-closing={panelP.closing || undefined}
            aria-hidden={panelP.closing || undefined}
            onMouseEnter={isFloating ? float.cancelHide : undefined}
            onMouseLeave={
              isFloating && !hasFloatingOverlayOpen
                ? (e) => {
                    if (!isPointerEnteringFloatingPortal(e.relatedTarget)) float.scheduleHide();
                  }
                : undefined
            }
          >
            <ConversationCleanupNotice />
            <div className={styles.top}>
              <button
                type="button"
                className={styles.searchTrigger}
                onClick={() => setSearchOpen(true)}
                aria-label={searchLabel}
                data-testid="sidebar-search-toggle"
              >
                <SearchIcon />
                <span>{searchLabel}</span>
              </button>
            </div>

            {/* CLI 模式：agent 竖排 rail 固定在会话列表左侧（不做 52px 那条独立左侧边） */}
            <div className={styles.listBody}>
              {isDev && (
                <AgentFilterRail
                  visible={agentStrip}
                  menuOrder={agentMenu}
                  active={activeAgent}
                  counts={agentCounts}
                  lives={agentLives}
                  customOrder={!!agentOrder}
                  onPick={agentFilterOn}
                  onReorder={setAgentOrder}
                  onToggle={(b, show) =>
                    setAgentOrder(toggleAgentInStrip(stripAgents, agentStrip, b, show))
                  }
                />
              )}

              <nav
                className={styles.threads}
                aria-label={t('ui.chat-settings.history')}
                data-testid="conversation-list"
                onScroll={() => {
                  hideSessionPeek();
                  hideProjectPeek();
                }}
              >
                {onOpenSettings && (
                  <GettingStarted
                    mode={isDev ? 'workbench' : 'assistant'}
                    hasChats={list.length > 0 || histItems.length > 0}
                    onOpenSettings={onOpenSettings}
                    onStart={handleNewClick}
                  />
                )}
                <SidebarThreads
                  grouped={wsGroups.grouped}
                  wsGroups={wsGroups}
                  collapsedWorkspaces={collapsedWorkspaces}
                  onToggleCollapsed={setWorkspaceCollapsed}
                  onNewIn={(g, b, p) =>
                    void createFor(
                      // 组内新建沿用本视图的 agent（组内指定了端时以它为准）
                      b ?? activeAgent,
                      g.project.id,
                      p,
                    )
                  }
                  onEdit={(g) => {
                    hideProjectPeek();
                    setProjectDialog(g.project);
                  }}
                  activeId={rowActiveId}
                  rows={rowProps}
                  headerActions={listActions}
                  newChatAction={newBtn}
                  botsSection={
                    quickNav?.onCreateBot && (
                      <SidebarBots
                        items={quickNav.botsList ?? []}
                        activeId={quickNav.openPage === 'bots' ? quickNav.activeBotId : undefined}
                        onOpenChat={quickNav.onOpenBotChat}
                        onOpenWorkflow={quickNav.onOpenBotWorkflow}
                        onOpenSettings={quickNav.onOpenBotSettings}
                        onOpenRuns={quickNav.onOpenBotRuns}
                        onStopRun={quickNav.onStopBotRun}
                        onCreate={quickNav.onCreateBot}
                      />
                    )
                  }
                  isDev={isDev}
                  bins={bins}
                  onProjectPeek={handleProjectPeek}
                  onHideProjectPeek={hideProjectPeek}
                  onImportArchive={(projectId) => void handleImportArchive(projectId)}
                  importing={importing}
                  listLabel={t('ui.chat-settings.chats')}
                  listOpen={listOpen}
                  onToggleList={() => setWorkspaceCollapsed(SECTION_WORKSPACES, listOpen)}
                  ordered={ordered}
                  tabById={tabById}
                  runningIds={runningIds}
                  doneIds={doneIds}
                  outcomes={outcomes}
                  renamingId={renamingId}
                  histVisible={histVisible}
                  histItems={histItems}
                  histScanning={histScanning}
                  openingKey={openingKey}
                  onOpenHistory={(h) => void openHistory(h)}
                  onHistMenu={(h, x, y, anchor) => {
                    setNewMenu(false);
                    setCtx(null);
                    // 再点同一个「更多」按钮：关掉菜单
                    setHistMenu((cur) =>
                      anchor && cur?.anchor === anchor ? null : { h, x, y, anchor },
                    );
                  }}
                  hasMore={histHasMore()}
                  historyLoading={history.loading}
                  onLoadMore={histLoadMore}
                  onRefreshHistory={history.refresh}
                />
                <PluginSidebarSections context={{ projectId: ws.chosen ?? undefined }} />
              </nav>
            </div>
            {(!isFloating || footerLeading || footerTrailing) &&
              (footerLeading || footerTrailing || onOpenSettings) && (
                <div className={styles.footer} data-testid="sidebar-footer">
                  <div className={styles.footerLeft}>{footerLeading}</div>
                  <div className={styles.footerRight}>
                    {footerTrailing}
                    {onOpenSettings && (
                      <button
                        type="button"
                        className={styles.settingsIconBtn}
                        onClick={() => onOpenSettings('general')}
                        aria-label={t('ui.foundation.settings')}
                        aria-current={settingsActive ? 'page' : undefined}
                        data-testid="sidebar-settings"
                      >
                        <Icon icon={SIDEBAR_ICONS.settings} size={18} />
                        {hasUpdateBadge && (
                          <span
                            className={styles.settingsUpdateDot}
                            data-testid="sidebar-settings-update-dot"
                            aria-hidden="true"
                          />
                        )}
                      </button>
                    )}
                  </div>
                </div>
              )}
          </div>
        )}

        <SidebarOverlays
          list={list}
          visible={visible}
          tabById={tabById}
          runningIds={runningIds}
          doneIds={doneIds}
          outcomes={outcomes}
          onForkRequest={onForkRequest}
          onExportRequest={onExportRequest}
          startRename={startRename}
          togglePin={togglePin}
          setUnread={(id, u) => void setUnread(id, u)}
          isUnread={isUnread}
          closeItem={(m) => void closeItem(m)}
          archiveItem={(id) => void archiveItem(id)}
          removeItem={(id) => void removeItem(id)}
          onCtx={onCtx}
          openToSide={openToSide}
          canOpenToSide={canOpenToSide}
          ctxP={ctxP}
          setCtx={setCtx}
          listPeek={linkedListPeek}
          projectPeek={linkedProjectPeek}
          projectGroups={wsGroups.groups}
          onToggleProjectPin={toggleProjectPin}
          onEditProject={(g) => {
            hideProjectPeek();
            setProjectDialog(g.project);
          }}
          commitRename={commitRename}
          projectDialog={projectDialog}
          setProjectDialog={setProjectDialog}
          onProjectSaved={(p) =>
            void createFor(isNormal || cliMissing(activeAgent) ? 'nomi' : activeAgent, p.id)
          }
          searchOpen={searchOpen}
          query={query}
          setQuery={setQuery}
          inputRef={inputRef}
          closeSearch={closeSearch}
          searching={searching}
          shown={shown}
          results={results}
          searchIndex={searchIndex}
          canSearchMore={canSearchMore}
          openingKey={openingKey}
          open={(id) => void openWithFloatClose(id)}
          openHistory={(h) => {
            if (isFloating) float.hide();
            void openHistory(h);
          }}
          newLabel={newLabel}
          newHint={formatCombo(bindings.newChat)}
          onNew={handleNewClick}
          onOpenTask={onOpenTask}
          onOpenAsset={onOpenAsset}
          bots={quickNav?.botsList}
          onOpenBot={quickNav?.onOpenBotChat}
          histMenuP={histMenuP}
          setHistMenu={setHistMenu}
          deleteHistory={(h) => void deleteHistory(h)}
        />
      </aside>
    </SidebarFloatContext.Provider>
  );
};

/** memo：App 每次渲染（流式输出、标签进度）不再连带重渲染整个侧栏 */
export const Sidebar = React.memo(SidebarImpl);
