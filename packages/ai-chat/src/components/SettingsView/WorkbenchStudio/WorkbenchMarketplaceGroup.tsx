import {
  Badge,
  Button,
  Icon,
  IconButton,
  Input,
  SegmentedControl,
  SettingsGroup,
  t,
} from '@nomi-ai/ui';
import { IconDownload, IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react';
import React, { useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import {
  deleteMarketplaceSource,
  downloadMarketplaceArchive,
  ensureMarketplaceCatalog,
  getMarketplaceCatalog,
  installFromMarketplace,
  isMarketplaceCatalogLoaded,
  isMarketplaceCatalogLoading,
  listMarketplaceSources,
  refreshMarketplaceCatalog,
  saveMarketplaceSource,
  subscribeMarketplaceCatalog,
  type InstalledPlugin,
  type PluginMarketplaceCatalogEntry,
  type PluginMarketplaceSource,
} from '../../../services/plugins';
import { confirmDialog } from '../../ConfirmDialog';
import { ThemeMiniature } from '../../ThemeChoice';
import type { SettingsSection, SettingsTab } from '../sections';

import styles from './WorkbenchStudioSection.module.css';

interface WorkbenchMarketplaceGroupProps {
  locale: string;
  installed: ReadonlyMap<string, InstalledPlugin>;
  onError: (msg: string) => void;
  formatError: (err: unknown) => string;
  go?: (section: SettingsSection, tab?: SettingsTab) => void;
}

type KindFilter =
  'all' | 'character' | 'character-template' | 'theme' | 'theme-template' | 'workbench';

function inferEntryKind(c: PluginMarketplaceCatalogEntry): Exclude<KindFilter, 'all'> {
  if (c.kind === 'character' || c.kind === 'character-template') return c.kind;
  if (c.kind === 'theme' || c.kind === 'theme-template') return c.kind;
  const tags = c.tags ?? [];
  if (tags.includes('character-template')) return 'character-template';
  if (tags.includes('character')) return 'character';
  if (tags.includes('theme-template')) return 'theme-template';
  if (tags.includes('theme')) return 'theme';
  return 'workbench';
}

export const WorkbenchMarketplaceGroup: React.FC<WorkbenchMarketplaceGroupProps> = ({
  locale,
  installed,
  onError,
  formatError,
  go,
}) => {
  const catalogSnap = useSyncExternalStore(subscribeMarketplaceCatalog, getMarketplaceCatalog);
  const loaded = useSyncExternalStore(subscribeMarketplaceCatalog, isMarketplaceCatalogLoaded);
  const storeLoading = useSyncExternalStore(
    subscribeMarketplaceCatalog,
    isMarketplaceCatalogLoading,
  );
  const [refreshing, setRefreshing] = useState(false);
  const [sources, setSources] = useState<PluginMarketplaceSource[]>([]);
  const [newSourceName, setNewSourceName] = useState('');
  const [newSourceUrl, setNewSourceUrl] = useState('');
  const [marketQuery, setMarketQuery] = useState('');
  const [kindFilter, setKindFilter] = useState<KindFilter>('all');
  const [installing, setInstalling] = useState<PluginMarketplaceCatalogEntry | null>(null);
  const [downloadingId, setDownloadingId] = useState<string | null>(null);
  const [status, setStatus] = useState('');

  const loading = refreshing || storeLoading;
  const catalog = catalogSnap.entries;

  const sourceWarn = useMemo(() => {
    const failed = catalogSnap.sources.filter((s) => !s.ok);
    if (failed.length === 0) return '';
    const fallbackErr = t('ui.chat-settings.plugin-market-source-error-unknown');
    return t(
      'ui.chat-settings.plugin-market-source-errors',
      failed.map((s) => `${s.id}: ${s.error || fallbackErr}`).join('; '),
    );
  }, [catalogSnap.sources]);

  useEffect(() => {
    void listMarketplaceSources().then(setSources, () => setSources([]));
    void ensureMarketplaceCatalog(false);
  }, []);

  const refreshMarket = async () => {
    setRefreshing(true);
    onError('');
    try {
      const [srcList] = await Promise.all([listMarketplaceSources(), refreshMarketplaceCatalog()]);
      setSources(srcList);
    } catch (e) {
      onError(formatError(e));
    } finally {
      setRefreshing(false);
    }
  };

  const filteredCatalog = useMemo(() => {
    const q = marketQuery.trim().toLowerCase();
    return catalog.filter((c) => {
      if (kindFilter !== 'all' && inferEntryKind(c) !== kindFilter) {
        return false;
      }
      if (!q) return true;
      return (
        c.id.toLowerCase().includes(q) ||
        Object.values(c.name).some((n) => n.toLowerCase().includes(q)) ||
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
      const result = await installFromMarketplace(entry.sourceId, entry.id, entry.version);
      if (result) {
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

  const handleDownloadTemplate = async (entry: PluginMarketplaceCatalogEntry) => {
    if (downloadingId) return;
    onError('');
    setStatus('');
    setDownloadingId(entry.id);
    try {
      const saved = await downloadMarketplaceArchive(entry.sourceId, entry.id, entry.version);
      if (saved) setStatus(t('ui.chat-settings.template-downloaded', saved));
    } catch (e) {
      onError(formatError(e));
    } finally {
      setDownloadingId(null);
    }
  };

  return (
    <SettingsGroup
      title={t('ui.chat-settings.plugin-market-title')}
      description={t('ui.chat-settings.plugin-market-desc')}
      actions={
        <div className={styles.rowGroup}>
          {go && (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => go('marketplace')}
              data-testid="workbench-goto-model-marketplace"
            >
              {t('ui.workbench.market-goto-model-plugins')}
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
      <div className={styles.grid2}>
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
          <div className={styles.inlineInputRow}>
            <Input
              size="sm"
              className={styles.flexInput}
              value={newSourceUrl}
              aria-label={t('ui.chat-settings.plugin-market-source-url')}
              onChange={(e) => setNewSourceUrl(e.target.value)}
            />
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
      </div>

      {sourceWarn ? <p className={styles.errorText}>{sourceWarn}</p> : null}

      {sources.map((src) => (
        <div key={src.id} className={styles.cardHeader}>
          <div className={styles.cardSub}>
            {src.name}
            {src.builtin ? ` · ${t('ui.chat-settings.plugin-market-official')}` : ''} ({src.url})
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
      ))}

      <div className={styles.toolbar}>
        <SegmentedControl<KindFilter>
          value={kindFilter}
          onChange={setKindFilter}
          aria-label={t('ui.chat-settings.plugin-market-category')}
          options={[
            { value: 'all', label: t('ui.providers-schedule.all') },
            { value: 'character', label: t('ui.mascot-theme.the-mascot') },
            {
              value: 'character-template',
              label: t('ui.chat-settings.plugin-market-cat-template'),
            },
            { value: 'theme', label: t('ui.chat-settings.theme') },
            {
              value: 'theme-template',
              label: t('ui.chat-settings.plugin-market-cat-theme-template'),
            },
            { value: 'workbench', label: t('ui.chat-settings.plugin-market-cat-workbench') },
          ]}
        />
        <Input
          size="sm"
          value={marketQuery}
          placeholder={t('ui.chat-settings.plugin-market-search')}
          aria-label={t('ui.chat-settings.plugin-market-search')}
          onChange={(e) => setMarketQuery(e.target.value)}
        />
      </div>

      {status && (
        <p role="status" className={styles.cardSub}>
          {status}
        </p>
      )}
      {!loaded && loading ? (
        <p className={styles.cardSub}>{t('ui.chat-settings.plugin-market-loading')}</p>
      ) : filteredCatalog.length === 0 ? (
        <p className={styles.cardSub}>{t('ui.chat-settings.plugin-market-empty')}</p>
      ) : (
        filteredCatalog.map((entry) => {
          const lang = locale.startsWith('zh') ? 'zh' : 'en';
          const title = entry.name[lang] || entry.name.en || entry.name.zh || entry.id;
          const kind = inferEntryKind(entry);
          const isTemplate = kind === 'character-template' || kind === 'theme-template';
          const current = installed.get(entry.id);
          const replacing = current && !current.requiresMarketplaceInstall;
          const sameVersion =
            replacing &&
            current.marketplaceSourceId === entry.sourceId &&
            current.manifest.version === entry.version;
          const sizeLabel =
            entry.packageBytes && entry.packageBytes > 0
              ? entry.packageBytes >= 1024 * 1024
                ? `${(entry.packageBytes / (1024 * 1024)).toFixed(1)} MB`
                : `${Math.max(1, Math.round(entry.packageBytes / 1024))} KB`
              : '';
          return (
            <div key={`${entry.sourceId}:${entry.id}:${entry.version}`} className={styles.card}>
              <div className={styles.cardHeader}>
                <div className={styles.rowGroup}>
                  {entry.swatch ? (
                    <ThemeMiniature swatch={entry.swatch} />
                  ) : entry.previewUrl ? (
                    <img src={entry.previewUrl} alt={title} className={styles.marketPreview} />
                  ) : null}
                  <div>
                    <div className={styles.cardTitle}>
                      <span>{title}</span>
                      {entry.characterMode ? (
                        <Badge tone="accent">{entry.characterMode}</Badge>
                      ) : null}
                      {entry.themeBase ? <Badge tone="accent">{entry.themeBase}</Badge> : null}
                      {entry.license ? <Badge tone="neutral">{entry.license}</Badge> : null}
                      {entry.tier ? <Badge tone="neutral">{entry.tier}</Badge> : null}
                    </div>
                    <div className={styles.cardSub}>
                      {entry.id} · {entry.sourceId} ·{' '}
                      {replacing && !sameVersion ? `v${current.manifest.version} → ` : ''}v
                      {entry.version}
                      {sizeLabel ? ` · ${sizeLabel}` : ''}
                      {entry.author ? ` · ${entry.author}` : ''}
                    </div>
                  </div>
                </div>
                <div className={styles.rowGroup}>
                  {isTemplate && (
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={!!downloadingId || loading}
                      data-testid={`market-download-${entry.id}`}
                      onClick={() => void handleDownloadTemplate(entry)}
                    >
                      <Icon icon={IconDownload} size={14} />
                      {t('ui.chat-settings.template-download-btn')}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant={replacing ? 'secondary' : 'primary'}
                    disabled={!!installing || loading}
                    onClick={() => void handleInstallMarket(entry)}
                  >
                    <Icon icon={replacing ? IconRefresh : IconDownload} size={14} />
                    {installing === entry
                      ? t('ui.foundation.getting-started-installing')
                      : sameVersion
                        ? t('ui.chat-settings.plugin-market-reinstall')
                        : replacing
                          ? t('ui.chat-settings.plugin-market-replace')
                          : t('ui.chat-settings.plugin-market-install')}
                  </Button>
                </div>
              </div>
            </div>
          );
        })
      )}
    </SettingsGroup>
  );
};
