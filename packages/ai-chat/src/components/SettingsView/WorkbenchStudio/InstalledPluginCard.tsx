import { BUILTIN_CLI_ORDER, BUILTIN_MANIFESTS } from '@nomi-ai/cli-catalog';
import {
  Badge,
  Button,
  Icon,
  IconButton,
  Input,
  Select,
  SettingRow,
  Switch,
  Tooltip,
  t,
} from '@nomi-ai/ui';
import { IconRefresh, IconTrash } from '@tabler/icons-react';
import React, { useEffect, useSyncExternalStore } from 'react';

import {
  ensurePluginCliSharing,
  getCachedPluginCliSharing,
  hasOptionalWritePermissions,
  isPluginReadOnlyGrant,
  pluginHasCredentialOrData,
  setPluginCliSharing,
  setPluginSettings,
  subscribePluginCliSharing,
  type InstalledPlugin,
} from '../../../services/plugins';

import styles from './WorkbenchStudioSection.module.css';

const SHAREABLE_CLIS = BUILTIN_CLI_ORDER.filter(
  (id) => !BUILTIN_MANIFESTS[id]?.capabilities?.interactiveOnly,
);

function hasCliShareableContribs(p: InstalledPlugin): boolean {
  const c = p.manifest.contributes;
  if (!c) return false;
  return (
    (c.skills?.length ?? 0) > 0 ||
    (c.mcpServers?.length ?? 0) > 0 ||
    (c.commands?.length ?? 0) > 0 ||
    (c.tools?.length ?? 0) > 0 ||
    (c.agents?.some((a) => a.type === 'role') ?? false)
  );
}

interface ValveProperty {
  type?: string;
  title?: string;
  description?: string;
  default?: unknown;
  enum?: string[];
}

interface InstalledPluginCardProps {
  plugin: InstalledPlugin;
  name: string;
  tierText: string;
  onToggleEnabled: (p: InstalledPlugin, enabled: boolean) => void;
  onToggleReadOnly?: (p: InstalledPlugin) => void;
  onSignOutAndClear?: (p: InstalledPlugin) => void;
  onReload: (id: string) => void;
  onUninstall: (p: InstalledPlugin) => void;
}

export const InstalledPluginCard: React.FC<InstalledPluginCardProps> = ({
  plugin: p,
  name,
  tierText,
  onToggleEnabled,
  onToggleReadOnly,
  onSignOutAndClear,
  onUninstall,
  onReload,
}) => {
  const schema = p.manifest.settingsSchema as
    { properties?: Record<string, ValveProperty> } | undefined;
  const props = schema?.properties;
  const curSettings = p.settings ?? {};
  const updateVal = (key: string, val: unknown) => {
    void setPluginSettings(p.id, { ...curSettings, [key]: val });
  };
  const perms = p.manifest.permissions ?? [];
  const canShareCli = p.enabled && !p.requiresMarketplaceInstall && hasCliShareableContribs(p);
  const cliSharing = useSyncExternalStore(subscribePluginCliSharing, getCachedPluginCliSharing);
  useEffect(() => {
    if (canShareCli) void ensurePluginCliSharing();
  }, [canShareCli]);
  const disabledClis = new Set(cliSharing.disabledByPlugin[p.id] ?? []);

  return (
    <div className={styles.card} data-testid={`plugin-card-${p.id}`}>
      <div className={styles.cardHeader}>
        <div>
          <div className={styles.cardTitle}>
            <span>{name}</span>
            <Badge
              tone={p.tier === 'native' ? 'warning' : p.tier === 'sandboxed' ? 'accent' : 'success'}
            >
              {tierText}
            </Badge>
            {perms.length > 0 && (
              <Tooltip content={perms.join(' · ')}>
                <Badge tone="neutral">
                  {t('ui.workbench.plugin-perms-count', String(perms.length))}
                </Badge>
              </Tooltip>
            )}
            {isPluginReadOnlyGrant(p) && (
              <Badge tone="success">{t('ui.workbench.plugin-readonly-badge')}</Badge>
            )}
            {p.requiresMarketplaceInstall && (
              <Badge tone="warning">{t('ui.chat-settings.plugin-market-required')}</Badge>
            )}
          </div>
          <div className={styles.cardSub}>
            {p.id}
            {p.manifest.version ? ` · v${p.manifest.version}` : ''}
            {p.marketplaceSourceId ? ` · ${p.marketplaceSourceId}` : ''}
            {p.manifest.author ? ` · ${p.manifest.author}` : ''}
          </div>
        </div>
        <div className={styles.rowGroup}>
          {!p.requiresMarketplaceInstall && (
            <>
              {onToggleReadOnly && hasOptionalWritePermissions(p) && Boolean(p.grantedAt) && (
                <Button
                  size="sm"
                  variant="ghost"
                  data-testid={`plugin-readonly-toggle-${p.id}`}
                  onClick={() => onToggleReadOnly(p)}
                >
                  {isPluginReadOnlyGrant(p)
                    ? t('ui.foundation.sandbox-allow-write')
                    : t('ui.workbench.plugin-set-readonly')}
                </Button>
              )}
              {onSignOutAndClear && !p.builtin && pluginHasCredentialOrData(p) && (
                <Button
                  size="sm"
                  variant="ghost"
                  data-testid={`plugin-signout-clear-${p.id}`}
                  onClick={() => onSignOutAndClear(p)}
                >
                  {t('ui.workbench.plugin-signout-clear')}
                </Button>
              )}
              <Switch
                checked={p.enabled}
                onChange={(en) => onToggleEnabled(p, en)}
                aria-label={t('ui.chat-settings.plugin-enable')}
                data-testid={`plugin-enable-switch-${p.id}`}
              />
              <IconButton
                icon={<Icon icon={IconRefresh} size={14} />}
                label={t('ui.chat-settings.plugin-reload')}
                size="sm"
                onClick={() => onReload(p.id)}
              />
            </>
          )}
          {!p.builtin && (
            <IconButton
              icon={<Icon icon={IconTrash} size={14} />}
              label={t('ui.foundation.delete')}
              size="sm"
              onClick={() => onUninstall(p)}
            />
          )}
        </div>
      </div>

      {p.error ? <p className={styles.errorText}>{p.error}</p> : null}

      {canShareCli && (
        <div className={styles.valvesBox} data-testid={`plugin-cli-sharing-${p.id}`}>
          <SettingRow
            title={t('ui.workbench.plugin-cli-share-title')}
            description={t('ui.workbench.plugin-cli-share-desc')}
          >
            <div className={styles.rowGroup}>
              {SHAREABLE_CLIS.map((cliId) => {
                const enabledForCli = cliSharing.globalEnabled && !disabledClis.has(cliId);
                const label = BUILTIN_MANIFESTS[cliId]?.displayName ?? cliId;
                return (
                  <Button
                    key={cliId}
                    size="sm"
                    variant={enabledForCli ? 'secondary' : 'ghost'}
                    aria-pressed={enabledForCli}
                    disabled={!cliSharing.globalEnabled}
                    data-testid={`plugin-share-${p.id}-${cliId}`}
                    onClick={() =>
                      void setPluginCliSharing({
                        pluginId: p.id,
                        cliId,
                        enabled: disabledClis.has(cliId),
                      })
                    }
                  >
                    {label}
                  </Button>
                );
              })}
            </div>
          </SettingRow>
        </div>
      )}

      {props && Object.keys(props).length > 0 && (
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
      )}
    </div>
  );
};
