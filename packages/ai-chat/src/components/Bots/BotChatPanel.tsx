import { Button, Icon, IconButton, t, useLocale } from '@nomi-ai/ui';
import { IconRefresh, IconSend, IconSparkles, IconSquare } from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { BotAvatar } from './BotAvatar';
import styles from './BotChatPanel.module.css';
import {
  extractRunPreviewText,
  extractRunReplyText,
  extractTriggerMessage,
  writeBotPreview,
} from './botDefaults';
import type { BotHITLInboxItem, BotRun, BotRunDetail, BotSpec } from './DagEditor/types';

interface OptimisticTurn {
  localId: string;
  runId?: string;
  text: string;
  createdAt: number;
}

interface BotChatPanelProps {
  bot: BotSpec;
  runs: BotRun[];
  inbox: BotHITLInboxItem[];
  busy: boolean;
  onSendMessage: (text: string) => Promise<BotRun | null>;
  onGetRunDetail: (runId: string) => Promise<BotRunDetail | null>;
  onCancelRun: (runId: string) => Promise<void>;
  onResolveInbox: (
    id: string,
    resolution: { action: string; feedback?: string; payload?: Record<string, unknown> },
  ) => Promise<void>;
  onInspectXRay: (runId: string) => void;
  onSwitchToDag: () => void;
}

export const BotChatPanel: React.FC<BotChatPanelProps> = ({
  bot,
  runs,
  inbox,
  busy,
  onSendMessage,
  onGetRunDetail,
  onCancelRun,
  onResolveInbox,
  onInspectXRay,
  onSwitchToDag,
}) => {
  useLocale();
  const [input, setInput] = useState('');
  const [sending, setSending] = useState(false);
  const [optimistic, setOptimistic] = useState<OptimisticTurn[]>([]);
  const [detailsByRunId, setDetailsByRunId] = useState<Record<string, BotRunDetail>>({});
  const scrollEndRef = useRef<HTMLDivElement | null>(null);
  const loadedTerminalRef = useRef<Set<string>>(new Set());
  const optSeqRef = useRef(0);

  const botId = bot.id ?? '';
  const orderedRuns = useMemo(
    () =>
      [...runs]
        .filter((r) => !botId || r.botId === botId)
        .sort((a, b) => a.startedAt - b.startedAt),
    [botId, runs],
  );

  // 清理已出现在 runs 中的乐观消息
  const pendingOptimistic = useMemo(() => {
    const knownRunIds = new Set(orderedRuns.map((r) => r.id));
    return optimistic.filter((o) => !o.runId || !knownRunIds.has(o.runId));
  }, [optimistic, orderedRuns]);

  useEffect(() => {
    setOptimistic([]);
    loadedTerminalRef.current.clear();
  }, [botId]);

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
  }, [orderedRuns.length, pendingOptimistic.length]);

  const sendText = async (rawText: string) => {
    const trimmed = rawText.trim();
    if (!trimmed || sending || busy) return;
    setSending(true);
    setInput('');
    const localId = `opt_${++optSeqRef.current}`;
    setOptimistic((prev) => [...prev, { localId, text: trimmed, createdAt: 0 }]);
    if (botId) writeBotPreview(botId, trimmed);
    try {
      const created = await onSendMessage(trimmed);
      if (created?.id) {
        setOptimistic((prev) =>
          prev.map((item) => (item.localId === localId ? { ...item, runId: created.id } : item)),
        );
      }
    } finally {
      setSending(false);
    }
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === 'Enter' && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      void sendText(input);
    }
  };

  const inboxByRunId = useMemo(() => {
    const map = new Map<string, BotHITLInboxItem>();
    for (const item of inbox) map.set(item.runId, item);
    return map;
  }, [inbox]);

  const starterPrompts = [
    String(t('ui.bots.chat-quick-prompt-1')),
    String(t('ui.bots.chat-quick-prompt-2')),
  ];

  const isEmpty = orderedRuns.length === 0 && pendingOptimistic.length === 0;
  const emptyDescription = bot.description?.trim() || String(t('ui.bots.chat-empty-desc'));

  return (
    <div className={styles.root} data-empty={isEmpty || undefined} data-testid="bot-chat-panel">
      <div className={styles.scrollArea}>
        {isEmpty ? (
          <div className={styles.emptyHero}>
            <BotAvatar seed={botId || bot.name} icon={bot.icon} size="lg" />
            <h2 className={styles.emptyTitle}>{t('ui.bots.chat-empty-title', bot.name)}</h2>
            <p className={styles.emptyDesc}>{emptyDescription}</p>
            <div className={styles.quickStarters}>
              {starterPrompts.map((prompt) => (
                <button
                  key={prompt}
                  type="button"
                  className={styles.starterChip}
                  disabled={sending || busy}
                  onClick={() => void sendText(prompt)}
                >
                  <Icon icon={IconSparkles} size={13} />
                  <span>{prompt}</span>
                </button>
              ))}
            </div>
          </div>
        ) : (
          <div className={styles.thread}>
            {orderedRuns.map((run) => {
              const detail = detailsByRunId[run.id];
              const userPrompt = extractTriggerMessage(run.triggerPayload);
              const replyText = extractRunReplyText(run, detail);
              const isRunning = run.status === 'running' || run.status === 'queued';
              const isWaiting = run.status === 'waiting_approval';
              const isFailed = run.status === 'failed' || run.status === 'cancelled';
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
                        <div className={styles.approvalBox}>
                          <span>{hitlItem?.title || t('ui.bots.chat-waiting-approval')}</span>
                          {hitlItem && (
                            <div className={styles.inlineActions}>
                              <Button
                                size="sm"
                                variant="primary"
                                onClick={() =>
                                  void onResolveInbox(hitlItem.id, { action: 'approve' })
                                }
                              >
                                {t('ui.bots.action-approve')}
                              </Button>
                              <Button
                                size="sm"
                                variant="danger"
                                onClick={() =>
                                  void onResolveInbox(hitlItem.id, { action: 'abort' })
                                }
                              >
                                {t('ui.bots.action-abort')}
                              </Button>
                            </div>
                          )}
                        </div>
                      ) : isFailed ? (
                        <>
                          <div className={styles.errorBox}>
                            {replyText || run.error || run.status}
                          </div>
                          <div className={styles.metaFooter}>
                            <span>{run.status}</span>
                            <div className={styles.inlineActions}>
                              {userPrompt && (
                                <Button
                                  size="sm"
                                  variant="ghost"
                                  onClick={() => void sendText(userPrompt)}
                                >
                                  <Icon icon={IconRefresh} size={13} />
                                  {t('ui.bots.dlq-replay')}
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
                        <span>{t('ui.bots.chat-running')}</span>
                      </span>
                    </div>
                  </div>
                </div>
              </div>
            ))}
            <div ref={scrollEndRef} />
          </div>
        )}
      </div>

      <div className={styles.composerWrap}>
        <div className={styles.composerBox}>
          <textarea
            className={styles.composerInput}
            aria-label={t('ui.bots.chat-placeholder', bot.name)}
            placeholder={t('ui.bots.chat-placeholder', bot.name)}
            rows={1}
            value={input}
            onChange={(e) => setInput(e.target.value)}
            onKeyDown={handleKeyDown}
            data-testid="bot-chat-input"
          />
          <IconButton
            size="md"
            variant="primary"
            className={styles.sendBtn}
            label={t('ui.knowledge-local.send')}
            icon={<Icon icon={IconSend} size={16} />}
            disabled={!input.trim() || sending || busy}
            onClick={() => void sendText(input)}
            data-testid="bot-chat-send"
          />
        </div>
      </div>
    </div>
  );
};
