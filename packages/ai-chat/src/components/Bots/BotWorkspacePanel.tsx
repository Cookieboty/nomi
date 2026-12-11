import { brand } from '@nomi-ai/types';
import { Button, EmptyState, Icon, t } from '@nomi-ai/ui';
import { IconPlus, IconRobot } from '@tabler/icons-react';
import React, { useState } from 'react';

import { BotChatPanel } from './BotChatPanel';
import { findUnboundExternalTriggers } from './botDefaults';
import { BotHeaderBar, type BotTab } from './BotHeaderBar';
import { BotRunsPanel } from './BotRunsPanel';
import styles from './Bots.module.css';
import { BotSettingsDrawer } from './BotSettingsDrawer';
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
  dirty: boolean;
  botTab: BotTab;
  settingsOpen: boolean;
  busy: boolean;
  data: BotsDataController;
  botDlq: BotsDataController['dlq'];
  issues: ValidationIssue[];
  scopedRunDetail: BotRunDetail | null;
  onBackToHub: () => void;
  onSelectTab: (tab: BotTab) => void;
  onSetSettingsOpen: (open: boolean) => void;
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
  onOpenConnectors: () => void;
  runSafe: (fn: () => Promise<void>) => Promise<void>;
}

export const BotWorkspacePanel: React.FC<BotWorkspacePanelProps> = ({
  draftBot,
  activeBot,
  effectiveBotId,
  displayedEnabled,
  dirty,
  botTab,
  settingsOpen,
  busy,
  data,
  botDlq,
  issues,
  scopedRunDetail,
  onBackToHub,
  onSelectTab,
  onSetSettingsOpen,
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
  onOpenConnectors,
  runSafe,
}) => {
  const [enableError, setEnableError] = useState('');
  const [prevScope, setPrevScope] = useState(`${effectiveBotId}:${settingsOpen}`);
  const curScope = `${effectiveBotId}:${settingsOpen}`;
  if (curScope !== prevScope) {
    setPrevScope(curScope);
    if (enableError) setEnableError('');
  }

  if (!draftBot) {
    return (
      <div className={styles.content}>
        <EmptyState
          icon={IconRobot}
          title={t('ui.bots.welcome-title', brand.appName)}
          description={t('ui.bots.welcome-desc')}
          action={
            <div className={styles.row}>
              <Button size="sm" variant="primary" disabled={busy} onClick={onCreateBlankBot}>
                <Icon icon={IconPlus} size={14} />
                {t('ui.bots.new-bot')}
              </Button>
              <Button size="sm" variant="secondary" onClick={onOpenTemplates}>
                {t('ui.bots.open-templates')}
              </Button>
            </div>
          }
        />
      </div>
    );
  }

  const handleSave = () =>
    void runSafe(async () => {
      setEnableError('');
      const toSave: BotSpec = {
        ...draftBot,
        enabled: activeBot?.enabled ?? draftBot.enabled,
      };
      const saved = await data.updateBot(toSave);
      if (saved?.id) onClearDraft(saved.id);
    });

  const handleToggleEnabledWithCheck = (enabled: boolean) => {
    if (!enabled) {
      setEnableError('');
      onToggleEnabled(false);
      return;
    }
    const unbound = findUnboundExternalTriggers(draftBot.triggers);
    if (unbound.length > 0) {
      setEnableError(String(t('ui.bots.enable-blocked-missing-connector')));
      return;
    }
    setEnableError('');
    const triggerConfigChanged =
      Boolean(activeBot) &&
      (JSON.stringify(draftBot.triggers) !== JSON.stringify(activeBot?.triggers ?? []) ||
        JSON.stringify(draftBot.capabilities.connections ?? []) !==
          JSON.stringify(activeBot?.capabilities.connections ?? []));
    if (triggerConfigChanged && draftBot.id) {
      void runSafe(async () => {
        const saved = await data.updateBot({ ...draftBot, enabled: true });
        if (saved?.id) onClearDraft(saved.id);
      });
      return;
    }
    onToggleEnabled(true);
  };

  const handleTestRun = () => {
    if (!draftBot.id) return;
    void runSafe(async () => {
      const run = await data.triggerManual(draftBot.id!, {});
      if (botTab === 'dag' && run?.id) {
        const detail = await data.getRunDetail(run.id);
        if (detail) onSetRunDetail(detail);
      } else if (botTab !== 'chat') {
        onSelectTab('runs');
      }
    });
  };

  return (
    <>
      <BotHeaderBar
        draftBot={draftBot}
        displayedEnabled={displayedEnabled}
        dirty={dirty}
        botTab={botTab}
        detailsOpen={settingsOpen}
        busy={busy}
        onToggleDetails={() => onSetSettingsOpen(!settingsOpen)}
        onBackToChat={() => onSelectTab('chat')}
        onSave={handleSave}
        onTestRun={handleTestRun}
      />

      {botTab === 'chat' && (
        <BotChatPanel
          bot={draftBot}
          runs={data.runs}
          inbox={data.inbox}
          busy={busy}
          onSendMessage={async (text) => {
            if (!draftBot.id) return null;
            return await data.triggerManual(draftBot.id, { message: text, text });
          }}
          onGetRunDetail={data.getRunDetail}
          onCancelRun={data.cancelRun}
          onResolveInbox={data.resolveInbox}
          onInspectXRay={(runId) =>
            void runSafe(async () => {
              const detail = await data.getRunDetail(runId);
              if (detail) {
                onSetRunDetail(detail);
                onSelectTab('dag');
              }
            })
          }
          onSwitchToDag={() => onSelectTab('dag')}
        />
      )}

      {botTab === 'dag' && (
        <div className={styles.studioCanvasHost}>
          <DagEditor
            botId={effectiveBotId}
            dag={draftBot.playbook}
            connectors={data.connectors}
            boards={data.boards}
            bots={data.bots}
            onChange={(next) => {
              onUpdateDraft((prev) => ({ ...prev, playbook: next }));
              onScheduleValidate(next, draftBot);
            }}
            validationIssues={issues}
            runDetail={scopedRunDetail}
            onExitXRay={() => onSetRunDetail(null)}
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

      <BotSettingsDrawer
        open={settingsOpen}
        draftBot={draftBot}
        connectors={data.connectors}
        displayedEnabled={displayedEnabled}
        dirty={dirty}
        botTab={botTab}
        busy={busy}
        runsCount={data.runs.length}
        ledgerCount={data.ledger.length}
        dlqCount={botDlq.length}
        enableError={enableError}
        onClearEnableError={() => setEnableError('')}
        onClose={() => onSetSettingsOpen(false)}
        onUpdateDraft={onUpdateDraft}
        onToggleEnabled={handleToggleEnabledWithCheck}
        onSave={handleSave}
        onTestRun={handleTestRun}
        onSelectTab={onSelectTab}
        onBackToHub={onBackToHub}
        onOpenConnectors={onOpenConnectors}
        onDeleteBot={onDeleteBot}
      />
    </>
  );
};
