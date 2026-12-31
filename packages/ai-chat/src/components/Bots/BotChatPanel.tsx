import { Button, Icon, IconButton, Select, t, Tooltip, useLocale } from '@nomi-ai/ui';
import {
  IconAdjustmentsHorizontal,
  IconPlayerPlay,
  IconPlus,
  IconRefresh,
  IconSend,
  IconSparkles,
  IconSquare,
  IconX,
} from '@tabler/icons-react';
import React, { useCallback, useContext, useEffect, useId, useMemo, useRef, useState } from 'react';

import { SubagentOutboxProvider } from '../../contexts/SubagentOutboxContext';
import { SubagentPaneProvider, useSubagentPane } from '../../contexts/SubagentPaneContext';
import { useBrowserAssist } from '../../hooks/useBrowserAssist';
import type { HostDroppedFile } from '../../services/api';
import {
  botAttachmentConversationId,
  persistComposerAttachments,
} from '../../services/conversationAttachments';
import {
  joinFileAttachments,
  splitFileAttachments,
  type FileAttachment,
} from '../../services/fileAttachments';
import type { HarnessTraceEvent } from '../../services/harnessClient';
import type { ConvMessage } from '../../types/conversation';
import { deriveStatus } from '../../utils/convStatus';
import { countActiveLiveSteps } from '../../utils/minimalTurn';
import { sideTabItems } from '../../utils/sideTabs';
import { buildTimeline } from '../../utils/toolTrace';
import { Markdown } from '../Conversation/Markdown';
import { AssistantBody } from '../Conversation/Messages';
import { MinimalOpenProvider } from '../Conversation/MinimalSteps';
import { StatusLine } from '../Conversation/StatusLine';
import { useTranscriptViewMode } from '../Conversation/transcriptViewContext';
import { DesktopConfirmDock } from '../DesktopConfirmDock';
import { FileChipRow } from '../FileAttachment';
import {
  mergeFilesList,
  processHostDroppedFiles,
  processOtherFiles,
} from '../MessageInput/fileHandlers';
import { useDragDrop } from '../MessageInput/useDragDrop';
import { SessionDetailsProvider } from '../SessionDetails';
import { ChangesUiProvider } from '../SessionWorkspace';
import type { SubagentPaneActions } from '../SubagentPane';

import { BotAvatar } from './BotAvatar';
import {
  deriveTimelineAvatarState,
  isTriggerOnlyDetail,
  type BotAvatarExpression,
  type BotAvatarMood,
} from './botAvatarExpression';
import { BotChatExample, isExampleRequest, useChatExample } from './BotChatExample';
import styles from './BotChatPanel.module.css';
import { BotConfirmDockContext } from './BotConfirmDockContext';
import {
  extractRunPreviewText,
  extractRunReplyText,
  extractTriggerMessage,
  isRawTriggerOutput,
  isUnsuccessfulRun,
  writeBotPreview,
} from './botDefaults';
import { BotFailure, BotRecovery } from './BotRecovery';
import { BotSideDrawer } from './BotSideDrawer';
import type { BotHITLInboxItem, BotRun, BotRunDetail, BotSpec } from './DagEditor/types';
import {
  computeRunDurationMs,
  formatDurationMs,
  resolveActiveRunStartedAt,
  resolveRunTokens,
} from './DagEditor/xrayFormat';
import { InboxPanel } from './InboxPanel';
import { useBotDialogue } from './useBotDialogue';
import {
  buildLiveRunTrace,
  buildSettledRunTrace,
  buildTraceEntries,
  countToolEntries,
  useBotRunStream,
} from './useBotRunStream';

interface OptimisticTurn {
  localId: string;
  runId?: string;
  text: string;
  startedAt: number;
}

const BotUserMessage: React.FC<{ text: string; conversationId?: string }> = ({
  text,
  conversationId,
}) => {
  const { text: bodyText, files } = useMemo(() => splitFileAttachments(text), [text]);
  if (!bodyText && files.length === 0) return null;
  return (
    <div className={styles.userRow}>
      <div className={styles.userStack}>
        {files.length > 0 && (
          <FileChipRow files={files} conversationId={conversationId} className={styles.userFiles} />
        )}
        {bodyText && <div className={styles.userBubble}>{bodyText}</div>}
      </div>
    </div>
  );
};

const BotRunningBody: React.FC<{
  run: BotRun;
  startedAt: number;
  text: string;
  trace: HarnessTraceEvent[];
  thinking?: boolean;
  onCancel: () => void;
}> = ({ run, startedAt, text, trace, thinking, onCancel }) => {
  const transcriptView = useTranscriptViewMode();
  const entries = useMemo(() => buildTraceEntries(trace), [trace]);
  const items = useMemo(() => buildTimeline(entries, false), [entries]);
  const phase = run.status === 'queued' ? 'queued' : 'running';
  const statusInfo = useMemo(
    () =>
      deriveStatus({
        phase,
        live: { text, thinking, trace, startedAt },
        items,
      }),
    [items, phase, startedAt, text, thinking, trace],
  );
  const activeSteps = countActiveLiveSteps(entries, thinking);
  const toolCount = countToolEntries(entries);
  const statusEmbeddedInMinimal = transcriptView === 'minimal' && activeSteps > 0;
  const stopButton = (
    <Tooltip content={t('ui.bots.cancel-run')}>
      <button
        type="button"
        className={styles.stopBtn}
        aria-label={t('ui.bots.cancel-run')}
        onClick={onCancel}
        data-testid="bot-cancel-run"
      >
        <Icon icon={IconSquare} size={13} />
      </button>
    </Tooltip>
  );
  return (
    <div className={styles.runningBlock}>
      <AssistantBody
        text={text}
        trace={trace}
        live
        streaming
        thinking={thinking}
        liveStatus={
          statusInfo ? { status: statusInfo, startedAt, trailing: stopButton } : undefined
        }
        minimalStateKey={run.id}
      />
      {!statusEmbeddedInMinimal && (
        <div className={styles.statusActionsRow}>
          {statusInfo && (
            <StatusLine
              status={statusInfo}
              startedAt={startedAt}
              stepCount={toolCount > 0 ? toolCount : undefined}
            />
          )}
          {stopButton}
        </div>
      )}
    </div>
  );
};

interface BotChatPanelProps {
  active?: boolean;
  paneActions?: SubagentPaneActions;
  bot: BotSpec;
  runs: BotRun[];
  inbox: BotHITLInboxItem[];
  busy: boolean;
  onAddWorkflow?: () => void;
  onSendMessage: (text: string, workflowId?: string) => Promise<BotRun | null>;
  onGetRunDetail: (runId: string) => Promise<BotRunDetail | null>;
  onCancelRun: (runId: string) => Promise<void>;
  onResolveInbox: (
    id: string,
    resolution: { action: string; feedback?: string; payload?: Record<string, unknown> },
  ) => Promise<void>;
  onInspectXRay: (runId: string) => void;
  onSwitchToDag: () => void;
  onOpenConnectors?: () => void;
  onOpenSettings?: () => void;
  detailsOpen?: boolean;
  dirty?: boolean;
  onToggleDetails?: () => void;
  onAvatarStateChange?: (state: {
    mood: BotAvatarMood;
    expression: BotAvatarExpression | null;
  }) => void;
}

const BotChatPanelInner: React.FC<BotChatPanelProps> = ({
  active = true,
  paneActions,
  bot,
  runs,
  inbox,
  busy,
  onAddWorkflow,
  onSendMessage,
  onGetRunDetail,
  onCancelRun,
  onResolveInbox,
  onInspectXRay,
  onSwitchToDag,
  onOpenConnectors,
  onOpenSettings,
  detailsOpen = false,
  dirty = false,
  onToggleDetails,
  onAvatarStateChange,
}) => {
  useLocale();
  const [input, setInput] = useState('');
  const [sending, setSending] = useState(false);
  const [sendFailed, setSendFailed] = useState<string | null>(null);
  const [bufferedAfter, setBufferedAfter] = useState<string | null>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const composerRef = useRef<HTMLDivElement>(null);
  const composerDropTargetId = useId();
  const [attachments, setAttachments] = useState<FileAttachment[]>([]);
  const attachmentsRef = useRef<FileAttachment[]>([]);
  const [attachmentError, setAttachmentError] = useState('');
  const mountedRef = useRef(true);
  const rehydratingRef = useRef<Set<string>>(new Set());
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);
  const updateAttachments = useCallback((next: FileAttachment[]) => {
    attachmentsRef.current = next;
    setAttachments(next);
  }, []);
  const [optimistic, setOptimistic] = useState<OptimisticTurn[]>([]);
  const [detailsByRunId, setDetailsByRunId] = useState<Record<string, BotRunDetail>>({});
  const scrollEndRef = useRef<HTMLDivElement | null>(null);
  const loadedTerminalRef = useRef<Set<string>>(new Set());
  const optSeqRef = useRef(0);

  const botId = bot.id ?? '';
  const attachmentOwnerId = useMemo(
    () => (botId ? botAttachmentConversationId(botId) : undefined),
    [botId],
  );
  const confirmCtx = useContext(BotConfirmDockContext);
  const pane = useSubagentPane();
  const hasSideTabs = Boolean(pane && sideTabItems(pane.tabs).length > 0);
  const [sideWide, setSideWide] = useState(false);
  const effectiveSideWide = hasSideTabs && sideWide;
  const route = useBotDialogue(bot);
  const example = useChatExample(bot, route.selected?.id);
  const [quickMode, setQuickMode] = useState<'select' | 'run' | null>(null);
  const [thinking, setThinking] = useState(false);
  const orderedRuns = useMemo(
    () =>
      [...runs]
        .filter((r) => !botId || r.botId === botId)
        .sort((a, b) => a.startedAt - b.startedAt),
    [botId, runs],
  );
  useBrowserAssist({
    enabled: active,
    filter: (ev) =>
      Boolean(ev.runId) &&
      (orderedRuns.some((r) => r.id === ev.runId) ||
        (Boolean(botId) && ev.runId === `cli-${botId}`) ||
        (bot.name ? ev.actor === bot.name : false)),
  });
  const handleNeedRehydrate = useCallback(
    (runId: string) => {
      if (!runId || rehydratingRef.current.has(runId)) return;
      rehydratingRef.current.add(runId);
      void onGetRunDetail(runId)
        .then((detail) => {
          if (!mountedRef.current || !detail) return;
          setDetailsByRunId((prev) => ({ ...prev, [runId]: detail }));
        })
        .catch(() => {
          /* ignore background rehydrate failure */
        })
        .finally(() => {
          rehydratingRef.current.delete(runId);
        });
    },
    [onGetRunDetail],
  );
  const liveStreams = useBotRunStream(botId, orderedRuns, detailsByRunId, handleNeedRehydrate);

  const columnMessages = useMemo<ConvMessage[]>(() => {
    const out: ConvMessage[] = [];
    for (const run of orderedRuns) {
      const detail = detailsByRunId[run.id];
      const liveState = liveStreams[run.id];
      const isRunning = run.status === 'running' || run.status === 'queued';
      const isWaiting = run.status === 'waiting_approval';
      const trace =
        isRunning || isWaiting
          ? buildLiveRunTrace(bot, detail, liveState)
          : buildSettledRunTrace(bot, detail);
      if (!trace.length) continue;
      const text = isRunning ? (liveState?.text ?? '') : extractRunReplyText(run, detail);
      out.push({
        id: run.id,
        role: 'assistant',
        text,
        at: run.startedAt,
        trace,
      });
    }
    return out;
  }, [bot, detailsByRunId, liveStreams, orderedRuns]);

  const timeline = useMemo(
    () =>
      [
        ...orderedRuns.map((run) => ({ time: run.startedAt, run })),
        ...route.dialogue.map((turn) => ({ time: turn.createdAt, turn })),
      ].sort((a, b) => a.time - b.time),
    [orderedRuns, route.dialogue],
  );

  // 清理已出现在 runs 中的乐观消息
  const pendingOptimistic = useMemo(() => {
    const knownRunIds = new Set(orderedRuns.map((r) => r.id));
    return optimistic.filter((o) => !o.runId || !knownRunIds.has(o.runId));
  }, [optimistic, orderedRuns]);

  // 自动拉取每个运行的检查点详情，运行中每 4s 兜底轮询更新（实时流已走 WS bot.runStream，后台暂停 + 防并发重入）
  useEffect(() => {
    let alive = true;
    let inflight = false;
    const liveIds = new Set(orderedRuns.map((r) => r.id));
    for (const id of loadedTerminalRef.current) {
      if (!liveIds.has(id)) loadedTerminalRef.current.delete(id);
    }

    const fetchMissingOrActive = async () => {
      if (inflight || (typeof document !== 'undefined' && document.hidden)) return;
      const targets = orderedRuns.filter((r) => {
        const active =
          r.status === 'queued' || r.status === 'running' || r.status === 'waiting_approval';
        if (active) return true;
        return !loadedTerminalRef.current.has(r.id);
      });
      if (targets.length === 0) {
        await Promise.resolve();
        if (!alive) return;
        setDetailsByRunId((prev) => {
          let hasStale = false;
          for (const id of Object.keys(prev)) {
            if (!liveIds.has(id)) {
              hasStale = true;
              break;
            }
          }
          if (!hasStale) return prev;
          const next: Record<string, BotRunDetail> = {};
          for (const id of Object.keys(prev)) {
            if (liveIds.has(id)) next[id] = prev[id]!;
          }
          return next;
        });
        return;
      }
      inflight = true;
      try {
        const updates: Record<string, BotRunDetail> = {};
        const newlyLoadedTerminal: Array<{ id: string; detail: BotRunDetail }> = [];
        let hasUpdate = false;
        for (const r of targets.slice(-8)) {
          if (!alive) break;
          try {
            const detail = await onGetRunDetail(r.id);
            if (!alive) break;
            if (!detail) continue;
            updates[r.id] = detail;
            hasUpdate = true;
            const terminal =
              detail.run.status !== 'queued' &&
              detail.run.status !== 'running' &&
              detail.run.status !== 'waiting_approval';
            if (terminal) {
              newlyLoadedTerminal.push({ id: r.id, detail });
            }
          } catch {
            /* ignore background poll failure */
          }
        }
        if (alive && hasUpdate) {
          for (const item of newlyLoadedTerminal) {
            loadedTerminalRef.current.add(item.id);
            if (botId) {
              const preview = extractRunPreviewText(item.detail.run, item.detail);
              if (preview) writeBotPreview(botId, preview);
            }
          }
          setDetailsByRunId((prev) => {
            const next: Record<string, BotRunDetail> = {};
            for (const id of Object.keys(prev)) {
              if (liveIds.has(id)) next[id] = prev[id]!;
            }
            return { ...next, ...updates };
          });
        }
      } finally {
        inflight = false;
      }
    };

    const onVisible = () => {
      if (!document.hidden) void fetchMissingOrActive();
    };
    if (typeof document !== 'undefined') {
      document.addEventListener('visibilitychange', onVisible);
    }
    void fetchMissingOrActive();
    const hasActive = orderedRuns.some(
      (r) => r.status === 'queued' || r.status === 'running' || r.status === 'waiting_approval',
    );
    if (!hasActive) {
      return () => {
        alive = false;
        if (typeof document !== 'undefined') {
          document.removeEventListener('visibilitychange', onVisible);
        }
      };
    }
    const timer = setInterval(() => {
      void fetchMissingOrActive();
    }, 4000);
    return () => {
      alive = false;
      if (typeof document !== 'undefined') {
        document.removeEventListener('visibilitychange', onVisible);
      }
      clearInterval(timer);
    };
  }, [botId, onGetRunDetail, orderedRuns]);

  useEffect(() => {
    scrollEndRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [orderedRuns.length, pendingOptimistic.length, route.dialogue.length, example.preview]);

  const latestId = orderedRuns[orderedRuns.length - 1]?.id ?? '';
  const buffered = bufferedAfter === latestId;
  const fillDraft = (rawText: string) => {
    setSendFailed(null);
    const { text: bodyText, files } = splitFileAttachments(rawText);
    setInput(bodyText);
    if (files.length > 0) {
      updateAttachments(files);
      setAttachmentError('');
    }
    inputRef.current?.focus();
  };

  const appendAttachments = useCallback(
    (incoming: FileAttachment[]) => {
      if (!incoming.length) return;
      const merged = mergeFilesList(attachmentsRef.current, incoming);
      updateAttachments(merged.files);
      setAttachmentError(merged.error);
    },
    [updateAttachments],
  );

  const takeFiles = useCallback(
    (list: File[]) => {
      if (!list.length || sending || !bot.enabled) return false;
      void processOtherFiles(list, setAttachmentError).then(appendAttachments);
      return true;
    },
    [appendAttachments, bot.enabled, sending],
  );

  const takeHostFiles = useCallback(
    async (list: HostDroppedFile[]) => {
      if (
        !active ||
        sending ||
        !bot.enabled ||
        composerRef.current?.closest('[hidden], [inert], [aria-hidden="true"]')
      ) {
        return;
      }
      const files = list.filter((file) => !file.isDir);
      if (!files.length) return;
      const processed = await processHostDroppedFiles(files, setAttachmentError);
      const imageAttachments = processed.images.length
        ? await processOtherFiles(processed.images, setAttachmentError)
        : [];
      appendAttachments([...processed.files, ...imageAttachments]);
    },
    [active, appendAttachments, bot.enabled, sending],
  );

  const dragOver = useDragDrop(takeFiles, takeHostFiles, composerRef, composerDropTargetId);

  const sendText = async (suggestion?: { message: string; workflowId: string }) => {
    const trimmed = (suggestion?.message ?? input).trim();
    if ((!trimmed && !suggestion && !attachments.length) || sending || busy || !bot.enabled) return;
    const workflowId = suggestion?.workflowId ?? route.selected?.id;
    if (
      !suggestion &&
      !attachments.length &&
      route.routing &&
      route.mode !== 'chat' &&
      isExampleRequest(trimmed)
    ) {
      setSendFailed(null);
      setInput('');
      void example.show();
      return;
    }
    example.close();
    setSending(true);
    setSendFailed(null);
    setBufferedAfter(null);
    let localId = '';
    try {
      const prepared = attachments.length
        ? await persistComposerAttachments(botAttachmentConversationId(botId), attachments, [])
        : { files: attachments, images: [], imageNote: '' };
      const message = joinFileAttachments(trimmed, prepared.files);
      const displayText =
        trimmed ||
        prepared.files.map((file) => file.name).join(', ') ||
        t(
          'ui.bots.route-run',
          route.tasks.find((task) => task.id === suggestion?.workflowId)?.name ?? bot.name,
        );
      setThinking(route.routing && !workflowId);
      localId = `opt_${++optSeqRef.current}`;
      setOptimistic((prev) => [...prev, { localId, text: message, startedAt: Date.now() }]);
      if (route.routing && !workflowId) {
        const turn = await route.chat(message);
        setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
        setInput('');
        updateAttachments([]);
        writeBotPreview(botId, turn.reply);
        return;
      }
      const created = workflowId
        ? await onSendMessage(message, workflowId)
        : await onSendMessage(message);
      if (!created?.id) {
        setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
        if (['batch', 'reactive'].includes(bot.schedulePolicy.mode)) {
          setBufferedAfter(latestId);
          setInput('');
          updateAttachments([]);
        } else {
          setSendFailed('');
        }
        return;
      }
      setInput('');
      updateAttachments([]);
      if (botId) writeBotPreview(botId, displayText);
      setOptimistic((prev) =>
        prev.map((item) => (item.localId === localId ? { ...item, runId: created.id } : item)),
      );
    } catch (error) {
      setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
      setSendFailed(error instanceof Error ? error.message : String(error));
      inputRef.current?.focus();
    } finally {
      setThinking(false);
      setSending(false);
    }
  };

  const selectMode = (mode: string) => {
    example.close();
    route.setMode(mode);
    inputRef.current?.focus();
  };
  const runQuick = (id?: string) => {
    if (!bot.enabled || busy || sending || !route.routing) return;
    const task = id
      ? route.tasks.find((w) => w.id === id)
      : (route.selected ?? (route.tasks.length === 1 ? route.tasks[0] : undefined));
    if (!task) {
      setQuickMode('run');
      return;
    }
    setQuickMode(null);
    inputRef.current?.focus();
    void sendText({ message: input, workflowId: task.id });
  };
  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
    if (e.key !== 'Enter') return;
    if (route.routing && (e.ctrlKey || e.metaKey)) {
      e.preventDefault();
      e.stopPropagation();
      if (e.repeat || sending || busy || !bot.enabled) return;
      if (e.shiftKey) runQuick();
      else setQuickMode('select');
      return;
    }
    if (!e.shiftKey) {
      e.preventDefault();
      if (!e.repeat) void sendText();
    }
  };

  const inboxByRunId = useMemo(() => {
    const map = new Map<string, BotHITLInboxItem>();
    for (const item of inbox) map.set(item.runId, item);
    return map;
  }, [inbox]);

  const avatarState = deriveTimelineAvatarState({
    botId: botId || bot.name,
    enabled: bot.enabled,
    runs: orderedRuns,
    last: timeline[timeline.length - 1],
    liveStreams,
    detailsByRunId,
    nodes: bot.playbook.nodes,
    isSending: sending || thinking || pendingOptimistic.length > 0,
    hasDraft: Boolean(input.trim() || attachments.length > 0),
    extractReply: extractRunReplyText,
    extractTrigger: extractTriggerMessage,
    isRawTriggerOutput,
  });
  const avatarMood = avatarState.mood;
  const exprSig = avatarState.expression
    ? `${avatarState.expression.key}:${avatarState.expression.action}`
    : '';
  useEffect(() => {
    onAvatarStateChange?.(avatarState);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [onAvatarStateChange, avatarMood, exprSig]);

  const starterPrompts = [
    String(t('ui.bots.chat-quick-prompt-1')),
    route.routing ? t('ui.bots.chat-show-example') : t('ui.bots.chat-quick-prompt-2'),
  ];

  const isEmpty = timeline.length === 0 && pendingOptimistic.length === 0 && !example.preview;
  const emptyDescription = bot.description?.trim();

  return (
    <MinimalOpenProvider>
      <div
        className={styles.layout}
        data-has-side={hasSideTabs || undefined}
        data-side-wide={effectiveSideWide ? 'true' : undefined}
        data-testid="bot-chat-layout"
      >
        <div className={styles.root} data-empty={isEmpty || undefined} data-testid="bot-chat-panel">
          <div className={styles.scrollArea}>
            {isEmpty ? (
              <div className={styles.emptyHero}>
                <BotAvatar
                  seed={botId || bot.name}
                  icon={bot.icon}
                  size="lg"
                  pointerFollow
                  mood={avatarMood}
                />
                <h2 className={styles.emptyTitle}>{t('ui.bots.chat-empty-title', bot.name)}</h2>
                {emptyDescription && <p className={styles.emptyDesc}>{emptyDescription}</p>}
                {bot.enabled && !buffered && (
                  <div className={styles.quickStarters}>
                    {starterPrompts.map((prompt) => (
                      <button
                        key={prompt}
                        type="button"
                        className={styles.starterChip}
                        disabled={sending || busy || (!!input && !starterPrompts.includes(input))}
                        onClick={() =>
                          route.routing && prompt === starterPrompts[1]
                            ? void example.show()
                            : fillDraft(prompt)
                        }
                      >
                        <Icon icon={IconSparkles} size={13} />
                        <span>{prompt}</span>
                      </button>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              <div className={styles.thread}>
                {timeline.map((item) => {
                  if ('turn' in item) {
                    const { turn } = item;
                    const task = route.tasks.find((w) => w.id === turn.workflowId);
                    return (
                      <div key={turn.id} className={styles.turn}>
                        <BotUserMessage text={turn.message} conversationId={attachmentOwnerId} />
                        <div className={styles.botRow}>
                          <div className={styles.botReply}>
                            <div className={styles.botMarkdown}>
                              <Markdown text={turn.reply} settled />
                            </div>
                            {task &&
                              route.mode === 'auto' &&
                              !pendingOptimistic.length &&
                              !buffered &&
                              bot.enabled &&
                              item === timeline[timeline.length - 1] && (
                                <div>
                                  <Button
                                    size="sm"
                                    variant="secondary"
                                    disabled={!!input || sending || busy}
                                    onClick={() =>
                                      void sendText({ message: turn.message, workflowId: task.id })
                                    }
                                  >
                                    <Icon icon={IconPlayerPlay} size={14} />
                                    {t('ui.bots.route-run', task.name)}
                                  </Button>
                                </div>
                              )}
                          </div>
                        </div>
                      </div>
                    );
                  }
                  const { run } = item;
                  const detail = detailsByRunId[run.id];
                  const liveState = liveStreams[run.id];
                  const userPrompt = extractTriggerMessage(run.triggerPayload);
                  const replyText = extractRunReplyText(run, detail);
                  const isRunning = run.status === 'running' || run.status === 'queued';
                  const isWaiting = run.status === 'waiting_approval';
                  const isFailed = isUnsuccessfulRun(run);
                  const hitlItem = inboxByRunId.get(run.id);
                  const totalMs =
                    detail?.checkpoints.reduce((acc, cp) => acc + (cp.durationMs || 0), 0) ?? 0;
                  const settledTrace = buildSettledRunTrace(bot, detail);
                  const liveTrace = buildLiveRunTrace(bot, detail, liveState);
                  const liveText = liveState?.text ?? '';
                  const liveThinking = liveState?.thinking;
                  const effectiveStartedAt = resolveActiveRunStartedAt(run, detail);

                  return (
                    <div
                      key={run.id}
                      className={styles.turn}
                      data-testid={`bot-chat-turn-${run.id}`}
                    >
                      {userPrompt && (
                        <BotUserMessage text={userPrompt} conversationId={attachmentOwnerId} />
                      )}

                      <div className={styles.botRow}>
                        <div className={styles.botReply}>
                          {isRunning ? (
                            <BotRunningBody
                              run={run}
                              startedAt={effectiveStartedAt}
                              text={liveText}
                              trace={liveTrace}
                              thinking={liveThinking}
                              onCancel={() => void onCancelRun(run.id)}
                            />
                          ) : isWaiting ? (
                            (() => {
                              const waitingReply =
                                hitlItem?.targetAction === 'hitl_gate' ? '' : replyText;
                              return (
                                <>
                                  {(liveTrace.length > 0 || Boolean(waitingReply)) && (
                                    <div className={waitingReply ? styles.botMarkdown : undefined}>
                                      <AssistantBody
                                        text={waitingReply}
                                        trace={liveTrace}
                                        live={false}
                                        durationMs={totalMs || undefined}
                                        minimalStateKey={run.id}
                                      />
                                    </div>
                                  )}
                                  {hitlItem ? (
                                    <InboxPanel
                                      items={[hitlItem]}
                                      inlineReply={replyText}
                                      onResolve={onResolveInbox}
                                    />
                                  ) : (
                                    <div className={styles.approvalBox} role="status">
                                      {t('ui.bots.chat-waiting-approval')}
                                    </div>
                                  )}
                                </>
                              );
                            })()
                          ) : isFailed ? (
                            <>
                              {settledTrace.length > 0 && (
                                <AssistantBody
                                  text=""
                                  trace={settledTrace}
                                  live={false}
                                  endedAt={run.finishedAt ?? undefined}
                                  durationMs={totalMs || undefined}
                                  minimalStateKey={run.id}
                                />
                              )}
                              <div className={styles.errorBox}>
                                {replyText ? (
                                  <BotFailure
                                    message={replyText}
                                    onOpenConnectors={onOpenConnectors}
                                    onOpenSettings={onOpenSettings}
                                    onSwitchToDag={onSwitchToDag}
                                  />
                                ) : run.status === 'cancelled' ? (
                                  t('ui.bots.chat-cancelled')
                                ) : (
                                  t('ui.bots.chat-run-failed')
                                )}
                              </div>
                              <div className={styles.metaFooter}>
                                <div className={styles.inlineActions}>
                                  {userPrompt && run.triggerKind === 'manual' && bot.enabled && (
                                    <Button
                                      size="sm"
                                      variant="ghost"
                                      disabled={!!input || sending || busy}
                                      onClick={() => fillDraft(userPrompt)}
                                    >
                                      <Icon icon={IconRefresh} size={13} />
                                      {t('ui.bots.chat-edit-retry')}
                                    </Button>
                                  )}
                                  <Button size="sm" variant="ghost" onClick={onSwitchToDag}>
                                    {t('ui.bots.open-studio')}
                                  </Button>
                                </div>
                              </div>
                            </>
                          ) : (
                            <>
                              <div className={styles.botMarkdown}>
                                <AssistantBody
                                  text={
                                    replyText ||
                                    (isTriggerOnlyDetail(
                                      detail,
                                      bot.playbook.nodes,
                                      isRawTriggerOutput,
                                    )
                                      ? t('ui.bots.chat-empty-trigger-only')
                                      : t('ui.bots.chat-empty-output'))
                                  }
                                  trace={settledTrace}
                                  live={false}
                                  endedAt={run.finishedAt ?? undefined}
                                  durationMs={totalMs || undefined}
                                  minimalStateKey={run.id}
                                />
                              </div>
                              <div className={styles.metaFooter}>
                                {(() => {
                                  const workflowLabel =
                                    run.workflowId && run.workflowId !== 'primary'
                                      ? (bot.workflows?.find((w) => w.id === run.workflowId)
                                          ?.name ??
                                        run.workflowName ??
                                        '')
                                      : (bot.workflows?.length ?? 0) > 0
                                        ? bot.name
                                        : '';
                                  const runDurationMs =
                                    totalMs || computeRunDurationMs(run, detail?.checkpoints) || 0;
                                  const durText = formatDurationMs(runDurationMs);
                                  const tokInfo = resolveRunTokens(run, detail?.checkpoints);
                                  const tokText = tokInfo.estimated
                                    ? `~${tokInfo.tokens.toLocaleString()}`
                                    : tokInfo.tokens.toLocaleString();
                                  const nodeCount = detail?.checkpoints.length ?? 0;
                                  return (
                                    <>
                                      {workflowLabel && <span>{workflowLabel}</span>}
                                      <span>
                                        {nodeCount > 2
                                          ? t('ui.bots.chat-step-meta', nodeCount, durText, tokText)
                                          : t('ui.bots.chat-run-meta', durText, tokText)}
                                      </span>
                                    </>
                                  );
                                })()}
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  onClick={() => onInspectXRay(run.id)}
                                >
                                  {t('ui.bots.inspect-xray')}
                                </Button>
                              </div>
                            </>
                          )}
                        </div>
                      </div>
                    </div>
                  );
                })}

                {pendingOptimistic.map((opt) => (
                  <div key={opt.localId} className={styles.turn}>
                    <BotUserMessage text={opt.text} conversationId={attachmentOwnerId} />
                    <div className={styles.botRow}>
                      <div className={styles.botReply}>
                        <StatusLine
                          status={{
                            kind: thinking ? 'thinking' : 'first-token',
                            label: thinking
                              ? t('ui.bots.route-thinking')
                              : t('ui.bots.chat-running'),
                          }}
                          startedAt={opt.startedAt}
                        />
                      </div>
                    </div>
                  </div>
                ))}
                {example.preview && (
                  <div className={styles.botRow}>
                    <BotChatExample
                      example={example}
                      canFill={bot.enabled && !input && !sending && !busy}
                      review={
                        (route.selected ?? route.tasks[0])?.playbook.nodes.some(
                          (n) => n.type === 'hitl_gate',
                        ) ?? false
                      }
                      onFill={fillDraft}
                    />
                  </div>
                )}
                <div ref={scrollEndRef} />
              </div>
            )}
          </div>

          <div className={styles.composerWrap}>
            <div ref={confirmCtx?.setChatHost} className={styles.confirmDockSlot}>
              {!confirmCtx?.hosted && <DesktopConfirmDock />}
            </div>
            {!bot.enabled ? (
              <div className={styles.composerStatus} role="status">
                {t('ui.bots.chat-paused')}
                {onOpenSettings && (
                  <Button size="sm" variant="secondary" onClick={onOpenSettings}>
                    {t('ui.bots.bot-settings')}
                  </Button>
                )}
              </div>
            ) : sendFailed !== null ? (
              <div className={styles.composerStatus} role="alert">
                {t('ui.bots.chat-send-failed')}
                <BotRecovery
                  message={sendFailed}
                  onOpenConnectors={onOpenConnectors}
                  onOpenSettings={onOpenSettings}
                  onSwitchToDag={onSwitchToDag}
                />
              </div>
            ) : buffered ? (
              <div className={styles.composerStatus} role="status">
                {t('ui.bots.chat-buffered')}
              </div>
            ) : null}
            {bot.enabled && (route.routing || onAddWorkflow) && (
              <div className={styles.routeBar}>
                {route.routing && (
                  <Select
                    size="sm"
                    variant="ghost"
                    className={styles.modeSelect}
                    aria-label={t('ui.bots.route-label')}
                    value={route.mode}
                    disabled={sending || busy}
                    onChange={(e) => selectMode(e.target.value)}
                    options={[
                      { value: 'auto', label: t('ui.bots.route-auto') },
                      { value: 'chat', label: t('ui.bots.route-chat') },
                      ...route.tasks.map((w) => ({ value: w.id, label: w.name })),
                    ]}
                  />
                )}
                {route.routing && (
                  <Button
                    size="sm"
                    variant="ghost"
                    aria-keyshortcuts="Control+Shift+Enter Meta+Shift+Enter"
                    disabled={sending || busy}
                    onClick={() => runQuick()}
                    data-testid="bot-quick-run"
                  >
                    <Icon icon={IconPlayerPlay} size={14} />
                    {t('ui.bots.quick-run')}
                  </Button>
                )}
                {route.routing && !isEmpty && !example.preview && route.mode !== 'chat' && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={sending || busy}
                    onClick={() => void example.show()}
                  >
                    <Icon icon={IconSparkles} size={14} />
                    {t('ui.bots.chat-show-example')}
                  </Button>
                )}
                {onAddWorkflow && (
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={sending || busy}
                    onClick={onAddWorkflow}
                  >
                    <Icon icon={IconPlus} size={14} />
                    {t('ui.bots.route-add')}
                  </Button>
                )}
              </div>
            )}
            {quickMode && bot.enabled && route.routing && (
              <div
                className={styles.quickPicker}
                onKeyDownCapture={(e) => {
                  if (
                    e.nativeEvent.isComposing ||
                    e.keyCode === 229 ||
                    (e.key === 'Enter' && e.repeat)
                  )
                    e.stopPropagation();
                }}
                onBlur={(e) => {
                  if (!e.currentTarget.contains(e.relatedTarget)) setQuickMode(null);
                }}
              >
                <Select
                  inline
                  searchable
                  inlineMaxHeight={220}
                  data-testid="quick-workflows"
                  aria-label={t(
                    quickMode === 'select' ? 'ui.bots.route-label' : 'ui.bots.quick-run',
                  )}
                  value={quickMode === 'select' ? (route.selected?.id ?? '') : ''}
                  options={route.tasks.map((w) => ({
                    value: w.id,
                    label: quickMode === 'select' ? w.name : t('ui.bots.route-run', w.name),
                  }))}
                  onChange={(e) => {
                    if (sending || busy) return;
                    if (quickMode === 'select') selectMode(e.target.value);
                    else runQuick(e.target.value);
                  }}
                  onOpenChange={(open) => {
                    if (!open) {
                      setQuickMode(null);
                      inputRef.current?.focus();
                    }
                  }}
                />
              </div>
            )}
            <div
              ref={composerRef}
              className={styles.composerBox}
              data-file-drop-target=""
              data-nomi-composer-drop-target={composerDropTargetId}
              data-drop-active={dragOver ? 'true' : undefined}
            >
              <div className={styles.composerMain}>
                {attachments.length > 0 && (
                  <div className={styles.attachmentRow} data-testid="bot-chat-attachments">
                    {attachments.map((file) => (
                      <span className={styles.attachmentChip} key={file.id}>
                        <span className={styles.attachmentName}>{file.name}</span>
                        <button
                          type="button"
                          className={styles.attachmentRemove}
                          aria-label={t('ui.knowledge-local.remove-file', file.name)}
                          onClick={() =>
                            updateAttachments(
                              attachmentsRef.current.filter((item) => item.id !== file.id),
                            )
                          }
                        >
                          <Icon icon={IconX} size={12} />
                        </button>
                      </span>
                    ))}
                  </div>
                )}
                {attachmentError && (
                  <div className={styles.attachmentError} role="status">
                    {attachmentError}
                  </div>
                )}
                <textarea
                  ref={inputRef}
                  readOnly={sending}
                  aria-keyshortcuts={
                    route.routing
                      ? 'Control+Enter Meta+Enter Control+Shift+Enter Meta+Shift+Enter'
                      : undefined
                  }
                  className={styles.composerInput}
                  aria-label={t('ui.bots.chat-placeholder', bot.name)}
                  placeholder={
                    route.selected
                      ? t('ui.bots.chat-workflow-prompt')
                      : t('ui.bots.chat-placeholder', bot.name)
                  }
                  rows={1}
                  value={sending ? '' : input}
                  onChange={(e) => {
                    setInput(e.target.value);
                    setSendFailed(null);
                  }}
                  onKeyDown={handleKeyDown}
                  onPaste={(event) => {
                    const files = Array.from(event.clipboardData.files);
                    if (files.length && takeFiles(files)) event.preventDefault();
                  }}
                  data-testid="bot-chat-input"
                />
              </div>
              {(onToggleDetails || onOpenSettings) && (
                <Tooltip content={t('ui.bots.bot-settings')} placement="top">
                  <button
                    type="button"
                    className={styles.composerToolBtn}
                    aria-label={t('ui.bots.bot-settings')}
                    aria-expanded={detailsOpen}
                    data-active={detailsOpen || undefined}
                    data-testid="bot-details-toggle"
                    onClick={onToggleDetails ?? onOpenSettings}
                  >
                    <Icon icon={IconAdjustmentsHorizontal} size={16} />
                    {dirty && <span className={styles.composerDirtyDot} aria-hidden="true" />}
                  </button>
                </Tooltip>
              )}
              <IconButton
                size="md"
                variant="primary"
                className={styles.sendBtn}
                label={
                  route.selected
                    ? t('ui.bots.route-run', route.selected.name)
                    : t('ui.knowledge-local.send')
                }
                icon={<Icon icon={route.selected ? IconPlayerPlay : IconSend} size={16} />}
                disabled={!bot.enabled || (!input.trim() && !attachments.length) || sending || busy}
                onClick={() => void sendText()}
                data-testid="bot-chat-send"
              />
            </div>
          </div>
        </div>
        <BotSideDrawer
          active={active}
          columnMessages={columnMessages}
          paneActions={paneActions}
          wide={effectiveSideWide}
          onToggleWide={() => setSideWide((v) => !v)}
        />
      </div>
    </MinimalOpenProvider>
  );
};

export const BotChatPanel: React.FC<BotChatPanelProps> = (props) => (
  <ChangesUiProvider>
    <SubagentPaneProvider isolated scope={`bot-chat:${props.bot.id || 'draft'}`}>
      <SubagentOutboxProvider>
        <SessionDetailsProvider>
          <BotChatPanelInner {...props} />
        </SessionDetailsProvider>
      </SubagentOutboxProvider>
    </SubagentPaneProvider>
  </ChangesUiProvider>
);
