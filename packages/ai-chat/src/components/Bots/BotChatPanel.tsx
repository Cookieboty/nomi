import { Button, Icon, t, useLocale } from '@nomi-ai/ui';
import { IconPlayerPlay, IconRefresh, IconSparkles, IconXboxX } from '@tabler/icons-react';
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
import type { ConvMessage } from '../../types/conversation';
import { ENDPOINT_NAME, type EndpointKey } from '../../utils/endpointBadge';
import { sideTabItems } from '../../utils/sideTabs';
import { Markdown } from '../Conversation/Markdown';
import { AssistantBody } from '../Conversation/Messages';
import { MinimalOpenProvider } from '../Conversation/MinimalSteps';
import { StatusLine } from '../Conversation/StatusLine';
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
import { BotRunningBody, BotUserMessage, CopyIconAction } from './BotChatTurnRows';
import { BotComposer } from './BotComposer';
import { BotConfirmDockContext } from './BotConfirmDockContext';
import {
  extractRunPreviewText,
  extractRunReplyText,
  extractTriggerMessage,
  isRawTriggerOutput,
  isUnsuccessfulRun,
  readBotRuntime,
  writeBotPreview,
} from './botDefaults';
import { resolveReplayNodeId } from './BotQueuedDock';
import { BotFailure } from './BotRecovery';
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
import { buildLiveRunTrace, buildSettledRunTrace, useBotRunStream } from './useBotRunStream';

interface OptimisticTurn {
  localId: string;
  runId?: string;
  text: string;
  startedAt: number;
}

interface BotChatPanelProps {
  active?: boolean;
  paneActions?: SubagentPaneActions;
  bot: BotSpec;
  runs: BotRun[];
  inbox: BotHITLInboxItem[];
  busy: boolean;
  onAddWorkflow?: () => void;
  onSendMessage: (
    text: string,
    workflowId?: string,
    opts?: { steerRunId?: string },
  ) => Promise<BotRun | null>;
  onReplayFromStep?: (runId: string, nodeId: string) => Promise<BotRun | null>;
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
  onReplayFromStep,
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
  const inputLatestRef = useRef('');
  useEffect(() => {
    inputLatestRef.current = input;
  }, [input]);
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
  const botRuntime = useMemo(() => readBotRuntime(bot), [bot]);
  const botBackend: EndpointKey = botRuntime.kind === 'cli' ? botRuntime.cli : 'nomi';
  const botIdentity = useMemo(
    () => ({ backend: botBackend, label: ENDPOINT_NAME[botBackend] }),
    [botBackend],
  );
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
  const activeRuns = useMemo(
    () => orderedRuns.filter((r) => r.status === 'running' || r.status === 'queued'),
    [orderedRuns],
  );
  const liveBlockingRuns = useMemo(
    () => orderedRuns.filter((r) => r.status === 'running' || r.status === 'waiting_approval'),
    [orderedRuns],
  );
  const firstLiveIdx = useMemo(
    () => orderedRuns.findIndex((r) => r.status === 'running' || r.status === 'waiting_approval'),
    [orderedRuns],
  );
  const queuedDockRuns = useMemo(
    () =>
      firstLiveIdx < 0
        ? []
        : orderedRuns.filter(
            (r, idx) => idx > firstLiveIdx && r.status === 'queued' && r.triggerKind === 'manual',
          ),
    [firstLiveIdx, orderedRuns],
  );
  const queuedDockIds = useMemo(() => new Set(queuedDockRuns.map((r) => r.id)), [queuedDockRuns]);
  const steerableRun = useMemo(() => {
    for (let i = orderedRuns.length - 1; i >= 0; i--) {
      const r = orderedRuns[i]!;
      if (r.status === 'running' && r.triggerKind === 'manual' && !r.taintedFromExternal) {
        return r;
      }
    }
    return undefined;
  }, [orderedRuns]);
  const canSteer = Boolean(steerableRun && !route.routing && bot.enabled);
  const singleActiveRunId = activeRuns.length === 1 ? activeRuns[0]!.id : undefined;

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
        ...orderedRuns
          .filter((run) => !queuedDockIds.has(run.id))
          .map((run) => ({ time: run.startedAt, run })),
        ...route.dialogue.map((turn) => ({ time: turn.createdAt, turn })),
      ].sort((a, b) => a.time - b.time),
    [orderedRuns, queuedDockIds, route.dialogue],
  );

  const pendingOptimistic = useMemo(() => {
    const knownRunIds = new Set(orderedRuns.map((r) => r.id));
    return optimistic.filter((o) => !o.runId || !knownRunIds.has(o.runId));
  }, [optimistic, orderedRuns]);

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
        const isActive =
          r.status === 'queued' || r.status === 'running' || r.status === 'waiting_approval';
        if (isActive) return true;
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

  const sendText = async (
    suggestion?: { message: string; workflowId: string },
    mode?: { steer?: boolean },
  ) => {
    const rawDraft = suggestion?.message ?? input;
    const trimmed = rawDraft.trim();
    const prevAttachments = suggestion ? [] : attachmentsRef.current;
    if ((!trimmed && !suggestion && !prevAttachments.length) || busy || !bot.enabled) return;
    if (sending && !canSteer) return;
    const workflowId = suggestion?.workflowId ?? route.selected?.id;
    const shouldSteer =
      !suggestion &&
      Boolean(steerableRun && !route.routing) &&
      (mode?.steer !== undefined ? mode.steer : true);
    const steerRunId = shouldSteer ? steerableRun?.id : undefined;
    if (
      !suggestion &&
      !prevAttachments.length &&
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
    if (!suggestion) {
      setInput('');
      updateAttachments([]);
    }
    setSending(true);
    setSendFailed(null);
    setBufferedAfter(null);
    let localId = '';
    const restoreDraftIfEmpty = () => {
      if (!suggestion && !inputLatestRef.current && attachmentsRef.current.length === 0) {
        setInput(rawDraft);
        if (prevAttachments.length > 0) updateAttachments(prevAttachments);
      }
    };
    try {
      const prepared = prevAttachments.length
        ? await persistComposerAttachments(botAttachmentConversationId(botId), prevAttachments, [])
        : { files: prevAttachments, images: [], imageNote: '' };
      const message = joinFileAttachments(trimmed, prepared.files);
      const displayText =
        trimmed ||
        prepared.files.map((file) => file.name).join(', ') ||
        t(
          'ui.bots.route-run',
          route.tasks.find((task) => task.id === suggestion?.workflowId)?.name ?? bot.name,
        );
      setThinking(route.routing && !workflowId);
      if (!steerRunId) {
        localId = `opt_${++optSeqRef.current}`;
        setOptimistic((prev) => [...prev, { localId, text: message, startedAt: Date.now() }]);
      }
      if (route.routing && !workflowId) {
        const turn = await route.chat(message);
        setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
        writeBotPreview(botId, turn.reply);
        return;
      }
      const created = steerRunId
        ? await onSendMessage(message, workflowId, { steerRunId })
        : workflowId
          ? await onSendMessage(message, workflowId)
          : await onSendMessage(message);
      if (!created?.id) {
        if (localId) setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
        if (['batch', 'reactive'].includes(bot.schedulePolicy.mode)) {
          setBufferedAfter(latestId);
        } else {
          setSendFailed('');
          restoreDraftIfEmpty();
        }
        return;
      }
      if (steerRunId) {
        if (created.id !== steerRunId) {
          const fallbackLocalId = `opt_${++optSeqRef.current}`;
          setOptimistic((prev) => [
            ...prev,
            { localId: fallbackLocalId, runId: created.id, text: message, startedAt: Date.now() },
          ]);
        }
        return;
      }
      if (botId) writeBotPreview(botId, displayText);
      setOptimistic((prev) =>
        prev.map((item) => (item.localId === localId ? { ...item, runId: created.id } : item)),
      );
    } catch (error) {
      if (localId) setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
      restoreDraftIfEmpty();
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
    if (e.ctrlKey || e.metaKey) {
      e.preventDefault();
      e.stopPropagation();
      if (e.repeat || busy || !bot.enabled) return;
      if (route.routing) {
        if (sending) return;
        if (e.shiftKey) runQuick();
        else setQuickMode('select');
      } else if (canSteer) {
        void sendText(undefined, { steer: false });
      }
      return;
    }
    if (!e.shiftKey) {
      e.preventDefault();
      if (!e.repeat) void sendText(undefined, canSteer ? { steer: true } : undefined);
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
                        <BotUserMessage
                          text={turn.message}
                          conversationId={attachmentOwnerId}
                          at={turn.createdAt}
                          onEditRetry={
                            bot.enabled && !sending && !busy
                              ? () => fillDraft(turn.message)
                              : undefined
                          }
                        />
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
                            {turn.reply && (
                              <div className={styles.metaFooter}>
                                <span className={styles.metaSpacer} />
                                <CopyIconAction text={turn.reply} />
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
                        <BotUserMessage
                          text={userPrompt}
                          conversationId={attachmentOwnerId}
                          at={run.startedAt}
                          onEditRetry={
                            run.triggerKind === 'manual' && bot.enabled && !sending && !busy
                              ? () => fillDraft(userPrompt)
                              : undefined
                          }
                        />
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
                              backend={botBackend}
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
                                        backend={botBackend}
                                        identity={botIdentity}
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
                                  backend={botBackend}
                                  identity={botIdentity}
                                  endedAt={run.finishedAt ?? undefined}
                                  durationMs={totalMs || undefined}
                                  minimalStateKey={run.id}
                                />
                              )}
                              {run.status === 'cancelled' && !replyText ? (
                                <div className={styles.stoppedNote}>
                                  <Icon icon={IconXboxX} size={13} />
                                  <span>{t('ui.bots.chat-cancelled')}</span>
                                </div>
                              ) : (
                                <div className={styles.errorBox}>
                                  {replyText ? (
                                    <BotFailure
                                      message={replyText}
                                      onOpenConnectors={onOpenConnectors}
                                      onOpenSettings={onOpenSettings}
                                      onSwitchToDag={onSwitchToDag}
                                    />
                                  ) : (
                                    t('ui.bots.chat-run-failed')
                                  )}
                                </div>
                              )}
                              <div className={styles.metaFooter}>
                                <div className={styles.inlineActions}>
                                  {(() => {
                                    const replayNodeId =
                                      onReplayFromStep && bot.enabled
                                        ? resolveReplayNodeId(bot, detail)
                                        : undefined;
                                    return replayNodeId ? (
                                      <Button
                                        size="sm"
                                        variant="secondary"
                                        disabled={sending || busy}
                                        data-testid="bot-continue-run"
                                        onClick={() => void onReplayFromStep!(run.id, replayNodeId)}
                                      >
                                        <Icon icon={IconPlayerPlay} size={13} />
                                        {t('ui.providers-schedule.task-conv-send-followup')}
                                      </Button>
                                    ) : null;
                                  })()}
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
                                {replyText && (
                                  <>
                                    <span className={styles.metaSpacer} />
                                    <CopyIconAction text={replyText} />
                                  </>
                                )}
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
                                  backend={botBackend}
                                  identity={botIdentity}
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
                                <span className={styles.metaSpacer} />
                                {replyText && <CopyIconAction text={replyText} />}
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
                    <BotUserMessage
                      text={opt.text}
                      conversationId={attachmentOwnerId}
                      at={opt.startedAt}
                    />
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

          <BotComposer
            bot={bot}
            route={route}
            input={input}
            sending={sending}
            busy={busy}
            isEmpty={isEmpty}
            hasExamplePreview={Boolean(example.preview)}
            hasActiveRun={activeRuns.length > 0}
            canSteer={canSteer}
            singleActiveRunId={singleActiveRunId}
            queuedRuns={queuedDockRuns}
            canStopAndSend={liveBlockingRuns.length > 0}
            buffered={buffered}
            sendFailed={sendFailed}
            attachments={attachments}
            attachmentError={attachmentError}
            dragOver={dragOver}
            composerDropTargetId={composerDropTargetId}
            quickMode={quickMode}
            detailsOpen={detailsOpen}
            dirty={dirty}
            inputRef={inputRef}
            composerRef={composerRef}
            confirmSetChatHost={confirmCtx?.setChatHost}
            confirmHosted={confirmCtx?.hosted}
            onInputChange={(val) => {
              setInput(val);
              setSendFailed(null);
            }}
            onKeyDown={handleKeyDown}
            onTakeFiles={takeFiles}
            onRemoveAttachment={(id) =>
              updateAttachments(attachmentsRef.current.filter((item) => item.id !== id))
            }
            onSelectMode={selectMode}
            onRunQuick={runQuick}
            onShowExample={() => void example.show()}
            onAddWorkflow={onAddWorkflow}
            onQuickModeChange={setQuickMode}
            onSend={() => void sendText()}
            onInsert={() => void sendText(undefined, { steer: true })}
            onQueue={() => void sendText(undefined, { steer: false })}
            onWithdrawQueued={(run, text) => {
              fillDraft(text);
              void onCancelRun(run.id);
            }}
            onCancelQueued={(runId) => void onCancelRun(runId)}
            onStopAndSend={() => {
              for (const r of liveBlockingRuns) {
                void onCancelRun(r.id);
              }
            }}
            onCancelActiveRun={(runId) => void onCancelRun(runId)}
            onOpenConnectors={onOpenConnectors}
            onOpenSettings={onOpenSettings}
            onSwitchToDag={onSwitchToDag}
            onToggleDetails={onToggleDetails}
          />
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
