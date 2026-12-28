import {
  Badge,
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
import React from 'react';

import { setPluginSettings, type InstalledPlugin } from '../../../services/plugins';

import styles from './WorkbenchStudioSection.module.css';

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
  onReload: (id: string) => void;
  onUninstall: (p: InstalledPlugin) => void;
}

export const InstalledPluginCard: React.FC<InstalledPluginCardProps> = ({
  plugin: p,
  name,
  tierText,
  onToggleEnabled,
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
