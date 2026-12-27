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
  Switch,
  useLocale,
  t as tr,
  type BadgeTone,
} from '@nomi-ai/ui';
import {
  IconExternalLink as ExternalLink,
  IconFolderOpen as FolderOpen,
  IconLoader2 as Loader2,
  IconPuzzle as Puzzle,
  IconStack2,
  IconRefresh as RefreshCw,
  IconTrash as Trash2,
} from '@tabler/icons-react';
import React, { useCallback, useEffect, useMemo, useState } from 'react';

import { useLibrary, useLibraryPlugin } from '../../contexts/ArtifactLibrary';
import {
  extClient,
  type PluginCatalogItem,
  type PluginCatalogState,
  type PluginKind,
  type PluginTier,
} from '../../services/extClient';
import { setPluginEnabled, setPluginSettings } from '../../services/plugins';
import { confirmDialog } from '../ConfirmDialog';

import styles from './PluginMarketplaceTab.module.css';

const PLUGIN_GUIDE_URL =
  'https://github.com/nomi-agents/nomi/blob/main/docs/integrations/provider-plugins.md';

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
      <div className={styles.cardHead}>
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

export interface PluginMarketplaceTabProps {
  onPluginChanged?: () => void;
  onConfigureProvider?: (pluginId: string) => void;
  onOpenWorkbenchPlugins?: () => void;
}

export const PluginMarketplaceTab: React.FC<PluginMarketplaceTabProps> = ({
  onPluginChanged,
  onConfigureProvider,
  onOpenWorkbenchPlugins,
}) => {
  const [state, setState] = useState<PluginCatalogState | null>(null);
  const [err, setErr] = useState('');
  const [actionErr, setActionErr] = useState('');
  const [busyId, setBusyId] = useState<string | null>(null);
  const [query, setQuery] = useState('');
  const [filter, setFilter] = useState<'all' | 'installed'>('all');
  const [kindFilter, setKindFilter] = useState<'all' | PluginKind>('all');

  const load = useCallback(async () => {
    try {
      const next = await extClient.pluginCatalog();
      setState(next);
      setErr('');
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

  const kinds = useMemo(() => [...new Set((state?.items ?? []).map((it) => it.kind))], [state]);

  const items = useMemo(() => {
    const list = state?.items ?? [];
    const q = query.trim().toLowerCase();
    return list.filter((it) => {
      if (filter === 'installed' && !it.installed) return false;
      if (kindFilter !== 'all' && it.kind !== kindFilter) return false;
      if (!q) return true;
      return (
        it.id.toLowerCase().includes(q) ||
        it.name.toLowerCase().includes(q) ||
        it.description.toLowerCase().includes(q) ||
        it.author.toLowerCase().includes(q) ||
        Boolean(it.keywords?.some((k) => k.toLowerCase().includes(q)))
      );
    });
  }, [state, query, filter, kindFilter]);

  const installedCount = useMemo(
    () => (state?.items ?? []).filter((it) => it.installed).length,
    [state],
  );

  if (err && !state) {
    return (
      <>
        <LibraryCard />
        <ErrorState
          detail={err}
          onRetry={() => void load()}
          data-testid="plugin-marketplace-error"
        />
      </>
    );
  }
  if (!state) {
    return (
      <>
        <LibraryCard />
        <LoadingState rows={3} />
      </>
    );
  }

  return (
    <div className={styles.stack} data-testid="plugin-marketplace">
      {onOpenWorkbenchPlugins && (
        <section className={styles.card} data-testid="goto-character-workbench-market">
          <div className={styles.cardHead}>
            <Icon icon={Puzzle} size={20} />
            <div className={styles.titleWrap}>
              <div className={styles.titleRow}>
                <span className={styles.name}>{tr('ui.chat-settings.character-open-market')}</span>
                <Badge tone="accent">.nomiplugin</Badge>
              </div>
              <p className={styles.desc}>{tr('ui.chat-settings.plugin-local-import-hint')}</p>
            </div>
            <Button size="sm" variant="primary" onClick={onOpenWorkbenchPlugins}>
              {tr('ui.chat-settings.character-open-market')}
            </Button>
          </div>
        </section>
      )}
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
            value={kindFilter}
            onChange={setKindFilter}
            aria-label={tr('ui.foundation.plugin-kind-filter-aria')}
            options={[
              { value: 'all', label: tr('ui.foundation.plugin-kind-all') },
              ...kinds.map((k) => ({ value: k, label: tr(KIND_LABEL[k] ?? k) })),
            ]}
          />
        )}
        <SegmentedControl<'all' | 'installed'>
          value={filter}
          onChange={setFilter}
          aria-label={tr('ui.foundation.plugin-filter-aria')}
          options={[
            { value: 'all', label: tr('ui.foundation.plugin-filter-all', state.items.length) },
            {
              value: 'installed',
              label: tr('ui.foundation.plugin-filter-installed', installedCount),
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
                const next = await extClient.pluginRefreshCatalog();
                setState(next);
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
          {onOpenWorkbenchPlugins && (
            <Button
              size="sm"
              variant="ghost"
              onClick={onOpenWorkbenchPlugins}
              data-testid="plugin-goto-workbench-plugins"
            >
              {tr('ui.workbench.goto-workbench-plugins')}
            </Button>
          )}
        </div>
      </div>

      <LibraryCard query={query} />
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

      {items.length === 0 ? (
        <EmptyState
          icon={Puzzle}
          title={tr('ui.foundation.plugin-empty-title')}
          description={tr('ui.foundation.plugin-empty-hint')}
        />
      ) : (
        <div className={styles.grid}>
          {items.map((it: PluginCatalogItem) => {
            const tierInfo = TIER_BADGE[it.tier] ?? TIER_BADGE.community;
            const repoUrl = it.repo ? `https://github.com/${it.repo}` : undefined;
            const busyThis = busyId === it.id;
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
                    <div className={styles.titleRow}>
                      <span className={styles.name}>{it.name}</span>
                      <span className={styles.version}>v{it.version}</span>
                      <Badge tone={tierInfo.tone}>{tr(tierInfo.label)}</Badge>
                      <Badge tone="neutral">{tr(KIND_LABEL[it.kind] ?? it.kind)}</Badge>
                    </div>
                  </div>
                </div>
                <p className={styles.desc}>{it.description}</p>
                {it.hint && <p className={styles.hint}>{it.hint}</p>}
                <div className={styles.footer}>
                  <div className={styles.meta}>
                    <span>
                      {it.author} · {it.license}
                    </span>
                    {isSafeExternalUrl(repoUrl) && (
                      <a className={styles.link} href={repoUrl} target="_blank" rel="noreferrer">
                        {it.commit ? `${it.repo}@${it.commit.slice(0, 7)}` : it.repo}
                      </a>
                    )}
                    {!isSafeExternalUrl(repoUrl) && isSafeExternalUrl(it.homepage) && (
                      <a
                        className={styles.link}
                        href={it.homepage}
                        target="_blank"
                        rel="noreferrer"
                      >
                        {tr('ui.foundation.plugin-homepage')}
                      </a>
                    )}
                  </div>
                  <div className={styles.cardActions}>
                    {!it.installed ? (
                      <Button
                        size="sm"
                        variant="primary"
                        disabled={busyThis}
                        onClick={() => void runAction(it.id, () => extClient.pluginInstall(it.id))}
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
                            onClick={() =>
                              void runAction(it.id, () => extClient.pluginInstall(it.id))
                            }
                            data-testid={`plugin-update-${it.id}`}
                          >
                            {tr('ui.provider-link.update')}
                          </Button>
                        )}
                        <Switch
                          checked={it.enabled}
                          disabled={busyThis}
                          onChange={(v) =>
                            void runAction(it.id, () => extClient.pluginToggle(it.id, v))
                          }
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
                              void runAction(it.id, () => extClient.pluginUninstall(it.id));
                            }
                          }}
                        />
                      </>
                    )}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
