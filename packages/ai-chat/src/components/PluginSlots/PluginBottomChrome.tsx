/**
 * workbench.bottomPanel + statusbar.item chrome at the bottom of the workspace card.
 * Both collapse to null when Safe Mode is on or there are no contributions
 * (no permanent empty status bar / drawer).
 */
import { Button, Icon, t } from '@nomi-ai/ui';
import { IconChevronDown, IconChevronUp } from '@tabler/icons-react';
import React, { useMemo, useState, useSyncExternalStore } from 'react';

import { getInstalledPlugins, getPluginSlots, subscribePlugins } from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import { PluginChromePillHost } from './PluginChromePillHost';
import { PluginSlotFrame } from './PluginSlotFrame';
import styles from './PluginSlots.module.css';

export const PluginBottomPanelHost: React.FC = () => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const [open, setOpen] = useState(true);
  const items = useMemo(() => {
    void plugins;
    return getPluginSlots('workbench.bottomPanel');
  }, [plugins]);

  if (wb.safeMode || items.length === 0) return null;

  const title = items.map((i) => i.title || i.id).join(' · ');

  return (
    <div
      className={styles.bottomPanel}
      data-testid="plugin-slot-workbench.bottomPanel"
      data-plugin-slot="workbench.bottomPanel"
      data-collapsed={!open || undefined}
    >
      <div className={styles.bottomPanelHead}>
        <span className={styles.bottomPanelTitle}>{title}</span>
        <Button
          size="sm"
          variant="ghost"
          onClick={() => setOpen((v) => !v)}
          aria-expanded={open}
          aria-label={t(
            open
              ? 'ui.chat-settings.plugin-bottom-panel-collapse'
              : 'ui.chat-settings.plugin-bottom-panel-expand',
          )}
          data-testid="plugin-bottom-panel-toggle"
        >
          <Icon icon={open ? IconChevronDown : IconChevronUp} size={14} />
        </Button>
      </div>
      {open && (
        <div className={styles.bottomPanelBody}>
          {items.map((item) => (
            <div key={`${item.pluginId}:${item.id}`} className={styles.slotCard}>
              <div className={styles.slotCardHead}>
                <span className={styles.slotTitle}>{item.title || item.id}</span>
              </div>
              <PluginSlotFrame slotItem={item} height={140} />
            </div>
          ))}
        </div>
      )}
    </div>
  );
};

export const PluginStatusBarHost: React.FC = () => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const items = useMemo(() => {
    void plugins;
    return getPluginSlots('statusbar.item');
  }, [plugins]);
  const pills = useMemo(() => {
    void plugins;
    return getPluginSlots('statusbar.pill');
  }, [plugins]);

  if (wb.safeMode || (items.length === 0 && pills.length === 0)) return null;

  return (
    <div
      className={styles.statusBar}
      data-testid="plugin-slot-statusbar.item"
      data-plugin-slot="statusbar.item"
    >
      {items.map((item) => (
        <PluginSlotFrame key={`${item.pluginId}:${item.id}`} slotItem={item} compact />
      ))}
      <PluginChromePillHost slot="statusbar.pill" />
    </div>
  );
};
