import {
  Badge,
  BrandIcon,
  Button,
  EmptyState,
  ErrorState,
  Icon,
  IconButton,
  Input,
  LoadingState,
  SegmentedControl,
  SettingsGroup,
  Switch,
  Tooltip,
  useLocale,
  t as tr,
  type BadgeTone,
} from '@nomi-ai/ui';
import {
  IconExternalLink as ExternalLink,
  IconFolderOpen as FolderOpen,
  IconLoader2 as Loader2,
  IconPuzzle as Puzzle,
  IconRefresh as RefreshCw,
  IconStack2,
  IconTrash as Trash2,
} from '@tabler/icons-react';
import React, { useCallback, useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import { LIBRARY_ID, useLibrary, useLibraryPlugin } from '../../contexts/ArtifactLibrary';
import { activatePluginTheme } from '../../services/customThemes';
import {
  extClient,
  type PluginCatalogItem,
  type PluginCatalogState,
  type PluginKind,
  type PluginTier,
} from '../../services/extClient';
import {
  getInstalledPlugins,
  grantPlugin,
  importLocalPlugin,
  reloadPlugin,
  setPluginEnabled,
  setPluginSettings,
  subscribePlugins,
  uninstallPlugin,
  type InstalledPlugin,
} from '../../services/plugins';
import { confirmDialog } from '../ConfirmDialog';
import { InstalledPluginCard } from '../SettingsView/WorkbenchStudio/InstalledPluginCard';
import {
  WorkbenchMarketplaceGroup,
  type MarketplaceKindFilter,
} from '../SettingsView/WorkbenchStudio/WorkbenchMarketplaceGroup';

import styles from './PluginMarketplaceTab.module.css';

const PLUGIN_GUIDE_URL =
  'https://github.com/nomi-agents/nomi/blob/main/docs/integrations/provider-plugins.md';

const TIER_BADGE: Record<PluginTier, { tone: BadgeTone; label: string }> = {
  official: { tone: 'accent', label: 'ui.models.official' },
  verified: { tone: 'success', label: 'ui.foundation.plugin-tier-verified' },
  community: { tone: 'neutral', label: 'ui.foundation.plugin-tier-community' },
  local: { tone: 'warning', label: 'ui.providers-schedule.local' },
};

const KIND_LABEL: Record<PluginKind, string> = {
  'model-provider': 'ui.foundation.plugin-kind-model-provider',
};

const isSafeExternalUrl = (u?: string): u is string => Boolean(u && /^https:\/\//i.test(u));

function formatPluginError(err: unknown): string {
  const code =
    err && typeof err === 'object' && 'code' in err && typeof err.code === 'string' ? err.code : '';
  const msg = err instanceof Error ? err.message : String(err);
  if (code === 'PERMISSION_REQUIRED' || msg.includes('PERMISSION_REQUIRED')) {
    return tr('ui.chat-settings.plugin-error-permission-required');
  }
  if (code === 'BAD_INPUT' || msg.includes('BAD_INPUT')) {
    return tr('ui.chat-settings.plugin-error-bad-input');
  }
  if (code === 'NOT_FOUND' || msg.includes('NOT_FOUND')) {
    return tr('ui.chat-settings.plugin-error-not-found');
  }
  if (code === 'UNAVAILABLE' || msg.includes('UNAVAILABLE')) {
    return tr('ui.chat-settings.plugin-error-unavailable');
  }
  return tr('ui.chat-settings.plugin-error-generic', msg);
}

function tierLabel(tier: InstalledPlugin['tier']): string {
  if (tier === 'native') return tr('ui.chat-settings.plugin-tier-native');
  if (tier === 'sandboxed') return tr('ui.chat-settings.plugin-tier-sandboxed');
  return tr('ui.chat-settings.plugin-tier-safe');
}

function needsPermissionGrant(p: InstalledPlugin): boolean {
  if (p.tier === 'safe') return false;
  if (!p.grantedAt || p.grantedAt <= 0) return true;
  const granted = new Set(p.grantedPermissions ?? []);
  return (p.manifest.permissions ?? []).some((perm) => !granted.has(perm));
}

function normalizeProviderCatalog(raw: unknown): PluginCatalogState | null {
  if (!raw || typeof raw !== 'object') return null;
  const obj = raw as Partial<PluginCatalogState>;
  if (!Array.isArray(obj.items)) return null;
  return {
    catalogUrl: typeof obj.catalogUrl === 'string' ? obj.catalogUrl : '',
    items: obj.items,
  };
}

function LibraryCard({ query = '' }: { query?: string }) {
  const { plugin, enabled, safeMode } = useLibraryPlugin();
  const library = useLibrary();
  const locale = useLocale();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  if (
    !plugin ||
    ![plugin.id, ...Object.values(plugin.manifest.name)]
      .join(' ')
      .toLowerCase()
      .includes(query.trim().toLowerCase())
  )
    return null;
  async function change(action: () => Promise<void>) {
    setBusy(true);
    setError('');
    try {
      await action();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }
  const toggle = (on: boolean) =>
    void change(async () => {
      await setPluginEnabled(plugin.id, on);
      if (on) await library?.enabledFromMarket();
    });
  return (
    <section className={styles.card} data-testid="library-market">
      <div className={styles.libraryHead}>
        <Icon icon={IconStack2} size={20} />
        <div className={styles.titleWrap}>
          <div className={styles.titleRow}>
            <span className={styles.name}>{tr('ui.media.asset-library')}</span>
            <Badge tone="accent">{tr('ui.media.artifact-builtin')}</Badge>
          </div>
          <p className={styles.desc}>
            {plugin.manifest.description?.[locale] ?? plugin.manifest.description?.en}
          </p>
        </div>
        {enabled && library?.pending ? (
          <Button
            size="sm"
            variant="primary"
            disabled={busy}
            onClick={() => void change(library.enabledFromMarket)}
          >
            {tr('ui.media.artifact-save')}
          </Button>
        ) : (
          enabled &&
          library && (
            <Button size="sm" onClick={library.openLibrary}>
              {tr('ui.media.artifact-open')}
            </Button>
          )
        )}
        {safeMode ? (
          <span className={styles.hint}>{tr('ui.session-workspace.studio-safe-mode')}</span>
        ) : enabled ? (
          <Switch
            checked
            disabled={busy}
            onChange={toggle}
            aria-label={tr('ui.media.asset-library')}
          />
        ) : (
          <Button size="sm" variant="primary" disabled={busy} onClick={() => toggle(true)}>
            {tr(library?.pending ? 'ui.media.artifact-enable-save' : 'ui.media.artifact-enable')}
          </Button>
        )}
      </div>
      {enabled && (
        <div className={styles.actions}>
          <Switch
            disabled={busy}
            aria-label={tr('ui.media.artifact-auto')}
            checked={plugin.settings?.manualOnly !== true}
            onChange={(value) =>
              void change(() =>
                setPluginSettings(plugin.id, { ...plugin.settings, manualOnly: !value }),
              )
            }
          />
          <span className={styles.desc}>{tr('ui.media.artifact-auto')}</span>
          <Switch
            disabled={busy}
            aria-label={tr('ui.media.artifact-pin')}
            checked={plugin.settings?.pinned !== false}
            onChange={(value) =>
              void change(() => setPluginSettings(plugin.id, { ...plugin.settings, pinned: value }))
            }
          />
          <span className={styles.desc}>{tr('ui.media.artifact-pin')}</span>
        </div>
      )}
      {error && (
        <span className={styles.err} role="alert">
          {error}
        </span>
      )}
    </section>
  );
}

const ProviderCard: React.FC<{
  item: PluginCatalogItem;
  busyThis: boolean;
  onRunAction: (key: string, fn: () => Promise<unknown>) => void;
  onConfigureProvider?: (pluginId: string) => void;
}> = ({ item: it, busyThis, onRunAction, onConfigureProvider }) => {
  const tierInfo = TIER_BADGE[it.tier] ?? TIER_BADGE.community;
  const repoUrl = it.repo ? `https://github.com/${it.repo}` : undefined;
  return (
    <div key={it.id} className={styles.card} data-testid={`plugin-card-${it.id}`}>
      <div className={styles.cardHead}>
        <span className={styles.iconTile} aria-hidden="true">
          <BrandIcon
            brand={it.id}
            name={it.name}
            customSvg={it.iconSvg}
            customMono={it.iconMono}
            size={24}
            fallbackIcon={Puzzle}
          />
        </span>
        <div className={styles.titleWrap}>
          <div className={styles.titleLine}>
            <span className={styles.name} title={it.name}>
              {it.name}
            </span>
            <span className={styles.version}>v{it.version}</span>
          </div>
          <div className={styles.badgeRow}>
            <Badge tone={tierInfo.tone}>{tr(tierInfo.label)}</Badge>
            <Badge tone="neutral">{tr(KIND_LABEL[it.kind] ?? it.kind)}</Badge>
          </div>
        </div>
      </div>
      <p className={styles.desc} title={it.description}>
        {it.description}
      </p>
      {it.hint && (
        <p className={styles.cardHint} title={it.hint}>
          {it.hint}
        </p>
      )}
      <div className={styles.footer}>
        <div className={styles.meta}>
          <span className={styles.metaText} title={`${it.author} · ${it.license}`}>
            {it.author} · {it.license}
          </span>
          {isSafeExternalUrl(repoUrl) && (
            <Tooltip content={it.commit ? `${it.repo}@${it.commit.slice(0, 7)}` : (it.repo ?? '')}>
              <a className={styles.link} href={repoUrl} target="_blank" rel="noreferrer">
                {tr('ui.foundation.plugin-homepage')}
                <Icon icon={ExternalLink} size={11} />
              </a>
            </Tooltip>
          )}
          {!isSafeExternalUrl(repoUrl) && isSafeExternalUrl(it.homepage) && (
            <a className={styles.link} href={it.homepage} target="_blank" rel="noreferrer">
              {tr('ui.foundation.plugin-homepage')}
              <Icon icon={ExternalLink} size={11} />
            </a>
          )}
        </div>
        <div className={styles.cardActions}>
          {!it.installed ? (
            <Button
              size="sm"
              variant="primary"
              disabled={busyThis}
              onClick={() => onRunAction(it.id, () => extClient.pluginInstall(it.id))}
              data-testid={`plugin-install-${it.id}`}
            >
              {busyThis && <Icon icon={Loader2} size={13} className={styles.spin} />}
              {tr('ui.models.install')}
            </Button>
          ) : (
            <>
              {it.enabled && it.kind === 'model-provider' && onConfigureProvider && (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={busyThis}
                  onClick={() => onConfigureProvider(it.id)}
                  data-testid={`plugin-configure-${it.id}`}
                >
                  {tr('ui.models.cli-welcome-configure')}
                </Button>
              )}
              {it.updateAvailable && (
                <Button
                  size="sm"
                  variant="primary"
                  disabled={busyThis}
                  onClick={() => onRunAction(it.id, () => extClient.pluginInstall(it.id))}
                  data-testid={`plugin-update-${it.id}`}
                >
                  {tr('ui.provider-link.update')}
                </Button>
              )}
              <Switch
                checked={it.enabled}
                disabled={busyThis}
                onChange={(v) => onRunAction(it.id, () => extClient.pluginToggle(it.id, v))}
                aria-label={tr('ui.foundation.plugin-toggle-aria', it.name)}
                data-testid={`plugin-toggle-${it.id}`}
              />
              <IconButton
                size="sm"
                icon={<Icon icon={Trash2} size={14} />}
                disabled={busyThis}
                label={tr('ui.foundation.plugin-uninstall-title', it.name)}
                data-testid={`plugin-uninstall-${it.id}`}
                onClick={async () => {
                  if (
                    await confirmDialog({
                      title: tr('ui.foundation.plugin-uninstall-title', it.name),
                      message: tr('ui.foundation.plugin-uninstall-confirm', it.name),
                      confirmLabel: tr('ui.foundation.plugin-uninstall'),
                      danger: true,
                    })
                  ) {
                    onRunAction(it.id, () => extClient.pluginUninstall(it.id));
                  }
                }}
              />
            </>
          )}
        </div>
      </div>
    </div>
  );
};

export interface PluginMarketplaceTabProps {
  onPluginChanged?: () => void;
  onConfigureProvider?: (pluginId: string) => void;
  /** 仅展示模型供应商插件（用于添加供应商弹窗内嵌选择；传了 onPluginChanged 时默认开启） */
  providersOnly?: boolean;
  /** 统一市场初始分类 */
  initialKind?: MarketplaceKindFilter;
  /** 外部跳转序号，变化时强制同步 initialKind */
  initialKindSeq?: number;
}

export const PluginMarketplaceTab: React.FC<PluginMarketplaceTabProps> = ({
  onPluginChanged,
  onConfigureProvider,
  providersOnly,
  initialKind = 'all',
  initialKindSeq = 0,
}) => {
  const isProvidersOnly = providersOnly ?? Boolean(onPluginChanged);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const locale = useLocale();
  const { plugin: libraryPlugin, enabled: libraryEnabled } = useLibraryPlugin();

  const [state, setState] = useState<PluginCatalogState | null>(null);
  const [err, setErr] = useState('');
  const [actionErr, setActionErr] = useState('');
  const [statusMsg, setStatusMsg] = useState('');
  const [busyId, setBusyId] = useState<string | null>(null);
  const [importingLocal, setImportingLocal] = useState(false);
  const [query, setQuery] = useState('');
  const [providerFilter, setProviderFilter] = useState<'all' | 'installed'>('all');
  const [providerKindFilter, setProviderKindFilter] = useState<'all' | PluginKind>('all');
  const [kindFilter, setKindFilter] = useState<MarketplaceKindFilter>(initialKind);
  const [seenJump, setSeenJump] = useState({ kind: initialKind, seq: initialKindSeq });
  if (initialKind !== seenJump.kind || initialKindSeq !== seenJump.seq) {
    setSeenJump({ kind: initialKind, seq: initialKindSeq });
    setKindFilter(initialKind);
  }

  const load = useCallback(async () => {
    try {
      const next = normalizeProviderCatalog(await extClient.pluginCatalog());
      if (next) {
        setState(next);
        setErr('');
      }
    } catch (e) {
      setErr((e as Error).message);
    }
  }, []);

  useEffect(() => {
    // 挂载即拉取插件市场目录并订阅变更事件
    // eslint-disable-next-line react-hooks/set-state-in-effect
    void load();
    return extClient.onChanged(() => void load());
  }, [load]);

  const runAction = async (key: string, fn: () => Promise<unknown>) => {
    setBusyId(key);
    setActionErr('');
    try {
      await fn();
      await load();
      onPluginChanged?.();
    } catch (e) {
      setActionErr((e as Error).message);
    } finally {
      setBusyId(null);
    }
  };

  const installedMap = useMemo(() => new Map(plugins.map((p) => [p.id, p])), [plugins]);
  const visibleInstalled = useMemo(
    () => plugins.filter((p) => !p.builtin || p.id !== LIBRARY_ID),
    [plugins],
  );
  const filteredInstalledPacks = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return visibleInstalled;
    return visibleInstalled.filter(
      (p) =>
        p.id.toLowerCase().includes(q) ||
        Object.values(p.manifest.name).some((n) => n.toLowerCase().includes(q)) ||
        Object.values(p.manifest.description ?? {}).some((d) => d.toLowerCase().includes(q)),
    );
  }, [visibleInstalled, query]);

  const localizedName = (p: InstalledPlugin) => {
    const lang = locale.startsWith('zh') ? 'zh' : 'en';
    return p.manifest.name[lang] || p.manifest.name.en || p.manifest.name.zh || p.id;
  };

  const handleReload = async (id: string) => {
    setActionErr('');
    try {
      await reloadPlugin(id);
    } catch (e) {
      setActionErr(formatPluginError(e));
    }
  };

  const handleToggleEnabled = async (p: InstalledPlugin, enabled: boolean) => {
    setActionErr('');
    try {
      if (enabled && needsPermissionGrant(p)) {
        const declared = p.manifest.permissions ?? [];
        const permsSummary =
          declared.length > 0
            ? declared.join(', ')
            : tr('ui.chat-settings.plugin-no-declared-permissions');
        const confirmed = await confirmDialog({
          title: tr('ui.chat-settings.plugin-grant-confirm-title'),
          message: tr(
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
      if (enabled && (p.manifest.contributes?.themes?.length ?? 0) > 0) {
        await activatePluginTheme(p.id);
      }
    } catch (e) {
      setActionErr(formatPluginError(e));
    }
  };

  const handleUninstall = async (p: InstalledPlugin) => {
    const ok = await confirmDialog({
      message: tr('ui.chat-settings.plugin-uninstall-confirm', localizedName(p)),
      danger: true,
    });
    if (ok) await uninstallPlugin(p.id);
  };

  const handleImportLocal = async () => {
    setActionErr('');
    setStatusMsg('');
    setImportingLocal(true);
    try {
      let p = await importLocalPlugin();
      if (p) {
        if ((p.manifest.contributes?.themes?.length ?? 0) > 0) {
          if (!p.enabled) {
            if (needsPermissionGrant(p)) {
              const declared = p.manifest.permissions ?? [];
              const permsSummary =
                declared.length > 0
                  ? declared.join(', ')
                  : tr('ui.chat-settings.plugin-no-declared-permissions');
              const confirmed = await confirmDialog({
                title: tr('ui.chat-settings.plugin-grant-confirm-title'),
                message: tr(
                  'ui.chat-settings.plugin-grant-confirm-body',
                  localizedName(p),
                  tierLabel(p.tier),
                  permsSummary,
                ),
                danger: p.tier === 'native',
              });
              if (confirmed) {
                await grantPlugin(p.id, declared);
                await setPluginEnabled(p.id, true);
                p = { ...p, enabled: true };
              }
            } else {
              await setPluginEnabled(p.id, true);
              p = { ...p, enabled: true };
            }
          }
          if (p.enabled) {
            await activatePluginTheme(p.id);
          }
        }
        setStatusMsg(
          p.enabled
            ? tr('ui.chat-settings.plugin-market-active', p.id, p.manifest.version)
            : tr('ui.chat-settings.plugin-market-inactive', p.id, p.manifest.version),
        );
      }
    } catch (e) {
      setActionErr(formatPluginError(e));
    } finally {
      setImportingLocal(false);
    }
  };

  const kinds = useMemo(() => [...new Set((state?.items ?? []).map((it) => it.kind))], [state]);

  const providerItems = useMemo(() => {
    const list = state?.items ?? [];
    const q = query.trim().toLowerCase();
    return list.filter((it) => {
      if (isProvidersOnly) {
        if (providerFilter === 'installed' && !it.installed) return false;
        if (providerKindFilter !== 'all' && it.kind !== providerKindFilter) return false;
      } else {
        if (kindFilter === 'installed' && !it.installed) return false;
        if (kindFilter !== 'all' && kindFilter !== 'provider' && kindFilter !== 'installed') {
          return false;
        }
      }
      if (!q) return true;
      return (
        it.id.toLowerCase().includes(q) ||
        it.name.toLowerCase().includes(q) ||
        it.description.toLowerCase().includes(q) ||
        it.author.toLowerCase().includes(q) ||
        Boolean(it.keywords?.some((k) => k.toLowerCase().includes(q)))
      );
    });
  }, [state, query, isProvidersOnly, providerFilter, providerKindFilter, kindFilter]);

  const installedProviderCount = useMemo(
    () => (state?.items ?? []).filter((it) => it.installed).length,
    [state],
  );

  const libraryMatchesQuery = useMemo(() => {
    if (!libraryPlugin) return false;
    const q = query.trim().toLowerCase();
    if (!q) return true;
    return [libraryPlugin.id, ...Object.values(libraryPlugin.manifest.name)]
      .join(' ')
      .toLowerCase()
      .includes(q);
  }, [libraryPlugin, query]);

  if (isProvidersOnly) {
    if (err && !state) {
      return (
        <ErrorState
          detail={err}
          onRetry={() => void load()}
          data-testid="plugin-marketplace-error"
        />
      );
    }
    if (!state) return <LoadingState rows={3} />;
    return (
      <div className={styles.stack} data-testid="plugin-marketplace">
        <div className={styles.toolbar}>
          <Input
            size="sm"
            className={styles.search}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={tr('ui.foundation.plugin-search-placeholder')}
            aria-label={tr('ui.foundation.plugin-search-placeholder')}
            data-testid="plugin-search"
          />
          {kinds.length > 1 && (
            <SegmentedControl<'all' | PluginKind>
              value={providerKindFilter}
              onChange={setProviderKindFilter}
              aria-label={tr('ui.foundation.plugin-kind-filter-aria')}
              options={[
                { value: 'all', label: tr('ui.foundation.plugin-kind-all') },
                ...kinds.map((k) => ({ value: k, label: tr(KIND_LABEL[k] ?? k) })),
              ]}
            />
          )}
          <SegmentedControl<'all' | 'installed'>
            value={providerFilter}
            onChange={setProviderFilter}
            aria-label={tr('ui.foundation.plugin-filter-aria')}
            options={[
              { value: 'all', label: tr('ui.foundation.plugin-filter-all', state.items.length) },
              {
                value: 'installed',
                label: tr('ui.foundation.plugin-filter-installed', installedProviderCount),
              },
            ]}
          />
          <div className={styles.actions}>
            <Button
              size="sm"
              disabled={busyId !== null}
              onClick={() => void runAction('import', () => extClient.pluginImportLocal())}
              data-testid="plugin-import-local"
            >
              <Icon icon={FolderOpen} size={14} />
              {tr('ui.foundation.plugin-import-local')}
            </Button>
            <Button
              size="sm"
              disabled={busyId !== null}
              onClick={() =>
                void runAction('refresh', async () => {
                  const next = normalizeProviderCatalog(await extClient.pluginRefreshCatalog());
                  if (next) setState(next);
                })
              }
              data-testid="plugin-refresh"
            >
              <Icon
                icon={busyId === 'refresh' ? Loader2 : RefreshCw}
                size={14}
                className={busyId === 'refresh' ? styles.spin : undefined}
              />
              {tr('ui.foundation.plugin-refresh')}
            </Button>
          </div>
        </div>
        <div className={styles.subbar}>
          <p className={styles.hint}>{tr('ui.foundation.plugin-marketplace-hint')}</p>
          <a
            className={styles.link}
            href={PLUGIN_GUIDE_URL}
            target="_blank"
            rel="noreferrer"
            data-testid="plugin-submit-link"
          >
            {tr('ui.foundation.plugin-submit-guide')}
            <Icon icon={ExternalLink} size={12} />
          </a>
        </div>
        {actionErr && (
          <div className={styles.err} role="alert" data-testid="plugin-action-error">
            {actionErr}
          </div>
        )}
        {providerItems.length === 0 ? (
          <EmptyState
            icon={Puzzle}
            title={tr('ui.foundation.plugin-empty-title')}
            description={tr('ui.foundation.plugin-empty-hint')}
          />
        ) : (
          <div className={styles.grid}>
            {providerItems.map((it) => (
              <ProviderCard
                key={it.id}
                item={it}
                busyThis={busyId === it.id}
                onRunAction={(k, fn) => void runAction(k, fn)}
                onConfigureProvider={onConfigureProvider}
              />
            ))}
          </div>
        )}
      </div>
    );
  }

  const showLibrary =
    (kindFilter === 'all' ||
      kindFilter === 'workbench' ||
      (kindFilter === 'installed' && libraryEnabled)) &&
    libraryMatchesQuery;

  const providerSubmitBar = (
    <div className={styles.subbar}>
      <p className={styles.hint}>{tr('ui.foundation.plugin-marketplace-hint')}</p>
      <a
        className={styles.link}
        href={PLUGIN_GUIDE_URL}
        target="_blank"
        rel="noreferrer"
        data-testid="plugin-submit-link"
      >
        {tr('ui.foundation.plugin-submit-guide')}
        <Icon icon={ExternalLink} size={12} />
      </a>
    </div>
  );

  const providerGrid =
    providerItems.length > 0 ? (
      <div className={styles.grid}>
        {providerItems.map((it) => (
          <ProviderCard
            key={it.id}
            item={it}
            busyThis={busyId === it.id}
            onRunAction={(k, fn) => void runAction(k, fn)}
            onConfigureProvider={onConfigureProvider}
          />
        ))}
      </div>
    ) : null;

  const customBody =
    kindFilter === 'provider' ? (
      err && !state ? (
        <ErrorState
          detail={err}
          onRetry={() => void load()}
          data-testid="plugin-marketplace-error"
        />
      ) : !state ? (
        <LoadingState rows={3} />
      ) : (
        <div className={styles.stack}>
          {providerSubmitBar}
          {providerGrid ?? (
            <EmptyState
              icon={Puzzle}
              title={tr('ui.foundation.plugin-empty-title')}
              description={tr('ui.foundation.plugin-empty-hint')}
            />
          )}
        </div>
      )
    ) : kindFilter === 'installed' ? (
      showLibrary || filteredInstalledPacks.length > 0 || providerItems.length > 0 ? (
        <div className={styles.stack}>
          {showLibrary ? <LibraryCard query={query} /> : null}
          {filteredInstalledPacks.length > 0 && (
            <div className={styles.stack}>
              {filteredInstalledPacks.map((p) => (
                <InstalledPluginCard
                  key={p.id}
                  plugin={p}
                  name={localizedName(p)}
                  tierText={tierLabel(p.tier)}
                  onReload={(id) => void handleReload(id)}
                  onToggleEnabled={(item, en) => void handleToggleEnabled(item, en)}
                  onUninstall={(item) => void handleUninstall(item)}
                />
              ))}
            </div>
          )}
          {providerGrid}
        </div>
      ) : (
        <EmptyState
          icon={Puzzle}
          title={tr('ui.foundation.plugin-empty-title')}
          description={tr('ui.foundation.plugin-empty-hint')}
        />
      )
    ) : undefined;

  return (
    <div className={styles.stack} data-testid="plugin-marketplace">
      {actionErr && (
        <div className={styles.err} role="alert" data-testid="plugin-action-error">
          {actionErr}
        </div>
      )}
      {statusMsg && (
        <p role="status" className={styles.hint}>
          {statusMsg}
        </p>
      )}

      <WorkbenchMarketplaceGroup
        unified
        locale={locale}
        installed={installedMap}
        query={query}
        onQueryChange={setQuery}
        kindFilter={kindFilter}
        onKindFilterChange={setKindFilter}
        onError={setActionErr}
        formatError={formatPluginError}
        onImportLocal={() => void handleImportLocal()}
        importingLocal={importingLocal}
        onImportProviderLocal={() => void runAction('import', () => extClient.pluginImportLocal())}
        importingProviderLocal={busyId !== null}
        onRefreshExtra={() =>
          extClient
            .pluginRefreshCatalog()
            .then((res) => {
              const next = normalizeProviderCatalog(res);
              if (next) setState(next);
            })
            .catch(() => undefined)
        }
        hasExtraContent={Boolean(showLibrary || providerItems.length > 0)}
        beforeGrid={showLibrary ? <LibraryCard query={query} /> : undefined}
        afterGrid={
          kindFilter === 'all' && providerGrid ? (
            <div className={styles.stack}>{providerGrid}</div>
          ) : undefined
        }
        customBody={customBody}
      />

      {kindFilter !== 'installed' && kindFilter !== 'provider' && visibleInstalled.length > 0 && (
        <SettingsGroup
          title={tr('ui.workbench.installed-plugins-title')}
          description={tr('ui.workbench.installed-plugins-desc')}
        >
          <div className={styles.stack}>
            {visibleInstalled.map((p) => (
              <InstalledPluginCard
                key={p.id}
                plugin={p}
                name={localizedName(p)}
                tierText={tierLabel(p.tier)}
                onReload={(id) => void handleReload(id)}
                onToggleEnabled={(item, en) => void handleToggleEnabled(item, en)}
                onUninstall={(item) => void handleUninstall(item)}
              />
            ))}
          </div>
        </SettingsGroup>
      )}
    </div>
  );
};
