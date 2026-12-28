import { Button, Icon, t, useLocale } from '@nomi-ai/ui';
import { IconLayoutBoard as StudioIcon } from '@tabler/icons-react';
import React, { useMemo, useSyncExternalStore } from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import {
  getInstalledPlugins,
  subscribePlugins,
  type ActivePluginUISlot,
} from '../../services/plugins';
import { findPluginForStudioType, pickLocalizedTitle } from '../../services/studio';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import { PluginSlotFrame } from '../PluginSlots/PluginSlotFrame';

import styles from './PluginStudioTab.module.css';

export const PluginStudioTab: React.FC<{
  pluginId: string;
  studioType: string;
  docId: string;
  title?: string;
  sessionId?: string | null;
  projectId?: string | null;
  hidden?: boolean;
}> = ({ pluginId, studioType, docId, title, sessionId, projectId, hidden = false }) => {
  const locale = useLocale();
  const library = useLibrary();
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const installed = useSyncExternalStore(subscribePlugins, getInstalledPlugins);

  const studio = useMemo(() => {
    void installed;
    return findPluginForStudioType(studioType, pluginId);
  }, [installed, studioType, pluginId]);

  const context = useMemo(
    () => ({
      docId,
      studioType,
      ...(sessionId ? { sessionId } : {}),
      ...(projectId ? { projectId } : {}),
    }),
    [docId, studioType, sessionId, projectId],
  );

  const slotItem: ActivePluginUISlot | null = useMemo(() => {
    if (!studio) return null;
    const resolvedTitle =
      title ||
      pickLocalizedTitle(studio.title, locale) ||
      t('ui.session-workspace.studio-untitled');
    return {
      pluginId: studio.pluginId,
      runtimeRevision: studio.runtimeRevision,
      slot: 'studio',
      id: studio.id,
      title: resolvedTitle,
      entry: studio.entry,
      url: studio.url,
      settings: studio.settings,
    };
  }, [studio, title, locale]);

  if (wb.safeMode) {
    return (
      <div className={styles.root} hidden={hidden} data-testid="plugin-studio-tab-safe-mode">
        <div className={styles.fallback}>
          <Icon icon={StudioIcon} size={28} className={styles.fallbackIcon} />
          <div className={styles.fallbackTitle}>
            {title || t('ui.session-workspace.studio-untitled')}
          </div>
          <p className={styles.fallbackText}>{t('ui.session-workspace.studio-safe-mode')}</p>
        </div>
      </div>
    );
  }

  if (!slotItem) {
    return (
      <div className={styles.root} hidden={hidden} data-testid="plugin-studio-tab-unavailable">
        <div className={styles.fallback}>
          <Icon icon={StudioIcon} size={28} className={styles.fallbackIcon} />
          <div className={styles.fallbackTitle}>
            {title || t('ui.session-workspace.studio-untitled')}
          </div>
          <p className={styles.fallbackText}>{t('ui.session-workspace.studio-plugin-disabled')}</p>
          {library && (
            <Button size="sm" variant="primary" onClick={library.openMarket}>
              {t('ui.session-workspace.studio-install-from-market')}
            </Button>
          )}
        </div>
      </div>
    );
  }

  return (
    <div
      className={styles.root}
      hidden={hidden}
      data-testid="plugin-studio-tab"
      data-studio-doc-id={docId}
      data-studio-type={studioType}
    >
      <PluginSlotFrame slotItem={slotItem} fill visible={!hidden} context={context} />
    </div>
  );
};
