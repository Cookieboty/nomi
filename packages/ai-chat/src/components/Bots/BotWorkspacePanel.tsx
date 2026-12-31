import { brand } from '@nomi-ai/types';
import { Button, EmptyState, Icon, Input, Select, t } from '@nomi-ai/ui';
import { IconPlus, IconSparkles, IconTrash } from '@tabler/icons-react';
import React, { Suspense, useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { providerOverrideActive } from '../../services/providerClient';
import { confirmDialog } from '../ConfirmDialog';
import { PanelFallback } from '../PanelFallback';
import type { SubagentPaneActions } from '../SubagentPane';

import type { BotAvatarExpression, BotAvatarMood } from './botAvatarExpression';
import { BotChatPanel } from './BotChatPanel';
import {
  ensureBotExecutablePlaybook,
  ensurePlaybookExecutable,
  findUnboundExternalTriggers,
  hasExecutableSteps,
  readBotRuntime,
} from './botDefaults';
import { BotHeaderBar, type BotTab } from './BotHeaderBar';
import { BotRunsPanel } from './BotRunsPanel';
import styles from './Bots.module.css';
import { BotSettingsDrawer } from './BotSettingsDrawer';
import type { BotStudioHeaderState } from './BotTitleMenu';
import { BotWorkflowDialog } from './BotWorkflowDialog';
import type { BotRunDetail, BotSpec, PlaybookDAG, ValidationIssue } from './DagEditor/types';
import { DlqPanel } from './DlqPanel';
import { LedgerPanel } from './LedgerPanel';
import type { BotsDataController } from './useBotsData';

const LazyDagEditor = React.lazy(() =>
  import('./DagEditor/DagEditor').then((m) => ({ default: m.DagEditor })),
);

interface BotWorkspacePanelProps {
  active?: boolean;
  paneActions?: SubagentPaneActions;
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
  onHeaderStateChange?: (state: BotStudioHeaderState | null) => void;
  runSafe: (fn: () => Promise<void>) => Promise<void>;
}

export const BotWorkspacePanel: React.FC<BotWorkspacePanelProps> = ({
  active = true,
  paneActions,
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
  onHeaderStateChange,
  runSafe,
}) => {
  const [workflowId, setWorkflowId] = useState('primary');
  const [adding, setAdding] = useState(false);
  const [attaching, setAttaching] = useState(false);
  const [enableError, setEnableError] = useState('');
  const [chatAvatarState, setChatAvatarState] = useState<{
    botId: string;
    mood: BotAvatarMood;
    expression: BotAvatarExpression | null;
  } | null>(null);
  const [prevScope, setPrevScope] = useState(`${effectiveBotId}:${settingsOpen}`);
  const curScope = `${effectiveBotId}:${settingsOpen}`;
  if (curScope !== prevScope) {
    setPrevScope(curScope);
    if (enableError) setEnableError('');
  }

  // A new Bot can be selected before its run history finishes loading.
  const botRuns = useMemo(
    () => data.runs.filter((run) => run.botId === effectiveBotId),
    [data.runs, effectiveBotId],
  );
  const chatBot = useMemo(() => {
    if (!activeBot) return draftBot;
    return activeBot.icon === draftBot?.icon ? activeBot : { ...activeBot, icon: draftBot?.icon };
  }, [activeBot, draftBot]);

  const selectedFlow = draftBot?.workflows?.find((w) => w.id === workflowId);
  const activeFlow = selectedFlow ?? draftBot;
  const activeFlowId = selectedFlow?.id ?? 'primary';
  const activePlaybook = activeFlow?.playbook;
  const activePlaybookSig = useMemo(
    () => (activePlaybook ? JSON.stringify(activePlaybook) : ''),
    [activePlaybook],
  );
  useEffect(() => {
    if (botTab !== 'dag' || !effectiveBotId || !draftBot || !activePlaybook) return;
    const snapshot = selectedFlow ? { ...draftBot, ...selectedFlow, id: draftBot.id } : draftBot;
    onScheduleValidate(activePlaybook, snapshot);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [botTab, effectiveBotId, activeFlowId, activePlaybookSig]);

  const isBotRunning = botRuns.some((r) => r.status === 'running' || r.status === 'queued');
  const actionsRef = useRef({
    onToggleSettings: () => onSetSettingsOpen(!settingsOpen),
    onSelectTab,
    onBackToHub,
  });
  useEffect(() => {
    actionsRef.current = {
      onToggleSettings: () => onSetSettingsOpen(!settingsOpen),
      onSelectTab,
      onBackToHub,
    };
  });
  const headerName = draftBot?.name ?? '';
  const headerBotId = draftBot?.id ?? effectiveBotId;
  const headerIcon = draftBot?.icon;
  const handleChatAvatarState = useCallback(
    (state: { mood: BotAvatarMood; expression: BotAvatarExpression | null }) => {
      setChatAvatarState({ botId: headerBotId, ...state });
    },
    [headerBotId],
  );
  const headerMood =
    botTab === 'chat' && chatAvatarState?.botId === headerBotId ? chatAvatarState.mood : undefined;
  const headerExpression =
    botTab === 'chat' && chatAvatarState?.botId === headerBotId ? chatAvatarState.expression : null;
  const headerExprSig = headerExpression
    ? `${headerExpression.key}:${headerExpression.action}`
    : '';
  useEffect(() => {
    if (!onHeaderStateChange) return;
    if (!headerName) {
      onHeaderStateChange(null);
      return;
    }
    onHeaderStateChange({
      botId: headerBotId,
      name: headerName,
      icon: headerIcon,
      enabled: displayedEnabled,
      running: isBotRunning,
      mood: headerMood,
      expression: headerExpression,
      dirty,
      botTab,
      onToggleSettings: () => actionsRef.current.onToggleSettings(),
      onSelectTab: (tab) => actionsRef.current.onSelectTab(tab),
      onBackToHub: () => actionsRef.current.onBackToHub(),
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [
    onHeaderStateChange,
    headerBotId,
    headerName,
    headerIcon,
    displayedEnabled,
    isBotRunning,
    headerMood,
    headerExprSig,
    dirty,
    botTab,
  ]);
  useEffect(() => {
    if (!onHeaderStateChange) return;
    return () => onHeaderStateChange(null);
  }, [onHeaderStateChange]);

  if (!draftBot || !activeFlow) {
    return (
      <div className={styles.content}>
        <EmptyState
          icon={IconSparkles}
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

  const changeFlow = (id: string) => {
    setWorkflowId(id);
    onSetRunDetail(null);
    onSetIssues([]);
  };
  const updateFlow = (patch: Partial<Pick<BotSpec, 'playbook' | 'name' | 'description'>>) => {
    onUpdateDraft((prev) =>
      selectedFlow
        ? {
            ...prev,
            workflows: prev.workflows?.map((w) =>
              w.id === selectedFlow.id ? { ...w, ...patch } : w,
            ),
          }
        : { ...prev, ...patch },
    );
  };
  const flowNames = [draftBot.name, ...(draftBot.workflows ?? []).map((w) => w.name)].map((name) =>
    name.trim().toLowerCase(),
  );
  const attach = async (spec: BotSpec) => {
    if (dirty) throw new Error(t('ui.bots.route-save-first'));
    if (flowNames.includes(spec.name.trim().toLowerCase()))
      throw new Error(t('ui.bots.route-duplicate'));
    const { name, description, triggers, playbook, capabilities } = spec;
    const flow = { id: crypto.randomUUID(), name, description, triggers, playbook, capabilities };
    setAttaching(true);
    try {
      const saved = await data.updateBot({
        ...draftBot,
        workflows: [...(draftBot.workflows ?? []), flow],
      });
      if (!saved) throw new Error(t('ui.bots.sidebar-create-failed'));
      setAdding(false);
      changeFlow(flow.id);
    } finally {
      setAttaching(false);
    }
  };

  const handleSave = () =>
    void runSafe(async () => {
      setEnableError('');
      if (new Set(flowNames).size !== flowNames.length)
        throw new Error(t('ui.bots.route-duplicate'));
      const toSave: BotSpec = {
        ...draftBot,
        enabled: activeBot?.enabled ?? draftBot.enabled,
      };
      const saved = await data.updateBot(toSave);
      if (saved?.id) onClearDraft(saved.id);
    });

  const handleChangeIcon = (icon: string | undefined) => {
    if (!dirty && activeBot?.id) {
      void runSafe(async () => {
        const saved = await data.updateBot({ ...activeBot, icon });
        if (saved?.id) onClearDraft(saved.id);
      });
      return;
    }
    onUpdateDraft((prev) => ({ ...prev, icon }));
  };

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
      const run =
        selectedFlow && botTab === 'dag'
          ? await data.triggerManual(draftBot.id!, {}, selectedFlow.id)
          : await data.triggerManual(draftBot.id!, {});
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
        running={isBotRunning}
        onToggleDetails={() => onSetSettingsOpen(!settingsOpen)}
        onBackToChat={() => onSelectTab('chat')}
        onSave={handleSave}
        onTestRun={handleTestRun}
      />

      {adding && (
        <BotWorkflowDialog
          onCreateConnector={data.createConnector}
          attachTo={draftBot.name}
          initialRuntime={readBotRuntime(draftBot)}
          initialPrompt=""
          initialName=""
          connectors={data.connectors}
          busy={busy || attaching}
          onGenerate={data.generateFromPrompt}
          onOpenConnectors={onOpenConnectors}
          onClose={() => setAdding(false)}
          onCreate={attach}
        />
      )}

      {botTab === 'chat' && (
        <BotChatPanel
          key={effectiveBotId}
          active={active}
          paneActions={paneActions}
          bot={chatBot!}
          onAddWorkflow={dirty ? undefined : () => setAdding(true)}
          runs={botRuns}
          inbox={data.inbox}
          busy={busy}
          onSendMessage={async (text, workflow, opts) => {
            if (!draftBot.id) return null;
            const targetWorkflow = workflow && workflow !== 'primary' ? workflow : undefined;
            const sourceBot = activeBot ?? draftBot;
            const targetPlaybook = targetWorkflow
              ? (sourceBot.workflows?.find((w) => w.id === targetWorkflow)?.playbook ??
                sourceBot.playbook)
              : sourceBot.playbook;
            if (!hasExecutableSteps(targetPlaybook)) {
              const repaired = ensureBotExecutablePlaybook(sourceBot, targetWorkflow);
              const saved = await data.updateBot(repaired);
              if (!dirty && saved?.id) onClearDraft(saved.id);
            }
            const payload = opts?.steerRunId
              ? { message: text, text, steerRunId: opts.steerRunId }
              : { message: text, text };
            return targetWorkflow
              ? data.triggerManual(draftBot.id, payload, targetWorkflow)
              : data.triggerManual(draftBot.id, payload);
          }}
          onReplayFromStep={data.replayFromStep}
          onGetRunDetail={data.getRunDetail}
          onCancelRun={data.cancelRun}
          onResolveInbox={data.resolveInbox}
          onInspectXRay={(runId) =>
            void runSafe(async () => {
              const detail = await data.getRunDetail(runId);
              if (detail) {
                setWorkflowId(detail.run.workflowId ?? 'primary');
                onSetRunDetail(detail);
                onSelectTab('dag');
              }
            })
          }
          onOpenConnectors={onOpenConnectors}
          onOpenSettings={() => onSetSettingsOpen(true)}
          onSwitchToDag={() => onSelectTab('dag')}
          detailsOpen={settingsOpen}
          dirty={dirty}
          onToggleDetails={() => onSetSettingsOpen(!settingsOpen)}
          onAvatarStateChange={handleChatAvatarState}
        />
      )}

      {botTab === 'dag' && (
        <div className={styles.studioCanvasHost}>
          <div className={styles.workflowBar}>
            <Select
              size="sm"
              variant="ghost"
              className={styles.flowSelect}
              aria-label={t('ui.bots.route-manage')}
              value={selectedFlow?.id ?? 'primary'}
              onChange={(e) => changeFlow(e.target.value)}
              options={[
                { value: 'primary', label: t('ui.bots.route-primary') + ' · ' + draftBot.name },
                ...(draftBot.workflows ?? []).map((w) => ({ value: w.id, label: w.name })),
              ]}
            />
            {selectedFlow && (
              <Input
                size="sm"
                aria-label={t('ui.bots.route-name')}
                value={selectedFlow.name}
                onChange={(e) => updateFlow({ name: e.target.value })}
              />
            )}
            <Input
              size="sm"
              aria-label={t('ui.bots.route-usage')}
              placeholder={t('ui.bots.route-usage')}
              value={activeFlow.description ?? ''}
              onChange={(e) => updateFlow({ description: e.target.value })}
            />
            <Button
              size="sm"
              variant="ghost"
              disabled={dirty || busy}
              onClick={() => setAdding(true)}
            >
              <Icon icon={IconPlus} size={14} />
              {t('ui.bots.route-add')}
            </Button>
            {dirty && <span className={styles.muted}>{t('ui.bots.route-save-first')}</span>}
            {selectedFlow && (
              <Button
                size="sm"
                variant="ghost"
                disabled={busy}
                onClick={async () => {
                  if (
                    !(await confirmDialog({
                      message: t('ui.bots.route-delete', selectedFlow.name),
                      danger: true,
                    }))
                  )
                    return;
                  onUpdateDraft((prev) => ({
                    ...prev,
                    workflows: prev.workflows?.filter((w) => w.id !== selectedFlow.id),
                  }));
                  changeFlow('primary');
                }}
              >
                <Icon icon={IconTrash} size={14} />
                {t('ui.bots.route-remove')}
              </Button>
            )}
          </div>
          <Suspense fallback={<PanelFallback />}>
            <LazyDagEditor
              key={selectedFlow?.id ?? 'primary'}
              botId={effectiveBotId}
              dag={activeFlow.playbook}
              connectors={data.connectors}
              boards={data.boards}
              bots={data.bots}
              onChange={(next) => {
                updateFlow({ playbook: next });
                onScheduleValidate(
                  next,
                  selectedFlow ? { ...draftBot, ...selectedFlow, id: draftBot.id } : draftBot,
                );
              }}
              validationIssues={issues}
              onRepairExecutableStep={() => {
                const repaired = ensurePlaybookExecutable(activeFlow.playbook, {
                  triggerKind:
                    activeFlow.triggers?.[0]?.kind || draftBot.triggers[0]?.kind || 'manual',
                  roleText: activeFlow.description || draftBot.description,
                  runtime: readBotRuntime(draftBot),
                });
                updateFlow({ playbook: repaired });
                onScheduleValidate(
                  repaired,
                  selectedFlow ? { ...draftBot, ...selectedFlow, id: draftBot.id } : draftBot,
                );
              }}
              runDetail={scopedRunDetail}
              onExitXRay={() => onSetRunDetail(null)}
              onGenerateFromPrompt={(prompt) =>
                runSafe(async () => {
                  const rt = readBotRuntime(draftBot);
                  const compiled =
                    rt.kind === 'cli'
                      ? await data.generateFromPrompt(prompt, undefined, rt)
                      : rt.modelRef && !providerOverrideActive()
                        ? await data.generateFromPrompt(prompt, rt.modelRef)
                        : await data.generateFromPrompt(prompt);
                  if (compiled) {
                    if (selectedFlow) {
                      onUpdateDraft((prev) => ({
                        ...prev,
                        workflows: prev.workflows?.map((w) =>
                          w.id === selectedFlow.id
                            ? {
                                ...w,
                                playbook: compiled.bot.playbook,
                                triggers: compiled.bot.triggers,
                              }
                            : w,
                        ),
                      }));
                    } else {
                      onUpdateDraft((prev) => ({
                        ...prev,
                        ...(compiled.bot.runtime ? { runtime: compiled.bot.runtime } : {}),
                        playbook: compiled.bot.playbook,
                        triggers: compiled.bot.triggers,
                        schedulePolicy: compiled.bot.schedulePolicy,
                      }));
                    }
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
          </Suspense>
        </div>
      )}

      {botTab === 'runs' && (
        <BotRunsPanel
          onOpenConnectors={onOpenConnectors}
          onOpenSettings={() => onSetSettingsOpen(true)}
          onSwitchToDag={() => onSelectTab('dag')}
          runs={botRuns}
          botName={activeBot?.name || draftBot.name}
          inbox={data.inbox}
          busy={busy}
          onInspectXRay={(runId) =>
            void runSafe(async () => {
              const detail = await data.getRunDetail(runId);
              if (detail) {
                setWorkflowId(detail.run.workflowId ?? 'primary');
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
        runsCount={botRuns.length}
        ledgerCount={data.ledger.length}
        dlqCount={botDlq.length}
        enableError={enableError}
        onClearEnableError={() => setEnableError('')}
        onClose={() => onSetSettingsOpen(false)}
        onUpdateDraft={onUpdateDraft}
        onChangeIcon={handleChangeIcon}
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
