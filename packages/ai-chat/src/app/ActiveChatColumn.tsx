/**
 * 焦点会话的对话列组件（对话头 / 待带入前文条 / 会话主体 / 输入框与授权卡）。
 * 单面板时是唯一的一列；并排时只有焦点那一列挂载窗口级的授权卡、会话详情与 ManagedRuntime 观察。
 */
import { t } from '@nomi-ai/ui';
import React, { useEffect, useRef, useState } from 'react';

import { ChatHeader } from '../components/ChatHeader';
import { ComputerActivityBar } from '../components/ComputerActivityBar';
import { ForkFromMessageContext } from '../components/Conversation/forkContext';
import { CliWelcomeActions } from '../components/ConversationWelcome/CliWelcomeActions';
import { WelcomeActions } from '../components/ConversationWelcome/WelcomeActions';
import { DesktopConfirmDock } from '../components/DesktopConfirmDock';
import { NewChatContext, SessionControls } from '../components/EndpointControls';
import { ManagedRuntimeDock } from '../components/ManagedRuntimeDock';
import { MessageInput } from '../components/MessageInput';
import { SendBlockedHint } from '../components/MessageInput/SendBlockedHint';
import { PendingDock } from '../components/PendingDock';
import { PluginSlotHost } from '../components/PluginSlots';
import { SessionDetailsDock } from '../components/SessionDetails';
import { ChatColumn } from '../components/SessionPane/ChatColumn';
import { SwarmBoardDrawer, type PeerChoice } from '../components/Swarm/SwarmBoardDrawer';
import { SwarmInboxBanner } from '../components/Swarm/SwarmInboxBanner';
import { SwarmOverviewBar } from '../components/Swarm/SwarmOverviewBar';
import { SwarmProposalDock } from '../components/Swarm/SwarmProposalDock';
import { SessionTitle } from '../components/TitleBar/SessionTitle';
import { UserQuestionDock } from '../components/UserQuestionCard/dock';
import {
  selectBusyHere,
  selectIpcClient,
  useAiChatActions,
  useAiChatSelector,
} from '../contexts/aiChatStore';
import type { HarnessTabsCore } from '../contexts/HarnessTabsContext';
import { ManagedRuntimeProvider } from '../contexts/ManagedRuntimeContext';
import type { useCliTabReadiness } from '../hooks/useCliTabReadiness';
import { useCliTaskCompletions } from '../hooks/useCliTaskCompletions';
import type { useComposerPending } from '../hooks/useComposerPending';
import type { SendBlockedReason } from '../hooks/useResourcePreview';
import type { useSessionComposerDrafts } from '../hooks/useSessionComposerDrafts';
import { useConversationSwarm, useSwarmJoinables } from '../hooks/useSwarm';
import { useSwarmMailbox } from '../hooks/useSwarmMailbox';
import { CONVERSATIONS_CHANGED_EVENT, type ConversationMeta } from '../services/conversationStore';
import type { HarnessTabMeta } from '../services/harnessClient';
import { openModelMenu } from '../services/modelMenu';
import { useProjects, type Project } from '../services/projects';
import { reportedModel } from '../slash/tokens';
import type { ConvMessage } from '../types/conversation';
import { CHAT_DROP_FILE_PATH_EVENT } from '../utils/filePathDrag';

import { ChatBody } from './ChatBody';
import type { useAppCommands } from './useAppCommands';
import type { AppPanels } from './useAppPanels';
import type { useAppSlash } from './useAppSlash';
import type { useCliContext } from './useCliContext';
import type { useComposerModeProps } from './useComposerModeProps';
import type { RailState } from './useRail';

export interface ActiveChatColumnProps {
  hidden: boolean;
  withSidePane: boolean;
  /** 并排会话：列更窄，最小宽度比单面板时小 */
  splitPanes?: boolean;
  mainShown: boolean;
  mainHidden: boolean;
  titleBar: boolean;
  sessionTools: React.ReactNode;
  isDev: boolean;
  tabs: HarnessTabsCore;
  sessionKey: string | null;
  nomiSessionId: string | undefined;
  activeCliTab: HarnessTabMeta | null;
  rail: RailState;
  cliConvMessages: ConvMessage[];
  nomiMessages: ConvMessage[];
  liveContext: ReturnType<typeof useCliContext>['liveContext'];
  cliContextMessages: ReturnType<typeof useCliContext>['cliContextMessages'];
  slash: ReturnType<typeof useAppSlash>['slash'];
  slashBackend: ReturnType<typeof useAppSlash>['backend'];
  commands: ReturnType<typeof useAppCommands>;
  pending: ReturnType<typeof useComposerPending>;
  composerRef: React.RefObject<HTMLElement | null>;
  sendBlocked: SendBlockedReason | null | undefined;
  sendMismatch: boolean;
  returnToPreviewScope: () => void;
  composerFill: React.ComponentProps<typeof MessageInput>['fill'];
  drafts: ReturnType<typeof useSessionComposerDrafts>;
  focusedPaneDraftKey: string;
  panels: AppPanels;
  chatEmpty: boolean;
  nomiEmpty: boolean;
  cliEmpty: boolean;
  cliActive: HarnessTabMeta | null;
  cliReadiness: ReturnType<typeof useCliTabReadiness>;
  inputModeProps: ReturnType<typeof useComposerModeProps>['inputModeProps'];
  setToast: (msg: string) => void;
  /** 文件区拖到最左（覆盖对话区）：这一列变成浮窗，加上收放标记 */
  covered?: boolean;
  /** 浮窗收成右下角的按钮（文档全屏时默认） */
  floatMinimized?: boolean;
  /** 浮窗展开：显示会话内容与输入框 */
  floatExpanded?: boolean;
}

export const ActiveChatColumn: React.FC<ActiveChatColumnProps> = ({
  hidden,
  withSidePane,
  splitPanes,
  mainShown,
  mainHidden,
  titleBar,
  sessionTools,
  isDev,
  tabs,
  sessionKey,
  nomiSessionId,
  activeCliTab,
  rail,
  cliConvMessages,
  nomiMessages,
  liveContext,
  cliContextMessages,
  slash,
  slashBackend,
  commands,
  pending,
  composerRef,
  sendBlocked,
  sendMismatch,
  returnToPreviewScope,
  composerFill,
  drafts,
  focusedPaneDraftKey,
  panels,
  chatEmpty,
  nomiEmpty,
  cliEmpty,
  cliActive,
  cliReadiness,
  inputModeProps,
  setToast,
  covered = false,
  floatMinimized = false,
  floatExpanded = false,
}) => {
  const chatColumnRef = useRef<HTMLDivElement>(null);
  const ipc = useAiChatSelector(selectIpcClient);
  const { actions } = useAiChatActions();
  const activeSwarmConv = tabs.isCliTab ? undefined : nomiSessionId;
  const { swarm, proposal, notifications, clearProposal } = useConversationSwarm(activeSwarmConv);
  useSwarmMailbox();
  const joinables = useSwarmJoinables();
  const projects = useProjects();
  const nomiBusy = useAiChatSelector(selectBusyHere);
  const activeBusy = tabs.isCliTab ? Boolean(inputModeProps.busyOverride) : nomiBusy;
  const sessionTaskCompletions = useCliTaskCompletions({
    enabled: !hidden && !activeBusy && (tabs.isCliTab ? Boolean(activeCliTab) : true),
    mode: tabs.isCliTab ? 'cli' : 'nomi',
    conversationId: tabs.isCliTab ? undefined : nomiSessionId,
    cwd: rail.cwd,
    roots: rail.roots,
    messages: tabs.isCliTab ? cliConvMessages : nomiMessages,
  });
  const [boardOpen, setBoardOpen] = useState(false);
  const [peerMetas, setPeerMetas] = useState<ConversationMeta[]>([]);

  useEffect(() => {
    if (!boardOpen) return;
    const store = ipc?.conversationStore?.();
    if (!store) {
      queueMicrotask(() => setPeerMetas([]));
      return;
    }
    const load = () => {
      const list = (store as { list?: () => ConversationMeta[] }).list?.() ?? [];
      queueMicrotask(() =>
        setPeerMetas(
          list.filter((c) => c.backend === 'nomi' && !c.archivedAt && c.id !== nomiSessionId),
        ),
      );
    };
    load();
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, load);
    return () => window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, load);
  }, [boardOpen, ipc, nomiSessionId]);

  const curMeta = nomiSessionId ? ipc?.conversationStore?.()?.get(nomiSessionId) : undefined;
  const curProjectId = typeof curMeta?.projectId === 'string' ? curMeta.projectId : undefined;
  const peerChoices: PeerChoice[] = React.useMemo(() => {
    if (!boardOpen) return [];
    const projMap = new Map<string, Project>();
    for (const p of projects) projMap.set(p.id, p);
    const enriched = peerMetas.map((c) => {
      const proj = c.projectId ? projMap.get(c.projectId) : undefined;
      const folderName = proj
        ? proj.name ||
          proj.primary.replace(/\\/g, '/').replace(/\/+$/, '').split('/').pop() ||
          proj.primary
        : undefined;
      const sameWorkspace = Boolean(curProjectId && c.projectId === curProjectId);
      const joinable = joinables.has(c.id);
      return {
        id: c.id,
        title: c.name ? t(c.name) : t('ui.chat-settings.new-chat'),
        ...(folderName ? { folderName } : {}),
        ...(proj?.primary ? { folderPath: proj.primary } : {}),
        sameWorkspace,
        joinable,
        updatedAt: c.updatedAt ?? 0,
      };
    });
    enriched.sort((a, b) => {
      if (a.sameWorkspace !== b.sameWorkspace) return a.sameWorkspace ? -1 : 1;
      if (a.joinable !== b.joinable) return a.joinable ? -1 : 1;
      const aHas = Boolean(a.folderName);
      const bHas = Boolean(b.folderName);
      if (aHas !== bHas) return aHas ? -1 : 1;
      return b.updatedAt - a.updatedAt;
    });
    return enriched;
  }, [boardOpen, peerMetas, projects, curProjectId, joinables]);

  return (
    <ChatColumn
      columnRef={chatColumnRef}
      hidden={hidden}
      // 空会话：整块居中（欢迎区 + 输入框），见 App.css 的 [data-empty]
      empty={chatEmpty && mainShown}
      withSidePane={withSidePane}
      covered={covered}
      minimized={covered && floatMinimized}
      expanded={covered && floatExpanded}
      minWidth={splitPanes ? 'var(--cd-chat-col-min-split)' : undefined}
    >
      {/* 桌面应用里会话名与工具在标题栏（与对话卡片对齐）；浏览器里没有标题栏，留一行顶栏 */}
      {!titleBar && (
        <ChatHeader
          title={
            <SessionTitle onFork={commands.onForkRequest} onExport={commands.onExportRequest} />
          }
          trailing={sessionTools}
        />
      )}
      {/* 待带入的新会话前文属于当前对话状态，放在对话区顶部，避免和输入工具混在一起。 */}
      <div className="session-bar chat-session-bar">
        <SessionControls />
      </div>
      {!tabs.isCliTab && (
        <SwarmOverviewBar
          swarm={swarm}
          boardOpen={boardOpen}
          onToggleBoard={() => setBoardOpen((v) => !v)}
          onToast={setToast}
        />
      )}
      {!tabs.isCliTab && (
        <SwarmInboxBanner
          notifications={notifications}
          onHandle={(n) =>
            actions.sendStreamMessage(
              t(
                'ui.session-workspace.swarm-inbox-prompt',
                n.fromTitle,
                n.fromConversationId,
                n.content,
              ),
            )
          }
        />
      )}
      {/* 会话详情始终浮在对话列右上角，不参与分栏 */}
      {!mainHidden && <SessionDetailsDock overlay messages={rail.messages} cwd={rail.cwd} />}
      {!mainHidden && !tabs.isCliTab && (
        <SwarmBoardDrawer
          swarm={swarm}
          open={boardOpen}
          onClose={() => setBoardOpen(false)}
          availablePeers={peerChoices}
          notifications={notifications}
          containerRef={chatColumnRef}
          onToast={setToast}
        />
      )}
      <ManagedRuntimeProvider conversationId={nomiSessionId} hidden={Boolean(activeCliTab)}>
        <main className="chat-container">
          {/* 每条回复末尾的「分叉」：从这条回复往前分叉，之后的消息不带 */}
          <ForkFromMessageContext.Provider value={commands.forkFromMessage}>
            <ChatBody
              tabs={tabs}
              isDev={isDev}
              sessionKey={sessionKey}
              workspaceCwd={rail.cwd}
              workspaceRoots={rail.roots}
              cliMessages={cliConvMessages}
              nomiMessages={nomiMessages}
              slash={slash}
            />
          </ForkFromMessageContext.Provider>
        </main>

        <footer className="input-container" ref={composerRef}>
          <PluginSlotHost slot="composer.pill" />
          <PluginSlotHost slot="composer.action" />
          <PluginSlotHost slot="composer.extension" />
          <PluginSlotHost slot="composer.mentionProvider" />
          <PluginSlotHost slot="slash.command" />
          {/* 正在操作桌面（Nomi / agents）：紧急停止 */}
          <ComputerActivityBar />
          {/* Nomi 桌面工具的授权卡片：对话窗口开着时确认请求只发到这里（整个窗口一份，归当前会话那一列） */}
          {!mainHidden && <DesktopConfirmDock />}
          {!tabs.isCliTab && <SwarmProposalDock proposal={proposal} onSettled={clearProposal} />}
          <UserQuestionDock
            conversationId={tabs.isCliTab ? undefined : nomiSessionId}
            tabId={tabs.isCliTab ? tabs.activeTab?.id : undefined}
          />
          <PendingDock
            items={pending.items}
            onWithdraw={pending.onWithdraw}
            onRemove={pending.onRemove}
            onFlush={pending.canFlush ? pending.onFlush : undefined}
            failure={pending.failure}
            failedText={pending.failedText}
            failedId={pending.failedId}
            onRetry={pending.onRetry}
            onSendTextOnly={pending.onSendTextOnly}
            steerable={pending.steerable}
            onToggleMode={pending.onToggleMode}
          />
          {/* 新会话：输入框上方的项目 · 分支，可以自由切换 */}
          <NewChatContext />
          <ManagedRuntimeDock />
          {/* 预览属于别的会话 / 工作区时输入框不能用：必须说明原因，并能一键回到原会话（空会话时贴在输入框下沿） */}
          {sendBlocked && (
            <SendBlockedHint
              reason={sendBlocked}
              floating={chatEmpty}
              onReturn={returnToPreviewScope}
            />
          )}
          <MessageInput
            {...inputModeProps}
            artifactChat={slashBackend === 'nomi'}
            disabled={sendMismatch}
            floating={covered}
            compact={covered}
            hideChangesPill={covered && !floatExpanded}
            cwd={rail.cwd ?? undefined}
            roots={rail.roots}
            taskCompletions={sessionTaskCompletions}
            suggestionTab={
              hidden || mainHidden ? undefined : tabs.isCliTab ? (activeCliTab ?? undefined) : null
            }
            endpointTab={splitPanes ? activeCliTab : undefined}
            delegate={slashBackend === 'nomi'}
            contextMessages={tabs.isCliTab ? cliContextMessages : nomiMessages}
            contextModel={
              tabs.isCliTab
                ? (tabs.activeTab?.modelOverride ??
                  liveContext?.model ??
                  reportedModel(cliConvMessages) ??
                  tabs.activeTab?.backend)
                : undefined
            }
            slash={slash.bridge}
            fill={composerFill}
            dropZoneRef={chatColumnRef}
            dropEvent={CHAT_DROP_FILE_PATH_EVENT}
            draftStore={drafts.draftStore}
            draftKey={splitPanes ? focusedPaneDraftKey : drafts.draftKey}
            // 只在 agent 标签里：Nomi 自己的 Skills / MCP 在「扩展」里管理
            onPluginsClick={slashBackend !== 'nomi' ? panels.openPlugins : undefined}
            onProvidersClick={panels.openProviders}
            onSettingsClick={panels.onInputSettings}
            onDesktopClick={panels.openDesktop}
            onHubClick={panels.openHub}
            onExtClick={panels.openExt}
            onLocalClick={panels.openLocal}
          />
          {/* 空会话主对话、输入框下方：缺模型时常驻「添加 / 选择模型」引导卡；
                    Agents 标签未选模型或未配置账号时在对应位置展示引导卡 */}
          {nomiEmpty && <WelcomeActions onOpenModels={panels.openProviders} />}
          {cliEmpty && cliActive && (
            <CliWelcomeActions
              tab={cliActive}
              readiness={cliReadiness}
              onPickModel={() => {
                if (!openModelMenu(cliActive.id)) {
                  setToast(t('ui.models.cli-pick-model-before-send'));
                }
              }}
              onOpenSetup={() => panels.onInputSettings('ai', cliActive.backend, 'assistants')}
              onOpenProviders={panels.openProviders}
            />
          )}
        </footer>
      </ManagedRuntimeProvider>
    </ChatColumn>
  );
};
