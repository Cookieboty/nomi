import {
  Badge,
  Button,
  Icon,
  IconButton,
  Input,
  Select,
  SettingRow,
  SettingsGroup,
  Switch,
  t,
  useLocale,
} from '@nomi-ai/ui';
import {
  IconDownload,
  IconFolderCode,
  IconPackageExport,
  IconPlus,
  IconRefresh,
  IconTrash,
  IconUpload,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import {
  deleteMarketplaceSource,
  exportPluginBundle,
  fetchMarketplaceCatalog,
  getInstalledPlugins,
  grantPlugin,
  installFromMarketplace,
  installPluginData,
  installPluginFile,
  listMarketplaceSources,
  mountDevPlugin,
  reloadPlugin,
  saveMarketplaceSource,
  setPluginEnabled,
  setPluginSettings,
  subscribePlugins,
  uninstallPlugin,
  type InstalledPlugin,
  type PluginMarketplaceCatalogEntry,
  type PluginMarketplaceSource,
} from '../../../services/plugins';
import type { WorkbenchState } from '../../../services/workbench';
import { confirmDialog } from '../../ConfirmDialog';

import styles from './WorkbenchStudioSection.module.css';

interface Props {
  wb: WorkbenchState;
}

interface ValveProperty {
  type?: string;
  title?: string;
  description?: string;
  default?: unknown;
  enum?: string[];
}

function formatPluginError(err: unknown): string {
  const code =
    err && typeof err === 'object' && 'code' in err && typeof err.code === 'string' ? err.code : '';
  const msg = err instanceof Error ? err.message : String(err);
  if (code === 'PERMISSION_REQUIRED' || msg.includes('PERMISSION_REQUIRED')) {
    return t('ui.chat-settings.plugin-error-permission-required');
  }
  if (code === 'BAD_INPUT' || msg.includes('BAD_INPUT')) {
    return t('ui.chat-settings.plugin-error-bad-input');
  }
  if (code === 'NOT_FOUND' || msg.includes('NOT_FOUND')) {
    return t('ui.chat-settings.plugin-error-not-found');
  }
  if (code === 'UNAVAILABLE' || msg.includes('UNAVAILABLE')) {
    return t('ui.chat-settings.plugin-error-unavailable');
  }
  return t('ui.chat-settings.plugin-error-generic', msg);
}

function tierLabel(tier: InstalledPlugin['tier']): string {
  if (tier === 'native') return t('ui.chat-settings.plugin-tier-native');
  if (tier === 'sandboxed') return t('ui.chat-settings.plugin-tier-sandboxed');
  return t('ui.chat-settings.plugin-tier-safe');
}

function needsPermissionGrant(p: InstalledPlugin): boolean {
  if (p.tier === 'safe') return false;
  if (!p.grantedAt || p.grantedAt <= 0) return true;
  const granted = new Set(p.grantedPermissions ?? []);
  return (p.manifest.permissions ?? []).some((perm) => !granted.has(perm));
}

export const PluginsTab: React.FC<Props> = ({ wb }) => {
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const locale = useLocale();
  const [dragOver, setDragOver] = useState(false);
  const [errorMsg, setErrorMsg] = useState('');
  const [sourceWarn, setSourceWarn] = useState('');
  const [exportId, setExportId] = useState('studio.my-workbench');
  const [exportName, setExportName] = useState('My Custom Workbench');
  const [exportAuthor, setExportAuthor] = useState('');
  const [exportSuccess, setExportSuccess] = useState('');
  const [sources, setSources] = useState<PluginMarketplaceSource[]>([]);
  const [catalog, setCatalog] = useState<PluginMarketplaceCatalogEntry[]>([]);
  const [newSourceName, setNewSourceName] = useState('');
  const [newSourceUrl, setNewSourceUrl] = useState('');
  const [marketQuery, setMarketQuery] = useState('');

  const refreshMarket = async () => {
    try {
      const [srcList, catRes] = await Promise.all([
        listMarketplaceSources(),
        fetchMarketplaceCatalog(),
      ]);
      setSources(srcList);
      setCatalog(catRes.entries);
      const failed = catRes.sources.filter((s) => !s.ok);
      if (failed.length > 0) {
        setSourceWarn(
          t(
            'ui.chat-settings.plugin-market-source-errors',
            failed.map((s) => `${s.id}: ${s.error || 'error'}`).join('; '),
          ),
        );
      } else {
        setSourceWarn('');
      }
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  useEffect(() => {
    void refreshMarket();
  }, []);

  const installedIds = useMemo(() => new Set(plugins.map((p) => p.id)), [plugins]);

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
    setErrorMsg('');
    try {
      const suffix = Date.now().toString(36).slice(-4);
      await saveMarketplaceSource({
        id: `feed-${suffix}`,
        name: newSourceName.trim() || `Feed ${suffix}`,
        url: newSourceUrl.trim(),
        enabled: true,
        allowLoopback: false,
        updatedAt: 0,
      });
      setNewSourceName('');
      setNewSourceUrl('');
      await refreshMarket();
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  const handleDeleteSource = async (id: string) => {
    setErrorMsg('');
    try {
      await deleteMarketplaceSource(id);
      await refreshMarket();
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  const handleInstallMarket = async (entry: PluginMarketplaceCatalogEntry) => {
    setErrorMsg('');
    try {
      await installFromMarketplace(entry.sourceId, entry.id, entry.version);
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  const localizedName = (p: InstalledPlugin) => {
    const lang = locale.startsWith('zh') ? 'zh' : 'en';
    return p.manifest.name[lang] || p.manifest.name.en || p.manifest.name.zh || p.id;
  };

  const handleInstallFile = async () => {
    setErrorMsg('');
    try {
      await installPluginFile();
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  const handleMountDev = async () => {
    setErrorMsg('');
    try {
      await mountDevPlugin();
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  const handleToggleEnabled = async (p: InstalledPlugin, enabled: boolean) => {
    setErrorMsg('');
    try {
      if (enabled && needsPermissionGrant(p)) {
        const declared = p.manifest.permissions ?? [];
        const permsSummary =
          declared.length > 0
            ? declared.join(', ')
            : t('ui.chat-settings.plugin-no-declared-permissions');
        const confirmed = await confirmDialog({
          title: t('ui.chat-settings.plugin-grant-confirm-title'),
          message: t(
            'ui.chat-settings.plugin-grant-confirm-body',
            localizedName(p),
            tierLabel(p.tier),
            permsSummary,
          ),
          danger: p.tier === 'native',
        });
        if (!confirmed) return;
        await grantPlugin(p.id, declared);
      }
      await setPluginEnabled(p.id, enabled);
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  const handleDrop = async (e: React.DragEvent<HTMLDivElement>) => {
    e.preventDefault();
    setDragOver(false);
    setErrorMsg('');
    const file = e.dataTransfer.files?.[0];
    if (!file) return;
    try {
      const buf = new Uint8Array(await file.arrayBuffer());
      await installPluginData(buf);
    } catch (err) {
      setErrorMsg(formatPluginError(err));
    }
  };

  const handleUninstall = async (p: InstalledPlugin) => {
    const ok = await confirmDialog({
      message: t('ui.chat-settings.plugin-uninstall-confirm', localizedName(p)),
      danger: true,
    });
    if (ok) await uninstallPlugin(p.id);
  };

  const handleExport = async () => {
    setErrorMsg('');
    setExportSuccess('');
    try {
      const saved = await exportPluginBundle({
        id: exportId.trim(),
        version: '1.0.0',
        name: { zh: exportName.trim(), en: exportName.trim() },
        ...(exportAuthor.trim() ? { author: exportAuthor.trim() } : {}),
        includeCssSnippetIds: wb.cssSnippets.map((s) => s.id),
        includeBackground: wb.background.enabled,
        includeLayoutPresetIds: [wb.layout.activePresetId],
      });
      if (saved) setExportSuccess(saved);
    } catch (e) {
      setErrorMsg(formatPluginError(e));
    }
  };

  const renderValves = (p: InstalledPlugin) => {
    const schema = p.manifest.settingsSchema as
      { properties?: Record<string, ValveProperty> } | undefined;
    const props = schema?.properties;
    if (!props || Object.keys(props).length === 0) return null;
    const curSettings = p.settings ?? {};
    const updateVal = (key: string, val: unknown) => {
      void setPluginSettings(p.id, { ...curSettings, [key]: val });
    };

    return (
      <div className={styles.valvesBox}>
        {Object.entries(props).map(([key, prop]) => {
          const val = curSettings[key] ?? prop.default;
          const label = prop.title || key;
          if (prop.type === 'boolean') {
            return (
              <SettingRow key={key} title={label} description={prop.description}>
                <Switch
                  checked={Boolean(val)}
                  onChange={(c) => updateVal(key, c)}
                  aria-label={label}
                />
              </SettingRow>
            );
          }
          if (Array.isArray(prop.enum) && prop.enum.length > 0) {
            return (
              <SettingRow key={key} title={label} description={prop.description}>
                <Select
                  size="sm"
                  aria-label={label}
                  value={String(val ?? prop.enum[0])}
                  options={prop.enum.map((o) => ({ value: o, label: o }))}
                  onChange={(e) => updateVal(key, e.target.value)}
                />
              </SettingRow>
            );
          }
          return (
            <SettingRow key={key} title={label} description={prop.description}>
              <Input
                size="sm"
                type={prop.type === 'number' || prop.type === 'integer' ? 'number' : 'text'}
                value={val !== undefined ? String(val) : ''}
                aria-label={label}
                onChange={(e) =>
                  updateVal(
                    key,
                    prop.type === 'number' || prop.type === 'integer'
                      ? Number(e.target.value)
                      : e.target.value,
                  )
                }
              />
            </SettingRow>
          );
        })}
      </div>
    );
  };

  return (
    <div className={styles.cardList}>
      <div className={styles.toolbar}>
        <div className={styles.rowGroup}>
          <Button size="sm" variant="primary" onClick={() => void handleInstallFile()}>
            <Icon icon={IconUpload} size={14} />
            {t('ui.chat-settings.plugin-install-file')}
          </Button>
          <Button size="sm" variant="secondary" onClick={() => void handleMountDev()}>
            <Icon icon={IconFolderCode} size={14} />
            {t('ui.chat-settings.plugin-mount-dev')}
          </Button>
        </div>
      </div>

      <div
        className={`${styles.dropzone} ${dragOver ? styles.dropzoneActive : ''}`}
        onDragOver={(e) => {
          e.preventDefault();
          setDragOver(true);
        }}
        onDragLeave={() => setDragOver(false)}
        onDrop={(e) => void handleDrop(e)}
      >
        {t('ui.chat-settings.plugin-drop-hint')}
      </div>

      {errorMsg ? <p className={styles.errorText}>{errorMsg}</p> : null}

      {plugins.map((p) => (
        <div key={p.id} className={styles.card} data-testid={`plugin-card-${p.id}`}>
          <div className={styles.cardHeader}>
            <div>
              <div className={styles.cardTitle}>
                <span>{localizedName(p)}</span>
                <Badge
                  tone={
                    p.tier === 'native' ? 'warning' : p.tier === 'sandboxed' ? 'accent' : 'success'
                  }
                >
                  {p.tier}
                </Badge>
                {p.devPath ? <Badge tone="neutral">dev</Badge> : null}
              </div>
              <div className={styles.cardSub}>
                {p.id} · v{p.manifest.version}
                {p.manifest.author ? ` · ${p.manifest.author}` : ''}
              </div>
            </div>
            <div className={styles.rowGroup}>
              <Switch
                checked={p.enabled}
                onChange={(en) => void handleToggleEnabled(p, en)}
                aria-label={t('ui.chat-settings.plugin-enable')}
                data-testid={`plugin-enable-switch-${p.id}`}
              />
              <IconButton
                icon={<Icon icon={IconRefresh} size={14} />}
                label={t('ui.chat-settings.plugin-reload')}
                size="sm"
                onClick={() => void reloadPlugin(p.id)}
              />
              <IconButton
                icon={<Icon icon={IconTrash} size={14} />}
                label={t('ui.foundation.delete')}
                size="sm"
                onClick={() => void handleUninstall(p)}
              />
            </div>
          </div>

          {p.error ? <p className={styles.errorText}>{p.error}</p> : null}

          {p.manifest.permissions?.length ? (
            <div className={styles.permList}>
              {p.manifest.permissions.map((perm) => (
                <Badge key={perm} tone="neutral">
                  {perm}
                </Badge>
              ))}
            </div>
          ) : null}

          {renderValves(p)}
        </div>
      ))}

      <SettingsGroup title={t('ui.chat-settings.plugin-export-bundle')}>
        <SettingRow title={t('ui.chat-settings.plugin-export-id')}>
          <Input
            size="sm"
            value={exportId}
            aria-label={t('ui.chat-settings.plugin-export-id')}
            onChange={(e) => setExportId(e.target.value)}
          />
        </SettingRow>
        <SettingRow title={t('ui.chat-settings.plugin-export-name')}>
          <Input
            size="sm"
            value={exportName}
            aria-label={t('ui.chat-settings.plugin-export-name')}
            onChange={(e) => setExportName(e.target.value)}
          />
        </SettingRow>
        <SettingRow title={t('ui.chat-settings.plugin-export-author')}>
          <Input
            size="sm"
            value={exportAuthor}
            aria-label={t('ui.chat-settings.plugin-export-author')}
            onChange={(e) => setExportAuthor(e.target.value)}
          />
        </SettingRow>
        <SettingRow
          title={t('ui.chat-settings.plugin-export-action')}
          description={exportSuccess || t('ui.chat-settings.plugin-export-desc')}
        >
          <Button size="sm" variant="primary" onClick={() => void handleExport()}>
            <Icon icon={IconPackageExport} size={14} />
            {t('ui.chat-settings.plugin-export-button')}
          </Button>
        </SettingRow>
      </SettingsGroup>

      <SettingsGroup
        title={t('ui.chat-settings.plugin-market-title')}
        description={t('ui.chat-settings.plugin-market-desc')}
        actions={
          <Button size="sm" variant="secondary" onClick={() => void refreshMarket()}>
            <Icon icon={IconRefresh} size={14} />
            {t('ui.chat-settings.plugin-market-refresh')}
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

        {filteredCatalog.length === 0 ? (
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
    </div>
  );
};
