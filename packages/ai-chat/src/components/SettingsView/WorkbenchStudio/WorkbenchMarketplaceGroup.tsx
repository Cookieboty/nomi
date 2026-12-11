import { Badge, Button, Icon, IconButton, Input, SettingsGroup, t } from '@nomi-ai/ui';
import { IconDownload, IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react';
import React, { useMemo, useState } from 'react';

import {
  deleteMarketplaceSource,
  fetchMarketplaceCatalog,
  installFromMarketplace,
  listMarketplaceSources,
  saveMarketplaceSource,
  type PluginMarketplaceCatalogEntry,
  type PluginMarketplaceSource,
} from '../../../services/plugins';

import styles from './WorkbenchStudioSection.module.css';

interface WorkbenchMarketplaceGroupProps {
  locale: string;
  installedIds: ReadonlySet<string>;
  onError: (msg: string) => void;
  formatError: (err: unknown) => string;
}

export const WorkbenchMarketplaceGroup: React.FC<WorkbenchMarketplaceGroupProps> = ({
  locale,
  installedIds,
  onError,
  formatError,
}) => {
  const [loaded, setLoaded] = useState(false);
  const [loading, setLoading] = useState(false);
  const [sourceWarn, setSourceWarn] = useState('');
  const [sources, setSources] = useState<PluginMarketplaceSource[]>([]);
  const [catalog, setCatalog] = useState<PluginMarketplaceCatalogEntry[]>([]);
  const [newSourceName, setNewSourceName] = useState('');
  const [newSourceUrl, setNewSourceUrl] = useState('');
  const [marketQuery, setMarketQuery] = useState('');

  const refreshMarket = async () => {
    setLoading(true);
    onError('');
    try {
      const [srcList, catRes] = await Promise.all([
        listMarketplaceSources(),
        fetchMarketplaceCatalog(),
      ]);
      setSources(srcList);
      setCatalog(catRes.entries);
      setLoaded(true);
      const failed = catRes.sources.filter((s) => !s.ok);
      if (failed.length > 0) {
        const fallbackErr = t('ui.chat-settings.plugin-market-source-error-unknown');
        setSourceWarn(
          t(
            'ui.chat-settings.plugin-market-source-errors',
            failed.map((s) => `${s.id}: ${s.error || fallbackErr}`).join('; '),
          ),
        );
      } else {
        setSourceWarn('');
      }
    } catch (e) {
      onError(formatError(e));
    } finally {
      setLoading(false);
    }
  };

  const filteredCatalog = useMemo(() => {
    const q = marketQuery.trim().toLowerCase();
    if (!q) return catalog;
    return catalog.filter(
      (c) =>
        c.id.toLowerCase().includes(q) ||
        Object.values(c.name).some((n) => n.toLowerCase().includes(q)) ||
        (c.tags ?? []).some((tag) => tag.toLowerCase().includes(q)),
    );
  }, [catalog, marketQuery]);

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
    onError('');
    try {
      await installFromMarketplace(entry.sourceId, entry.id, entry.version);
    } catch (e) {
      onError(formatError(e));
    }
  };

  return (
    <SettingsGroup
      title={t('ui.chat-settings.plugin-market-title')}
      description={t('ui.chat-settings.plugin-market-desc')}
      actions={
        <Button
          size="sm"
          variant="secondary"
          disabled={loading}
          onClick={() => void refreshMarket()}
          data-testid="workbench-market-refresh"
        >
          <Icon icon={IconRefresh} size={14} />
          {loaded
            ? t('ui.chat-settings.plugin-market-refresh')
            : t('ui.chat-settings.plugin-market-load')}
        </Button>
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
          <Input
            size="sm"
            value={newSourceUrl}
            aria-label={t('ui.chat-settings.plugin-market-source-url')}
            onChange={(e) => setNewSourceUrl(e.target.value)}
          />
        </div>
      </div>
      <div className={styles.toolbar}>
        <Input
          size="sm"
          value={marketQuery}
          placeholder={t('ui.chat-settings.plugin-market-search')}
          aria-label={t('ui.chat-settings.plugin-market-search')}
          onChange={(e) => setMarketQuery(e.target.value)}
        />
        <Button size="sm" variant="secondary" onClick={() => void handleAddSource()}>
          <Icon icon={IconPlus} size={14} />
          {t('ui.chat-settings.plugin-market-add-source')}
        </Button>
      </div>

      {sourceWarn ? <p className={styles.errorText}>{sourceWarn}</p> : null}

      {sources.map((src) => (
        <div key={src.id} className={styles.cardHeader}>
          <div className={styles.cardSub}>
            {src.name} ({src.url})
          </div>
          <IconButton
            icon={<Icon icon={IconTrash} size={14} />}
            label={t('ui.chat-settings.plugin-market-delete-source')}
            size="sm"
            onClick={() => void handleDeleteSource(src.id)}
          />
        </div>
      ))}

      {!loaded ? (
        <p className={styles.cardSub}>{t('ui.chat-settings.plugin-market-idle-hint')}</p>
      ) : filteredCatalog.length === 0 ? (
        <p className={styles.cardSub}>{t('ui.chat-settings.plugin-market-empty')}</p>
      ) : (
        filteredCatalog.map((entry) => {
          const lang = locale.startsWith('zh') ? 'zh' : 'en';
          const title = entry.name[lang] || entry.name.en || entry.name.zh || entry.id;
          const isInstalled = installedIds.has(entry.id);
          return (
            <div key={`${entry.sourceId}:${entry.id}`} className={styles.card}>
              <div className={styles.cardHeader}>
                <div>
                  <div className={styles.cardTitle}>
                    <span>{title}</span>
                    {entry.tier ? <Badge tone="neutral">{entry.tier}</Badge> : null}
                  </div>
                  <div className={styles.cardSub}>
                    {entry.id} · v{entry.version}
                    {entry.author ? ` · ${entry.author}` : ''}
                  </div>
                </div>
                <Button
                  size="sm"
                  variant={isInstalled ? 'ghost' : 'primary'}
                  disabled={isInstalled}
                  onClick={() => void handleInstallMarket(entry)}
                >
                  <Icon icon={IconDownload} size={14} />
                  {isInstalled
                    ? t('ui.chat-settings.plugin-market-installed')
                    : t('ui.chat-settings.plugin-market-install')}
                </Button>
              </div>
            </div>
          );
        })
      )}
    </SettingsGroup>
  );
};
