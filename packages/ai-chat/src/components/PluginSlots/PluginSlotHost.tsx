import { Badge, Button, Icon, t } from '@nomi-ai/ui';
import { IconLayoutGrid } from '@tabler/icons-react';
import React, { useMemo, useState, useSyncExternalStore } from 'react';

import { getInstalledPlugins, getPluginSlots, subscribePlugins } from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import { PluginSlotFrame } from './PluginSlotFrame';
import styles from './PluginSlots.module.css';

/** Sandboxed UI surfaces from docs/design/plugin-system.md §4.2 (+ existing hosts). */
export type PluginSlotName =
  | 'titlebar.action'
  | 'titlebar.tool'
  | 'workbench.widget'
  | 'workbench.canvas'
  | 'workbench.page'
  | 'workbench.bottomPanel'
  | 'workbench.overlay'
  | 'workspace.tab'
  | 'workspace.filePreviewer'
  | 'statusbar.item'
  | 'sidebar.railItem'
  | 'sidebar.panel'
  | 'conversation.toolRenderer'
  | 'conversation.codeBlock'
  | 'conversation.messageAction'
  | 'selection.action'
  | 'composer.action'
  | 'composer.pill'
  | 'composer.mentionProvider'
  | 'composer.extension'
  | 'slash.command'
  | 'commandPalette.command'
  | 'keybindings'
  | 'mascot.bridge';

interface Props {
  slot: PluginSlotName | string;
  /** Optional layout hint when the same host is reused in multiple anchors. */
  variant?: 'auto' | 'compact' | 'strip' | 'panel' | 'overlay' | 'rail';
}

function layoutOf(
  slot: string,
  variant: Props['variant'],
): 'compact' | 'strip' | 'panel' | 'overlay' | 'rail' {
  if (variant && variant !== 'auto') return variant;
  if (slot === 'titlebar.action' || slot === 'titlebar.tool' || slot === 'statusbar.item')
    return 'compact';
  if (slot === 'sidebar.railItem' || slot === 'selection.action' || slot === 'composer.action')
    return 'compact';
  if (slot === 'workbench.overlay' || slot === 'mascot.bridge') return 'overlay';
  if (slot === 'sidebar.panel' || slot === 'workbench.page' || slot === 'workbench.bottomPanel')
    return 'panel';
  if (slot === 'workspace.tab' || slot === 'workspace.filePreviewer') return 'panel';
  if (slot.startsWith('conversation.') || slot.startsWith('composer.') || slot === 'slash.command')
    return 'strip';
  if (slot === 'workbench.canvas') return 'panel';
  return 'strip';
}

export const PluginSlotHost: React.FC<Props> = ({ slot, variant = 'auto' }) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const [canvasOpen, setCanvasOpen] = useState(slot === 'workbench.canvas' ? false : true);

  const items = useMemo(() => {
    void plugins;
    return getPluginSlots(slot);
  }, [plugins, slot]);

  if (wb.safeMode || items.length === 0) {
    return null;
  }

  const layout = layoutOf(slot, variant);
  const testId = `plugin-slot-${slot.replace(/[^a-zA-Z0-9._-]/g, '-')}`;

  if (layout === 'compact') {
    return (
      <div className={styles.titlebarRow} data-testid={testId} data-plugin-slot={slot}>
        {items.map((item) => (
          <PluginSlotFrame key={`${item.pluginId}:${item.id}`} slotItem={item} compact />
        ))}
      </div>
    );
  }

  if (layout === 'overlay') {
    return (
      <div className={styles.overlayHost} data-testid={testId} data-plugin-slot={slot}>
        {items.map((item) => (
          <div key={`${item.pluginId}:${item.id}`} className={styles.overlayCard}>
            <PluginSlotFrame slotItem={item} height={120} />
          </div>
        ))}
      </div>
    );
  }

  if (layout === 'rail') {
    return (
      <div className={styles.railHost} data-testid={testId} data-plugin-slot={slot}>
        {items.map((item) => (
          <PluginSlotFrame key={`${item.pluginId}:${item.id}`} slotItem={item} compact />
        ))}
      </div>
    );
  }

  if (slot === 'workbench.canvas') {
    return (
      <div className={styles.canvasDock} data-testid={testId} data-plugin-slot={slot}>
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

  if (layout === 'panel') {
    return (
      <div className={styles.panelHost} data-testid={testId} data-plugin-slot={slot}>
        {items.map((item) => (
          <div key={`${item.pluginId}:${item.id}`} className={styles.slotCard}>
            <div className={styles.slotCardHead}>
              <span className={styles.slotTitle}>{item.title || item.id}</span>
              <Badge tone="neutral">{item.pluginId}</Badge>
            </div>
            <PluginSlotFrame slotItem={item} height={180} />
          </div>
        ))}
      </div>
    );
  }

  return (
    <div className={styles.widgetStrip} data-testid={testId} data-plugin-slot={slot}>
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
