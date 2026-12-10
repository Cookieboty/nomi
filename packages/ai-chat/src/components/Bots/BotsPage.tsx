import { brand } from '@nomi-ai/types';
import { t, useLocale } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import { BlackboardPanel } from './BlackboardPanel';
import styles from './Bots.module.css';
import { ConnectorsPanel } from './ConnectorsPanel';
import { DagEditor } from './DagEditor/DagEditor';
import type { BotRunDetail, BotSpec, PlaybookDAG, ValidationIssue } from './DagEditor/types';
import { DlqPanel } from './DlqPanel';
import { InboxPanel } from './InboxPanel';
import { LedgerPanel } from './LedgerPanel';
import { TemplateGalleryModal } from './TemplateGalleryModal';
import { useBotsData, type BotsDataController } from './useBotsData';

type GlobalView = 'bot' | 'inbox' | 'blackboards' | 'connectors';
type BotTab = 'dag' | 'runs' | 'ledger' | 'dlq';

const EMPTY_DAG: PlaybookDAG = {
  schemaVersion: 1,
  nodes: [{ id: 'n_trigger', type: 'trigger', label: 'Trigger', position: { x: 80, y: 140 } }],
  edges: [],
};

export const BotsPage: React.FC<{
  active?: boolean;
  onBack?: () => void;
  controller?: BotsDataController;
}> = ({ active = true, onBack, controller }) => {
  useLocale();
  const [selectedBotId, setSelectedBotId] = useState('');
  const [selectedBoardId, setSelectedBoardId] = useState('');
  const [globalView, setGlobalView] = useState<GlobalView>('bot');
  const [botTab, setBotTab] = useState<BotTab>('dag');
  const [tplOpen, setTplOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);

  const internalData = useBotsData(active && !controller, selectedBotId, selectedBoardId);
  const data = controller ?? internalData;

  const activeBot = useMemo(() => {
    if (selectedBotId) {
      return data.bots.find((b) => b.id === selectedBotId) ?? data.bots[0] ?? null;
    }
    return data.bots[0] ?? null;
  }, [data.bots, selectedBotId]);

  const effectiveBotId = activeBot?.id ?? '';
  const effectiveBoardId = useMemo(() => {
    if (selectedBoardId && data.boards.some((b) => b.id === selectedBoardId)) {
      return selectedBoardId;
    }
    return data.boards[0]?.id ?? '';
  }, [data.boards, selectedBoardId]);

  const [draftByBot, setDraftByBot] = useState<Record<string, BotSpec>>({});
  const [issues, setIssues] = useState<ValidationIssue[]>([]);
  const [runDetail, setRunDetail] = useState<BotRunDetail | null>(null);
  const [actionErr, setActionErr] = useState<string>('');
  const [busy, setBusy] = useState(false);

  const valTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const valSeqRef = useRef(0);

  // Clear X-Ray overlay & validation banner when switching Bots.
  useEffect(() => {
    valSeqRef.current += 1;
    setRunDetail(null);
    setIssues([]);
    if (valTimerRef.current) {
      clearTimeout(valTimerRef.current);
      valTimerRef.current = null;
    }
  }, [effectiveBotId]);

  useEffect(() => {
    return () => {
      valSeqRef.current += 1;
      if (valTimerRef.current) clearTimeout(valTimerRef.current);
    };
  }, []);

  const draftBot = useMemo(() => {
    if (!activeBot) return null;
    return draftByBot[effectiveBotId] ?? activeBot;
  }, [activeBot, draftByBot, effectiveBotId]);

  const activeBotRef = useRef(activeBot);
  activeBotRef.current = activeBot;

  const updateDraftBot = useCallback(
    (updater: (prev: BotSpec) => BotSpec) => {
      if (!effectiveBotId) return;
      setDraftByBot((prev) => {
        const cur = prev[effectiveBotId] ?? activeBotRef.current;
        if (!cur) return prev;
        return { ...prev, [effectiveBotId]: updater(cur) };
      });
    },
    [effectiveBotId],
  );

  const scheduleValidate = useCallback(
    (dag: PlaybookDAG, botSnapshot: BotSpec) => {
      if (valTimerRef.current) clearTimeout(valTimerRef.current);
      const seq = ++valSeqRef.current;
      valTimerRef.current = setTimeout(() => {
        void data
          .validateDag(dag, botSnapshot.budget, botSnapshot.capabilities)
          .then((res) => {
            if (seq === valSeqRef.current) setIssues(res.issues);
          })
          .catch((err: unknown) => {
            if (seq === valSeqRef.current) {
              setActionErr(err instanceof Error ? err.message : String(err));
            }
          });
      }, 250);
    },
    [data],
  );

  const botDlq = useMemo(
    () => data.dlq.filter((d) => !effectiveBotId || d.botId === effectiveBotId),
    [data.dlq, effectiveBotId],
  );

  const scopedRunDetail = runDetail && runDetail.run.botId === effectiveBotId ? runDetail : null;

  const runSafe = async (fn: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setActionErr('');
    try {
      await fn();
    } catch (err) {
      setActionErr(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const handleCreateBlankBot = () =>
    runSafe(async () => {
      const created = await data.createBot({
        name: `Bot ${data.bots.length + 1}`,
        enabled: true,
        triggers: [{ id: 'tr1', kind: 'manual', enabled: true }],
        schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
        playbook: EMPTY_DAG,
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
      });
      if (created?.id) {
        setSelectedBotId(created.id);
        setGlobalView('bot');
        setBotTab('dag');
      }
    });

  const bannerErr = actionErr || data.error || '';

  return (
    <div className={styles.page} data-testid="bots-page">
      <aside className={styles.aside}>
        <div className={styles.asideHeader}>
          <span className={styles.asideTitle}>{t('ui.bots.nav-title')}</span>
          {onBack && (
            <button type="button" className={styles.btn} onClick={onBack}>
              {t('ui.bots.back-to-chat')}
            </button>
          )}
        </div>

        <div className={styles.globalNav}>
          <button
            type="button"
            className={`${styles.navBtn} ${globalView === 'inbox' ? styles.navBtnActive : ''}`}
            onClick={() => setGlobalView('inbox')}
          >
            <span>{t('ui.bots.global-inbox')}</span>
            {data.inbox.length > 0 && (
              <span className={styles.badgeAlert}>{data.inbox.length}</span>
            )}
          </button>
          <button
            type="button"
            className={`${styles.navBtn} ${globalView === 'blackboards' ? styles.navBtnActive : ''}`}
            onClick={() => setGlobalView('blackboards')}
          >
            <span>{t('ui.bots.global-blackboards')}</span>
            <span className={styles.badgeNeutral}>{data.boards.length}</span>
          </button>
          <button
            type="button"
            className={`${styles.navBtn} ${globalView === 'connectors' ? styles.navBtnActive : ''}`}
            onClick={() => setGlobalView('connectors')}
          >
            <span>{t('ui.bots.global-connectors')}</span>
            <span className={styles.badgeNeutral}>{data.connectors.length}</span>
          </button>
        </div>

        <div className={styles.rowBetween}>
          <button
            type="button"
            disabled={busy}
            className={`${styles.btn} ${styles.btnPrimary}`}
            onClick={() => void handleCreateBlankBot()}
          >
            + {t('ui.bots.new-bot')}
          </button>
          <button type="button" className={styles.btn} onClick={() => setTplOpen(true)}>
            {t('ui.bots.open-templates')}
          </button>
        </div>

        <div className={styles.botList}>
          {data.bots.length === 0 ? (
            <div className={styles.muted}>{t('ui.bots.empty-bots')}</div>
          ) : (
            data.bots.map((b) => (
              <button
                key={b.id || b.name}
                type="button"
                className={`${styles.botRow} ${globalView === 'bot' && b.id === effectiveBotId ? styles.botRowActive : ''}`}
                onClick={() => {
                  if (b.id) {
                    setSelectedBotId(b.id);
                    setGlobalView('bot');
                  }
                }}
              >
                <span className={styles.botName}>{b.name}</span>
                <span className={styles.badgeNeutral}>{b.schedulePolicy.mode}</span>
              </button>
            ))
          )}
        </div>
      </aside>

      <section className={styles.main}>
        {bannerErr && (
          <div className={styles.errorBanner} role="alert">
            <span>{bannerErr}</span>
            <button
              type="button"
              className={styles.btn}
              onClick={() => {
                setActionErr('');
                data.clearError?.();
              }}
            >
              {t('ui.providers-schedule.close')}
            </button>
          </div>
        )}

        {data.loopAlert && (
          <div className={styles.warningBanner} role="status">
            <span>{data.loopAlert}</span>
            <button type="button" className={styles.btn} onClick={() => data.clearLoopAlert?.()}>
              {t('ui.providers-schedule.close')}
            </button>
          </div>
        )}

        {globalView === 'inbox' && (
          <div className={styles.content}>
            <InboxPanel items={data.inbox} onResolve={data.resolveInbox} />
          </div>
        )}

        {globalView === 'blackboards' && (
          <div className={styles.content}>
            <BlackboardPanel
              boards={data.boards}
              activeBoardId={effectiveBoardId}
              entries={data.boardEntries}
              leases={data.boardLeases}
              revisions={data.boardRevisions}
              onSelectBoard={(bid) => {
                setSelectedBoardId(bid);
                if (controller || bid === effectiveBoardId) {
                  void data.loadBoardScope(bid);
                }
              }}
              onCreateBoard={data.createBoard}
              onUpdateBoard={data.updateBoard}
              onDeleteBoard={async (id) => {
                await data.deleteBoard(id);
                if (id === selectedBoardId || id === effectiveBoardId) {
                  setSelectedBoardId('');
                }
              }}
              onPutEntry={data.putBoardEntry}
              onDeleteEntry={data.deleteBoardEntry}
              onReleaseLease={data.releaseBoardLease}
            />
          </div>
        )}

        {globalView === 'connectors' && (
          <div className={styles.content}>
            <ConnectorsPanel
              connectors={data.connectors}
              webhookStatus={data.webhookStatus}
              onCreate={data.createConnector}
              onUpdate={data.updateConnector}
              onDelete={data.deleteConnector}
              onTest={data.testConnector}
              onSetTunnelBaseUrl={data.setTunnelBaseUrl}
              onRotateWebhookSecret={data.rotateWebhookSecret}
            />
          </div>
        )}

        {globalView === 'bot' && (
          <>
            {!draftBot ? (
              <div className={styles.content}>
                <div className={styles.card}>
                  <strong>{t('ui.bots.welcome-title', brand.appName)}</strong>
                  <div className={styles.muted}>{t('ui.bots.welcome-desc')}</div>
                  <div className={styles.row}>
                    <button
                      type="button"
                      disabled={busy}
                      className={`${styles.btn} ${styles.btnPrimary}`}
                      onClick={() => void handleCreateBlankBot()}
                    >
                      {t('ui.bots.new-bot')}
                    </button>
                    <button type="button" className={styles.btn} onClick={() => setTplOpen(true)}>
                      {t('ui.bots.open-templates')}
                    </button>
                  </div>
                </div>
              </div>
            ) : (
              <>
                <div className={styles.topbar}>
                  <div className={styles.tabs}>
                    <button
                      type="button"
                      className={`${styles.tab} ${botTab === 'dag' ? styles.tabActive : ''}`}
                      onClick={() => setBotTab('dag')}
                    >
                      {t('ui.bots.tab-dag')}
                    </button>
                    <button
                      type="button"
                      className={`${styles.tab} ${botTab === 'runs' ? styles.tabActive : ''}`}
                      onClick={() => setBotTab('runs')}
                    >
                      {t('ui.bots.tab-runs')} ({data.runs.length})
                    </button>
                    <button
                      type="button"
                      className={`${styles.tab} ${botTab === 'ledger' ? styles.tabActive : ''}`}
                      onClick={() => setBotTab('ledger')}
                    >
                      {t('ui.bots.tab-ledger')} ({data.ledger.length})
                    </button>
                    <button
                      type="button"
                      className={`${styles.tab} ${botTab === 'dlq' ? styles.tabActive : ''}`}
                      onClick={() => setBotTab('dlq')}
                    >
                      {t('ui.bots.tab-dlq')} ({botDlq.length})
                    </button>
                  </div>

                  <div className={styles.row}>
                    <button
                      type="button"
                      className={styles.btn}
                      onClick={() => setSettingsOpen((v) => !v)}
                    >
                      {t('ui.bots.bot-settings')}
                    </button>
                    <select
                      aria-label={t('ui.bots.schedule-mode')}
                      className={styles.select}
                      value={draftBot.schedulePolicy.mode}
                      onChange={(e) =>
                        updateDraftBot((prev) => ({
                          ...prev,
                          schedulePolicy: { ...prev.schedulePolicy, mode: e.target.value },
                        }))
                      }
                    >
                      <option value="serial">serial</option>
                      <option value="concurrent">concurrent</option>
                      <option value="batch">batch</option>
                      <option value="reactive">reactive</option>
                    </select>
                    <label className={styles.muted}>
                      <input
                        type="checkbox"
                        checked={draftBot.enabled}
                        onChange={(e) => {
                          const enabledVal = e.target.checked;
                          const targetBotId = draftBot.id;
                          updateDraftBot((prev) => ({ ...prev, enabled: enabledVal }));
                          if (targetBotId) {
                            void data
                              .setBotEnabled(targetBotId, enabledVal)
                              .catch((err: unknown) => {
                                setDraftByBot((prev) => {
                                  const cur = prev[targetBotId];
                                  if (!cur || cur.enabled !== enabledVal) return prev;
                                  return {
                                    ...prev,
                                    [targetBotId]: { ...cur, enabled: !enabledVal },
                                  };
                                });
                                setActionErr(err instanceof Error ? err.message : String(err));
                              });
                          }
                        }}
                      />{' '}
                      {t('ui.bots.bot-enabled')}
                    </label>
                    {draftBot.id && (
                      <button
                        type="button"
                        disabled={busy}
                        className={`${styles.btn} ${styles.btnDanger}`}
                        onClick={() => {
                          const targetId = draftBot.id;
                          const targetName = draftBot.name;
                          if (!targetId) return;
                          void (async () => {
                            if (
                              !(await confirmDialog({
                                message: t('ui.bots.confirm-delete-bot', targetName),
                                danger: true,
                              }))
                            ) {
                              return;
                            }
                            await runSafe(async () => {
                              await data.deleteBot(targetId);
                              setSelectedBotId('');
                            });
                          })();
                        }}
                      >
                        {t('ui.bots.delete-action')}
                      </button>
                    )}
                  </div>
                </div>

                {settingsOpen && (
                  <div className={styles.settingsBar}>
                    <input
                      aria-label={t('ui.bots.bot-name')}
                      className={styles.input}
                      placeholder={t('ui.bots.bot-name')}
                      value={draftBot.name}
                      onChange={(e) =>
                        updateDraftBot((prev) => ({ ...prev, name: e.target.value }))
                      }
                    />
                    <input
                      aria-label={t('ui.bots.bot-description')}
                      className={styles.input}
                      placeholder={t('ui.bots.bot-description')}
                      value={draftBot.description ?? ''}
                      onChange={(e) =>
                        updateDraftBot((prev) => ({ ...prev, description: e.target.value }))
                      }
                    />
                    {draftBot.schedulePolicy.mode === 'concurrent' && (
                      <input
                        aria-label={t('ui.bots.schedule-concurrency')}
                        className={styles.input}
                        type="number"
                        min={1}
                        max={16}
                        value={draftBot.schedulePolicy.maxConcurrency ?? 3}
                        onChange={(e) =>
                          updateDraftBot((prev) => ({
                            ...prev,
                            schedulePolicy: {
                              ...prev.schedulePolicy,
                              maxConcurrency: Math.max(
                                1,
                                Math.min(16, Number(e.target.value) || 1),
                              ),
                            },
                          }))
                        }
                      />
                    )}
                    {draftBot.schedulePolicy.mode === 'batch' && (
                      <>
                        <input
                          aria-label={t('ui.bots.schedule-batch-max')}
                          className={styles.input}
                          type="number"
                          min={1}
                          value={draftBot.schedulePolicy.batchMaxItems ?? 20}
                          onChange={(e) =>
                            updateDraftBot((prev) => ({
                              ...prev,
                              schedulePolicy: {
                                ...prev.schedulePolicy,
                                batchMaxItems: Math.max(1, Number(e.target.value) || 1),
                              },
                            }))
                          }
                        />
                        <input
                          aria-label={t('ui.bots.schedule-batch-window')}
                          className={styles.input}
                          type="number"
                          min={100}
                          value={draftBot.schedulePolicy.batchWindowMs ?? 5000}
                          onChange={(e) =>
                            updateDraftBot((prev) => ({
                              ...prev,
                              schedulePolicy: {
                                ...prev.schedulePolicy,
                                batchWindowMs: Math.max(100, Number(e.target.value) || 1000),
                              },
                            }))
                          }
                        />
                      </>
                    )}
                    {draftBot.schedulePolicy.mode === 'reactive' && (
                      <input
                        aria-label={t('ui.bots.schedule-debounce')}
                        className={styles.input}
                        type="number"
                        min={0}
                        value={draftBot.schedulePolicy.debounceMs ?? 200}
                        onChange={(e) =>
                          updateDraftBot((prev) => ({
                            ...prev,
                            schedulePolicy: {
                              ...prev.schedulePolicy,
                              debounceMs: Math.max(0, Number(e.target.value) || 0),
                            },
                          }))
                        }
                      />
                    )}
                    <input
                      aria-label={t('ui.bots.budget-max-steps')}
                      className={styles.input}
                      type="number"
                      min={1}
                      value={draftBot.budget.maxStepsPerRun ?? 30}
                      onChange={(e) =>
                        updateDraftBot((prev) => ({
                          ...prev,
                          budget: {
                            ...prev.budget,
                            maxStepsPerRun: Math.max(1, Number(e.target.value) || 1),
                          },
                        }))
                      }
                    />
                    <input
                      aria-label={t('ui.bots.budget-max-hops')}
                      className={styles.input}
                      type="number"
                      min={1}
                      value={draftBot.budget.maxHops ?? 5}
                      onChange={(e) =>
                        updateDraftBot((prev) => ({
                          ...prev,
                          budget: {
                            ...prev.budget,
                            maxHops: Math.max(1, Number(e.target.value) || 1),
                          },
                        }))
                      }
                    />
                    <span className={styles.muted}>
                      {t('ui.bots.triggers-config')}:{' '}
                      {draftBot.triggers.map((tr) => tr.kind).join(', ') || 'manual'}
                    </span>
                  </div>
                )}

                {botTab === 'dag' && (
                  <div className={styles.content}>
                    <DagEditor
                      botId={effectiveBotId}
                      dag={draftBot.playbook}
                      onChange={(next) => {
                        updateDraftBot((prev) => ({ ...prev, playbook: next }));
                        scheduleValidate(next, draftBot);
                      }}
                      validationIssues={issues}
                      runDetail={scopedRunDetail}
                      onExitXRay={() => setRunDetail(null)}
                      onSave={() =>
                        void runSafe(async () => {
                          const saved = await data.updateBot(draftBot);
                          if (saved?.id) {
                            setDraftByBot((prev) => {
                              const next = { ...prev };
                              delete next[saved.id!];
                              return next;
                            });
                          }
                        })
                      }
                      onTestRun={() => {
                        if (!draftBot.id) return;
                        void runSafe(async () => {
                          await data.triggerManual(draftBot.id!, {});
                          setBotTab('runs');
                        });
                      }}
                      onGenerateFromPrompt={(prompt) =>
                        runSafe(async () => {
                          const compiled = await data.generateFromPrompt(prompt);
                          if (compiled) {
                            updateDraftBot((prev) => ({
                              ...prev,
                              playbook: compiled.bot.playbook,
                              triggers: compiled.bot.triggers,
                              schedulePolicy: compiled.bot.schedulePolicy,
                            }));
                            setIssues(compiled.validation.issues);
                          }
                        })
                      }
                      onOpenHITL={() => setGlobalView('inbox')}
                      onReplayFromStep={(nodeId) => {
                        if (!scopedRunDetail) return;
                        void runSafe(async () => {
                          const r = await data.replayFromStep(scopedRunDetail.run.id, nodeId);
                          if (r) {
                            const detail = await data.getRunDetail(r.id);
                            if (detail) setRunDetail(detail);
                          }
                        });
                      }}
                    />
                  </div>
                )}

                {botTab === 'runs' && (
                  <div className={styles.content}>
                    <div className={styles.card}>
                      <strong>{t('ui.bots.runs-history')}</strong>
                      {data.runs.length === 0 ? (
                        <div className={styles.muted}>{t('ui.bots.empty-runs')}</div>
                      ) : (
                        <table className={styles.table}>
                          <thead>
                            <tr>
                              <th>{t('ui.bots.col-id')}</th>
                              <th>{t('ui.cli-monitor.status')}</th>
                              <th>{t('ui.bots.node-trigger')}</th>
                              <th>{t('ui.bots.xray-tokens')}</th>
                              <th>{t('ui.foundation.action')}</th>
                            </tr>
                          </thead>
                          <tbody>
                            {data.runs.map((r) => (
                              <tr key={r.id}>
                                <td>{r.id.slice(0, 8)}</td>
                                <td>{r.status}</td>
                                <td>{r.triggerKind}</td>
                                <td>{r.usage?.totalTokens ?? 0}</td>
                                <td>
                                  <div className={styles.row}>
                                    <button
                                      type="button"
                                      disabled={busy}
                                      className={styles.btn}
                                      onClick={() =>
                                        void runSafe(async () => {
                                          const detail = await data.getRunDetail(r.id);
                                          if (detail) {
                                            setRunDetail(detail);
                                            setBotTab('dag');
                                          }
                                        })
                                      }
                                    >
                                      {t('ui.bots.inspect-xray')}
                                    </button>
                                    {(r.status === 'running' || r.status === 'queued') && (
                                      <button
                                        type="button"
                                        disabled={busy}
                                        className={`${styles.btn} ${styles.btnDanger}`}
                                        onClick={() =>
                                          void runSafe(async () => {
                                            await data.cancelRun(r.id);
                                          })
                                        }
                                      >
                                        {t('ui.bots.cancel-run')}
                                      </button>
                                    )}
                                  </div>
                                </td>
                              </tr>
                            ))}
                          </tbody>
                        </table>
                      )}
                    </div>
                  </div>
                )}

                {botTab === 'ledger' && (
                  <div className={styles.content}>
                    <LedgerPanel
                      botId={effectiveBotId}
                      records={data.ledger}
                      onUpsert={data.upsertLedger}
                      onDelete={data.deleteLedger}
                    />
                  </div>
                )}

                {botTab === 'dlq' && (
                  <div className={styles.content}>
                    <DlqPanel
                      items={botDlq}
                      onReplay={data.replayDlq}
                      onDismiss={data.dismissDlq}
                    />
                  </div>
                )}
              </>
            )}
          </>
        )}
      </section>

      <TemplateGalleryModal
        open={tplOpen}
        templates={data.templates}
        onClose={() => setTplOpen(false)}
        onInstantiate={async (tplId) => {
          const created = await data.instantiateTemplate(tplId);
          if (created[0]?.id) {
            setSelectedBotId(created[0].id);
            setGlobalView('bot');
            setBotTab('dag');
          }
        }}
      />
    </div>
  );
};
