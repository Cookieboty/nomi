import { t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useMemo, useState } from 'react';

import type { BotTab } from './BotHeaderBar';
import styles from './Bots.module.css';
import { BotsGlobalViews } from './BotsGlobalViews';
import { BotsSidebar, type GlobalView } from './BotsSidebar';
import { BotsStatusBanners } from './BotsStatusBanners';
import { BotWorkspacePanel } from './BotWorkspacePanel';
import type { BotRunDetail, PlaybookDAG } from './DagEditor/types';
import { TemplateGalleryModal } from './TemplateGalleryModal';
import { useBotDraftState } from './useBotDraftState';
import { useBotsData, type BotsDataController } from './useBotsData';

function createEmptyDag(): PlaybookDAG {
  return {
    schemaVersion: 1,
    nodes: [
      {
        id: 'n_trigger',
        type: 'trigger',
        label: String(t('ui.bots.node-trigger')),
        position: { x: 80, y: 140 },
      },
    ],
    edges: [],
  };
}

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
  const [runDetail, setRunDetail] = useState<BotRunDetail | null>(null);
  const [actionErr, setActionErr] = useState<string>('');
  const [busy, setBusy] = useState(false);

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

  useEffect(() => {
    setRunDetail(null);
  }, [effectiveBotId]);

  const {
    draftEntry,
    draftBot,
    displayedEnabled,
    issues,
    setIssues,
    updateDraftBot,
    clearDraftForBot,
    keepLocalDraftOverRemote,
    handleToggleEnabled,
    scheduleValidate,
  } = useBotDraftState(activeBot, effectiveBotId, data, setActionErr);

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
        name: t('ui.bots.default-bot-name', data.bots.length + 1),
        enabled: true,
        triggers: [{ id: 'tr1', kind: 'manual', enabled: true }],
        schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
        playbook: createEmptyDag(),
        capabilities: {},
        budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
      });
      if (created?.id) {
        setSelectedBotId(created.id);
        setGlobalView('bot');
        setBotTab('dag');
      }
    });

  return (
    <div className={styles.page} data-testid="bots-page">
      <BotsSidebar
        globalView={globalView}
        effectiveBotId={effectiveBotId}
        busy={busy}
        bots={data.bots}
        inbox={data.inbox}
        boards={data.boards}
        connectors={data.connectors}
        onBack={onBack}
        onSelectGlobalView={setGlobalView}
        onCreateBlankBot={() => void handleCreateBlankBot()}
        onOpenTemplates={() => setTplOpen(true)}
        onSelectBot={(id) => {
          setSelectedBotId(id);
          setGlobalView('bot');
        }}
      />

      <section className={styles.main}>
        <BotsStatusBanners
          bannerErr={actionErr || data.error || ''}
          loopAlert={data.loopAlert}
          showConflict={Boolean(
            globalView === 'bot' && draftEntry?.hasRemoteConflict && effectiveBotId,
          )}
          onDismissErr={() => {
            setActionErr('');
            data.clearError?.();
          }}
          onDismissLoopAlert={data.clearLoopAlert}
          onReloadRemote={() => {
            if (effectiveBotId) clearDraftForBot(effectiveBotId);
          }}
          onKeepLocalDraft={() => {
            if (effectiveBotId) keepLocalDraftOverRemote(effectiveBotId);
          }}
        />

        {globalView !== 'bot' ? (
          <BotsGlobalViews
            globalView={globalView}
            data={data}
            effectiveBoardId={effectiveBoardId}
            selectedBoardId={selectedBoardId}
            hasController={Boolean(controller)}
            onSelectBoardId={setSelectedBoardId}
          />
        ) : (
          <BotWorkspacePanel
            draftBot={draftBot}
            activeBot={activeBot}
            effectiveBotId={effectiveBotId}
            displayedEnabled={displayedEnabled}
            botTab={botTab}
            settingsOpen={settingsOpen}
            busy={busy}
            data={data}
            botDlq={botDlq}
            issues={issues}
            scopedRunDetail={scopedRunDetail}
            onSelectTab={setBotTab}
            onToggleSettings={() => setSettingsOpen((v) => !v)}
            onUpdateDraft={updateDraftBot}
            onToggleEnabled={handleToggleEnabled}
            onScheduleValidate={scheduleValidate}
            onCreateBlankBot={() => void handleCreateBlankBot()}
            onOpenTemplates={() => setTplOpen(true)}
            onDeleteBot={async (id) => {
              await runSafe(async () => {
                await data.deleteBot(id);
                setSelectedBotId('');
              });
            }}
            onClearDraft={clearDraftForBot}
            onSetIssues={setIssues}
            onSetRunDetail={setRunDetail}
            onOpenHITL={() => setGlobalView('inbox')}
            runSafe={runSafe}
          />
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
