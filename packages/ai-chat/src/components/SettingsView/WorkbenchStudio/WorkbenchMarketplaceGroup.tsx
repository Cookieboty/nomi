import {
  Badge,
  Button,
  EmptyState,
  Icon,
  IconButton,
  Input,
  LoadingState,
  Notice,
  SegmentedControl,
  SettingsGroup,
  t,
} from '@nomi-ai/ui';
import {
  IconDownload,
  IconFolderOpen,
  IconMoodSmile,
  IconPalette,
  IconPlus,
  IconPuzzle,
  IconRefresh,
  IconSearch,
  IconServer,
  IconSparkles,
  IconTrash,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import { hostAssetUrl } from '../../../services/api';
import { activatePluginTheme } from '../../../services/customThemes';
import {
  OPTIONAL_WRITE_PERMISSIONS,
  deleteMarketplaceSource,
  ensureMarketplaceCatalog,
  getMarketplaceCatalog,
  grantPlugin,
  hasOptionalWritePermissions,
  installFromMarketplace,
  isMarketplaceCatalogLoaded,
  isMarketplaceCatalogLoading,
  listMarketplaceSources,
  needsPluginPermissionGrant,
  refreshMarketplaceCatalog,
  saveMarketplaceSource,
  setPluginEnabled,
  subscribeMarketplaceCatalog,
  type InstalledPlugin,
  type PluginMarketplaceCatalogEntry,
  type PluginMarketplaceSource,
} from '../../../services/plugins';
import { confirmDialog } from '../../ConfirmDialog';
import { ThemeMiniature } from '../../ThemeChoice';

import marketStyles from './WorkbenchMarketplace.module.css';
import styles from './WorkbenchStudioSection.module.css';

export type MarketplaceKindFilter =
  'all' | 'character' | 'theme' | 'workbench' | 'provider' | 'installed';

interface WorkbenchMarketplaceGroupProps {
  locale: string;
  installed: ReadonlyMap<string, InstalledPlugin>;
  initialKind?: MarketplaceKindFilter;
  /** Controlled search query (optional) */
  query?: string;
  onQueryChange?: (q: string) => void;
  /** Controlled category filter (optional) */
  kindFilter?: MarketplaceKindFilter;
  onKindFilterChange?: (k: MarketplaceKindFilter) => void;
  onError: (msg: string) => void;
  formatError: (err: unknown) => string;
  onImportLocal?: () => void;
  onInstallUrl?: () => void;
  importingLocal?: boolean;
  /** Additional local-import button for provider plugins when viewing `provider` */
  onImportProviderLocal?: () => void;
  importingProviderLocal?: boolean;
  /** Extra refresh hook invoked alongside refreshing .nomiplugin feeds */
  onRefreshExtra?: () => Promise<void> | void;
  /** Whether provider/library items are shown for the active filter & query */
  hasExtraContent?: boolean;
  /** Optional custom view rendered instead of the .nomiplugin grid (for `provider` / `installed`) */
  customBody?: React.ReactNode;
  /** Optional content rendered before the .nomiplugin grid (e.g. LibraryCard) */
  beforeGrid?: React.ReactNode;
  /** Optional content rendered after the .nomiplugin grid (e.g. Model Provider cards) */
  afterGrid?: React.ReactNode;
  /** Include `provider` and `installed` tabs in the unified filter bar */
  unified?: boolean;
}

type RawEntryKind = 'character' | 'theme' | 'workbench';

function inferEntryKind(c: PluginMarketplaceCatalogEntry): RawEntryKind {
  if (c.kind === 'character') return 'character';
  if (c.kind === 'theme') return 'theme';
  const tags = c.tags ?? [];
  if (tags.includes('character')) return 'character';
  if (tags.includes('theme')) return 'theme';
  return 'workbench';
}

function matchesKindFilter(raw: RawEntryKind, filter: MarketplaceKindFilter): boolean {
  if (filter === 'all') return true;
  if (filter === 'provider' || filter === 'installed') return false;
  return raw === filter;
}

function friendlySourceName(id: string, fallback?: string): string {
  if (id === 'official-characters') return t('ui.workbench.market-source-official-characters');
  if (id === 'official-themes') return t('ui.workbench.market-source-official-themes');
  if (id === 'official-workbench') return t('ui.workbench.market-source-official-workbench');
  return fallback || id;
}

function sourceHostname(rawUrl: string): string {
  try {
    return new URL(rawUrl).hostname;
  } catch {
    return rawUrl;
  }
}

function cleanMarketErrorText(raw: string): string {
  const stripped = raw
    .replace(/[?#][^"\s;)]*/g, '')
    .replace(/\s+/g, ' ')
    .trim();
  if (stripped.length > 160) return `${stripped.slice(0, 157)}…`;
  return stripped || t('ui.chat-settings.plugin-market-source-error-unknown');
}

function charModeLabel(mode?: string): string {
  if (mode === 'rive') return t('ui.workbench.market-char-mode-rive');
  if (mode === 'sprite') return t('ui.workbench.market-char-mode-sprite');
  if (mode === 'static') return t('ui.workbench.market-char-mode-static');
  return mode || '';
}

function formatPackageSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return '';
  if (bytes >= 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${Math.max(1, Math.round(bytes / 1024))} KB`;
}

function tierDisplayLabel(tier: InstalledPlugin['tier']): string {
  if (tier === 'native') return t('ui.chat-settings.plugin-tier-native');
  if (tier === 'sandboxed') return t('ui.chat-settings.plugin-tier-sandboxed');
  return t('ui.chat-settings.plugin-tier-safe');
}

function needsPermissionGrant(p: InstalledPlugin): boolean {
  return needsPluginPermissionGrant(p);
}

async function ensurePluginEnabled(p: InstalledPlugin, locale: string): Promise<InstalledPlugin> {
  if (p.enabled) return p;
  if (needsPermissionGrant(p)) {
    const lang = locale.startsWith('zh') ? 'zh' : 'en';
    const name = p.manifest.name[lang] || p.manifest.name.en || p.manifest.name.zh || p.id;
    const declared = p.manifest.permissions ?? [];
    const permsSummary =
      declared.length > 0
        ? declared.join(', ')
        : t('ui.chat-settings.plugin-no-declared-permissions');
    const readOnlyChoice = { checked: false };
    const hasOptWrite = hasOptionalWritePermissions(p);
    const confirmed = await confirmDialog({
      title: t('ui.chat-settings.plugin-grant-confirm-title'),
      message: hasOptWrite ? (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 'var(--cd-space-2)' }}>
          <div style={{ whiteSpace: 'pre-wrap' }}>
            {t(
              'ui.chat-settings.plugin-grant-confirm-body',
              name,
              tierDisplayLabel(p.tier),
              permsSummary,
            )}
          </div>
          <label
            style={{
              display: 'inline-flex',
              alignItems: 'center',
              gap: 'var(--cd-space-2)',
              cursor: 'pointer',
            }}
          >
            <input
              type="checkbox"
              onChange={(e) => {
                readOnlyChoice.checked = e.target.checked;
              }}
            />
            <span>{t('ui.workbench.plugin-readonly-option')}</span>
          </label>
        </div>
      ) : (
        t(
          'ui.chat-settings.plugin-grant-confirm-body',
          name,
          tierDisplayLabel(p.tier),
          permsSummary,
        )
      ),
      danger: p.tier === 'native',
    });
    if (!confirmed) return p;
    const toGrant =
      hasOptWrite && readOnlyChoice.checked
        ? declared.filter((perm) => !OPTIONAL_WRITE_PERMISSIONS.has(perm))
        : declared;
    await grantPlugin(p.id, toGrant);
  }
  await setPluginEnabled(p.id, true);
  return { ...p, enabled: true };
}

export const WorkbenchMarketplaceGroup: React.FC<WorkbenchMarketplaceGroupProps> = ({
  locale,
  installed,
  initialKind = 'all',
  query: controlledQuery,
  onQueryChange,
  kindFilter: controlledKind,
  onKindFilterChange,
  onError,
  formatError,
  onImportLocal,
  onInstallUrl,
  importingLocal,
  onImportProviderLocal,
  importingProviderLocal,
  onRefreshExtra,
  hasExtraContent = false,
  customBody,
  beforeGrid,
  afterGrid,
  unified = false,
}) => {
  const catalogSnap = useSyncExternalStore(subscribeMarketplaceCatalog, getMarketplaceCatalog);
  const loaded = useSyncExternalStore(subscribeMarketplaceCatalog, isMarketplaceCatalogLoaded);
  const storeLoading = useSyncExternalStore(
    subscribeMarketplaceCatalog,
    isMarketplaceCatalogLoading,
  );
  const [refreshing, setRefreshing] = useState(false);
  const [sources, setSources] = useState<PluginMarketplaceSource[]>([]);
  const [feedsOpen, setFeedsOpen] = useState(false);
  const [newSourceName, setNewSourceName] = useState('');
  const [newSourceUrl, setNewSourceUrl] = useState('');
  const [uncontrolledQuery, setUncontrolledQuery] = useState('');
  const [uncontrolledKind, setUncontrolledKind] = useState<MarketplaceKindFilter>(initialKind);
  const [seenInitialKind, setSeenInitialKind] = useState<MarketplaceKindFilter>(initialKind);
  if (controlledKind === undefined && initialKind !== seenInitialKind) {
    setSeenInitialKind(initialKind);
    setUncontrolledKind(initialKind);
  }
  const marketQuery = controlledQuery ?? uncontrolledQuery;
  const setMarketQuery = (next: string) => {
    if (onQueryChange) onQueryChange(next);
    else setUncontrolledQuery(next);
  };
  const kindFilter = controlledKind ?? uncontrolledKind;
  const setKindFilter = (next: MarketplaceKindFilter) => {
    if (onKindFilterChange) onKindFilterChange(next);
    else setUncontrolledKind(next);
  };
  const [installing, setInstalling] = useState<PluginMarketplaceCatalogEntry | null>(null);
  const [brokenPreviewIds, setBrokenPreviewIds] = useState<Record<string, true>>({});
  const [status, setStatus] = useState('');

  const loading = refreshing || storeLoading;
  const catalog = catalogSnap.entries;
  const lang = locale.startsWith('zh') ? 'zh' : 'en';

  const sourceStatusById = useMemo(
    () => new Map(catalogSnap.sources.map((s) => [s.id, s])),
    [catalogSnap.sources],
  );
  const failedSources = useMemo(
    () => catalogSnap.sources.filter((s) => !s.ok),
    [catalogSnap.sources],
  );

  useEffect(() => {
    void listMarketplaceSources().then(setSources, () => setSources([]));
    void ensureMarketplaceCatalog(false);
  }, []);

  const refreshMarket = async () => {
    setRefreshing(true);
    onError('');
    try {
      await Promise.all([
        listMarketplaceSources().then(setSources, () => setSources([])),
        refreshMarketplaceCatalog(),
        onRefreshExtra ? Promise.resolve(onRefreshExtra()) : Promise.resolve(),
      ]);
    } catch (e) {
      onError(formatError(e));
    } finally {
      setRefreshing(false);
    }
  };

  const filteredCatalog = useMemo(() => {
    const q = marketQuery.trim().toLowerCase();
    return catalog.filter((c) => {
      if (c.kind?.endsWith('-template')) {
        return false;
      }
      if (!matchesKindFilter(inferEntryKind(c), kindFilter)) {
        return false;
      }
      if (!q) return true;
      return (
        c.id.toLowerCase().includes(q) ||
        Object.values(c.name).some((n) => n.toLowerCase().includes(q)) ||
        Object.values(c.description ?? {}).some((d) => d.toLowerCase().includes(q)) ||
        (c.tags ?? []).some((tag) => tag.toLowerCase().includes(q))
      );
    });
  }, [catalog, marketQuery, kindFilter]);

  const handleAddSource = async () => {
    if (!newSourceUrl.trim()) return;
    onError('');
    try {
      const suffix = Date.now().toString(36).slice(-4);
      await saveMarketplaceSource({
        id: `feed-${suffix}`,
        name:
          newSourceName.trim() || t('ui.chat-settings.plugin-market-default-source-name', suffix),
        url: newSourceUrl.trim(),
        enabled: true,
        allowLoopback: false,
        updatedAt: 0,
      });
      setNewSourceName('');
      setNewSourceUrl('');
      await refreshMarket();
    } catch (e) {
      onError(formatError(e));
    }
  };

  const handleDeleteSource = async (id: string) => {
    onError('');
    try {
      await deleteMarketplaceSource(id);
      await refreshMarket();
    } catch (e) {
      onError(formatError(e));
    }
  };

  const handleInstallMarket = async (entry: PluginMarketplaceCatalogEntry) => {
    if (installing) return;
    const current = installed.get(entry.id);
    if (current && !current.requiresMarketplaceInstall) {
      const confirmed = await confirmDialog({
        title: t('ui.chat-settings.plugin-market-replace'),
        message: t(
          'ui.chat-settings.plugin-market-confirm',
          entry.id,
          current.marketplaceSourceId ?? '',
          current.manifest.version,
          entry.sourceId,
          entry.version,
        ),
      });
      if (!confirmed) return;
    }
    onError('');
    setStatus('');
    setInstalling(entry);
    try {
      let result = await installFromMarketplace(entry.sourceId, entry.id, entry.version);
      if (result) {
        const entryKind = inferEntryKind(entry);
        const isTheme =
          entryKind === 'theme' || (result.manifest.contributes?.themes?.length ?? 0) > 0;
        const shouldAutoEnable =
          isTheme ||
          (entryKind === 'workbench' &&
            ((result.manifest.contributes?.studios?.length ?? 0) > 0 ||
              (result.manifest.contributes?.uiSlots?.length ?? 0) > 0));
        if (shouldAutoEnable) {
          result = await ensurePluginEnabled(result, locale);
          if (isTheme && result.enabled) {
            await activatePluginTheme(result.id);
          }
        }
        setStatus(
          result.enabled
            ? t('ui.chat-settings.plugin-market-active', result.id, result.manifest.version)
            : t('ui.chat-settings.plugin-market-inactive', result.id, result.manifest.version),
        );
      }
    } catch (e) {
      onError(formatError(e));
    } finally {
      setInstalling(null);
    }
  };

  const filterOptions = useMemo(() => {
    const base: Array<{ value: MarketplaceKindFilter; label: string; testId: string }> = [
      { value: 'all', label: t('ui.providers-schedule.all'), testId: 'market-filter-all' },
      {
        value: 'character',
        label: t('ui.mascot-theme.the-mascot'),
        testId: 'market-filter-character',
      },
      { value: 'theme', label: t('ui.chat-settings.theme'), testId: 'market-filter-theme' },
      {
        value: 'workbench',
        label: t('ui.workbench.market-cat-extensions'),
        testId: 'market-filter-workbench',
      },
    ];
    if (unified) {
      base.push(
        {
          value: 'provider',
          label: t('ui.foundation.plugin-kind-model-provider'),
          testId: 'market-filter-provider',
        },
        {
          value: 'installed',
          label: t('ui.knowledge-local.installed'),
          testId: 'market-filter-installed',
        },
      );
    }
    return base;
  }, [unified]);

  return (
    <SettingsGroup
      title={t('ui.chat-settings.plugin-market-title')}
      description={t('ui.chat-settings.plugin-market-desc')}
      actions={
        <div className={styles.rowGroup}>
          {kindFilter === 'provider' && onImportProviderLocal ? (
            <Button
              size="sm"
              variant="secondary"
              disabled={importingProviderLocal}
              data-testid="plugin-import-local"
              onClick={onImportProviderLocal}
            >
              <Icon icon={IconFolderOpen} size={14} />
              {t('ui.foundation.plugin-import-local')}
            </Button>
          ) : (
            <>
              {onInstallUrl && (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={importingLocal}
                  data-testid="plugins-install-url"
                  onClick={onInstallUrl}
                >
                  <Icon icon={IconDownload} size={14} />
                  {t('ui.workbench.plugin-install-url-btn')}
                </Button>
              )}
              {onImportLocal && (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={importingLocal}
                  data-testid="plugins-import-local"
                  onClick={onImportLocal}
                >
                  <Icon icon={IconFolderOpen} size={14} />
                  {t('ui.chat-settings.plugin-import-local')}
                </Button>
              )}
            </>
          )}
          {kindFilter !== 'provider' && (
            <Button
              size="sm"
              variant="secondary"
              aria-expanded={feedsOpen}
              data-testid="workbench-market-feeds-toggle"
              onClick={() => setFeedsOpen((v) => !v)}
            >
              <Icon icon={IconServer} size={14} />
              {t('ui.workbench.market-sources-btn', String(sources.length))}
              {failedSources.length > 0 ? (
                <span className={marketStyles.feedsDot} aria-hidden="true" />
              ) : null}
            </Button>
          )}
          <Button
            size="sm"
            variant="secondary"
            disabled={loading || !!installing}
            onClick={() => void refreshMarket()}
            data-testid="workbench-market-refresh"
          >
            <Icon icon={IconRefresh} size={14} />
            {t('ui.chat-settings.plugin-market-refresh')}
          </Button>
        </div>
      }
    >
      <div className={marketStyles.marketRoot}>
        <div className={marketStyles.marketToolbar}>
          <SegmentedControl<MarketplaceKindFilter>
            value={kindFilter}
            onChange={setKindFilter}
            aria-label={t('ui.chat-settings.plugin-market-category')}
            options={filterOptions}
          />
          <div className={marketStyles.marketSearchWrap}>
            <Input
              size="sm"
              value={marketQuery}
              placeholder={t('ui.chat-settings.plugin-market-search')}
              aria-label={t('ui.chat-settings.plugin-market-search')}
              data-testid="plugin-search"
              onChange={(e) => setMarketQuery(e.target.value)}
            />
          </div>
        </div>

        {feedsOpen && kindFilter !== 'provider' && (
          <div className={marketStyles.feedsDrawer} data-testid="workbench-market-feeds-panel">
            <span className={styles.fieldLabel}>{t('ui.workbench.market-sources-title')}</span>
            <div className={marketStyles.feedsList}>
              {sources.map((src) => {
                const st = sourceStatusById.get(src.id);
                return (
                  <div key={src.id} className={marketStyles.feedRow}>
                    <div className={marketStyles.feedInfo}>
                      <span className={marketStyles.feedName}>
                        {friendlySourceName(src.id, src.name)}
                      </span>
                      {src.builtin ? (
                        <Badge tone="neutral">{t('ui.chat-settings.plugin-market-official')}</Badge>
                      ) : null}
                      <span className={marketStyles.feedHost} title={src.url}>
                        {sourceHostname(src.url)}
                      </span>
                      {st ? (
                        <Badge tone={st.ok ? 'success' : 'warning'}>
                          {t(
                            st.ok
                              ? 'ui.cli-monitor.fleet-pressure-normal'
                              : 'ui.chat-settings.connection-failed',
                          )}
                        </Badge>
                      ) : null}
                    </div>
                    {!src.builtin && (
                      <IconButton
                        icon={<Icon icon={IconTrash} size={14} />}
                        label={t('ui.chat-settings.plugin-market-delete-source')}
                        size="sm"
                        onClick={() => void handleDeleteSource(src.id)}
                      />
                    )}
                  </div>
                );
              })}
            </div>

            <div className={marketStyles.feedsAddRow}>
              <div className={styles.field}>
                <span className={styles.fieldLabel}>
                  {t('ui.chat-settings.plugin-market-source-name')}
                </span>
                <Input
                  size="sm"
                  value={newSourceName}
                  aria-label={t('ui.chat-settings.plugin-market-source-name')}
                  onChange={(e) => setNewSourceName(e.target.value)}
                />
              </div>
              <div className={styles.field}>
                <span className={styles.fieldLabel}>
                  {t('ui.chat-settings.plugin-market-source-url')}
                </span>
                <Input
                  size="sm"
                  value={newSourceUrl}
                  placeholder="https://..."
                  aria-label={t('ui.chat-settings.plugin-market-source-url')}
                  onChange={(e) => setNewSourceUrl(e.target.value)}
                />
              </div>
              <Button
                size="sm"
                variant="secondary"
                disabled={!newSourceUrl.trim()}
                onClick={() => void handleAddSource()}
                data-testid="workbench-market-add-source"
              >
                <Icon icon={IconPlus} size={14} />
                {t('ui.chat-settings.plugin-market-add-source')}
              </Button>
            </div>
          </div>
        )}

        {failedSources.length > 0 && kindFilter !== 'provider' && (
          <Notice tone="warning" data-testid="workbench-market-error-notice">
            <div className={marketStyles.errorNotice}>
              <div className={marketStyles.errorNoticeBody}>
                <span>{t('ui.workbench.market-offline-hint')}</span>
                <ul className={marketStyles.errorNoticeList}>
                  {failedSources.map((s) => (
                    <li key={s.id}>
                      <strong>{friendlySourceName(s.id)}</strong>:{' '}
                      {cleanMarketErrorText(s.error || '')}
                    </li>
                  ))}
                </ul>
              </div>
              <div className={marketStyles.errorNoticeActions}>
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={loading}
                  onClick={() => void refreshMarket()}
                  data-testid="workbench-market-retry"
                >
                  <Icon icon={IconRefresh} size={14} />
                  {t('ui.workbench.market-retry')}
                </Button>
              </div>
            </div>
          </Notice>
        )}

        {status && (
          <p role="status" className={styles.cardSub}>
            {status}
          </p>
        )}

        {customBody ? (
          customBody
        ) : (
          <>
            {beforeGrid}
            {!loaded && loading && !hasExtraContent ? (
              <LoadingState rows={3} />
            ) : filteredCatalog.length === 0 && !hasExtraContent ? (
              <EmptyState
                icon={
                  kindFilter === 'character'
                    ? IconMoodSmile
                    : kindFilter === 'theme'
                      ? IconPalette
                      : IconSearch
                }
                title={t('ui.chat-settings.plugin-market-empty')}
                action={
                  <div className={styles.rowGroup}>
                    {kindFilter !== 'all' && (
                      <Button size="sm" variant="secondary" onClick={() => setKindFilter('all')}>
                        {t('ui.workbench.market-reset-filter')}
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={loading}
                      onClick={() => void refreshMarket()}
                    >
                      <Icon icon={IconRefresh} size={14} />
                      {t('ui.workbench.market-retry')}
                    </Button>
                    {onImportLocal && (
                      <Button size="sm" variant="primary" onClick={onImportLocal}>
                        <Icon icon={IconFolderOpen} size={14} />
                        {t('ui.chat-settings.plugin-import-local')}
                      </Button>
                    )}
                  </div>
                }
              />
            ) : (
              filteredCatalog.length > 0 && (
                <div className={marketStyles.marketGrid}>
                  {filteredCatalog.map((entry) => {
                    const title = entry.name[lang] || entry.name.en || entry.name.zh || entry.id;
                    const desc = entry.description?.[lang] || entry.description?.en || '';
                    const rawKind = inferEntryKind(entry);
                    const isCharacter = rawKind === 'character';
                    const isTheme = rawKind === 'theme';
                    const current = installed.get(entry.id);
                    const replacing = current && !current.requiresMarketplaceInstall;
                    const sameVersion =
                      replacing &&
                      current.marketplaceSourceId === entry.sourceId &&
                      current.manifest.version === entry.version;
                    const updateAvailable = replacing && !sameVersion;
                    const sizeLabel = formatPackageSize(entry.packageBytes);
                    const themeSwatch: [string, string, string, string] | null =
                      entry.swatch && entry.swatch.length >= 4
                        ? [entry.swatch[0]!, entry.swatch[1]!, entry.swatch[2]!, entry.swatch[3]!]
                        : isTheme
                          ? [
                              entry.themeBase === 'dark' ? '#141414' : '#faf9f6',
                              entry.themeBase === 'dark' ? '#1f1f1f' : '#ffffff',
                              entry.themeBase === 'dark' ? '#f2f2f2' : '#211d19',
                              '#2563eb',
                            ]
                          : null;
                    const hasVoice = Boolean(entry.capabilities?.includes('voice'));
                    const previewSrc =
                      entry.previewUrl && !brokenPreviewIds[entry.id]
                        ? hostAssetUrl(entry.previewUrl)
                        : '';

                    return (
                      <article
                        key={`${entry.sourceId}:${entry.id}:${entry.version}`}
                        className={marketStyles.marketCard}
                        data-testid={`market-card-${entry.id}`}
                      >
                        {isCharacter ? (
                          <div className={marketStyles.charStage}>
                            {previewSrc ? (
                              <img
                                src={previewSrc}
                                alt={title}
                                className={marketStyles.charPreviewImg}
                                onError={() =>
                                  setBrokenPreviewIds((prev) => ({ ...prev, [entry.id]: true }))
                                }
                              />
                            ) : (
                              <span className={marketStyles.charEmblem} aria-hidden="true">
                                <Icon icon={IconSparkles} size={26} />
                              </span>
                            )}
                            <span className={marketStyles.stageCornerBadge}>
                              {replacing ? (
                                <Badge tone="success">{t('ui.knowledge-local.installed')}</Badge>
                              ) : entry.characterMode ? (
                                <Badge tone="accent">{charModeLabel(entry.characterMode)}</Badge>
                              ) : null}
                            </span>
                          </div>
                        ) : isTheme && themeSwatch ? (
                          <div className={marketStyles.themeStage}>
                            <ThemeMiniature
                              size="showcase"
                              swatch={themeSwatch}
                              style={
                                previewSrc ? { backgroundImage: `url("${previewSrc}")` } : undefined
                              }
                            />
                            <span className={marketStyles.stageCornerBadge}>
                              {replacing ? (
                                <Badge tone="success">{t('ui.knowledge-local.installed')}</Badge>
                              ) : entry.themeBase ? (
                                <Badge tone="neutral">
                                  {t(
                                    entry.themeBase === 'dark'
                                      ? 'ui.mascot-theme.theme-dark'
                                      : 'ui.mascot-theme.theme-light',
                                  )}
                                </Badge>
                              ) : null}
                            </span>
                          </div>
                        ) : (
                          <div
                            className={
                              previewSrc ? marketStyles.extPreviewStage : marketStyles.extStage
                            }
                          >
                            {previewSrc ? (
                              <img
                                src={previewSrc}
                                alt={title}
                                className={marketStyles.extPreviewImg}
                                onError={() =>
                                  setBrokenPreviewIds((prev) => ({ ...prev, [entry.id]: true }))
                                }
                              />
                            ) : (
                              <span className={marketStyles.extIconTile} aria-hidden="true">
                                <Icon icon={IconPuzzle} size={20} />
                              </span>
                            )}
                            <span className={marketStyles.stageCornerBadge}>
                              {replacing ? (
                                <Badge tone="success">{t('ui.knowledge-local.installed')}</Badge>
                              ) : entry.tier ? (
                                <Badge tone="neutral">{entry.tier}</Badge>
                              ) : null}
                            </span>
                          </div>
                        )}

                        <div className={marketStyles.marketCardBody}>
                          <div className={marketStyles.marketCardTitleRow}>
                            <span className={marketStyles.marketCardTitle} title={title}>
                              {title}
                            </span>
                            {isTheme && themeSwatch ? (
                              <span className={marketStyles.swatchDots} aria-hidden="true">
                                {themeSwatch.map((hex, i) => (
                                  <span
                                    key={`${hex}-${i}`}
                                    className={marketStyles.swatchDot}
                                    style={{ background: hex }}
                                  />
                                ))}
                              </span>
                            ) : null}
                          </div>

                          {desc ? <p className={marketStyles.marketCardDesc}>{desc}</p> : null}

                          <div className={marketStyles.marketCardTags}>
                            {hasVoice ? (
                              <Badge tone="neutral">{t('ui.workbench.market-cap-voice')}</Badge>
                            ) : null}
                            {entry.license ? <Badge tone="neutral">{entry.license}</Badge> : null}
                            {sizeLabel ? <Badge tone="neutral">{sizeLabel}</Badge> : null}
                          </div>

                          <div className={marketStyles.marketCardFooter}>
                            <span
                              className={marketStyles.marketMeta}
                              title={`${entry.id} · v${entry.version}`}
                            >
                              {replacing && !sameVersion ? `v${current.manifest.version} → ` : ''}v
                              {entry.version}
                              {entry.author ? ` · ${entry.author}` : ''}
                            </span>
                            <div className={styles.rowGroup}>
                              <Button
                                size="sm"
                                variant={updateAvailable || !replacing ? 'primary' : 'secondary'}
                                disabled={!!installing || loading}
                                onClick={() => void handleInstallMarket(entry)}
                              >
                                <Icon icon={replacing ? IconRefresh : IconDownload} size={14} />
                                {installing === entry
                                  ? t('ui.foundation.getting-started-installing')
                                  : sameVersion
                                    ? t('ui.chat-settings.plugin-market-reinstall')
                                    : updateAvailable
                                      ? t('ui.provider-link.update')
                                      : t('ui.chat-settings.plugin-market-install')}
                              </Button>
                            </div>
                          </div>
                        </div>
                      </article>
                    );
                  })}
                </div>
              )
            )}
            {afterGrid}
          </>
        )}
      </div>
    </SettingsGroup>
  );
};
