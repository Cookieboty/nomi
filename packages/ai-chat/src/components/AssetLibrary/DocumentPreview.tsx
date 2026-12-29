import { Badge, Button, Icon, Select, t } from '@nomi-ai/ui';
import {
  IconArrowLeft,
  IconFileText,
  IconLayoutBoard,
  IconPhoto,
  IconPresentation,
  IconStack2,
  IconTable,
  IconWorld,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import { api } from '../../services/api';
import {
  artifactKindLabelKey,
  studioTypeToArtifactKind,
  type ArtifactKind,
} from '../../services/artifacts';
import { getInstalledPlugins, subscribePlugins } from '../../services/plugins';
import {
  acceptStudioRevision,
  findPluginForStudioType,
  listStudioRevisions,
  subscribeStudioDocChanged,
  type StudioDocView,
} from '../../services/studio';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';
import { diffStrings } from '../../utils/lineDiff';
import type { PluginStudioTarget } from '../../utils/sideTabs';
import { DiffView } from '../Conversation/DiffView';
import { Markdown } from '../Conversation/Markdown';

import styles from './Documents.module.css';

export function artifactKindIcon(kind: ArtifactKind) {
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

type Snapshot = {
  current: StudioDocView;
  prior?: StudioDocView | null;
  latest: number;
  versions: number[];
};

type PreviewProps = {
  docId: string;
  version?: number;
  fromVersion?: number;
  onBack: () => void;
  onOpenPluginStudio?: (target: PluginStudioTarget) => void;
};

export function DocumentPreview(props: PreviewProps) {
  const { docId, version, fromVersion } = props;
  return <RevisionPreview key={JSON.stringify([docId, version, fromVersion])} {...props} />;
}

function RevisionPreview({
  docId,
  version,
  fromVersion,
  onBack,
  onOpenPluginStudio,
}: PreviewProps) {
  const library = useLibrary();
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const installedPlugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const [chosen, setChosen] = useState(version);
  const [compare, setCompare] = useState(fromVersion);
  const [snapshot, setSnapshot] = useState<Snapshot>();
  const [error, setError] = useState('');
  const [missing, setMissing] = useState(false);
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    let seq = 0;
    async function load() {
      const request = ++seq;
      const read = async (v?: number) => {
        const view = await api.studio.getDoc({
          docId,
          includePayloads: true,
          ...(v !== undefined ? { version: v } : {}),
        });
        // Never present a fallback to the live document as a pinned revision.
        if (v !== undefined && view.document.contentVersion !== v) {
          throw new Error('Requested studio revision did not match the response');
        }
        return view;
      };
      try {
        const [head, revisions] = await Promise.all([read(), listStudioRevisions(docId)]);
        const latest = head.document.contentVersion ?? head.document.headRevision ?? 1;
        const versions = Array.from(
          new Set([
            latest,
            ...revisions.map((r) => r.contentVersion).filter((v): v is number => !!v),
          ]),
        ).sort((a, b) => b - a);
        const current =
          chosen === undefined || chosen === head.document.contentVersion
            ? head
            : await read(chosen);
        const prior = compare ? await read(compare).catch(() => null) : undefined;
        if (request !== seq) return;
        setSnapshot({ latest, current, prior, versions });
        setError('');
        setMissing(false);
      } catch {
        if (request !== seq) return;
        setSnapshot(undefined);
        setMissing(!!chosen);
        setError(t(chosen ? 'ui.media.artifact-expired' : 'ui.media.artifact-load-failed'));
      }
    }
    void load();
    const off = subscribeStudioDocChanged((ev) => {
      if (ev.docId === docId) void load();
    });
    return () => {
      seq++;
      off();
    };
  }, [docId, chosen, compare, retry]);
  const doc = snapshot?.current.document;
  const isMarkdownDoc = !doc?.studioType || doc.studioType === 'markdown';
  const docKind = doc?.studioType ? studioTypeToArtifactKind(doc.studioType) : 'doc';
  const studioPlugin = useMemo(() => {
    void installedPlugins;
    if (!doc?.studioType || doc.studioType === 'markdown' || wb.safeMode) return null;
    return findPluginForStudioType(doc.studioType);
  }, [doc?.studioType, installedPlugins, wb.safeMode]);
  const sortedItems = useMemo(() => {
    if (!doc || isMarkdownDoc) return [];
    return Object.values(doc.items ?? {}).sort(
      (a, b) => (a.layout?.order ?? 0) - (b.layout?.order ?? 0),
    );
  }, [doc, isMarkdownDoc]);
  const hasChangedItems = useMemo(() => sortedItems.some((item) => item.changed), [sortedItems]);
  const body = snapshot?.current.payloads?.body;
  const before = snapshot?.prior?.payloads?.body;
  const diff = useMemo(
    () => (before !== undefined && body !== undefined ? diffStrings(before, body) : null),
    [before, body],
  );
  const current = doc?.contentVersion;
  const latest = !!snapshot && current === snapshot.latest;
  const select = (value?: number) => {
    setChosen(value);
    setCompare(undefined);
    setSnapshot(undefined);
    setError('');
  };
  return (
    <section className={styles.preview} data-testid="document-preview">
      <header className={styles.previewHead}>
        <Button size="sm" variant="ghost" onClick={onBack}>
          <Icon icon={IconArrowLeft} size={14} />
          {t('ui.session-workspace.artifacts-back')}
        </Button>
        <span className={styles.previewIcon} aria-hidden>
          <Icon icon={artifactKindIcon(docKind)} size={15} />
        </span>
        <strong className={styles.title} title={doc?.title}>
          {doc?.title}
        </strong>
        {doc && (
          <Badge tone="neutral">
            {t(isMarkdownDoc ? 'ui.knowledge-local.documents' : artifactKindLabelKey(docKind))}
          </Badge>
        )}
        {doc && !isMarkdownDoc && (
          <Badge tone="neutral">v{doc.contentVersion ?? doc.headRevision ?? 1}</Badge>
        )}
        {isMarkdownDoc && snapshot && (
          <Select
            size="sm"
            variant="ghost"
            className={styles.versionSelect}
            value={String(current)}
            aria-label={t('ui.session-workspace.artifacts-revisions')}
            options={snapshot.versions.map((v) => ({ value: String(v), label: 'v' + v }))}
            onChange={(e) => select(Number(e.target.value))}
          />
        )}
        {isMarkdownDoc && ((snapshot && !latest) || missing) && (
          <Button size="sm" variant="secondary" onClick={() => select()}>
            {t('ui.media.artifact-latest')}
          </Button>
        )}
      </header>
      {error && (
        <div className={styles.alertBanner} role="alert">
          <span>{error}</span>
          <Button size="sm" variant="secondary" onClick={() => setRetry((r) => r + 1)}>
            {t('ui.mascot-theme.retry')}
          </Button>
        </div>
      )}
      {doc && snapshot && !isMarkdownDoc && (
        <>
          <div className={styles.actionBar}>
            {studioPlugin && onOpenPluginStudio ? (
              <Button
                size="sm"
                variant="primary"
                data-testid="document-preview-open-studio"
                onClick={() =>
                  onOpenPluginStudio({
                    pluginId: studioPlugin.pluginId,
                    studioType: doc.studioType,
                    docId: doc.id,
                    title: doc.title,
                  })
                }
              >
                {t('ui.session-workspace.studio-open-in')}
              </Button>
            ) : !wb.safeMode && library ? (
              <>
                <span className={styles.meta}>{t('ui.session-workspace.studio-no-plugin')}</span>
                <Button size="sm" variant="secondary" onClick={library.openMarket}>
                  {t('ui.session-workspace.studio-install-from-market')}
                </Button>
              </>
            ) : null}
            {hasChangedItems && !wb.safeMode && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() =>
                  void acceptStudioRevision(docId)
                    .then(() => setRetry((r) => r + 1))
                    .catch(() => setError(t('ui.media.artifact-load-failed')))
                }
              >
                {t('ui.session-workspace.artifacts-accept-changes')}
              </Button>
            )}
          </div>
          <div className={styles.body}>
            {sortedItems.length === 0 ? (
              <p className={styles.meta}>{t('ui.media.artifact-empty')}</p>
            ) : (
              <div className={styles.itemList}>
                {sortedItems.map((item) => {
                  const payload = snapshot.current.payloads?.[item.id];
                  return (
                    <article
                      key={item.id}
                      className={styles.itemCard}
                      data-testid={`artifact-item-${item.id}`}
                    >
                      <div className={styles.itemHead}>
                        <span className={styles.itemTitle}>{item.title || item.id}</span>
                        <Badge tone="neutral">{item.contentType}</Badge>
                        {item.changed && (
                          <Badge tone="accent">
                            {t('ui.session-workspace.studio-pending-review', 1)}
                          </Badge>
                        )}
                      </div>
                      {payload !== undefined &&
                        (item.contentType === 'markdown' ? (
                          <Markdown text={payload} settled />
                        ) : (
                          <pre className={styles.itemPre}>{payload}</pre>
                        ))}
                    </article>
                  );
                })}
              </div>
            )}
            {(doc.annotations?.length ?? 0) > 0 && (
              <>
                <h4 className={styles.sectionTitle}>
                  {t('ui.session-workspace.artifacts-comments-count', doc.annotations.length)}
                </h4>
                <div className={styles.itemList}>
                  {doc.annotations.map((ann) => (
                    <article key={ann.id} className={styles.itemCard}>
                      <div className={styles.itemHead}>
                        <Badge tone={ann.status === 'open' ? 'accent' : 'neutral'}>
                          {ann.status}
                        </Badge>
                        <span className={styles.itemTitle}>{ann.author}</span>
                      </div>
                      <div className={styles.commentBody}>{ann.body}</div>
                    </article>
                  ))}
                </div>
              </>
            )}
          </div>
        </>
      )}
      {doc && current && snapshot && isMarkdownDoc && (
        <>
          <div className={styles.actionBar}>
            {library?.enabled && (
              <>
                <Button
                  size="sm"
                  variant="secondary"
                  onClick={() => library.attach(doc, 'reference')}
                >
                  {t('ui.media.artifact-reference')}
                </Button>
                {latest && (
                  <Button size="sm" variant="primary" onClick={() => library.attach(doc, 'edit')}>
                    {t('ui.chat-settings.keep-editing')}
                  </Button>
                )}
                <Button size="sm" variant="secondary" onClick={() => library.attach(doc, 'derive')}>
                  {t('ui.media.artifact-derive')}
                </Button>
              </>
            )}
            {current > 1 && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => setCompare(compare ? undefined : current - 1)}
              >
                {t(compare ? 'ui.media.artifact-body' : 'ui.media.artifact-changes')}
              </Button>
            )}
            {compare && (
              <Select
                size="sm"
                variant="ghost"
                className={styles.versionSelect}
                aria-label={t('ui.media.artifact-compare')}
                value={String(compare)}
                options={snapshot.versions
                  .filter((v) => v < current)
                  .map((v) => ({ label: 'v' + v, value: String(v) }))}
                onChange={(e) => setCompare(Number(e.target.value))}
              />
            )}
            {latest && library?.enabled && doc.items.body?.changed && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() =>
                  void acceptStudioRevision(docId)
                    .then(() => setRetry((r) => r + 1))
                    .catch(() => setError(t('ui.media.artifact-load-failed')))
                }
              >
                {t('ui.session-workspace.artifacts-accept-changes')}
              </Button>
            )}
          </div>
          <div className={styles.body}>
            {compare && snapshot.prior === null && (
              <p className={styles.expiredNote} role="status">
                {t('ui.media.artifact-expired')}
              </p>
            )}
            {compare && diff ? (
              <DiffView
                diff={{ file: doc.title + ' · v' + compare + ' → v' + current, diff }}
                fill
                split="auto"
              />
            ) : (
              <Markdown text={body ?? ''} settled />
            )}
          </div>
        </>
      )}
    </section>
  );
}
