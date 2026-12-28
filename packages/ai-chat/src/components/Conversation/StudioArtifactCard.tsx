import { Icon, t } from '@nomi-ai/ui';
import { IconLayoutBoard as LayoutBoard } from '@tabler/icons-react';
import React, { useMemo, useSyncExternalStore } from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import { useSubagentPane } from '../../contexts/SubagentPaneContext';
import { getInstalledPlugins, subscribePlugins } from '../../services/plugins';
import { findPluginForStudioType } from '../../services/studio';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import { baseToolName, type ToolCall } from '../../utils/toolTrace';

import styles from './StudioArtifactCard.module.css';

const STUDIO_CARD_TOOLS = new Set([
  'studio_create_doc',
  'studio_upsert_items',
  'studio_arrange_layout',
  'studio_resolve_annotation',
  'studio_link_items',
  'artifact_import_images',
]);

export interface StudioArtifactInfo {
  tool: string;
  docId: string;
  studioType: string;
  title: string;
  itemCount: number;
  updatedCount: number;
  changedCount: number;
  openComments: number;
  edgeCount: number;
}

export function extractStudioArtifact(call: ToolCall): StudioArtifactInfo | null {
  if (call.status !== 'done' || !call.output) return null;
  const tool = baseToolName(call.name);
  if (!STUDIO_CARD_TOOLS.has(tool)) return null;
  try {
    const o = JSON.parse(call.output) as Record<string, unknown>;
    if (!o || o.ok !== true) return null;
    const docId = typeof o.docId === 'string' ? o.docId.trim() : '';
    const studioType = typeof o.studioType === 'string' ? o.studioType.trim() : '';
    if (!docId || !studioType) return null;
    const title = typeof o.title === 'string' ? o.title.trim() : '';
    const updatedItemIds = Array.isArray(o.updatedItemIds) ? o.updatedItemIds : [];
    const itemCount = typeof o.itemCount === 'number' ? o.itemCount : 0;
    const changedCount = typeof o.changedCount === 'number' ? o.changedCount : 0;
    const openComments = typeof o.openComments === 'number' ? o.openComments : 0;
    const edgeCount = typeof o.edgeCount === 'number' ? o.edgeCount : 0;
    return {
      tool,
      docId,
      studioType,
      title,
      itemCount,
      updatedCount: updatedItemIds.length || itemCount,
      changedCount,
      openComments,
      edgeCount,
    };
  } catch {
    return null;
  }
}

function summaryText(info: StudioArtifactInfo): string {
  switch (info.tool) {
    case 'studio_create_doc':
      return t('ui.session-workspace.studio-created-doc');
    case 'studio_upsert_items':
    case 'artifact_import_images':
      return t('ui.session-workspace.studio-updated-items', info.updatedCount);
    case 'studio_arrange_layout':
      return t('ui.session-workspace.studio-arranged-layout', info.itemCount);
    case 'studio_resolve_annotation':
      return t('ui.session-workspace.studio-resolved-comment');
    case 'studio_link_items':
      return t('ui.session-workspace.studio-linked-items', info.edgeCount);
    default:
      return t('ui.session-workspace.studio-updated-items', info.itemCount);
  }
}

export const StudioArtifactCard: React.FC<{ call: ToolCall }> = ({ call }) => {
  const pane = useSubagentPane();
  const library = useLibrary();
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const installedPlugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const info = useMemo(() => extractStudioArtifact(call), [call]);
  const plugin = useMemo(() => {
    void installedPlugins;
    if (!info || wb.safeMode) return null;
    return findPluginForStudioType(info.studioType);
  }, [info, installedPlugins, wb.safeMode]);

  if (!info) return null;

  const docTitle = info.title || t('ui.session-workspace.studio-untitled');
  const canOpenPlugin = Boolean(plugin && pane?.openPluginStudio);
  const canOpenMarket = Boolean(!wb.safeMode && !plugin && library);
  const canOpen = canOpenPlugin || canOpenMarket;

  return (
    <div
      className={styles.card}
      data-testid="studio-artifact-card"
      data-doc-id={info.docId}
      data-studio-type={info.studioType}
    >
      <div className={styles.info}>
        <span className={styles.iconBox} aria-hidden="true">
          <Icon icon={LayoutBoard} size={16} />
        </span>
        <div className={styles.metaCol}>
          <div className={styles.titleRow}>
            <span className={styles.title} title={docTitle}>
              {docTitle}
            </span>
            <span className={styles.typeChip}>{info.studioType}</span>
          </div>
          <div className={styles.subRow}>
            <span>{summaryText(info)}</span>
            {info.changedCount > 0 ? (
              <span className={styles.pendingBadge}>
                {t('ui.session-workspace.studio-pending-review', info.changedCount)}
              </span>
            ) : null}
            {info.openComments > 0 ? (
              <span className={styles.pendingBadge}>
                {t('ui.session-workspace.studio-open-comments', info.openComments)}
              </span>
            ) : null}
          </div>
        </div>
      </div>
      <button
        type="button"
        className={styles.openBtn}
        data-testid="studio-artifact-open"
        disabled={!canOpen}
        onClick={() => {
          if (canOpenPlugin && plugin && pane?.openPluginStudio) {
            pane.openPluginStudio({
              pluginId: plugin.pluginId,
              studioType: info.studioType,
              docId: info.docId,
              title: docTitle,
            });
            return;
          }
          if (canOpenMarket && library) {
            library.openMarket();
          }
        }}
      >
        {plugin
          ? t('ui.session-workspace.studio-open-in')
          : wb.safeMode
            ? t('ui.session-workspace.studio-safe-mode')
            : canOpenMarket
              ? t('ui.session-workspace.studio-install-from-market')
              : t('ui.session-workspace.studio-no-plugin')}
      </button>
    </div>
  );
};
