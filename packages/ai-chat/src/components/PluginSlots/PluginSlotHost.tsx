import { Badge, Button, Icon, t } from '@nomi-ai/ui';
import { IconLayoutGrid } from '@tabler/icons-react';
import React, { useMemo, useState, useSyncExternalStore } from 'react';

import { getInstalledPlugins, getPluginSlots, subscribePlugins } from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import { PluginSlotFrame } from './PluginSlotFrame';
import styles from './PluginSlots.module.css';

interface Props {
  slot: 'titlebar.action' | 'workbench.widget' | 'workbench.canvas';
}

export const PluginSlotHost: React.FC<Props> = ({ slot }) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const [canvasOpen, setCanvasOpen] = useState(false);

  const items = useMemo(() => {
    void plugins;
    return getPluginSlots(slot);
  }, [plugins, slot]);

  if (wb.safeMode || items.length === 0) {
    return null;
  }

  if (slot === 'titlebar.action') {
    return (
      <div className={styles.titlebarRow} data-testid="plugin-slot-titlebar">
        {items.map((item) => (
          <PluginSlotFrame key={`${item.pluginId}:${item.id}`} slotItem={item} compact />
        ))}
      </div>
    );
  }

  if (slot === 'workbench.canvas') {
    return (
      <div className={styles.canvasDock} data-testid="plugin-slot-canvas">
        <div className={styles.canvasHeader}>
          <div className={styles.canvasTitle}>
            <Icon icon={IconLayoutGrid} size={14} />
            <span>{t('ui.chat-settings.plugin-canvas-panel')}</span>
            <Badge tone="accent">{items.length}</Badge>
          </div>
          <Button size="sm" variant="ghost" onClick={() => setCanvasOpen((v) => !v)}>
            {canvasOpen
              ? t('ui.chat-settings.plugin-canvas-collapse')
              : t('ui.chat-settings.plugin-canvas-expand')}
          </Button>
        </div>
        {canvasOpen && (
          <div className={styles.canvasGrid}>
            {items.map((item) => (
              <div key={`${item.pluginId}:${item.id}`} className={styles.slotCard}>
                <div className={styles.slotCardHead}>
                  <span className={styles.slotTitle}>{item.title || item.id}</span>
                  <Badge tone="neutral">{item.pluginId}</Badge>
                </div>
                <PluginSlotFrame slotItem={item} height={260} />
              </div>
            ))}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className={styles.widgetStrip} data-testid="plugin-slot-widgets">
      {items.map((item) => (
        <div key={`${item.pluginId}:${item.id}`} className={styles.slotCard}>
          <div className={styles.slotCardHead}>
            <span className={styles.slotTitle}>{item.title || item.id}</span>
            <Badge tone="neutral">{item.pluginId}</Badge>
          </div>
          <PluginSlotFrame slotItem={item} height={160} />
        </div>
      ))}
    </div>
  );
};
