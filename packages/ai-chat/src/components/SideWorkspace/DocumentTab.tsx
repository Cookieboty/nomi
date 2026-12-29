import { Badge, Button, Icon, t } from '@nomi-ai/ui';
import { IconFileText, IconPuzzle } from '@tabler/icons-react';
import React, { useState, useSyncExternalStore } from 'react';

import { useLibrary, useLibraryPlugin } from '../../contexts/ArtifactLibrary';
import {
  artifactKindLabelKey,
  studioTypeToArtifactKind,
  useSessionArtifacts,
} from '../../services/artifacts';
import { getInstalledPlugins, subscribePlugins } from '../../services/plugins';
import { findPluginForStudioType } from '../../services/studio';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import type { PluginStudioTarget } from '../../utils/sideTabs';
import { artifactKindIcon, DocumentPreview } from '../AssetLibrary/DocumentPreview';
import docStyles from '../AssetLibrary/Documents.module.css';

import styles from './PluginStudioTab.module.css';

export const DocumentTab: React.FC<{
  hidden?: boolean;
  docId?: string;
  version?: number;
  fromVersion?: number;
  sessionId?: string | null;
  projectId?: string | null;
  onSelectDoc?: (docId?: string) => void;
  onOpenPluginStudio?: (target: PluginStudioTarget) => void;
  onBack?: () => void;
}> = ({
  hidden = false,
  docId,
  version,
  fromVersion,
  sessionId,
  projectId,
  onSelectDoc,
  onOpenPluginStudio,
  onBack,
}) => {
  const library = useLibrary();
  const { slotKey, safeMode } = useLibraryPlugin();
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const installedPlugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const effectiveSessionId = sessionId ?? library?.sessionId ?? null;

  const [selectedDocId, setSelectedDocId] = useState<string | undefined>(docId);
  const [prevDocId, setPrevDocId] = useState<string | undefined>(docId);
  const [prevSessionId, setPrevSessionId] = useState<string | null>(effectiveSessionId);
  if (prevDocId !== docId || prevSessionId !== effectiveSessionId) {
    const docChanged = prevDocId !== docId;
    setPrevDocId(docId);
    setPrevSessionId(effectiveSessionId);
    if (docChanged) {
      setSelectedDocId(docId);
    } else if (!onSelectDoc && !docId) {
      setSelectedDocId(undefined);
    }
  }

  const activeDocId = onSelectDoc ? docId : selectedDocId;
  const selectDoc = (nextDocId?: string) => {
    if (onSelectDoc) {
      onSelectDoc(nextDocId);
    } else {
      setSelectedDocId(nextDocId);
    }
  };

  const { studioDocs, loading } = useSessionArtifacts({
    sessionId: effectiveSessionId,
    projectId,
    scopeMode: 'session',
    active: !hidden,
    includeImages: false,
  });

  if (activeDocId) {
    return (
      <section className={styles.root} hidden={hidden} data-testid="artifacts-tab">
        <DocumentPreview
          key={JSON.stringify([activeDocId, version, fromVersion])}
          docId={activeDocId}
          version={activeDocId === docId ? version : undefined}
          fromVersion={activeDocId === docId ? fromVersion : undefined}
          onOpenPluginStudio={onOpenPluginStudio}
          onBack={() => {
            if (studioDocs.length > 0) {
              selectDoc(undefined);
            } else {
              onBack?.();
            }
          }}
        />
      </section>
    );
  }

  if (studioDocs.length > 0) {
    void installedPlugins;
    return (
      <section className={styles.root} hidden={hidden} data-testid="artifacts-tab">
        <div className={docStyles.listRoot} data-testid="artifacts-session-list">
          <header className={docStyles.listHead}>
            <div className={docStyles.listTitleGroup}>
              <Icon icon={IconFileText} size={16} className={styles.fallbackIcon} />
              <span className={docStyles.listTitle}>{t('ui.session-workspace.artifacts-tab')}</span>
              <Badge tone="neutral">{studioDocs.length}</Badge>
            </div>
            {library && slotKey && !safeMode && (
              <Button size="sm" variant="ghost" onClick={library.openLibrary}>
                <Icon icon={IconPuzzle} size={14} />
                {t('ui.media.artifact-open')}
              </Button>
            )}
          </header>
          <div className={docStyles.listBody}>
            {studioDocs.map((doc) => {
              const kind = studioTypeToArtifactKind(doc.studioType);
              const isMarkdown = doc.studioType === 'markdown';
              const docTitle = doc.title || t('ui.session-workspace.studio-untitled');
              const plugin =
                !isMarkdown && !wb.safeMode && !safeMode
                  ? findPluginForStudioType(doc.studioType)
                  : null;
              const canOpenPlugin = Boolean(plugin && onOpenPluginStudio);
              const openPrimary = () => {
                if (canOpenPlugin && plugin && onOpenPluginStudio) {
                  onOpenPluginStudio({
                    pluginId: plugin.pluginId,
                    studioType: doc.studioType,
                    docId: doc.id,
                    title: docTitle,
                  });
                } else {
                  selectDoc(doc.id);
                }
              };
              return (
                <article
                  key={doc.id}
                  className={docStyles.card}
                  data-testid={`artifact-card-${doc.id}`}
                >
                  <button type="button" className={docStyles.cardMain} onClick={openPrimary}>
                    <span className={docStyles.previewIcon} aria-hidden>
                      <Icon icon={artifactKindIcon(kind)} size={15} />
                    </span>
                    <span className={docStyles.cardText}>
                      <span className={docStyles.cardTitle} title={docTitle}>
                        {docTitle}
                      </span>
                      <span className={docStyles.cardMeta}>
                        <span>{t(artifactKindLabelKey(kind))}</span>
                        <span>v{doc.contentVersion ?? doc.headRevision ?? 1}</span>
                        {!isMarkdown && (
                          <span>
                            {t('ui.session-workspace.artifacts-items-count', doc.itemCount)}
                          </span>
                        )}
                        {doc.changedCount > 0 && (
                          <Badge tone="accent">
                            {t('ui.session-workspace.studio-pending-review', doc.changedCount)}
                          </Badge>
                        )}
                        {doc.openComments > 0 && (
                          <Badge tone="neutral">
                            {t('ui.session-workspace.artifacts-comments-count', doc.openComments)}
                          </Badge>
                        )}
                      </span>
                    </span>
                  </button>
                  <div className={docStyles.cardActions}>
                    {canOpenPlugin && plugin && onOpenPluginStudio && (
                      <Button
                        size="sm"
                        variant="primary"
                        data-testid={`artifact-open-studio-${doc.id}`}
                        onClick={() =>
                          onOpenPluginStudio({
                            pluginId: plugin.pluginId,
                            studioType: doc.studioType,
                            docId: doc.id,
                            title: docTitle,
                          })
                        }
                      >
                        {t('ui.session-workspace.studio-open-in')}
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="secondary"
                      data-testid={`artifact-inspect-${doc.id}`}
                      onClick={() => selectDoc(doc.id)}
                    >
                      {t('ui.session-workspace.artifacts-inspect')}
                    </Button>
                  </div>
                </article>
              );
            })}
          </div>
        </div>
      </section>
    );
  }

  if (loading) {
    return <section className={styles.root} hidden={hidden} data-testid="artifacts-tab" />;
  }

  return (
    <section className={styles.root} hidden={hidden} data-testid="artifacts-tab">
      <div className={styles.fallback}>
        <Icon icon={IconFileText} size={28} className={styles.fallbackIcon} />
        <div className={styles.fallbackTitle}>{t('ui.session-workspace.artifacts-tab')}</div>
        <p className={styles.fallbackText}>{t('ui.session-workspace.artifacts-empty')}</p>
        {library && !safeMode && (
          <Button
            size="sm"
            variant="primary"
            onClick={slotKey ? library.openLibrary : library.openMarket}
          >
            <Icon icon={IconPuzzle} size={14} />
            {t(
              slotKey
                ? 'ui.media.artifact-open'
                : 'ui.session-workspace.studio-install-from-market',
            )}
          </Button>
        )}
      </div>
    </section>
  );
};
