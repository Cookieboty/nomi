/**
 * 右侧分屏工作区的通用插件自定义面板标签（workspace.panel）。
 * 无需绑定 Studio docId，复用分栏并排、拖拽排序与 detachTab 弹出独立窗口。
 */
import { Icon, t, useLocale } from '@nomi-ai/ui';
import { IconPuzzle } from '@tabler/icons-react';
import React, { useMemo, useSyncExternalStore } from 'react';

import {
  getInstalledPlugins,
  resolvePluginSlotTitle,
  subscribePlugins,
  type ActivePluginUISlot,
} from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import { PluginSlotFrame } from '../PluginSlots/PluginSlotFrame';

import styles from './PluginStudioTab.module.css';

export const PluginPanelTab: React.FC<{
  pluginId: string;
  slotId: string;
  title?: string;
  sessionId?: string | null;
  projectId?: string | null;
  extraContext?: Record<string, unknown>;
  hidden?: boolean;
}> = ({ pluginId, slotId, title, sessionId, projectId, extraContext, hidden = false }) => {
  const locale = useLocale();
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const installed = useSyncExternalStore(subscribePlugins, getInstalledPlugins);

  const slotItem: ActivePluginUISlot | null = useMemo(() => {
    const plug = installed.find((p) => p.id === pluginId && p.enabled && !p.error);
    const slot = plug?.resolvedUISlots?.find((s) => s.id === slotId);
    if (!plug || !slot) return null;
    return {
      ...slot,
      pluginId: plug.id,
      runtimeRevision: plug.runtimeRevision,
      settings: plug.settings,
      title: title || resolvePluginSlotTitle(slot, locale),
    };
  }, [installed, pluginId, slotId, title, locale]);

  const context = useMemo(
    () => ({
      ...(extraContext ?? {}),
      ...(sessionId ? { sessionId } : {}),
      ...(projectId ? { projectId } : {}),
    }),
    [extraContext, sessionId, projectId],
  );

  if (wb.safeMode || !slotItem) {
    return (
      <div className={styles.root} hidden={hidden} data-testid="plugin-panel-tab-unavailable">
        <div className={styles.fallback}>
          <Icon icon={IconPuzzle} size={28} className={styles.fallbackIcon} />
          <div className={styles.fallbackTitle}>{title || slotId}</div>
          <p className={styles.fallbackText}>
            {t(
              wb.safeMode
                ? 'ui.session-workspace.studio-safe-mode'
                : 'ui.workbench.plugin-panel-unavailable',
            )}
          </p>
        </div>
      </div>
    );
  }

  return (
    <div
      className={styles.root}
      hidden={hidden}
      data-testid="plugin-panel-tab"
      data-plugin-id={pluginId}
      data-slot-id={slotId}
    >
      <PluginSlotFrame slotItem={slotItem} fill visible={!hidden} context={context} />
    </div>
  );
};
