import { Button, Icon, IconButton, Select, t, useLocale } from '@nomi-ai/ui';
import {
  IconPlayerPlay,
  IconPlus,
  IconRefresh,
  IconSend,
  IconSparkles,
  IconSquare,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { BotAvatar } from './BotAvatar';
import { BotChatExample, isExampleRequest, useChatExample } from './BotChatExample';
import styles from './BotChatPanel.module.css';
import {
  extractRunPreviewText,
  extractRunReplyText,
  extractTriggerMessage,
  isUnsuccessfulRun,
  writeBotPreview,
} from './botDefaults';
import { BotFailure, BotRecovery } from './BotRecovery';
import type { BotHITLInboxItem, BotRun, BotRunDetail, BotSpec } from './DagEditor/types';
import { InboxPanel } from './InboxPanel';
import { useBotDialogue } from './useBotDialogue';

interface OptimisticTurn {
  localId: string;
  runId?: string;
  text: string;
}

interface BotChatPanelProps {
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
}

export const BotChatPanel: React.FC<BotChatPanelProps> = ({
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
}) => {
  useLocale();
  const [input, setInput] = useState('');
  const [sending, setSending] = useState(false);
  const [sendFailed, setSendFailed] = useState<string | null>(null);
  const [bufferedAfter, setBufferedAfter] = useState<string | null>(null);
  const inputRef = useRef<HTMLTextAreaElement>(null);
  const [optimistic, setOptimistic] = useState<OptimisticTurn[]>([]);
  const [detailsByRunId, setDetailsByRunId] = useState<Record<string, BotRunDetail>>({});
  const scrollEndRef = useRef<HTMLDivElement | null>(null);
  const loadedTerminalRef = useRef<Set<string>>(new Set());
  const optSeqRef = useRef(0);

  const botId = bot.id ?? '';
  const route = useBotDialogue(bot);
  const example = useChatExample(bot, route.selected?.id);
  const [thinking, setThinking] = useState(false);
  const orderedRuns = useMemo(
    () =>
      [...runs]
        .filter((r) => !botId || r.botId === botId)
        .sort((a, b) => a.startedAt - b.startedAt),
    [botId, runs],
  );

  const timeline = [
    ...orderedRuns.map((run) => ({ time: run.startedAt, run })),
    ...route.dialogue.map((turn) => ({ time: turn.createdAt, turn })),
  ].sort((a, b) => a.time - b.time);

  // 清理已出现在 runs 中的乐观消息
  const pendingOptimistic = useMemo(() => {
    const knownRunIds = new Set(orderedRuns.map((r) => r.id));
    return optimistic.filter((o) => !o.runId || !knownRunIds.has(o.runId));
  }, [optimistic, orderedRuns]);

  // 自动拉取每个运行的检查点详情，运行中每 1.5s 轮询更新
  useEffect(() => {
    let alive = true;
    const fetchMissingOrActive = async () => {
      const targets = orderedRuns.filter((r) => {
        const active =
          r.status === 'queued' || r.status === 'running' || r.status === 'waiting_approval';
        if (active) return true;
        return !loadedTerminalRef.current.has(r.id);
      });
      if (targets.length === 0) return;
      for (const r of targets.slice(-8)) {
        try {
          const detail = await onGetRunDetail(r.id);
          if (!alive || !detail) continue;
          setDetailsByRunId((prev) => ({ ...prev, [r.id]: detail }));
          const terminal =
            detail.run.status !== 'queued' &&
            detail.run.status !== 'running' &&
            detail.run.status !== 'waiting_approval';
          if (terminal) {
            loadedTerminalRef.current.add(r.id);
            if (botId) {
              const preview = extractRunPreviewText(detail.run, detail);
              if (preview) writeBotPreview(botId, preview);
            }
          }
        } catch {
          /* ignore background poll failure */
        }
      }
    };

    void fetchMissingOrActive();
    const hasActive = orderedRuns.some(
      (r) => r.status === 'queued' || r.status === 'running' || r.status === 'waiting_approval',
    );
    if (!hasActive)
      return () => {
        alive = false;
      };
    const timer = setInterval(() => {
      void fetchMissingOrActive();
    }, 1500);
    return () => {
      alive = false;
      clearInterval(timer);
    };
  }, [botId, onGetRunDetail, orderedRuns]);

  useEffect(() => {
    scrollEndRef.current?.scrollIntoView({ behavior: 'smooth', block: 'end' });
  }, [orderedRuns.length, pendingOptimistic.length, route.dialogue.length, example.preview]);

  const latestId = orderedRuns[orderedRuns.length - 1]?.id ?? '';
  const buffered = bufferedAfter === latestId;
  const fillDraft = (text: string) => {
    setSendFailed(null);
    setInput(text);
    inputRef.current?.focus();
  };

  const sendText = async (suggestion?: { message: string; workflowId: string }) => {
    const trimmed = (suggestion?.message ?? input).trim();
    if (!trimmed || sending || busy || !bot.enabled) return;
    const workflowId = suggestion?.workflowId ?? route.selected?.id;
    if (!suggestion && route.routing && route.mode !== 'chat' && isExampleRequest(trimmed)) {
      setSendFailed(null);
      setInput('');
      void example.show();
      return;
    }
    example.close();
    setThinking(route.routing && !workflowId);
    setSending(true);
    setSendFailed(null);
    setBufferedAfter(null);
    const localId = `opt_${++optSeqRef.current}`;
    setOptimistic((prev) => [...prev, { localId, text: trimmed }]);
    try {
      if (route.routing && !workflowId) {
        const turn = await route.chat(trimmed);
        setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
        setInput('');
        writeBotPreview(botId, turn.reply);
        return;
      }
      const created = workflowId
        ? await onSendMessage(trimmed, workflowId)
        : await onSendMessage(trimmed);
      if (!created?.id) {
        setOptimistic((prev) => prev.filter((item) => item.localId !== localId));
        if (['batch', 'reactive'].includes(bot.schedulePolicy.mode)) {
          setBufferedAfter(latestId);
          setInput('');
        } else {
          setSendFailed('');
        }
        return;
      }
      setInput('');
      if (botId) writeBotPreview(botId, trimmed);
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

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      void sendText();
    }
  };

  const inboxByRunId = useMemo(() => {
    const map = new Map<string, BotHITLInboxItem>();
    for (const item of inbox) map.set(item.runId, item);
    return map;
  }, [inbox]);

  const starterPrompts = [
    String(t('ui.bots.chat-quick-prompt-1')),
    route.routing ? t('ui.bots.chat-show-example') : t('ui.bots.chat-quick-prompt-2'),
  ];

  const isEmpty = timeline.length === 0 && pendingOptimistic.length === 0 && !example.preview;
  const emptyDescription = bot.description?.trim();

  return (
    <div className={styles.root} data-empty={isEmpty || undefined} data-testid="bot-chat-panel">
      <div className={styles.scrollArea}>
        {isEmpty ? (
          <div className={styles.emptyHero}>
            <BotAvatar seed={botId || bot.name} icon={bot.icon} size="lg" />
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
                    <div className={styles.userRow}>
                      <div className={styles.userBubble}>{turn.message}</div>
                    </div>
                    <div className={styles.botRow}>
                      <BotAvatar seed={botId || bot.name} icon={bot.icon} size="sm" />
                      <div className={styles.botReply}>
                        <div className={styles.botText}>{turn.reply}</div>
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
              const userPrompt = extractTriggerMessage(run.triggerPayload);
              const replyText = extractRunReplyText(run, detail);
              const isRunning = run.status === 'running' || run.status === 'queued';
              const isWaiting = run.status === 'waiting_approval';
              const isFailed = isUnsuccessfulRun(run);
              const hitlItem = inboxByRunId.get(run.id);
              const totalMs =
                detail?.checkpoints.reduce((acc, cp) => acc + (cp.durationMs || 0), 0) ?? 0;

              return (
                <div key={run.id} className={styles.turn} data-testid={`bot-chat-turn-${run.id}`}>
                  {userPrompt && (
                    <div className={styles.userRow}>
                      <div className={styles.userBubble}>{userPrompt}</div>
                    </div>
                  )}

                  <div className={styles.botRow}>
                    <BotAvatar
                      seed={botId || bot.name}
                      icon={bot.icon}
                      size="sm"
                      badge={isRunning ? 'running' : isWaiting ? 'pending' : 'none'}
                    />
                    <div className={styles.botReply}>
                      {isRunning ? (
                        <div className={styles.statusRow}>
                          <span className={styles.runningLeft}>
                            <span className={styles.pulseDot} aria-hidden="true" />
                            <span>{t('ui.bots.chat-running')}</span>
                          </span>
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => void onCancelRun(run.id)}
                          >
                            <Icon icon={IconSquare} size={13} />
                            {t('ui.bots.cancel-run')}
                          </Button>
                        </div>
                      ) : isWaiting ? (
                        hitlItem ? (
                          <InboxPanel
                            items={[hitlItem]}
                            inlineReply={replyText}
                            onResolve={onResolveInbox}
                          />
                        ) : (
                          <div className={styles.approvalBox} role="status">
                            {t('ui.bots.chat-waiting-approval')}
                          </div>
                        )
                      ) : isFailed ? (
                        <>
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
                          <div className={styles.botText}>
                            {replyText || t('ui.bots.chat-empty-output')}
                          </div>
                          <div className={styles.metaFooter}>
                            {run.workflowName && <span>{run.workflowName}</span>}
                            <span>
                              {t(
                                'ui.bots.chat-step-meta',
                                detail?.checkpoints.length ?? 0,
                                totalMs,
                                run.usage?.totalTokens ?? 0,
                              )}
                            </span>
                            <Button size="sm" variant="ghost" onClick={() => onInspectXRay(run.id)}>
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
                <div className={styles.userRow}>
                  <div className={styles.userBubble}>{opt.text}</div>
                </div>
                <div className={styles.botRow}>
                  <BotAvatar seed={botId || bot.name} icon={bot.icon} size="sm" badge="running" />
                  <div className={styles.botReply}>
                    <div className={styles.statusRow}>
                      <span className={styles.runningLeft}>
                        <span className={styles.pulseDot} aria-hidden="true" />
                        <span>
                          {thinking ? t('ui.bots.route-thinking') : t('ui.bots.chat-running')}
                        </span>
                      </span>
                    </div>
                  </div>
                </div>
              </div>
            ))}
            {example.preview && (
              <div className={styles.botRow}>
                <BotAvatar seed={botId || bot.name} icon={bot.icon} size="sm" />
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
                onChange={(e) => {
                  example.close();
                  route.setMode(e.target.value);
                  inputRef.current?.focus();
                }}
                options={[
                  { value: 'auto', label: t('ui.bots.route-auto') },
                  { value: 'chat', label: t('ui.bots.route-chat') },
                  ...route.tasks.map((w) => ({ value: w.id, label: w.name })),
                ]}
              />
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
              <Button size="sm" variant="ghost" disabled={sending || busy} onClick={onAddWorkflow}>
                <Icon icon={IconPlus} size={14} />
                {t('ui.bots.route-add')}
              </Button>
            )}
          </div>
        )}
        <div className={styles.composerBox}>
          <textarea
            ref={inputRef}
            readOnly={sending}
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
            data-testid="bot-chat-input"
          />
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
            disabled={!bot.enabled || !input.trim() || sending || busy}
            onClick={() => void sendText()}
            data-testid="bot-chat-send"
          />
        </div>
      </div>
    </div>
  );
};
