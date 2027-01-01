import { Icon, t, usePresence } from '@nomi-ai/ui';
import React, {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';

import { ActiveChatColumn } from './app/ActiveChatColumn';
import { AppOverlays, useToast } from './app/AppOverlays';
import { ScopedWorkspacePanes } from './app/ScopedWorkspacePanes';
import {
  SessionPanesHost,
  useFocusedSession,
  useSharedWorkspaceScope,
} from './app/SessionPanesHost';
import { useAppCommands } from './app/useAppCommands';
import { useAppPanels } from './app/useAppPanels';
import { useAppSlash } from './app/useAppSlash';
import { useCliContext } from './app/useCliContext';
import { useComposerModeProps } from './app/useComposerModeProps';
import { useOptionalAIClient } from './app/useOptionalAIClient';
import { usePaneDraftKey } from './app/usePaneComposerDrafts';
import { useRail } from './app/useRail';
import { useSelectionActions } from './app/useSelectionActions';
import { useSessionPaneLayout } from './app/useSessionPanes';
import { useSplitWidths } from './app/useSplitWidths';
import { useVisibleSessionsRead } from './app/useVisibleSessionsRead';
import { ChatBackgroundLayer } from './components/ChatBackground/ChatBackgroundLayer';
import { ErrorBoundary } from './components/ErrorBoundary';
import { FileMenuProvider } from './components/FileContextMenu';
import { prefetchPanels } from './components/lazyPanels';
import { MobileAppButton } from './components/MobileAppButton';
import { onboardingClient } from './components/Onboarding/client';
import { OnboardingHost } from './components/Onboarding/host';
import {
  PluginBottomPanelHost,
  PluginChromePillHost,
  PluginModalHost,
  PluginSlotHost,
  PluginStatusBarHost,
  type ActivePluginModalState,
} from './components/PluginSlots';
import { PREVIEW_CHAT_OPEN } from './components/PreviewChat/dismiss';
import { usePreviewChatWindow } from './components/PreviewChat/usePreviewChatWindow';
import { ProviderLinkHost } from './components/ProviderLink';
import { ReleaseNotesHost } from './components/ReleaseNotesModal';
import { RemoteHostBanner } from './components/RemoteHost/RemoteHostBanner';
import { RestartUpdateButton } from './components/RestartUpdateButton';
import { SelectionToolbar } from './components/SelectionToolbar';
import { useSessionDetails } from './components/SessionDetails';
import { useWorkspaceChanges } from './components/SessionDetails/useWorkspaceChanges';
import { SessionPane } from './components/SessionPane';
import { ChatColumn } from './components/SessionPane/ChatColumn';
import {
  EmptySessionPane,
  PaneChatColumnBody,
  PaneSessionView,
} from './components/SessionPane/PaneSessionView';
import {
  SessionDragGhost,
  SessionDropZoneOverlay,
} from './components/SessionPane/SessionDragOverlay';
import { SplitTitleBarPanes } from './components/SessionPane/SplitTitleBar';
import { ComposerChangesPill, useChangesUi } from './components/SessionWorkspace';
import { SettingsModal } from './components/SettingsView/SettingsModal';
import { Sidebar } from './components/Sidebar';
import { SIDEBAR_ICONS } from './components/Sidebar/icons';
import {
  SideSplitHandle,
  SideTabStrip,
  SideWorkspace,
  useSideWorkspace,
  useSideWorkspaceKeys,
} from './components/SideWorkspace';
import { AppTitleBar, hasAppTitleBar } from './components/TitleBar';
import { TitlebarPanelsProvider } from './components/TitleBar/panels';
import { SessionTools, TitleBarTitle } from './components/TitleBar/SessionTitle';
import { SidebarToggleButton } from './components/TitleBar/SidebarToggleButton';
import { UserMenu } from './components/UserMenu';
import { WorkbenchRuntime } from './components/WorkbenchRuntime';
import { AiChatContextProvider } from './contexts/AiChatContext';
import type { AiChatState } from './contexts/AiChatContext';
import {
  selectBusyHere,
  selectFirstMessageId,
  selectIpcClient,
  selectIsLoading,
  selectViewConvoId,
  shallowArrayEqual,
  useAiChatActions,
  useAiChatSelector,
} from './contexts/aiChatStore';
import { ArtifactLibraryProvider } from './contexts/ArtifactLibrary';
import {
  HarnessTabsProvider,
  useHarnessTabMessages,
  useHarnessTabsCore,
} from './contexts/HarnessTabsContext';
import { ResourceScopeProvider } from './contexts/ResourceContext';
import { SelectionActionsContext } from './contexts/SelectionActionsContext';
import { useSessionPanes } from './contexts/SessionPanesContext';
import type { SubagentPaneActions } from './contexts/subagentPaneActions';
import { useSubagentPane } from './contexts/SubagentPaneContext';
import { useManagedSteerSupport } from './contexts/useManagedSteerSupport';
import { useBrowserAssist } from './hooks/useBrowserAssist';
import { useChatMode } from './hooks/useChatMode';
import { useComposerPending } from './hooks/useComposerPending';
import { useHarnessState } from './hooks/useHarnessState';
import { useIslandOpenItem } from './hooks/useIslandOpenItem';
import { useMainPages } from './hooks/useMainPages';
import { usePluginSurfaceBridge } from './hooks/usePluginSurfaceBridge';
import { useResourcePreview } from './hooks/useResourcePreview';
import { useRestoreNomiOnMain } from './hooks/useRestoreNomiOnMain';
import { useRestoreOnReopen } from './hooks/useRestoreOnReopen';
import { useSemanticAura } from './hooks/useSemanticAura';
import { useSessionComposerDrafts } from './hooks/useSessionComposerDrafts';
import { useStudioHostBridge } from './hooks/useStudioHostBridge';
import { useWorkspaceLayoutMotion } from './hooks/useTabMotion';
import { useMigrateCliTranscriptView } from './hooks/useTranscriptView';
import { useWindowEvent } from './hooks/useWindowEvent';
import { resolveArtifactSessionId } from './services/artifacts';
import { watchCliPresence } from './services/cliPresence';
import {
  CONVERSATIONS_CHANGED_EVENT,
  notifyConversationsChanged,
  type ConversationStore,
} from './services/conversationStore';
import { watchNomiModel } from './services/nomiModel';
import { activeWorkbenchPreset, getWorkbenchState, subscribeWorkbench } from './services/workbench';
import { CHAT_COL_RATIO_COVERED, CHAT_COL_RATIO_MAX } from './utils/chatColumnWidth';
import { fromHarnessMessage, nomiConvMessages, settledNomiMessages } from './utils/convAdapters';
import { aggregateSessionChanges } from './utils/sessionChanges';
import { PANE_RATIO_MAX, PANE_RATIO_MIN } from './utils/sessionPanes';
import { CHANGES_SIDE_TAB, MAIN_SIDE_TAB, OPEN_FILE_SIDE_TAB } from './utils/sideTabs';
import './App.css';
import './components/TitleBar/panels.css';

const selectSettledNomi = (s: AiChatState) => settledNomiMessages(s.messages, selectBusyHere(s));
const DROP_PREVIEW_BUCKET_EVENT = 'nomi:drop-preview-bucket';

/**
 * 对话窗口的组装：侧栏 | 对话卡片（对话列、中栏、会话详情、整页、右栏）+ 覆盖层。
 * 各部分的状态在 app/ 下的 hook 里；这里只订阅需要的切片：流式输出的一帧只改最后一轮，
 * 由 NomiConversation（app/ChatBody）自己订阅，App 与其余部分不跟着重渲染。
 */
const AiChatContent: React.FC = () => {
  // 分栏拖到最左：把文件区切全屏（旧行为是把对话列压成浮窗盖住主会话）
  const maximizeSideRef = useRef<() => void>(() => undefined);
  const split = useSplitWidths({ onSideMaximize: () => maximizeSideRef.current() });
  const { composerFill, workbench, closeWorkbench, closeDetail } = useChangesUi();
  const { actions } = useAiChatActions();
  const isLoading = useAiChatSelector(selectIsLoading);
  const busyHere = useAiChatSelector(selectBusyHere);
  const ipcClient = useAiChatSelector(selectIpcClient);
  const firstMessageId = useAiChatSelector(selectFirstMessageId);
  const settledNomi = useAiChatSelector(selectSettledNomi, shallowArrayEqual);
  // 不订阅完整标签列表：后台标签的状态 / 未读广播不让整个 App 重渲染
  const tabs = useHarnessTabsCore();
  const { isDev, hasAgents, uiMode } = useChatMode();
  const harness = useHarnessState();
  // ───── 主区的会话面板：焦点会话信息与标签反查由外层 ScopedWorkspacePanes 统一下传 ─────
  const sessionPanes = useSessionPanes();
  const sharedWorkspace = useSharedWorkspaceScope();
  const { focusedTab, sessionKey, nomiSessionId, activeCliTab, paneTabOf } = useFocusedSession();
  // agent 标签拿到会话 id 后，把按标签存的 Transcript view 覆盖搬到会话键（关标签、从历史重开也在）
  useMigrateCliTranscriptView(activeCliTab);
  // ───── 统一会话视图的数据：Nomi 主对话与 agent 标签走同一个 ConversationView ─────
  const nomiMessages = useMemo(() => nomiConvMessages(settledNomi), [settledNomi]);
  // 焦点面板的 CLI 标签：并排时可能是别的标签（不是 harness 当前标签），消息按它的 id 读
  const focusedPaneIsCli = !!focusedTab;
  const paneTabMessages = useHarnessTabMessages(focusedPaneIsCli ? focusedTab!.id : null);
  const cliBackend = (focusedTab ?? tabs.activeTab)?.backend ?? 'claude';
  const cliConvMessages = useMemo(() => {
    const raw = focusedTab ? paneTabMessages : tabs.isCliTab ? tabs.messages : [];
    return raw.map((m) => fromHarnessMessage(m, focusedTab?.backend ?? cliBackend));
  }, [focusedTab, paneTabMessages, tabs.isCliTab, tabs.messages, cliBackend]);
  const { liveContext, cliContextMessages } = useCliContext(tabs, cliConvMessages);
  const rail = useRail({
    tabs,
    isDev,
    harness,
    busyHere,
    cliConvMessages,
    nomiMessages,
    ...(sessionPanes
      ? { focusedTab, focusedNomiId: activeCliTab ? undefined : nomiSessionId }
      : {}),
  });
  // 对话旁的标签区（子任务 + 文件）：外层 ScopedWorkspacePanes 已按 sessionKey 同帧同步注入 scope
  const pane = useSubagentPane();
  // 侧边聊天带上当前会话所属的项目（只读）
  const setPaneProject = pane?.setProjectId;
  useEffect(() => {
    setPaneProject?.(rail.projectId ?? null);
  }, [setPaneProject, rail.projectId]);
  const openChangesTab = pane?.openChanges;
  const prevSessionKeyRef = useRef(sessionKey);
  const prevWorkbenchRef = useRef(workbench);
  useEffect(() => {
    const sessionChanged = prevSessionKeyRef.current !== sessionKey;
    prevSessionKeyRef.current = sessionKey;
    const workbenchChanged = prevWorkbenchRef.current !== workbench;
    prevWorkbenchRef.current = workbench;
    if (sessionChanged) {
      closeWorkbench();
      closeDetail();
      return;
    }
    if (workbenchChanged && workbench) {
      openChangesTab?.();
    }
  }, [sessionKey, workbench, openChangesTab, closeWorkbench, closeDetail]);
  const activatePane = pane?.activate;
  const fallbackCwds = useMemo(() => {
    const rest = (rail.roots ?? []).filter((r) => r && r !== rail.cwd);
    return rest.length > 0 ? rest : undefined;
  }, [rail.roots, rail.cwd]);
  const resourcePreview = useResourcePreview(
    {
      id: sessionKey ?? '',
      cwd: rail.cwd,
      source:
        isDev && (activeCliTab ? true : tabs.isCliTab)
          ? (activeCliTab ?? tabs.activeTab)?.backend
          : 'nomi',
      fallbackCwds,
    },
    // 开了 / 切到一个文件：标签区切到文件；并排时共享同一个文件区桶，打开文件覆盖同一文件区
    {
      scoped: true,
      ...(sharedWorkspace?.workspaceScope ? { bucketId: sharedWorkspace.workspaceScope } : {}),
      ...(sharedWorkspace?.allowedScopeIds
        ? { allowedScopeIds: sharedWorkspace.allowedScopeIds }
        : {}),
      onShow: (kind) => {
        if (kind === 'diff') {
          pane?.openChanges?.();
          activatePane?.(CHANGES_SIDE_TAB);
        } else {
          pane?.openFileBrowser?.();
          activatePane?.(OPEN_FILE_SIDE_TAB);
        }
      },
    },
  );
  const dropPreviewBucket = resourcePreview.dropBucket;
  useEffect(() => {
    let prevIds: Set<string> | null = null;
    const syncBuckets = () => {
      const store = ipcClient.conversationStore?.() as ConversationStore | undefined;
      const list = store?.list?.();
      if (!list) return;
      const next = new Set<string>(list.map((c) => c.id));
      if (prevIds) {
        for (const id of prevIds) {
          if (!next.has(id)) dropPreviewBucket(`nomi:${id}`);
        }
      }
      prevIds = next;
    };
    syncBuckets();
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, syncBuckets);
    return () => window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, syncBuckets);
  }, [ipcClient, dropPreviewBucket]);
  useEffect(() => {
    const onDropBucket = (ev: Event) => {
      const bucket = (ev as CustomEvent<string>).detail;
      if (bucket) dropPreviewBucket(bucket);
    };
    window.addEventListener(DROP_PREVIEW_BUCKET_EVENT, onDropBucket);
    return () => window.removeEventListener(DROP_PREVIEW_BUCKET_EVENT, onDropBucket);
  }, [dropPreviewBucket]);
  // agent 新标签拿到 cliSessionId 后，绘制前把已打开的工作区 Tabs 与文件预览平滑迁移到稳定会话键
  const migratePaneScope = pane?.migrateScope;
  const migratePreviewScope = resourcePreview.migrateScope;
  const cliTabId = activeCliTab?.id;
  useLayoutEffect(() => {
    if (!cliTabId || !sessionKey || sessionKey === `tab:${cliTabId}`) return;
    const fromKey = `tab:${cliTabId}`;
    migratePaneScope?.(fromKey, sessionKey);
    migratePreviewScope(fromKey, sessionKey);
  }, [cliTabId, sessionKey, migratePaneScope, migratePreviewScope]);
  const side = useSideWorkspace({
    entries: resourcePreview.entries,
    activeKey: resourcePreview.activeKey,
    render: resourcePreview.renderEmbedded,
    closeEntries: resourcePreview.closeEntries,
    railSplit: split.filesRail,
  });
  const setSideExpanded = side.setExpanded;
  // 分割线拖到最左 → 文件区全屏（全屏里有「缩小」按钮回到侧边）
  useEffect(() => {
    maximizeSideRef.current = () => setSideExpanded(true);
  }, [setSideExpanded]);
  useSideWorkspaceKeys(side);
  const selectionActions = useSelectionActions(side);
  const mainPagesRef = useRef<ReturnType<typeof useMainPages> | null>(null);
  const attachArtifactRef = useRef<
    | ((
        doc: { id: string; title: string; contentVersion?: number; projectId?: string },
        intent: 'reference' | 'edit' | 'derive',
      ) => void)
    | null
  >(null);
  const [pluginModal, setPluginModal] = useState<ActivePluginModalState | null>(null);
  const ipcClientRef = useRef(ipcClient);
  const activeSessionIdRef = useRef<string | null>(null);
  useEffect(() => {
    ipcClientRef.current = ipcClient;
    activeSessionIdRef.current = nomiSessionId ?? null;
  });
  useStudioHostBridge({
    selectionActions,
    openPluginStudio: pane?.openPluginStudio,
    openDocument: (docId) => {
      mainPagesRef.current?.leave();
      pane?.openArtifacts?.({ docId });
    },
    attachArtifact: (doc, intent) => {
      attachArtifactRef.current?.(doc, intent);
      mainPagesRef.current?.leave();
    },
    openMarket: () => {
      panels.openSettings('marketplace');
    },
  });
  usePluginSurfaceBridge({
    openPluginPage: (slotKey) => mainPagesRef.current?.openPluginPage?.(slotKey),
    openPluginPanel: (target) => pane?.openPluginPanel?.(target),
    openPluginSettings: (pluginId, slotId) =>
      panels.openSettings(
        `plugin:${pluginId}:${slotId}` as Parameters<typeof panels.openSettings>[0],
      ),
    openPluginModal: (next) => setPluginModal(next),
    closePluginModal: () => setPluginModal(null),
    getConversationStore: () => ipcClientRef.current?.conversationStore?.(),
    getActiveSessionId: () => activeSessionIdRef.current,
  });
  // 选区菜单「问助手」往输入框里填引用：铺满时先切到主会话标签
  useWindowEvent(PREVIEW_CHAT_OPEN, () => {
    if (side.maximized) activatePane?.(MAIN_SIDE_TAB);
  });
  const details = useSessionDetails();
  const panels = useAppPanels();
  const closeSettings = panels.closeSettings;
  // 子任务侧栏里的设置 / 插件 / 模型等按钮：打开主窗口的同一组面板
  const { openPlugins, openProviders, onInputSettings, openDesktop, openHub, openExt, openLocal } =
    panels;
  const paneActions = useMemo<SubagentPaneActions>(
    () => ({
      openPlugins,
      openProviders,
      openSettings: onInputSettings,
      openCodingSettings: (backend) => onInputSettings('ai', backend, 'assistants'),
      openDesktop,
      openHub,
      openExt,
      openLocal,
    }),
    [openPlugins, openProviders, onInputSettings, openDesktop, openHub, openExt, openLocal],
  );
  const [toast, setToast] = useToast();
  // 不论从哪个入口回到主标签（顶栏 / 快捷键 / 侧栏 / 分叉后），都把当前会话恢复成 Nomi 会话
  useRestoreNomiOnMain(
    tabs.activeTabId,
    () => ipcClient.conversationStore?.(),
    () => actions.loadChatHistory(),
  );
  // 输入草稿按会话隔离（空会话共用一份，发出后按会话 / 标签各存一份；并排时用面板会话键统一分桶）
  const drafts = useSessionComposerDrafts();
  const focusedPaneDraftKey = usePaneDraftKey({ sessionKey, tabId: activeCliTab?.id });
  // 输入框上方的待发列表（插入 / 排队，见 utils/pendingSends）：存在当前 Nomi 会话的元信息里，重启后恢复
  const viewConvoId = useAiChatSelector(selectViewConvoId);
  const pendingStore = ipcClient.conversationStore?.();
  const pendingConvoId = useMemo(() => {
    // 回到空会话 / 正在回复的会话时 viewConvoId 可能还没有：之前的列表归它（发送时才生成 id，之后从 meta 接管）
    const a = pendingStore?.get?.(viewConvoId);
    if (viewConvoId && a?.backend === 'nomi' && !a.tabId) return viewConvoId;
    return viewConvoId === undefined ? nomiSessionId : undefined;
  }, [pendingStore, viewConvoId, nomiSessionId]);
  const pendingSource = useCallback(
    () => ({ store: ipcClient.conversationStore?.(), ipc: ipcClient }),
    [ipcClient],
  );
  // 托管主对话的底座能不能插入（capabilities.steer）：能力未知 / 明确不支持时待发列表一律标「排队」
  const pendingManagedRuntime = useManagedSteerSupport(pendingConvoId);
  const pendingManagedHosted = Boolean(pendingManagedRuntime?.hosted);
  const pendingManagedCanSteer = pendingManagedRuntime?.canSteer === true;
  const pendingManaged = useMemo(
    () => ({
      hidden: Boolean(activeCliTab),
      hosted: pendingManagedHosted,
      canSteer: pendingManagedCanSteer,
    }),
    [pendingManagedHosted, pendingManagedCanSteer, activeCliTab],
  );
  const pending = useComposerPending(actions, busyHere, pendingConvoId, {
    convoId: pendingConvoId,
    source: pendingSource,
    managed: pendingManaged,
  });

  const { enqueue } = pending.nomiQueue;
  const enqueueNomi = useCallback((text: string) => enqueue(text, { mode: 'queue' }), [enqueue]);

  // 首屏后空闲时预取设置 / 面板 chunk（不占首屏，打开时无需等待）
  useEffect(() => {
    const ric = (window as { requestIdleCallback?: (cb: () => void, o?: object) => number })
      .requestIdleCallback;
    const id = ric
      ? ric(prefetchPanels, { timeout: 2000 })
      : window.setTimeout(prefetchPanels, 500);
    return () => {
      if (ric) (window as { cancelIdleCallback?: (n: number) => void }).cancelIdleCallback?.(id);
      else window.clearTimeout(id);
    };
  }, []);
  // mascot holds a thinking pose while a reply is being generated (semantic event)
  useEffect(() => {
    if (!isLoading) return;
    onboardingClient.mascot({ type: 'reply', phase: 'waiting' });
    return () => onboardingClient.mascot({ type: 'reply', phase: 'settled' });
  }, [isLoading]);
  useEffect(() => watchNomiModel(), []);
  // 装了 agent 才显示 agent 相关界面（没有「对话 / 工坊」切换）
  useEffect(() => watchCliPresence(), []);
  // 没有 agent（如被卸载）时若正停在 CLI 标签，回到主对话（后台标签继续跑）
  useEffect(() => {
    if (!isDev && tabs.isCliTab) void tabs.activate('main');
  }, [isDev, tabs.isCliTab, tabs]);

  const {
    slash,
    backend: slashBackend,
    cwd: slashCwd,
  } = useAppSlash({
    isDev,
    tabs,
    harness,
    ipcClient,
    firstMessageId,
    actions,
    busyHere,
    enqueue: enqueueNomi,
    cliContextMessages,
    nomiMessages,
    panels,
  });
  /**
   * 空会话（新窗口 / 当前会话没发过消息）：整块居中（欢迎区 + 聊天框 + 模型引导）。
   * 口径与 ChatBody 的空态判定保持一致：CLI 标签看标签消息，主对话看 Nomi 消息与斜杠卡。
   */
  const chatEmpty =
    slash.cards.length === 0 &&
    (tabs.isCliTab ? cliConvMessages.length === 0 : nomiMessages.length === 0);
  /** 空会话的 Nomi 主对话：缺模型引导卡与输入框缺省文案只在它成立时出现（agent 标签不参与） */
  const nomiEmpty = chatEmpty && !tabs.isCliTab;
  const commands = useAppCommands({
    actions,
    ipcClient,
    tabs,
    isDev,
    panels,
    setToast,
    cwd: rail.cwd,
    toggleTabs: pane?.togglePane,
  });

  const [convStoreRev, setConvStoreRev] = useState(0);
  useEffect(() => {
    const onChanged = () => setConvStoreRev((v) => v + 1);
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, onChanged);
    return () => window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, onChanged);
  }, []);
  const artifactSessionId = useMemo(() => {
    void convStoreRev;
    const store = ipcClient.conversationStore?.() as ConversationStore | undefined;
    return resolveArtifactSessionId({
      store,
      cliTab: activeCliTab,
      nomiSessionId,
      sessionKey,
    });
  }, [convStoreRev, ipcClient, activeCliTab, nomiSessionId, sessionKey]);
  const openMarket = useCallback(() => panels.openSettings('marketplace'), [panels]);
  const mainPageContext = useMemo(
    () => ({ sessionId: artifactSessionId, projectId: rail.projectId ?? null }),
    [artifactSessionId, rail.projectId],
  );
  const mainPages = useMainPages(
    () => panels.openSettings('knowledge', 'schedule'),
    closeSettings,
    false,
    paneActions,
    openMarket,
    mainPageContext,
  );
  useEffect(() => {
    mainPagesRef.current = mainPages;
  }, [mainPages]);
  const { openPage, leave: leavePage, openTask, openBot } = mainPages;
  const mainHidden = openPage !== null;
  useBrowserAssist({ enabled: !mainHidden });
  const leaveSettingsPage = useCallback(() => {
    closeSettings();
    leavePage();
  }, [closeSettings, leavePage]);
  const openIslandTask = useCallback(
    (id: string) => {
      closeSettings();
      openTask?.(id);
    },
    [closeSettings, openTask],
  );
  const openIslandBot = useCallback(
    (id: string) => {
      closeSettings();
      openBot?.(id);
    },
    [closeSettings, openBot],
  );
  const openIslandConversation = useCallback(
    (id: string) => {
      actions.clearDone?.(id);
      const switched =
        id !== ipcClient.currentConversationId?.()
          ? ipcClient.switchConversation(id).then(() => actions.loadChatHistory())
          : Promise.resolve();
      void switched
        .then(() => {
          notifyConversationsChanged();
        })
        .catch(() => undefined);
    },
    [actions, ipcClient],
  );
  const openIslandTab = useCallback(
    (tabId: string) => {
      const store = ipcClient.conversationStore?.() as ConversationStore | undefined;
      const meta = store?.list().find((c) => c.tabId === tabId);
      if (!meta || meta.id === ipcClient.currentConversationId?.()) return;
      void ipcClient
        .switchConversation(meta.id)
        .then(() => {
          notifyConversationsChanged();
        })
        .catch(() => undefined);
    },
    [ipcClient],
  );
  const auraPhase = useSemanticAura(
    Boolean(isLoading || busyHere || activeCliTab?.status === 'running'),
  );
  const setHostSuspended = pane?.setHostSuspended;
  useEffect(() => {
    setHostSuspended?.(mainHidden);
  }, [setHostSuspended, mainHidden]);
  // 灵动岛上点「打开」/ 点某一条：跳到任务详情 / Bot 页面 / agent 标签 / 主对话（含指定会话）
  useIslandOpenItem(
    openIslandTask,
    leaveSettingsPage,
    openIslandConversation,
    openIslandTab,
    openIslandBot,
  );
  // 「回到原会话」：切到预览所属的那个 Nomi 会话；预览就属于当前会话（只是工作区换了）或不是 Nomi 会话时，
  // 切过去也解不开，只能关掉这些对不上的预览
  const returnToPreviewScope = useCallback(() => {
    const blocked = resourcePreview.sendBlocked;
    const id = blocked && blocked.previewId !== blocked.scopeId ? blocked.previewId : '';
    const conversationId = id.startsWith('nomi:') ? id.slice('nomi:'.length) : '';
    if (conversationId) void ipcClient?.switchConversation?.(conversationId);
    else resourcePreview.closeEntries(resourcePreview.entries.map((entry) => entry.key));
  }, [ipcClient, resourcePreview]);
  const hasOpenWorkspaceInCurrent = side.mounted || resourcePreview.entries.length > 0;
  const handleNewChat = useCallback(
    (opts?: { projectId?: string | null }) => {
      leaveSettingsPage();
      const notReuse = hasOpenWorkspaceInCurrent && nomiSessionId ? [nomiSessionId] : undefined;
      return actions.newConversation({ ...opts, ...(notReuse ? { notReuse } : {}) });
    },
    [actions, leaveSettingsPage, hasOpenWorkspaceInCurrent, nomiSessionId],
  );

  // ───── stable props for the memoized composer ─────
  const { cliActive, cliReadiness, cliEmpty, inputModeProps } = useComposerModeProps({
    isDev,
    tabs,
    chatEmpty,
    nomiEmpty,
    queueProps: pending.queueProps,
    setToast,
    steerable: pending.steerable,
  });

  // 详情与文件栏开关：桌面应用在标题栏右侧，更多操作与详细程度归入左侧标题下拉
  const titleBar = hasAppTitleBar();

  const { openSettings: openSettingsPanel } = panels;
  const openExperimentalSettings = useCallback(
    () => openSettingsPanel('experimental'),
    [openSettingsPanel],
  );
  const wbState = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const activePreset = activeWorkbenchPreset(wbState);
  const sidebarHiddenByPreset = !wbState.safeMode && activePreset.hideSidebar;
  const sideWorkspaceHiddenByPreset = !wbState.safeMode && activePreset.hideSideWorkspace;
  const sidebarUnavailable = panels.sidebarCollapsed || sidebarHiddenByPreset;

  /** 顶栏左侧工具组：小房子 →（侧栏不可用时回退个人中心/手机端/设置）→ 模式切换 → 负载监控。 */
  const sidebarLead = (
    <>
      {(!sidebarHiddenByPreset || Boolean(panels.settings) || mainHidden) && (
        <SidebarToggleButton
          sidebarCollapsed={panels.sidebarCollapsed}
          onClick={() => {
            if (panels.settings) closeSettings();
            else if (mainHidden) leavePage();
            else panels.toggleSidebar();
          }}
        />
      )}
      {sidebarUnavailable && (
        <>
          <UserMenu
            nav={mainPages.topNav}
            placement="bottom"
            hoverOpen
            onOpenUsage={(tab) => panels.openSettings('usage', tab)}
            onOpenModels={() => panels.openSettings('ai')}
            onOpenMarketplace={openMarket}
            onOpenAccount={() => panels.openSettings('general')}
          />
          <MobileAppButton
            placement="bottom"
            active={panels.settings === 'experimental'}
            onOpenSettings={openExperimentalSettings}
          />
          <button
            type="button"
            className="app-titlebar-btn"
            aria-label={t('ui.foundation.settings')}
            aria-pressed={!!panels.settings}
            data-testid="titlebar-settings"
            onClick={() => panels.openSettings('general')}
          >
            <Icon icon={SIDEBAR_ICONS.settings} size={18} />
          </button>
        </>
      )}
      {mainPages.fleetIndicator}
    </>
  );

  const sidebarFooterLeading = sidebarUnavailable ? undefined : (
    <UserMenu
      nav={mainPages.topNav}
      variant="footer"
      placement="top"
      hoverOpen
      onOpenUsage={(tab) => panels.openSettings('usage', tab)}
      onOpenModels={() => panels.openSettings('ai')}
      onOpenMarketplace={openMarket}
      onOpenAccount={() => panels.openSettings('general')}
    />
  );

  const sidebarFooterTrailing = sidebarUnavailable ? undefined : (
    <MobileAppButton
      placement="top"
      active={panels.settings === 'experimental'}
      onOpenSettings={openExperimentalSettings}
    />
  );
  const sideMaximized = side.maximized;
  const restoreSide = side.restore;
  const toggleSidePane = useCallback(() => {
    // 全屏状态下先退出全屏，再隐藏工作区；否则只改可见偏好，最大化状态会把它重新顶回来。
    if (sideMaximized) {
      restoreSide();
      pane?.hidePane?.();
      return;
    }
    pane?.togglePane();
  }, [pane, restoreSide, sideMaximized]);
  const openSidePaneForPane = useCallback(() => {
    if (sideMaximized) restoreSide();
    pane?.showPane?.();
  }, [pane, restoreSide, sideMaximized]);
  // 对话旁那一栏：子任务 / 文件标签，或右栏的未提交文件预览（挂载点）
  const centerOpen = side.open && !sideWorkspaceHiddenByPreset;
  const centerP = usePresence(centerOpen, 205);
  const centerRendered = !!centerP.value;
  // 拖动收起后再次展开：把分栏比例回到收起前的值（标准见 hooks/useRestoreOnReopen）
  useRestoreOnReopen(centerOpen, split.chatColumn.restore);
  const sideMax = centerOpen && side.maximized;
  // 铺满时向右拆分：左主会话、右当前标签，中间分割线
  const sideSplit = sideMax && side.split;
  const mainShown = !sideMax || sideSplit || side.active === MAIN_SIDE_TAB;
  // 对话列脱离文档流、变成可移动的浮窗（文件区吃满主区）：
  // - 文件区拖到最左（比例 0）；
  // - 或者文件区已铺满、当前标签不是主会话（主会话被收起）——这时同样要给一个右下角的极简浮窗，
  //   否则全屏看文件时根本没法继续对话。
  const centerCovered = centerRendered && (sideMax ? !mainShown : split.chatColumn.ratio <= 0);
  // 浮窗里带了预览区、用户在它的下拉里换了会话：切到那个会话（与预览区「回到原会话」同一条路）
  const floatChatSelected = useCallback(
    (scope: { id: string }) => {
      const conversationId = scope.id.startsWith('nomi:') ? scope.id.slice('nomi:'.length) : '';
      if (conversationId) void ipcClient?.switchConversation?.(conversationId);
    },
    [ipcClient],
  );
  // 浮窗收成右下角按钮（文档全屏时默认如此），点按钮 / 选区菜单「问助手」展开；Esc 逐级收起
  const floatChat = usePreviewChatWindow(centerCovered, floatChatSelected, rail.cwd);
  const sessionTools = (
    <SessionTools
      messages={rail.messages}
      cwd={rail.cwd}
      busy={rail.busy}
      rail={
        pane && !sideWorkspaceHiddenByPreset ? { open: side.open, onToggle: toggleSidePane } : null
      }
      hideDetails={sideMax}
    />
  );
  const titleBarSessionTools = (hideDetails: boolean, hideRailToggle = false) => (
    <SessionTools
      messages={rail.messages}
      cwd={rail.cwd}
      busy={rail.busy}
      rail={
        pane && !sideWorkspaceHiddenByPreset ? { open: side.open, onToggle: toggleSidePane } : null
      }
      hideDetails={hideDetails}
      hideRailToggle={hideRailToggle}
    />
  );
  const mainContentRef = useRef<HTMLDivElement>(null);
  useWorkspaceLayoutMotion({
    mainRef: mainContentRef,
    maximized: sideMax,
    split: sideSplit,
    open: centerOpen,
    closing: centerP.closing,
    chatRatio: split.chatColumn.ratio,
  });

  // ───── 并排会话的布局 ─────
  // 单面板时与原来一致（有中栏 / 文件时才分栏）；并排时总是 [会话 | 会话] 再与唯一的文件区分栏
  const paneLayout = useSessionPaneLayout({
    singlePaneWithSide: centerOpen && !sideMax,
    tabOf: paneTabOf,
  });
  useVisibleSessionsRead({
    visible: !mainHidden && !panels.settings && !(centerCovered && floatChat.minimized),
    columns: paneLayout.columns,
    nomiSessionId,
    activeCliTabId: activeCliTab?.id,
  });
  const splitTitleBar = titleBar && paneLayout.split && !mainHidden && mainShown;
  const focusedSessionChangesCount = useMemo(
    () => aggregateSessionChanges(rail.messages).length,
    [rail.messages],
  );
  const focusedGitChanges = useWorkspaceChanges(
    splitTitleBar ? rail.cwd : null,
    `${rail.messages.length}:${focusedSessionChangesCount}:${rail.busy ? 1 : 0}`,
  );
  const focusedChangesCount = focusedGitChanges
    ? focusedGitChanges.files
    : focusedSessionChangesCount;
  const composerContextMessages = tabs.isCliTab ? cliContextMessages : nomiMessages;
  const hasActiveColumn = paneLayout.columns.some(
    (column) => column.focus && !(paneLayout.split && column.key === null),
  );
  const floatCompactChangesPill =
    centerCovered && !floatChat.minimized && !floatChat.expanded && hasActiveColumn;
  const splitter = (
    <div
      key="session-pane-splitter"
      className="session-pane-splitter"
      data-testid="session-pane-splitter"
      role="separator"
      aria-orientation="vertical"
      aria-label={t('ui.session-panes.handle')}
      aria-valuenow={Math.round(paneLayout.ratio * 100)}
      aria-valuemin={Math.round(PANE_RATIO_MIN * 100)}
      aria-valuemax={Math.round(PANE_RATIO_MAX * 100)}
      tabIndex={0}
      onPointerDown={paneLayout.onPointerDown}
      onDoubleClick={paneLayout.onDoubleClick}
      onKeyDown={paneLayout.onKeyDown}
    />
  );

  const workspace = (
    <SelectionActionsContext.Provider value={selectionActions}>
      <ResourceScopeProvider value={resourcePreview.value}>
        {/* 文件右键菜单（文件列表 / 顶栏共用）：全应用只挂一次浮层 */}
        <FileMenuProvider>
          <SelectionToolbar />
          <div className="ai-chat-app" data-nomi-part="workbench">
            <WorkbenchRuntime />
            <ChatBackgroundLayer />
            <AppTitleBar
              sidebarCollapsed={sidebarUnavailable}
              /* 顶栏只留会话标题与右侧的工具：标签栏（文件栏）排在会话标题下方自成一行（二级栏目），
                 右栏工具在面板自己头上；两者都不再 portal 进顶栏，顶栏也就不会和会话标题挤在一起。 */
              filesOpen={false}
              centerOpen={false}
              /* 侧边铺满 / 对话被文档覆盖时没有「主会话列」可对齐，会话标题改为整条顶栏居中 */
              centerTitle={sideMax || centerCovered}
              lead={titleBar ? sidebarLead : undefined}
              /* layoutKey 带上模式：切 Agents / CLI 或布局预设隐藏侧栏/工作区时顶栏重挂测量一次 */
              layoutKey={`${openPage}:${sideMax}:${sideSplit}:${centerCovered}:${details?.visible}:${paneLayout.split}:${hasAgents}:${uiMode}:${sidebarHiddenByPreset}:${sideWorkspaceHiddenByPreset}`}
              onToggleSidebar={panels.toggleSidebar}
              title={
                <TitleBarTitle
                  page={openPage}
                  customTitle={mainPages.pageTitle}
                  onFork={commands.onForkRequest}
                  onExport={commands.onExportRequest}
                />
              }
              splitTitle={
                splitTitleBar ? (
                  <SplitTitleBarPanes
                    tabOf={paneLayout.tabOf}
                    workspace={
                      pane && !sideWorkspaceHiddenByPreset
                        ? {
                            open: side.open,
                            focusedChangesCount,
                            onToggleFocused: toggleSidePane,
                            onOpenForPane: openSidePaneForPane,
                          }
                        : null
                    }
                    onFork={commands.onForkRequest}
                    onExport={commands.onExportRequest}
                  />
                ) : undefined
              }
              trailing={
                titleBar ? (
                  <>
                    {/* 更新下载/安装/就绪：在标题栏提示进度与「重启更新」 */}
                    <RestartUpdateButton
                      placement="titlebar"
                      onOpenAbout={() => panels.openSettings('about')}
                    />
                    <PluginChromePillHost
                      slot="titlebar.pill"
                      context={{
                        sessionId: nomiSessionId ?? undefined,
                        projectId: rail.projectId ?? undefined,
                      }}
                    />
                    <PluginSlotHost slot="titlebar.action" />
                    <PluginSlotHost slot="titlebar.tool" />
                    {!mainHidden && titleBarSessionTools(sideMax || splitTitleBar, splitTitleBar)}
                  </>
                ) : undefined
              }
            />
            <Sidebar
              collapsed={sidebarUnavailable}
              pill={titleBar ? undefined : sidebarLead}
              footerLeading={sidebarFooterLeading}
              footerTrailing={sidebarFooterTrailing}
              onToggle={panels.toggleSidebar}
              onNewChat={handleNewChat}
              onForkRequest={commands.onForkRequest}
              onExportRequest={commands.onExportRequest}
              onNotice={setToast}
              onOpenSettings={panels.openSettings}
              settingsActive={!!panels.settings}
              pageOpen={mainHidden}
              onLeavePage={leaveSettingsPage}
              onOpenTask={mainPages.openTask}
              onOpenAsset={mainPages.openAsset}
              onOpenToSide={sessionPanes?.openToSide}
              onOpenOnSide={sessionPanes?.openOnSide}
              onOpenInFocus={sessionPanes?.openSessionInFocus}
              quickNav={mainPages.quickNav}
            />

            {/* 对话区（对话 / 中栏 / 任务 / 素材库 / 右栏）是白色圆角卡片；会话面板展开时是它左边的灰色半张 */}
            <div
              className="workspace-card"
              data-testid="workspace-card"
              data-nomi-part="workspace-card"
              data-aura={auraPhase}
            >
              <RemoteHostBanner />
              {/* 会话内容保活：整页（任务 / 素材库 / 看板）切换时草稿、滚动与订阅保留。 */}
              <div className="chat-keepalive">
                <PluginSlotHost slot="workbench.widget" />
                <PluginSlotHost slot="workbench.canvas" />
                <PluginSlotHost slot="workbench.overlay" />
                <PluginSlotHost slot="mascot.bridge" />
                <PluginSlotHost slot="keybindings" />
                {/* 主内容：无查看区时对话全宽；有本会话 Diff 或右栏文件预览时 chat-column | 中栏 横排全高 */}
                <div
                  ref={mainContentRef}
                  className={`main-content${centerRendered ? ' main-content--with-changes' : ''}${sideMax ? ' main-content--side-max' : ''}${sideSplit ? ' main-content--side-split' : ''}`}
                  data-nomi-part="main-content"
                  data-with-changes={centerOpen ? 'true' : undefined}
                  data-chat-covered={centerCovered ? 'true' : undefined}
                  data-side-max={sideMax ? 'true' : undefined}
                  data-side-main={sideMax && !sideSplit && mainShown ? 'true' : undefined}
                  style={
                    sideSplit
                      ? ({ '--side-split': `${side.splitRatio * 100}%` } as React.CSSProperties)
                      : centerRendered && !sideMax
                        ? ({
                            '--chat-col-grow': centerCovered ? 0 : split.chatColumn.ratio,
                            '--side-pane-grow': centerCovered ? 1 : 1 - split.chatColumn.ratio,
                          } as React.CSSProperties)
                        : undefined
                  }
                  hidden={mainHidden}
                >
                  {/* 铺满时标签栏在整个对话区顶上，主会话是第一个标签（不能关） */}
                  {sideMax && (
                    <SideTabStrip
                      model={side}
                      columnMessages={rail.messages}
                      actionsInTitlebar={!mainHidden}
                    />
                  )}
                  {/* 主区里的会话：单面板时就是原来那一列；「向右打开」后左右并排，中间可拖（App.css 的 .session-panes）。
                    DOM 严格按左→右：pane-a、分割线、pane-b（焦点在右边时也不换顺序，否则视觉左右反了）。
                    并排不换掉任何一边的会话，也不影响右边唯一的工作区。 */}
                  <div
                    className={`session-panes${paneLayout.split ? ' session-panes--split' : ''}`}
                    data-testid="session-panes"
                    data-nomi-part="panes"
                    data-split={paneLayout.split ? 'true' : undefined}
                    data-with-changes={paneLayout.withSidePane ? 'true' : undefined}
                    data-preview-chat-min={
                      centerCovered && floatChat.minimized ? 'true' : undefined
                    }
                    data-preview-chat-open={
                      centerCovered && floatChat.expanded ? 'true' : undefined
                    }
                    hidden={!mainShown && !centerCovered}
                    ref={centerCovered ? floatChat.ref : undefined}
                    style={{
                      ...paneLayout.style,
                      ...(centerCovered ? floatChat.style : {}),
                      ...(paneLayout.withSidePane ? { minWidth: 'var(--cd-chat-col-min)' } : {}),
                    }}
                    {...(centerCovered ? floatChat.events : {})}
                  >
                    {/* 极简浮窗态：把「N 个文件已更改」放到浮窗卡片正上方外部，不夹在顶栏与输入栏之间 */}
                    {floatCompactChangesPill && composerContextMessages.length > 0 ? (
                      <div
                        className="preview-chat-changes-pill"
                        data-testid="preview-chat-changes-pill"
                      >
                        <ComposerChangesPill messages={composerContextMessages} />
                      </div>
                    ) : null}
                    {/* 文件区覆盖对话区时：浮窗顶栏（会话切换 / 收起 / 拖动） */}
                    {centerCovered ? floatChat.header : null}
                    {paneLayout.columns.map((column, index) => {
                      const focused = column.focus;
                      const isEmptySplitPane = paneLayout.split && column.key === null;
                      // 焦点面板 = 「当前会话」：就是 App 原来那一列（对话头、前文条、会话详情、授权卡、输入框、
                      // 回到预览所在会话的提示都只在这里）；非焦点面板按它自己绑定的会话只读展示；
                      // 拆分出的空面板单独展示占位提示，不重复渲染原会话也不留白。
                      const body = isEmptySplitPane ? (
                        <EmptySessionPane
                          paneId={column.paneId}
                          onNewChat={() => void handleNewChat()}
                        />
                      ) : focused ? (
                        <ActiveChatColumn
                          key="chat-column"
                          hidden={!mainShown && !centerCovered}
                          withSidePane={paneLayout.withSidePane}
                          splitPanes={paneLayout.split}
                          mainShown={mainShown}
                          mainHidden={mainHidden}
                          titleBar={titleBar}
                          sessionTools={sessionTools}
                          isDev={isDev}
                          tabs={tabs}
                          sessionKey={sessionKey}
                          nomiSessionId={nomiSessionId}
                          activeCliTab={activeCliTab}
                          rail={rail}
                          cliConvMessages={cliConvMessages}
                          nomiMessages={nomiMessages}
                          liveContext={liveContext}
                          cliContextMessages={cliContextMessages}
                          slash={slash}
                          slashBackend={slashBackend}
                          commands={commands}
                          pending={pending}
                          composerRef={resourcePreview.composerRef}
                          sendBlocked={resourcePreview.sendBlocked}
                          sendMismatch={resourcePreview.sendMismatch}
                          returnToPreviewScope={returnToPreviewScope}
                          composerFill={composerFill}
                          drafts={drafts}
                          focusedPaneDraftKey={focusedPaneDraftKey}
                          panels={panels}
                          chatEmpty={chatEmpty}
                          nomiEmpty={nomiEmpty}
                          cliEmpty={cliEmpty}
                          cliActive={cliActive}
                          cliReadiness={cliReadiness}
                          inputModeProps={inputModeProps}
                          setToast={setToast}
                          covered={centerCovered}
                          floatMinimized={floatChat.minimized}
                          floatExpanded={floatChat.expanded}
                        />
                      ) : (
                        <PaneSessionView sessionKey={column.key}>
                          {(view) => (
                            <ChatColumn
                              hidden={!mainShown}
                              empty={!view.hasMessages && mainShown}
                              withSidePane={paneLayout.withSidePane}
                              minWidth={
                                paneLayout.split ? 'var(--cd-chat-col-min-split)' : undefined
                              }
                            >
                              <PaneChatColumnBody
                                view={view}
                                paneId={column.paneId}
                                hideChangesPill={centerCovered && !floatChat.expanded}
                              />
                            </ChatColumn>
                          )}
                        </PaneSessionView>
                      );
                      return (
                        <React.Fragment key={column.paneId}>
                          {index > 0 && paneLayout.split && splitter}
                          <SessionPane
                            paneId={column.paneId}
                            index={index}
                            header={paneLayout.split && !titleBar}
                            tabOf={paneLayout.tabOf}
                          >
                            {body}
                          </SessionPane>
                        </React.Fragment>
                      );
                    })}
                    <SessionDropZoneOverlay />
                  </div>

                  {sideSplit && (
                    <SideSplitHandle ratio={side.splitRatio} onRatio={side.setSplitRatio} />
                  )}
                  {resourcePreview.overlays}
                  {centerRendered ? (
                    <>
                      <div
                        hidden={sideMax || centerP.closing}
                        className="center-changes-splitter"
                        data-testid="center-changes-splitter"
                        role="separator"
                        aria-orientation="vertical"
                        aria-valuenow={Math.round(
                          (centerCovered ? CHAT_COL_RATIO_COVERED : split.chatColumn.ratio) * 100,
                        )}
                        aria-valuemin={Math.round(CHAT_COL_RATIO_COVERED * 100)}
                        aria-valuemax={Math.round(CHAT_COL_RATIO_MAX * 100)}
                        onPointerDown={(ev) =>
                          split.chatColumn.onPointerDown(
                            ev,
                            // 往右拖到旁栏比阈值还窄：收起整栏（与文件列表拖隐同一套手感）
                            () => pane?.hidePane?.(),
                          )
                        }
                        onDoubleClick={split.chatColumn.onDoubleClick}
                        title={t('ui.session-workspace.drag-to-resize-chat-and-diff-double-click')}
                      />
                      <SideWorkspace
                        model={side}
                        messages={rail.messages}
                        cwd={rail.cwd}
                        roots={rail.roots}
                        projectId={rail.projectId}
                        projectPrimary={rail.projectPrimary}
                        artifactSessionId={artifactSessionId}
                        busy={rail.busy}
                        actions={paneActions}
                        showStrip={!sideMax && !centerP.closing && !mainHidden}
                        closing={centerP.closing}
                      />
                    </>
                  ) : side.mounted ? (
                    <div hidden>
                      <SideWorkspace
                        model={side}
                        messages={rail.messages}
                        cwd={rail.cwd}
                        roots={rail.roots}
                        projectId={rail.projectId}
                        projectPrimary={rail.projectPrimary}
                        artifactSessionId={artifactSessionId}
                        busy={rail.busy}
                        actions={paneActions}
                        showStrip={false}
                      />
                    </div>
                  ) : null}
                </div>
                {/* 整页（素材库 / 任务 / Agent 看板 / 插件 page）：替换对话区（对话区只隐藏不卸载），侧栏保持 */}
                {mainPages.pages}
                {/* §4.2 bottom surfaces: only render chrome when plugins contribute */}
                <PluginBottomPanelHost />
                <PluginStatusBarHost />
              </div>
            </div>

            <SettingsModal
              section={panels.settings}
              deepLink={panels.settingsLink}
              onSection={panels.setSettings}
              onClose={panels.closeSettings}
            />

            <AppOverlays
              panels={panels}
              commands={commands}
              slash={slash}
              slashBackend={slashBackend}
              slashCwd={slashCwd}
              toast={toast}
            />
            <PluginModalHost
              active={pluginModal}
              onOpen={setPluginModal}
              onClose={() => setPluginModal(null)}
            />
            <SessionDragGhost />
          </div>
        </FileMenuProvider>
      </ResourceScopeProvider>
    </SelectionActionsContext.Provider>
  );
  return (
    <ArtifactLibraryProvider
      sessionId={nomiSessionId ?? undefined}
      bindSession={() => {
        const id = ipcClient.ensureConversationId?.();
        if (id) notifyConversationsChanged();
        return id;
      }}
      projectId={rail.projectId ?? undefined}
      active={!activeCliTab}
      market={panels.settings === 'marketplace'}
      openMarket={() => panels.openSettings('marketplace')}
      openLibrary={mainPages.openLibrary}
      leave={leaveSettingsPage}
      toast={setToast}
      attachRef={attachArtifactRef}
    >
      {workspace}
    </ArtifactLibraryProvider>
  );
};

function App() {
  const client = useOptionalAIClient();
  return (
    <ErrorBoundary>
      <AiChatContextProvider client={client}>
        <HarnessTabsProvider>
          <SessionPanesHost>
            <ScopedWorkspacePanes>
              <TitlebarPanelsProvider>
                <AiChatContent />
              </TitlebarPanelsProvider>
            </ScopedWorkspacePanes>
          </SessionPanesHost>
        </HarnessTabsProvider>
        {/* 首次启动引导（未完成时覆盖在对话窗口上；设置 → 通用 可重新打开） */}
        <OnboardingHost />
        <ReleaseNotesHost />
        <ProviderLinkHost />
      </AiChatContextProvider>
    </ErrorBoundary>
  );
}

export default App;
