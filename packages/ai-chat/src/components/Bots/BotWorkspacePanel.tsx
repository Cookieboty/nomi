import { brand } from '@nomi-ai/types';
import { Button, t } from '@nomi-ai/ui';
import React from 'react';

import { BotHeaderBar, type BotTab } from './BotHeaderBar';
import { BotRunsPanel } from './BotRunsPanel';
import styles from './Bots.module.css';
import { DagEditor } from './DagEditor/DagEditor';
import type { BotRunDetail, BotSpec, PlaybookDAG, ValidationIssue } from './DagEditor/types';
import { DlqPanel } from './DlqPanel';
import { LedgerPanel } from './LedgerPanel';
import type { BotsDataController } from './useBotsData';

interface BotWorkspacePanelProps {
  draftBot: BotSpec | null;
  activeBot: BotSpec | null;
  effectiveBotId: string;
  displayedEnabled: boolean;
  botTab: BotTab;
  settingsOpen: boolean;
  busy: boolean;
  data: BotsDataController;
  botDlq: BotsDataController['dlq'];
  issues: ValidationIssue[];
  scopedRunDetail: BotRunDetail | null;
  onSelectTab: (tab: BotTab) => void;
  onToggleSettings: () => void;
  onUpdateDraft: (updater: (prev: BotSpec) => BotSpec) => void;
  onToggleEnabled: (enabled: boolean) => void;
  onScheduleValidate: (dag: PlaybookDAG, snapshot: BotSpec) => void;
  onCreateBlankBot: () => void;
  onOpenTemplates: () => void;
  onDeleteBot: (id: string) => Promise<void>;
  onClearDraft: (id: string) => void;
  onSetIssues: (issues: ValidationIssue[]) => void;
  onSetRunDetail: (detail: BotRunDetail | null) => void;
  onOpenHITL: () => void;
  runSafe: (fn: () => Promise<void>) => Promise<void>;
}

export const BotWorkspacePanel: React.FC<BotWorkspacePanelProps> = ({
  draftBot,
  activeBot,
  effectiveBotId,
  displayedEnabled,
  botTab,
  settingsOpen,
  busy,
  data,
  botDlq,
  issues,
  scopedRunDetail,
  onSelectTab,
  onToggleSettings,
  onUpdateDraft,
  onToggleEnabled,
  onScheduleValidate,
  onCreateBlankBot,
  onOpenTemplates,
  onDeleteBot,
  onClearDraft,
  onSetIssues,
  onSetRunDetail,
  onOpenHITL,
  runSafe,
}) => {
  if (!draftBot) {
    return (
      <div className={styles.content}>
        <div className={styles.card}>
          <strong>{t('ui.bots.welcome-title', brand.appName)}</strong>
          <div className={styles.muted}>{t('ui.bots.welcome-desc')}</div>
          <div className={styles.row}>
            <Button size="sm" variant="primary" disabled={busy} onClick={onCreateBlankBot}>
              {t('ui.bots.new-bot')}
            </Button>
            <Button size="sm" variant="secondary" onClick={onOpenTemplates}>
              {t('ui.bots.open-templates')}
            </Button>
          </div>
        </div>
      </div>
    );
  }

  return (
    <>
      <BotHeaderBar
        draftBot={draftBot}
        displayedEnabled={displayedEnabled}
        botTab={botTab}
        settingsOpen={settingsOpen}
        busy={busy}
        runsCount={data.runs.length}
        ledgerCount={data.ledger.length}
        dlqCount={botDlq.length}
        onSelectTab={onSelectTab}
        onToggleSettings={onToggleSettings}
        onUpdateDraft={onUpdateDraft}
        onToggleEnabled={onToggleEnabled}
        onDeleteBot={onDeleteBot}
      />

      {botTab === 'dag' && (
        <div className={styles.content}>
          <DagEditor
            botId={effectiveBotId}
            dag={draftBot.playbook}
            onChange={(next) => {
              onUpdateDraft((prev) => ({ ...prev, playbook: next }));
              onScheduleValidate(next, draftBot);
            }}
            validationIssues={issues}
            runDetail={scopedRunDetail}
            onExitXRay={() => onSetRunDetail(null)}
            onSave={() =>
              void runSafe(async () => {
                const toSave: BotSpec = {
                  ...draftBot,
                  enabled: activeBot?.enabled ?? draftBot.enabled,
                };
                const saved = await data.updateBot(toSave);
                if (saved?.id) onClearDraft(saved.id);
              })
            }
            onTestRun={() => {
              if (!draftBot.id) return;
              void runSafe(async () => {
                await data.triggerManual(draftBot.id!, {});
                onSelectTab('runs');
              });
            }}
            onGenerateFromPrompt={(prompt) =>
              runSafe(async () => {
                const compiled = await data.generateFromPrompt(prompt);
                if (compiled) {
                  onUpdateDraft((prev) => ({
                    ...prev,
                    playbook: compiled.bot.playbook,
                    triggers: compiled.bot.triggers,
                    schedulePolicy: compiled.bot.schedulePolicy,
                  }));
                  onSetIssues(compiled.validation.issues);
                }
              })
            }
            onOpenHITL={onOpenHITL}
            onReplayFromStep={(nodeId) => {
              if (!scopedRunDetail) return;
              void runSafe(async () => {
                const r = await data.replayFromStep(scopedRunDetail.run.id, nodeId);
                if (r) {
                  const detail = await data.getRunDetail(r.id);
                  if (detail) onSetRunDetail(detail);
                }
              });
            }}
          />
        </div>
      )}

      {botTab === 'runs' && (
        <BotRunsPanel
          runs={data.runs}
          busy={busy}
          onInspectXRay={(runId) =>
            void runSafe(async () => {
              const detail = await data.getRunDetail(runId);
              if (detail) {
                onSetRunDetail(detail);
                onSelectTab('dag');
              }
            })
          }
          onCancelRun={(runId) =>
            void runSafe(async () => {
              await data.cancelRun(runId);
            })
          }
        />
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
          <DlqPanel items={botDlq} onReplay={data.replayDlq} onDismiss={data.dismissDlq} />
        </div>
      )}
    </>
  );
};
