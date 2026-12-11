import { useLocale } from '@nomi-ai/ui';
import React, { useEffect, useMemo, useState } from 'react';

import { BotCreateView } from './BotCreateView';
import { type BotsRouteTarget, type BotTab } from './botDefaults';
import styles from './Bots.module.css';
import { BotsHubView, type HubTab } from './BotsHubView';
import { BotsStatusBanners } from './BotsStatusBanners';
import { BotWorkspacePanel } from './BotWorkspacePanel';
import type { BotRunDetail } from './DagEditor/types';
import { TemplateGalleryModal } from './TemplateGalleryModal';
import { useBotDraftState } from './useBotDraftState';
import { useBotsData, type BotsDataController } from './useBotsData';

export const BotsPage: React.FC<{
  active?: boolean;
  onBack?: () => void;
  controller?: BotsDataController;
  routeTarget?: BotsRouteTarget;
  initialMode?: 'hub' | 'create' | 'studio';
  onActiveBotChange?: (botId: string | null) => void;
}> = ({
  active = true,
  onBack,
  controller,
  routeTarget,
  initialMode = 'hub',
  onActiveBotChange,
}) => {
  useLocale();
  const [pageMode, setPageMode] = useState<'hub' | 'create' | 'studio'>(() =>
    routeTarget?.mode === 'studio'
      ? 'studio'
      : routeTarget?.mode === 'create'
        ? 'create'
        : initialMode,
  );
  const [hubTab, setHubTab] = useState<HubTab>('bots');
  const [selectedBotId, setSelectedBotId] = useState(
    routeTarget?.mode === 'studio' ? routeTarget.botId : '',
  );
  const [selectedBoardId, setSelectedBoardId] = useState('');
  const [botTab, setBotTab] = useState<BotTab>(
    routeTarget?.mode === 'studio' ? routeTarget.tab : 'chat',
  );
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

  // 响应来自侧边栏的路由指令
  const routeNonce = routeTarget?.nonce ?? 0;
  useEffect(() => {
    if (!routeTarget || routeNonce === 0) return;
    if (routeTarget.mode === 'hub') {
      setPageMode('hub');
      setHubTab('bots');
      setSettingsOpen(false);
    } else if (routeTarget.mode === 'create') {
      setPageMode('create');
      setSettingsOpen(false);
    } else {
      setSelectedBotId(routeTarget.botId);
      setPageMode('studio');
      setBotTab(routeTarget.tab);
      setSettingsOpen(false);
    }
  }, [routeNonce, routeTarget]);

  useEffect(() => {
    onActiveBotChange?.(pageMode === 'studio' ? effectiveBotId || null : null);
  }, [effectiveBotId, onActiveBotChange, pageMode]);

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

  const openCreateBot = () => {
    setSettingsOpen(false);
    setPageMode('create');
  };

  const handleSubmitNewBot = (spec: Parameters<typeof data.createBot>[0]) =>
    runSafe(async () => {
      const created = await data.createBot(spec);
      if (created?.id) {
        setSelectedBotId(created.id);
        setPageMode('studio');
        setBotTab('chat');
      }
    });

  const openBotInStudio = (botId: string, tab: BotTab) => {
    setSelectedBotId(botId);
    setPageMode('studio');
    setBotTab(tab);
    setSettingsOpen(false);
  };

  return (
    <div className={styles.page} data-testid="bots-page">
      <BotsStatusBanners
        bannerErr={actionErr || data.error || ''}
        loopAlert={data.loopAlert}
        showConflict={Boolean(
          pageMode === 'studio' && draftEntry?.hasRemoteConflict && effectiveBotId,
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

      {pageMode === 'hub' ? (
        <BotsHubView
          hubTab={hubTab}
          onSelectHubTab={setHubTab}
          data={data}
          effectiveBoardId={effectiveBoardId}
          selectedBoardId={selectedBoardId}
          hasController={Boolean(controller)}
          busy={busy}
          onSelectBoardId={setSelectedBoardId}
          onBack={onBack}
          onCreateBlankBot={openCreateBot}
          onOpenTemplates={() => setTplOpen(true)}
          onOpenBotChat={(id) => openBotInStudio(id, 'chat')}
          onOpenBotStudio={(id) => openBotInStudio(id, 'dag')}
          onTestRunBot={(id) =>
            void runSafe(async () => {
              const run = await data.triggerManual(id, {});
              setSelectedBotId(id);
              setPageMode('studio');
              if (run?.id) {
                const detail = await data.getRunDetail(run.id);
                if (detail) setRunDetail(detail);
                setBotTab('dag');
              } else {
                setBotTab('runs');
              }
            })
          }
          onToggleBotEnabled={(id, enabled) => {
            void runSafe(async () => {
              await data.setBotEnabled(id, enabled);
            });
          }}
          onInstantiateTemplate={async (tplId) => {
            await runSafe(async () => {
              const created = await data.instantiateTemplate(tplId);
              if (created[0]?.id) {
                setSelectedBotId(created[0].id);
                setPageMode('studio');
                setBotTab('dag');
              }
            });
          }}
        />
      ) : pageMode === 'create' ? (
        <BotCreateView
          existingCount={data.bots.length}
          connectors={data.connectors}
          busy={busy}
          onCancel={() => setPageMode('hub')}
          onCreate={handleSubmitNewBot}
        />
      ) : (
        <BotWorkspacePanel
          draftBot={draftBot}
          activeBot={activeBot}
          effectiveBotId={effectiveBotId}
          displayedEnabled={displayedEnabled}
          dirty={Boolean(draftEntry?.dirty)}
          botTab={botTab}
          settingsOpen={settingsOpen}
          busy={busy}
          data={data}
          botDlq={botDlq}
          issues={issues}
          scopedRunDetail={scopedRunDetail}
          onBackToHub={() => {
            setSettingsOpen(false);
            setPageMode('hub');
          }}
          onSelectTab={setBotTab}
          onSetSettingsOpen={setSettingsOpen}
          onUpdateDraft={updateDraftBot}
          onToggleEnabled={handleToggleEnabled}
          onScheduleValidate={scheduleValidate}
          onCreateBlankBot={openCreateBot}
          onOpenTemplates={() => setTplOpen(true)}
          onDeleteBot={async (id) => {
            await runSafe(async () => {
              await data.deleteBot(id);
              setSelectedBotId('');
              setPageMode('hub');
            });
          }}
          onClearDraft={clearDraftForBot}
          onSetIssues={setIssues}
          onSetRunDetail={setRunDetail}
          onOpenHITL={() => {
            setPageMode('hub');
            setHubTab('inbox');
          }}
          onOpenConnectors={() => {
            setSettingsOpen(false);
            setPageMode('hub');
            setHubTab('connectors');
          }}
          runSafe={runSafe}
        />
      )}

      <TemplateGalleryModal
        open={tplOpen}
        templates={data.templates}
        onClose={() => setTplOpen(false)}
        onInstantiate={async (tplId) => {
          const created = await data.instantiateTemplate(tplId);
          if (created[0]?.id) {
            setSelectedBotId(created[0].id);
            setPageMode('studio');
            setBotTab('dag');
          }
        }}
      />
    </div>
  );
};
