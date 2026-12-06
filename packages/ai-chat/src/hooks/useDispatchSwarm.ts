import { t } from '@nomi-ai/ui';
import { useCallback } from 'react';

import { promptDialog } from '../components/ConfirmDialog';
import { selectIpcClient, useAiChatActions, useAiChatSelector } from '../contexts/aiChatStore';
import { useHarnessTabsCore } from '../contexts/HarnessTabsContext';
import { MAIN_TAB_ID } from '../services/harnessClient';
import { bindNextSwarmConversation, setNextSwarm } from '../services/swarmClient';

export function useDispatchSwarm(): (onBeforeStart?: () => void) => Promise<void> {
  const { actions } = useAiChatActions();
  const ipc = useAiChatSelector(selectIpcClient);
  const tabs = useHarnessTabsCore();
  return useCallback(
    async (onBeforeStart?: () => void) => {
      const goal = (
        await promptDialog({
          title: t('ui.cli-monitor.fleet-dispatch-swarm-title'),
          label: t('ui.cli-monitor.fleet-dispatch-swarm-label'),
          confirmLabel: t('ui.cli-monitor.fleet-dispatch-swarm-confirm'),
        })
      )?.trim();
      if (!goal) return;
      onBeforeStart?.();
      const projectId = tabs.activeTabId !== MAIN_TAB_ID ? tabs.activeTab?.projectId : undefined;
      if (tabs.available && tabs.activeTabId !== MAIN_TAB_ID)
        await tabs.activate(MAIN_TAB_ID).catch(() => undefined);
      await actions.newConversation(projectId ? { projectId } : undefined);
      bindNextSwarmConversation(ipc?.currentConversationId?.());
      setNextSwarm({ preferredCLIs: [] });
      await actions.sendStreamMessage(goal);
    },
    [actions, ipc, tabs],
  );
}
