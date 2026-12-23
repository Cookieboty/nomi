import { Badge, Button, Icon, t, useLocale } from '@nomi-ai/ui';
import {
  IconArrowLeft,
  IconCheck,
  IconFileText,
  IconHistory,
  IconLayoutBoard,
  IconMessagePlus,
  IconPhoto,
  IconPlus,
  IconPresentation,
  IconSearch,
  IconStack2,
  IconTable,
  IconTrash,
  IconWorld,
} from '@tabler/icons-react';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import { useSelectionActions } from '../../contexts/SelectionActionsContext';
import { hostAssetUrl } from '../../services/api';
import {
  ARTIFACT_KINDS,
  artifactKindLabelKey,
  matchesArtifactQuery,
  normalizeArtifactSessionId,
  studioTypeToArtifactKind,
  useSessionArtifacts,
  type ArtifactKind,
  type ArtifactScopeMode,
} from '../../services/artifacts';
import { requestDeliveryTargetCompose } from '../../services/deliveryTarget';
import { getInstalledPlugins, getPluginStudios, subscribePlugins } from '../../services/plugins';
import {
  acceptStudioRevision,
  createStudioDoc,
  deleteStudioDoc,
  findPluginForStudioType,
  getStudioDoc,
  listStudioRevisions,
  pickLocalizedTitle,
  restoreStudioRevision,
  subscribeStudioDocChanged,
  type StudioDocIndexEntry,
  type StudioDocView,
  type StudioRevision,
} from '../../services/studio';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import type { PluginStudioTarget } from '../../utils/sideTabs';
import { DocumentPreview } from '../AssetLibrary/DocumentPreview';
import { ImageViewer, type AssetItem } from '../AssetLibrary/ImageViewer';
import { confirmDialog, promptDialog } from '../ConfirmDialog';

import styles from './ArtifactsTab.module.css';

export function kindIcon(kind: ArtifactKind) {
  switch (kind) {
    case 'canvas':
      return IconLayoutBoard;
    case 'slides':
      return IconPresentation;
    case 'doc':
      return IconFileText;
    case 'web':
      return IconWorld;
    case 'sheet':
      return IconTable;
    case 'image':
      return IconPhoto;
    default:
      return IconStack2;
  }
}

export const ArtifactsTab: React.FC<{
  hidden?: boolean;
  sessionId?: string | null;
  projectId?: string | null;
  initialDocId?: string;
  version?: number;
  fromVersion?: number;
  initialKindFilter?: string;
  onOpenPluginStudio?: (target: PluginStudioTarget) => void;
  onComposeText?: (text: string) => void;
}> = ({
  hidden = false,
  sessionId,
  projectId,
  initialDocId,
  version,
  fromVersion,
  initialKindFilter,
  onOpenPluginStudio,
  onComposeText,
}) => {
  const library = useLibrary();
  const locale = useLocale();
  const selectionActions = useSelectionActions();
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const installedPlugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);

  const [scopeMode, setScopeMode] = useState<ArtifactScopeMode>('session');
  const effectiveScope: ArtifactScopeMode =
    scopeMode === 'project' && !projectId ? 'session' : scopeMode;

  const [kindFilter, setKindFilter] = useState<ArtifactKind | 'all'>(() =>
    initialKindFilter && ARTIFACT_KINDS.includes(initialKindFilter as ArtifactKind)
      ? (initialKindFilter as ArtifactKind)
      : 'all',
  );
  const [query, setQuery] = useState('');
  const [createMenuOpen, setCreateMenuOpen] = useState(false);
  const [selectedDocId, setSelectedDocId] = useState<string | null>(initialDocId ?? null);
  const [docView, setDocView] = useState<StudioDocView | null>(null);
  const [revisions, setRevisions] = useState<StudioRevision[]>([]);
  const [showRevisions, setShowRevisions] = useState(false);
  const [viewerImage, setViewerImage] = useState<AssetItem | null>(null);
  const docSeqRef = useRef(0);
  const prevSessionRef = useRef(sessionId);

  useEffect(() => {
    if (prevSessionRef.current === sessionId) return;
    prevSessionRef.current = sessionId;
    if (!initialDocId) {
      docSeqRef.current += 1;
      queueMicrotask(() => {
        setSelectedDocId(null);
        setDocView(null);
        setRevisions([]);
        setShowRevisions(false);
      });
    }
  }, [sessionId, initialDocId]);

  useEffect(() => {
    if (initialDocId) queueMicrotask(() => setSelectedDocId(initialDocId));
  }, [initialDocId]);

  useEffect(() => {
    if (initialKindFilter && ARTIFACT_KINDS.includes(initialKindFilter as ArtifactKind)) {
      queueMicrotask(() => setKindFilter(initialKindFilter as ArtifactKind));
    }
  }, [initialKindFilter]);

  const { entries, images, countsByKind, reload } = useSessionArtifacts({
    sessionId,
    projectId,
    scopeMode: effectiveScope,
    active: !hidden && !!library?.enabled,
  });

  const studioPlugins = useMemo(() => {
    void installedPlugins;
    return wb.safeMode ? [] : getPluginStudios();
  }, [installedPlugins, wb.safeMode]);

  const loadSelectedDoc = useCallback(async (docId: string) => {
    const seq = ++docSeqRef.current;
    try {
      const [view, revs] = await Promise.all([
        getStudioDoc(docId, true),
        listStudioRevisions(docId).catch(() => []),
      ]);
      if (seq !== docSeqRef.current) return;
      setDocView(view);
      setRevisions(revs);
    } catch {
      if (seq !== docSeqRef.current) return;
      setDocView(null);
      setRevisions([]);
    }
  }, []);

  useEffect(() => {
    if (!selectedDocId || hidden) return;
    queueMicrotask(() => void loadSelectedDoc(selectedDocId));
    return subscribeStudioDocChanged((ev) => {
      if (ev.docId === selectedDocId) {
        void loadSelectedDoc(selectedDocId);
      }
    });
  }, [selectedDocId, hidden, loadSelectedDoc]);

  const filteredEntries = useMemo(() => {
    return entries.filter((entry) => {
      if (kindFilter !== 'all' && entry.kind !== kindFilter) return false;
      return matchesArtifactQuery(entry, query);
    });
  }, [entries, kindFilter, query]);

  const handleOpenInPlugin = useCallback(
    (doc: Pick<StudioDocIndexEntry, 'id' | 'studioType' | 'title'>) => {
      if (wb.safeMode || !onOpenPluginStudio) return false;
      const plugin = findPluginForStudioType(doc.studioType);
      if (!plugin) return false;
      onOpenPluginStudio({
        pluginId: plugin.pluginId,
        studioType: doc.studioType,
        docId: doc.id,
        title: doc.title,
      });
      return true;
    },
    [wb.safeMode, onOpenPluginStudio],
  );

  const handleCreateArtifact = useCallback(
    async (studioType: string, defaultTitle: string, preferredPluginId?: string) => {
      setCreateMenuOpen(false);
      const inputTitle = await promptDialog({
        title: t('ui.session-workspace.artifacts-new'),
        defaultValue: defaultTitle,
        placeholder: t('ui.session-workspace.studio-new-doc-placeholder'),
      });
      const title = inputTitle?.trim();
      if (!title) return;
      const normSession = normalizeArtifactSessionId(sessionId);
      const doc = await createStudioDoc({
        studioType,
        title,
        ...(normSession ? { sessionId: normSession } : {}),
        ...(projectId ? { projectId } : {}),
      });
      reload();
      const plugin = !wb.safeMode ? findPluginForStudioType(studioType, preferredPluginId) : null;
      if (plugin && onOpenPluginStudio) {
        onOpenPluginStudio({
          pluginId: plugin.pluginId,
          studioType,
          docId: doc.id,
          title: doc.title,
        });
      } else {
        setSelectedDocId(doc.id);
      }
    },
    [sessionId, projectId, reload, wb.safeMode, onOpenPluginStudio],
  );

  const handleAttachDoc = useCallback(
    (doc: { id: string; title: string; studioType: string }) => {
      if (!selectionActions) return;
      selectionActions.addToChat({
        source: `${t('ui.session-workspace.artifacts-tab')} · ${doc.title}`,
        text: `doc: studio://doc/${doc.id} (${doc.studioType})`,
      });
    },
    [selectionActions],
  );

  const handleAcceptAll = useCallback(async () => {
    if (!selectedDocId) return;
    await acceptStudioRevision(selectedDocId);
    await loadSelectedDoc(selectedDocId);
    reload();
  }, [selectedDocId, loadSelectedDoc, reload]);

  const handleRestoreRevision = useCallback(
    async (revision: number) => {
      if (!selectedDocId) return;
      const ok = await confirmDialog({
        title: t('ui.session-workspace.artifacts-revisions'),
        message: t('ui.session-workspace.artifacts-restore-confirm', revision),
      });
      if (!ok) return;
      await restoreStudioRevision(selectedDocId, revision);
      await loadSelectedDoc(selectedDocId);
      reload();
    },
    [selectedDocId, loadSelectedDoc, reload],
  );

  const handleDeleteDoc = useCallback(
    async (doc: Pick<StudioDocIndexEntry, 'id' | 'title'>) => {
      const ok = await confirmDialog({
        title: t('ui.media.delete-artifact-title'),
        message: t('ui.media.delete-artifact-body', doc.title),
        danger: true,
      });
      if (!ok) return;
      await deleteStudioDoc(doc.id);
      if (selectedDocId === doc.id) {
        setSelectedDocId(null);
        setDocView(null);
        setShowRevisions(false);
      }
      reload();
    },
    [selectedDocId, reload],
  );

  if (
    selectedDocId &&
    docView?.document.id === selectedDocId &&
    docView.document.studioType === 'markdown'
  ) {
    return (
      <section className={styles.root} hidden={hidden}>
        <DocumentPreview
          key={selectedDocId}
          docId={selectedDocId}
          version={selectedDocId === initialDocId ? version : undefined}
          fromVersion={selectedDocId === initialDocId ? fromVersion : undefined}
          onBack={() => {
            setSelectedDocId(null);
            setDocView(null);
          }}
        />
      </section>
    );
  }
  if (library && !library.enabled)
    return (
      <section hidden={hidden} className={styles.root}>
        {selectedDocId && !docView ? null : (
          <Button onClick={library.openMarket}>{t('ui.media.artifact-enable')}</Button>
        )}
      </section>
    );
  if (selectedDocId && docView && docView.document.id === selectedDocId) {
    const doc = docView.document;
    const itemList = Object.values(doc.items ?? {}).sort(
      (a, b) => (a.layout?.order ?? 0) - (b.layout?.order ?? 0),
    );
    const hasPlugin = !wb.safeMode && !!findPluginForStudioType(doc.studioType);
    const changedItems = itemList.filter((x) => x.changed);

    return (
      <section
        className={styles.root}
        hidden={hidden}
        data-testid="artifacts-tab"
        data-artifacts-view="inspector"
      >
        <header className={styles.inspectorHead}>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => {
              setSelectedDocId(null);
              setShowRevisions(false);
            }}
            data-testid="artifacts-back-list"
          >
            <Icon icon={IconArrowLeft} size={14} />
            {t('ui.session-workspace.artifacts-back')}
          </Button>
          <h3 className={styles.inspectorTitle}>{doc.title}</h3>
          <Badge tone="neutral">v{doc.contentVersion ?? doc.headRevision}</Badge>
          <Badge tone="neutral">
            {t(artifactKindLabelKey(studioTypeToArtifactKind(doc.studioType)))}
          </Badge>
          <span className={styles.spacer} />
          <Button
            size="sm"
            variant={showRevisions ? 'primary' : 'ghost'}
            onClick={() => setShowRevisions((v) => !v)}
            data-testid="artifacts-toggle-revisions"
          >
            <Icon icon={IconHistory} size={14} />
            {t('ui.session-workspace.artifacts-revisions')} ({revisions.length})
          </Button>
          {changedItems.length > 0 && (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => void handleAcceptAll()}
              data-testid="artifacts-accept-all"
            >
              <Icon icon={IconCheck} size={14} />
              {t('ui.session-workspace.artifacts-accept-changes')}
            </Button>
          )}
          {selectionActions && (
            <Button
              size="sm"
              variant="secondary"
              onClick={() => handleAttachDoc(doc)}
              data-testid="artifacts-attach-chat"
            >
              <Icon icon={IconMessagePlus} size={14} />
              {t('ui.session-workspace.artifacts-attach')}
            </Button>
          )}
          {hasPlugin && onOpenPluginStudio && (
            <Button
              size="sm"
              variant="primary"
              onClick={() => void handleOpenInPlugin(doc)}
              data-testid="artifacts-open-studio"
            >
              {t('ui.session-workspace.studio-open-in')}
            </Button>
          )}
          <Button
            size="sm"
            variant="ghost"
            onClick={() => void handleDeleteDoc(doc)}
            data-testid={`artifact-delete-${doc.id}`}
          >
            <Icon icon={IconTrash} size={14} />
            {t('ui.foundation.delete')}
          </Button>
        </header>

        <div className={styles.inspectorBody}>
          {showRevisions && (
            <div className={styles.section} data-testid="artifacts-revisions-panel">
              <h4 className={styles.sectionTitle}>
                {t('ui.session-workspace.artifacts-revisions')}
              </h4>
              {revisions.length === 0 ? (
                <p className={styles.empty}>{t('ui.session-workspace.artifacts-empty')}</p>
              ) : (
                revisions.map((rev) => (
                  <div key={rev.revision} className={styles.revisionRow}>
                    <div>
                      <strong>v{rev.revision}</strong> · {rev.author} · {rev.summary}
                    </div>
                    {rev.revision !== doc.headRevision && (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => void handleRestoreRevision(rev.revision)}
                        data-testid={`artifacts-restore-${rev.revision}`}
                      >
                        {t('ui.session-workspace.artifacts-restore')}
                      </Button>
                    )}
                  </div>
                ))
              )}
            </div>
          )}

          <div className={styles.section}>
            <h4 className={styles.sectionTitle}>
              {t('ui.session-workspace.artifacts-items-count', itemList.length)}
            </h4>
            {itemList.length === 0 ? (
              <p className={styles.empty}>{t('ui.session-workspace.artifacts-no-items')}</p>
            ) : (
              itemList.map((item) => {
                const payload = docView.payloads?.[item.id];
                return (
                  <div
                    key={item.id}
                    className={styles.itemCard}
                    data-testid={`artifact-item-${item.id}`}
                  >
                    <div className={styles.itemHead}>
                      <span className={styles.itemName}>{item.title}</span>
                      <Badge tone="neutral">{item.contentType}</Badge>
                      {item.changed && (
                        <Badge tone="accent">{t('ui.session-workspace.artifacts-changed')}</Badge>
                      )}
                    </div>
                    {payload && <pre className={styles.payloadPre}>{payload}</pre>}
                  </div>
                );
              })
            )}
          </div>

          {doc.annotations && doc.annotations.length > 0 && (
            <div className={styles.section}>
              <h4 className={styles.sectionTitle}>
                {t('ui.session-workspace.artifacts-comments')} ({doc.annotations.length})
              </h4>
              {doc.annotations.map((ann) => (
                <div key={ann.id} className={styles.itemCard}>
                  <div className={styles.itemHead}>
                    <Badge tone={ann.status === 'open' ? 'accent' : 'neutral'}>{ann.status}</Badge>
                    <span className={styles.itemName}>{ann.author}</span>
                  </div>
                  <div>{ann.body}</div>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>
    );
  }

  return (
    <section
      className={styles.root}
      hidden={hidden}
      data-testid="artifacts-tab"
      data-artifacts-view="list"
    >
      <header className={styles.header}>
        <div
          className={styles.scopeSwitch}
          role="group"
          aria-label={t('ui.session-workspace.artifacts-scope')}
        >
          <button
            type="button"
            className={styles.scopeBtn}
            aria-pressed={effectiveScope === 'session'}
            onClick={() => setScopeMode('session')}
            data-testid="artifacts-scope-session"
          >
            {t('ui.session-workspace.artifacts-scope-session')}
          </button>
          {projectId && (
            <button
              type="button"
              className={styles.scopeBtn}
              aria-pressed={effectiveScope === 'project'}
              onClick={() => setScopeMode('project')}
              data-testid="artifacts-scope-project"
            >
              {t('ui.session-workspace.artifacts-scope-project')}
            </button>
          )}
          <button
            type="button"
            className={styles.scopeBtn}
            aria-pressed={effectiveScope === 'all'}
            onClick={() => setScopeMode('all')}
          >
            {t('ui.providers-schedule.all')}
          </button>
        </div>

        <label className={styles.searchWrap}>
          <Icon icon={IconSearch} size={14} />
          <input
            type="search"
            className={styles.searchInput}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t('ui.session-workspace.artifacts-search')}
            aria-label={t('ui.session-workspace.artifacts-search')}
            data-testid="artifacts-search"
          />
        </label>

        <span className={styles.spacer} />

        {library?.enabled && (
          <Button
            size="sm"
            variant="ghost"
            onClick={library.openLibrary}
            data-testid="artifacts-open-library"
          >
            {t('ui.media.artifact-open')}
          </Button>
        )}

        {studioPlugins.length > 0 && (
          <div className={styles.createWrap}>
            <Button
              size="sm"
              variant="primary"
              onClick={() => setCreateMenuOpen((v) => !v)}
              data-testid="artifacts-new-button"
            >
              <Icon icon={IconPlus} size={14} />
              {t('ui.session-workspace.artifacts-new')}
            </Button>
            {createMenuOpen && (
              <div className={styles.createMenu} role="menu" data-testid="artifacts-new-menu">
                {studioPlugins.map((plugin) => {
                  const label =
                    pickLocalizedTitle(plugin.title, locale) ||
                    t('ui.session-workspace.studio-untitled');
                  const IconComp = kindIcon(studioTypeToArtifactKind(plugin.studioType));
                  return (
                    <button
                      key={`${plugin.pluginId}:${plugin.id}`}
                      type="button"
                      role="menuitem"
                      className={styles.createOption}
                      onClick={() =>
                        void handleCreateArtifact(plugin.studioType, label, plugin.pluginId)
                      }
                    >
                      <Icon icon={IconComp} size={14} />
                      <span>{label}</span>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        )}
      </header>

      <div
        className={styles.kindBar}
        role="group"
        aria-label={t('ui.session-workspace.artifacts-kinds')}
      >
        {(['all', ...ARTIFACT_KINDS] as const).map((k) => {
          const count = countsByKind.get(k) ?? 0;
          if (k !== 'all' && count === 0) return null;
          return (
            <button
              key={k}
              type="button"
              className={styles.kindChip}
              aria-pressed={kindFilter === k}
              onClick={() => setKindFilter(k)}
              data-testid={`artifacts-kind-${k}`}
            >
              <span>
                {k === 'all' ? t('ui.providers-schedule.all') : t(artifactKindLabelKey(k))}
              </span>
              <span>{count}</span>
            </button>
          );
        })}
      </div>

      <div className={styles.body}>
        {filteredEntries.length === 0 ? (
          <div className={styles.empty} data-testid="artifacts-empty">
            <p>{t('ui.session-workspace.artifacts-empty')}</p>
            {onComposeText && (
              <Button
                size="sm"
                variant="secondary"
                data-testid="artifacts-quick-generate-images"
                onClick={() => {
                  const prompt = t('ui.media.quick-generate-images-prompt');
                  onComposeText(prompt);
                  requestDeliveryTargetCompose('images', prompt);
                }}
              >
                {t('ui.media.quick-generate-images-cta')}
              </Button>
            )}
          </div>
        ) : (
          <div className={styles.grid} data-testid="artifacts-grid">
            {filteredEntries.map((entry) => {
              if (entry.source === 'image') {
                const img = entry.image;
                return (
                  <article
                    key={entry.id}
                    className={styles.card}
                    data-testid={`artifact-card-${img.file}`}
                  >
                    <div
                      className={styles.thumbWrap}
                      role="button"
                      tabIndex={0}
                      aria-label={entry.title}
                      onClick={() => setViewerImage(img)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault();
                          setViewerImage(img);
                        }
                      }}
                    >
                      <img
                        className={styles.thumbImg}
                        src={hostAssetUrl(img.url)}
                        alt=""
                        loading="lazy"
                      />
                    </div>
                    <div className={styles.cardHead}>
                      <span className={styles.cardTitle}>{entry.title}</span>
                    </div>
                    <div className={styles.cardMeta}>
                      <Badge tone="neutral">{t('ui.providers-schedule.image')}</Badge>
                      {img.width && img.height ? <span>{`${img.width}×${img.height}`}</span> : null}
                    </div>
                    <div className={styles.cardActions}>
                      <Button size="sm" variant="secondary" onClick={() => setViewerImage(img)}>
                        {t('ui.session-workspace.artifacts-inspect')}
                      </Button>
                    </div>
                  </article>
                );
              }
              const doc = entry.doc;
              const hasPlugin =
                doc.studioType !== 'markdown' &&
                !wb.safeMode &&
                !!findPluginForStudioType(doc.studioType);
              return (
                <article
                  key={entry.id}
                  className={styles.card}
                  data-testid={`artifact-card-${doc.id}`}
                >
                  <div className={styles.cardHead}>
                    <span className={styles.cardIcon}>
                      <Icon icon={kindIcon(entry.kind)} size={16} />
                    </span>
                    <div className={styles.cardTitleWrap}>
                      <span className={styles.cardTitle}>{doc.title}</span>
                      <div className={styles.cardMeta}>
                        <span>{t(artifactKindLabelKey(entry.kind))}</span>
                        <span>v{doc.contentVersion ?? doc.headRevision}</span>
                        <span>
                          {t('ui.session-workspace.artifacts-items-count', doc.itemCount)}
                        </span>
                      </div>
                    </div>
                  </div>
                  {(doc.changedCount > 0 || doc.openComments > 0) && (
                    <div className={styles.cardMeta}>
                      {doc.changedCount > 0 && (
                        <Badge tone="accent">
                          {t('ui.session-workspace.artifacts-changed-count', doc.changedCount)}
                        </Badge>
                      )}
                      {doc.openComments > 0 && (
                        <Badge tone="neutral">
                          {t('ui.session-workspace.artifacts-comments-count', doc.openComments)}
                        </Badge>
                      )}
                    </div>
                  )}
                  <div className={styles.cardActions}>
                    {hasPlugin && onOpenPluginStudio && (
                      <Button
                        size="sm"
                        variant="primary"
                        onClick={() => void handleOpenInPlugin(doc)}
                        data-testid={`artifact-open-studio-${doc.id}`}
                      >
                        {t('ui.session-workspace.studio-open-in')}
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => setSelectedDocId(doc.id)}
                      data-testid={`artifact-inspect-${doc.id}`}
                    >
                      {t('ui.session-workspace.artifacts-inspect')}
                    </Button>
                    {doc.studioType === 'markdown' && library ? (
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => library.attach(doc, 'reference')}
                      >
                        {t('ui.media.artifact-reference')}
                      </Button>
                    ) : (
                      selectionActions && (
                        <Button
                          size="sm"
                          variant="ghost"
                          aria-label={t('ui.session-workspace.artifacts-attach')}
                          onClick={() => handleAttachDoc(doc)}
                          data-testid={`artifact-attach-${doc.id}`}
                        >
                          <Icon icon={IconMessagePlus} size={13} />
                        </Button>
                      )
                    )}
                    <Button
                      size="sm"
                      variant="ghost"
                      aria-label={t('ui.foundation.delete')}
                      onClick={() => void handleDeleteDoc(doc)}
                      data-testid={`artifact-delete-${doc.id}`}
                    >
                      <Icon icon={IconTrash} size={13} />
                    </Button>
                  </div>
                </article>
              );
            })}
          </div>
        )}
      </div>

      {viewerImage && (
        <ImageViewer
          item={viewerImage}
          items={images}
          onNavigate={setViewerImage}
          onClose={() => setViewerImage(null)}
          onChange={(next) => {
            setViewerImage(next);
            reload();
          }}
          {...(onComposeText
            ? {
                onCompose: (text: string) => {
                  setViewerImage(null);
                  onComposeText(text);
                },
              }
            : {})}
        />
      )}
    </section>
  );
};
