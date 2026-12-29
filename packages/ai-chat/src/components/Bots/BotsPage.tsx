import { Modal, t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useMemo, useState } from 'react';
import { createPortal } from 'react-dom';

import { DesktopConfirmDock } from '../DesktopConfirmDock';
import type { SubagentPaneActions } from '../SubagentPane';

import { BotConfirmDockContext } from './BotConfirmDockContext';
import { BotCreateView } from './BotCreateView';
import { type BotsRouteTarget, type BotTab } from './botDefaults';
import styles from './Bots.module.css';
import type { StarterScenario } from './botScenarios';
import { BotsGlobalViews } from './BotsGlobalViews';
import { BotsHubView, type HubTab } from './BotsHubView';
import { BotsStatusBanners } from './BotsStatusBanners';
import type { BotStudioHeaderState } from './BotTitleMenu';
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
  onStudioHeaderChange?: (state: BotStudioHeaderState | null) => void;
  paneActions?: SubagentPaneActions;
}> = ({
  active = true,
  onBack,
  controller,
  routeTarget,
  initialMode = 'hub',
  onActiveBotChange,
  onStudioHeaderChange,
  paneActions,
}) => {
  useLocale();
  const [pageMode, setPageMode] = useState(initialMode);
  const [createOrigin, setCreateOrigin] = useState<'chat' | 'hub' | 'studio'>('hub');
  const [hubTab, setHubTab] = useState<HubTab>('bots');
  const [selectedBotId, setSelectedBotId] = useState(
    routeTarget?.mode === 'studio' ? routeTarget.botId : '',
  );
  const [selectedBoardId, setSelectedBoardId] = useState('');
  const [botTab, setBotTab] = useState<BotTab>(
    routeTarget?.mode === 'studio' ? routeTarget.tab : 'chat',
  );
  const [initial, setInitial] = useState<StarterScenario>();
  const [connectorOpen, setConnectorOpen] = useState(false);
  const [tplOpen, setTplOpen] = useState(false);
  const [settingsOpen, setSettingsOpen] = useState(false);
  const [runDetail, setRunDetail] = useState<BotRunDetail | null>(null);
  const [actionErr, setActionErr] = useState<string>('');
  const [busy, setBusy] = useState(false);
  const [chatConfirmHost, setChatConfirmHost] = useState<HTMLDivElement | null>(null);
  const [fallbackConfirmHost, setFallbackConfirmHost] = useState<HTMLDivElement | null>(null);
  const confirmDockCtx = useMemo(() => ({ hosted: true, setChatHost: setChatConfirmHost }), []);
  const confirmTargetHost = chatConfirmHost ?? fallbackConfirmHost;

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

  // 只处理新的侧栏指令，避免重新渲染时覆盖创建草稿或取消后的页面。
  const [lastRouteNonce, setLastRouteNonce] = useState<number>();
  if (routeTarget && routeTarget.nonce !== lastRouteNonce) {
    setLastRouteNonce(routeTarget.nonce);
    setSettingsOpen(false);
    if (routeTarget.mode === 'create') {
      if (routeTarget.returnToChat) setCreateOrigin('chat');
      else if (pageMode !== 'create') setCreateOrigin(pageMode);
      if (pageMode !== 'create') {
        setInitial(undefined);
        setActionErr('');
      }
    } else if (routeTarget.mode === 'hub') {
      setHubTab('bots');
    } else {
      setSelectedBotId(routeTarget.botId);
      setBotTab(routeTarget.tab);
      if (routeTarget.openSettings) setSettingsOpen(true);
    }
    setPageMode(routeTarget.mode);
  }

  useEffect(() => {
    onActiveBotChange?.(pageMode === 'studio' ? effectiveBotId || null : null);
    if (pageMode !== 'studio') onStudioHeaderChange?.(null);
  }, [effectiveBotId, onActiveBotChange, onStudioHeaderChange, pageMode]);

  useEffect(() => {
    queueMicrotask(() => setRunDetail(null));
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

  const openCreateBot = (scenario?: StarterScenario) => {
    if (pageMode !== 'create') setCreateOrigin(pageMode);
    setActionErr('');
    setInitial(scenario);
    setSettingsOpen(false);
    setPageMode('create');
  };

  const handleSubmitNewBot = (spec: Parameters<typeof data.createBot>[0]) =>
    runSafe(async () => {
      const created = await data.createBot(spec);
      if (!created?.id) throw new Error(String(t('ui.bots.sidebar-create-failed')));
      setSelectedBotId(created.id);
      setPageMode('studio');
      setBotTab('chat');
      setSettingsOpen(!created.enabled);
    });

  const openBotInStudio = (botId: string, tab: BotTab) => {
    setSelectedBotId(botId);
    setPageMode('studio');
    setBotTab(tab);
    setSettingsOpen(false);
  };

  return (
    <BotConfirmDockContext.Provider value={confirmDockCtx}>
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
            onCreateBlankBot={() => openCreateBot()}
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
          />
        ) : pageMode === 'create' ? (
          <BotCreateView
            onCreateConnector={data.createConnector}
            focusKey={routeTarget?.nonce}
            initial={initial}
            onGenerate={data.generateFromPrompt}
            onOpenConnectors={() => setConnectorOpen(true)}
            onCreateWorkflow={async (spec) => {
              setBusy(true);
              try {
                const saved = await data.createBot(spec);
                if (!saved?.id) throw new Error(String(t('ui.bots.sidebar-create-failed')));
                openBotInStudio(saved.id, 'dag');
              } finally {
                setBusy(false);
              }
            }}
            existingCount={data.bots.length}
            connectors={data.connectors}
            busy={busy}
            onCancel={() => {
              setActionErr('');
              setPageMode(createOrigin === 'studio' ? 'studio' : 'hub');
              if (createOrigin === 'chat') onBack?.();
            }}
            onCreate={handleSubmitNewBot}
          />
        ) : (
          <BotWorkspacePanel
            key={effectiveBotId}
            active={active}
            paneActions={paneActions}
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
            onCreateBlankBot={() => openCreateBot()}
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
            onOpenConnectors={() => setConnectorOpen(true)}
            onHeaderStateChange={onStudioHeaderChange}
            runSafe={runSafe}
          />
        )}

        {connectorOpen && (
          <Modal
            open
            onClose={() => setConnectorOpen(false)}
            title={t('ui.bots.create-connectors-title')}
          >
            <BotsGlobalViews
              globalView="connectors"
              data={data}
              effectiveBoardId={effectiveBoardId}
              selectedBoardId={selectedBoardId}
              hasController={Boolean(controller)}
              onSelectBoardId={setSelectedBoardId}
            />
          </Modal>
        )}
        {tplOpen && (
          <TemplateGalleryModal
            onChoose={(scenario) => {
              setTplOpen(false);
              openCreateBot(scenario);
            }}
            open={tplOpen}
            templates={data.templates}
            onClose={() => setTplOpen(false)}
            onInstantiate={async (tplId) => {
              const created = await data.instantiateTemplate(tplId);
              if (!created[0]?.id) throw new Error(String(t('ui.bots.sidebar-create-failed')));
              openBotInStudio(created[0].id, 'dag');
              setSettingsOpen(true);
            }}
          />
        )}
        <div ref={setFallbackConfirmHost} className={styles.confirmFallbackDock} />
        {active && confirmTargetHost && createPortal(<DesktopConfirmDock />, confirmTargetHost)}
      </div>
    </BotConfirmDockContext.Provider>
  );
};
