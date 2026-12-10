import { t } from '@nomi-ai/ui';
import React, { useMemo, useState } from 'react';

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
  nodes: [
    { id: 'n_trigger', type: 'trigger', label: 'Manual Trigger', position: { x: 80, y: 140 } },
  ],
  edges: [],
};

export const BotsPage: React.FC<{
  active?: boolean;
  onBack?: () => void;
  controller?: BotsDataController;
}> = ({ active = true, onBack, controller }) => {
  const [selectedBotId, setSelectedBotId] = useState('');
  const [selectedBoardId, setSelectedBoardId] = useState('');
  const [globalView, setGlobalView] = useState<GlobalView>('bot');
  const [botTab, setBotTab] = useState<BotTab>('dag');
  const [tplOpen, setTplOpen] = useState(false);

  const internalData = useBotsData(active && !controller, selectedBotId, selectedBoardId);
  const data = controller ?? internalData;

  const activeBot = useMemo(() => {
    if (selectedBotId) {
      return data.bots.find((b) => b.id === selectedBotId) ?? data.bots[0] ?? null;
    }
    return data.bots[0] ?? null;
  }, [data.bots, selectedBotId]);

  const effectiveBotId = activeBot?.id ?? '';
  const effectiveBoardId = selectedBoardId || data.boards[0]?.id || '';

  const [draftByBot, setDraftByBot] = useState<Record<string, BotSpec>>({});
  const [issues, setIssues] = useState<ValidationIssue[]>([]);
  const [runDetail, setRunDetail] = useState<BotRunDetail | null>(null);

  const draftBot = useMemo(() => {
    if (!activeBot) return null;
    return draftByBot[effectiveBotId] ?? activeBot;
  }, [activeBot, draftByBot, effectiveBotId]);

  const setDraftBot = (next: BotSpec | null) => {
    if (!next || !effectiveBotId) return;
    setDraftByBot((prev) => ({ ...prev, [effectiveBotId]: next }));
  };

  const botDlq = useMemo(
    () => data.dlq.filter((d) => !effectiveBotId || d.botId === effectiveBotId),
    [data.dlq, effectiveBotId],
  );

  const handleCreateBlankBot = async () => {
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
  };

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
              <div
                key={b.id || b.name}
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
              </div>
            ))
          )}
        </div>
      </aside>

      <section className={styles.main}>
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
                void data.loadBoardScope(bid);
              }}
              onCreateBoard={data.createBoard}
              onDeleteBoard={data.deleteBoard}
              onPutEntry={data.putBoardEntry}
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
                  <strong>{t('ui.bots.welcome-title')}</strong>
                  <div className={styles.muted}>{t('ui.bots.welcome-desc')}</div>
                  <div className={styles.row}>
                    <button
                      type="button"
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
                    <select
                      aria-label={t('ui.bots.schedule-mode')}
                      className={styles.select}
                      value={draftBot.schedulePolicy.mode}
                      onChange={(e) =>
                        setDraftBot({
                          ...draftBot,
                          schedulePolicy: { ...draftBot.schedulePolicy, mode: e.target.value },
                        })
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
                          if (draftBot.id) void data.setBotEnabled(draftBot.id, e.target.checked);
                          setDraftBot({ ...draftBot, enabled: e.target.checked });
                        }}
                      />{' '}
                      {t('ui.bots.bot-enabled')}
                    </label>
                    {draftBot.id && (
                      <button
                        type="button"
                        className={`${styles.btn} ${styles.btnDanger}`}
                        onClick={async () => {
                          if (!draftBot.id) return;
                          if (
                            !(await confirmDialog({
                              message: t('ui.bots.confirm-delete-bot', draftBot.name),
                              danger: true,
                            }))
                          ) {
                            return;
                          }
                          await data.deleteBot(draftBot.id);
                          setSelectedBotId('');
                        }}
                      >
                        {t('ui.bots.delete-action')}
                      </button>
                    )}
                  </div>
                </div>

                {botTab === 'dag' && (
                  <div className={styles.content}>
                    <DagEditor
                      dag={draftBot.playbook}
                      onChange={async (next) => {
                        setDraftBot({ ...draftBot, playbook: next });
                        const val = await data.validateDag(next);
                        setIssues(val.issues);
                      }}
                      validationIssues={issues}
                      runDetail={runDetail}
                      onSave={async () => {
                        const saved = await data.updateBot(draftBot);
                        if (saved?.id) {
                          setDraftByBot((prev) => {
                            const next = { ...prev };
                            delete next[saved.id!];
                            return next;
                          });
                        }
                      }}
                      onTestRun={() => {
                        if (draftBot.id) {
                          void data.triggerManual(draftBot.id, {});
                          setBotTab('runs');
                        }
                      }}
                      onGenerateFromPrompt={async (prompt) => {
                        const compiled = await data.generateFromPrompt(prompt);
                        if (compiled) {
                          setDraftBot({
                            ...draftBot,
                            playbook: compiled.bot.playbook,
                            triggers: compiled.bot.triggers,
                            schedulePolicy: compiled.bot.schedulePolicy,
                          });
                          setIssues(compiled.validation.issues);
                        }
                      }}
                      onOpenHITL={() => setGlobalView('inbox')}
                      onReplayFromStep={async (nodeId) => {
                        if (!runDetail) return;
                        const r = await data.replayFromStep(runDetail.run.id, nodeId);
                        if (r) {
                          const detail = await data.getRunDetail(r.id);
                          if (detail) setRunDetail(detail);
                        }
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
                              <th>ID</th>
                              <th>Status</th>
                              <th>Trigger</th>
                              <th>Tokens</th>
                              <th>Actions</th>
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
                                      className={styles.btn}
                                      onClick={async () => {
                                        const detail = await data.getRunDetail(r.id);
                                        if (detail) {
                                          setRunDetail(detail);
                                          setBotTab('dag');
                                        }
                                      }}
                                    >
                                      {t('ui.bots.inspect-xray')}
                                    </button>
                                    {(r.status === 'running' || r.status === 'queued') && (
                                      <button
                                        type="button"
                                        className={`${styles.btn} ${styles.btnDanger}`}
                                        onClick={() => void data.cancelRun(r.id)}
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
