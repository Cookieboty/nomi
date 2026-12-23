/** 产物库整页：文档、画板与生成图片的统一聚合视图（首次打开时懒加载） */
import { Button, EmptyState, Icon, Select, Tabs, t } from '@nomi-ai/ui';
import {
  IconDatabase as Database,
  IconPhoto as Photo,
  IconSearch as Search,
  IconStack2 as Stack2,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState } from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import {
  ARTIFACT_KINDS,
  CORE_VAULT_KINDS,
  artifactKindLabelKey,
  matchesArtifactQuery,
  useSessionArtifacts,
  type ArtifactKind,
} from '../../services/artifacts';
import { requestDeliveryTargetCompose } from '../../services/deliveryTarget';
import { deleteStudioDoc, type StudioDocIndexEntry } from '../../services/studio';
import { confirmDialog } from '../ConfirmDialog';

import { AssetMasonry } from './AssetMasonry';
import { ASSET_CATEGORIES, CATEGORY_LABEL, formatBytes, type AssetCategory } from './categories';
import { DocumentPreview } from './DocumentPreview';
import { ImageViewer, sourceName, type AssetItem } from './ImageViewer';
import styles from './index.module.css';
import { VaultArtifactGrid, vaultKindIcon } from './VaultArtifactGrid';

type CategoryFilter = AssetCategory | 'all';
type VaultKindFilter = ArtifactKind | 'all';
type StatusFilter = 'all' | 'updated' | 'comments';

const TAB_ORDER: readonly ArtifactKind[] = [
  'doc',
  'canvas',
  'slides',
  'web',
  'sheet',
  'image',
  'other',
];

/** 主区整页 */
export const AssetLibraryPage: React.FC<{
  active: boolean;
  onBack: () => void;
  /** 以此修改 / 作为参考：回到对话并把这句话填进输入框 */
  onCompose?: (text: string) => void;
  /** 从产物库点击某份非 Markdown Studio 文档：回到对话并在右侧工作区打开 */
  onOpenStudioDoc?: (doc: StudioDocIndexEntry) => void;
  /** 从搜索打开某张图（nonce 变了就再打开一次） */
  focus?: { file: string; nonce: number } | null;
}> = ({ active, onBack, onCompose, onOpenStudioDoc, focus }) => {
  const library = useLibrary();
  const { entries, images, rawImages, countsByKind, reload } = useSessionArtifacts({
    scopeMode: 'all',
    active,
  });

  const [vaultKind, setVaultKind] = useState<VaultKindFilter>('all');
  const [statusFilter, setStatusFilter] = useState<StatusFilter>('all');
  const [source, setSource] = useState<string>('all');
  const [category, setCategory] = useState<CategoryFilter>('all');
  const [query, setQuery] = useState('');
  const [current, setCurrent] = useState<AssetItem | null>(null);
  const [preview, setPreview] = useState<string>();

  // 从搜索打开某张图：列表到了之后在查看器里打开它
  const [focusSeen, setFocusSeen] = useState<number | undefined>(undefined);
  const focused = focus && images.find((x) => x.file === focus.file);
  if (focus && focused && focus.nonce !== focusSeen) {
    setFocusSeen(focus.nonce);
    setPreview(undefined);
    setCurrent(focused);
  }

  const sources = useMemo(() => [...new Set(images.map((x) => x.source))], [images]);

  const statusMatches = useMemo(
    () => (entry: (typeof entries)[number]) => {
      if (statusFilter === 'updated') return entry.changedCount > 0;
      if (statusFilter === 'comments') return entry.openComments > 0;
      return true;
    },
    [statusFilter],
  );

  const queryAndStatusEntries = useMemo(
    () => entries.filter((e) => statusMatches(e) && matchesArtifactQuery(e, query)),
    [entries, statusMatches, query],
  );

  const tabCounts = useMemo(() => {
    const m = new Map<VaultKindFilter, number>([['all', queryAndStatusEntries.length]]);
    for (const k of ARTIFACT_KINDS) m.set(k, 0);
    for (const e of queryAndStatusEntries) {
      m.set(e.kind, (m.get(e.kind) ?? 0) + 1);
    }
    return m;
  }, [queryAndStatusEntries]);

  const visibleTabs = useMemo(
    () => [
      'all' as const,
      ...TAB_ORDER.filter(
        (k) => CORE_VAULT_KINDS.includes(k) || (countsByKind.get(k) ?? 0) > 0 || vaultKind === k,
      ),
    ],
    [countsByKind, vaultKind],
  );

  const hasAnyUpdated = useMemo(() => entries.some((e) => e.changedCount > 0), [entries]);
  const hasAnyComments = useMemo(() => entries.some((e) => e.openComments > 0), [entries]);

  // 图片标签页下的二级筛选：来源与搜索先筛，分类数字按筛过的算
  const imageBase = useMemo(() => {
    if (statusFilter !== 'all') return [];
    const q = query.trim().toLowerCase();
    return images.filter(
      (x) =>
        (source === 'all' || x.source === source) &&
        (!q ||
          [x.prompt ?? '', x.file, x.model ?? '', ...(x.tags ?? [])]
            .join('\n')
            .toLowerCase()
            .includes(q)),
    );
  }, [images, source, query, statusFilter]);

  const categoryCounts = useMemo(() => {
    const m = new Map<CategoryFilter, number>([['all', imageBase.length]]);
    for (const x of imageBase) if (x.category) m.set(x.category, (m.get(x.category) ?? 0) + 1);
    return m;
  }, [imageBase]);

  const shownImages = useMemo(
    () => (category === 'all' ? imageBase : imageBase.filter((x) => x.category === category)),
    [imageBase, category],
  );
  const usedBytes = useMemo(() => images.reduce((n, x) => n + (x.bytes || 0), 0), [images]);

  const visibleEntries = useMemo(() => {
    if (vaultKind === 'all') return queryAndStatusEntries;
    return queryAndStatusEntries.filter((e) => e.kind === vaultKind);
  }, [queryAndStatusEntries, vaultKind]);

  const visibleImageItems = useMemo(
    () =>
      visibleEntries
        .filter((e): e is Extract<typeof e, { source: 'image' }> => e.source === 'image')
        .map((e) => e.image),
    [visibleEntries],
  );

  const handleDeleteDoc = async (doc: StudioDocIndexEntry) => {
    const ok = await confirmDialog({
      title: t('ui.media.delete-artifact-title'),
      message: t('ui.media.delete-artifact-body', doc.title),
      danger: true,
    });
    if (!ok) return;
    await deleteStudioDoc(doc.id);
    if (preview === doc.id) setPreview(undefined);
    reload();
  };

  const activeCount = vaultKind === 'image' ? shownImages.length : visibleEntries.length;
  const hasFilters =
    Boolean(query.trim()) ||
    statusFilter !== 'all' ||
    (vaultKind === 'image' && (category !== 'all' || source !== 'all'));

  const resetFilters = () => {
    setQuery('');
    setStatusFilter('all');
    setCategory('all');
    setSource('all');
  };

  // 回对话：导航栏的「对话」，或者没开查看器时按 Esc
  useEffect(() => {
    if (!active || current) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        if (preview) setPreview(undefined);
        else onBack();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [active, current, onBack, preview]);

  const emptyIcon = vaultKind === 'all' ? Stack2 : vaultKindIcon(vaultKind);

  return (
    <section
      className={styles.page}
      aria-label={t('ui.media.asset-library')}
      data-testid="asset-library"
    >
      {preview && active && (
        <DocumentPreview key={preview} docId={preview} onBack={() => setPreview(undefined)} />
      )}
      <div style={{ display: preview ? 'none' : 'contents' }}>
        <header className={styles.pageHead}>
          <span className={styles.headIcon} aria-hidden>
            <Icon icon={Stack2} size={20} />
          </span>
          <div className={styles.headText}>
            <h2 className={styles.pageTitle}>{t('ui.media.asset-library')}</h2>
            <p className={styles.subtitle}>{t('ui.media.asset-library-subtitle')}</p>
          </div>
          <span className={styles.spacer} />
          <label className={styles.search}>
            <Icon icon={Search} size={14} />
            <input
              className={styles.searchInput}
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={t('ui.media.search-assets')}
              aria-label={t('ui.media.search-assets')}
              data-testid="asset-search"
            />
          </label>
        </header>

        <div className={styles.trackRow} data-testid="vault-kind-bar">
          <Tabs
            variant="underline"
            className={styles.trackTabs}
            items={visibleTabs.map((k) => ({
              value: k,
              testId: `vault-kind-${k}`,
              label: (
                <span className={styles.tabLabel}>
                  <span>
                    {k === 'all' ? t('ui.providers-schedule.all') : t(artifactKindLabelKey(k))}
                  </span>
                  <span className={styles.tabCount}>{tabCounts.get(k) ?? 0}</span>
                </span>
              ),
            }))}
            value={vaultKind}
            onChange={(next) => {
              setVaultKind(next);
              if (next !== 'image') {
                setCategory('all');
                setSource('all');
              }
            }}
            aria-label={t('ui.session-workspace.artifacts-kinds')}
          />
          <div className={styles.trackActions}>
            {(hasAnyUpdated || statusFilter === 'updated') && (
              <button
                type="button"
                className={styles.statusChip}
                aria-pressed={statusFilter === 'updated'}
                onClick={() => setStatusFilter((s) => (s === 'updated' ? 'all' : 'updated'))}
                data-testid="vault-status-updated"
              >
                {t('ui.media.vault-filter-updated')}
              </button>
            )}
            {(hasAnyComments || statusFilter === 'comments') && (
              <button
                type="button"
                className={styles.statusChip}
                aria-pressed={statusFilter === 'comments'}
                onClick={() => setStatusFilter((s) => (s === 'comments' ? 'all' : 'comments'))}
                data-testid="vault-status-comments"
              >
                {t('ui.media.vault-filter-comments')}
              </button>
            )}
            <span className={styles.count}>{t('ui.media.vault-count', activeCount)}</span>
          </div>
        </div>

        {vaultKind === 'image' && (
          <div className={styles.toolbar} data-testid="vault-image-toolbar">
            <div className={styles.chips} role="group" aria-label={t('ui.media.category')}>
              {(['all', ...ASSET_CATEGORIES] as CategoryFilter[]).map((c) => {
                const count = categoryCounts.get(c) ?? 0;
                return (
                  <button
                    key={c}
                    type="button"
                    className={styles.chip}
                    aria-pressed={category === c}
                    data-zero={count === 0 ? '' : undefined}
                    onClick={() => setCategory(c)}
                    data-testid={`asset-category-${c}`}
                  >
                    {c === 'all' ? t('ui.providers-schedule.all') : t(CATEGORY_LABEL[c])}
                    <span className={styles.chipCount}>{count}</span>
                  </button>
                );
              })}
            </div>
            <span className={styles.spacer} />
            {sources.length > 1 && (
              <Select
                size="sm"
                variant="ghost"
                className={styles.sourceSelect}
                value={source}
                onChange={(e) => setSource(e.target.value)}
                aria-label={t('ui.usage-tools.filter-by-source')}
                options={[
                  { value: 'all', label: t('ui.usage-tools.all-sources') },
                  ...sources.map((s) => ({ value: s, label: sourceName(s) })),
                ]}
                data-testid="asset-source-filter"
              />
            )}
            {rawImages !== null && (
              <span className={styles.usage} data-testid="asset-usage">
                <Icon icon={Database} size={14} />
                {t('ui.media.used-space')}
                <strong className={styles.usageValue}>{formatBytes(usedBytes)}</strong>
              </span>
            )}
          </div>
        )}

        <div className={styles.pageBody}>
          <div className={styles.gridWrap}>
            {vaultKind === 'image' ? (
              rawImages !== null && shownImages.length === 0 ? (
                <EmptyState
                  className={styles.emptyState}
                  icon={Photo}
                  title={
                    images.length === 0 && !hasFilters
                      ? t('ui.media.no-images-yet')
                      : t('ui.media.no-matching-images')
                  }
                  description={hasFilters ? t('ui.media.vault-no-match-desc') : undefined}
                  action={
                    hasFilters ? (
                      <Button size="sm" variant="secondary" onClick={resetFilters}>
                        {t('ui.model-quality.clear-filters')}
                      </Button>
                    ) : undefined
                  }
                  data-testid="asset-empty"
                />
              ) : (
                <AssetMasonry items={shownImages} onOpen={setCurrent} />
              )
            ) : visibleEntries.length > 0 ? (
              <VaultArtifactGrid
                entries={visibleEntries}
                canReferenceDoc={
                  library?.enabled
                    ? (doc) =>
                        (doc.projectId ?? '') === (library.projectId ?? '') && !!doc.contentVersion
                    : undefined
                }
                onOpenDoc={(doc) =>
                  doc.studioType === 'markdown' ? setPreview(doc.id) : onOpenStudioDoc?.(doc)
                }
                onReferenceDoc={
                  library?.enabled
                    ? (doc) => {
                        library.attach(doc, 'reference');
                        onBack();
                      }
                    : undefined
                }
                onDeleteDoc={(doc) => void handleDeleteDoc(doc)}
                onOpenImage={setCurrent}
              />
            ) : rawImages !== null || vaultKind !== 'all' ? (
              <EmptyState
                className={styles.emptyState}
                icon={emptyIcon}
                title={
                  hasFilters
                    ? t('ui.media.vault-no-match-title')
                    : vaultKind === 'all'
                      ? t('ui.media.vault-empty-title')
                      : t('ui.media.vault-empty-kind', t(artifactKindLabelKey(vaultKind)))
                }
                description={
                  hasFilters ? t('ui.media.vault-no-match-desc') : t('ui.media.vault-empty-desc')
                }
                action={
                  hasFilters ? (
                    <Button size="sm" variant="secondary" onClick={resetFilters}>
                      {t('ui.model-quality.clear-filters')}
                    </Button>
                  ) : onCompose ? (
                    <Button
                      size="sm"
                      variant="primary"
                      data-testid="asset-quick-generate-images"
                      onClick={() => {
                        const prompt = t('ui.media.quick-generate-images-prompt');
                        onCompose(prompt);
                        requestDeliveryTargetCompose('images', prompt);
                      }}
                    >
                      {t('ui.media.quick-generate-images-cta')}
                    </Button>
                  ) : undefined
                }
                data-testid="asset-empty"
              />
            ) : null}
          </div>
        </div>
      </div>

      {current && (
        <ImageViewer
          item={current}
          items={vaultKind === 'image' ? shownImages : visibleImageItems}
          onNavigate={setCurrent}
          onShowCategory={(c) => {
            setCurrent(null);
            setVaultKind('image');
            setCategory(c);
          }}
          onClose={() => setCurrent(null)}
          onChange={(next) => {
            setCurrent(next);
            reload();
          }}
          {...(onCompose
            ? {
                onCompose: (text: string) => {
                  setCurrent(null);
                  onCompose(text);
                },
              }
            : {})}
        />
      )}
    </section>
  );
};
