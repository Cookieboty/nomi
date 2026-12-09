import { useLocale } from '@nomi-ai/ui';
import React, { useEffect, useRef } from 'react';

import { hostAssetUrl } from '../../services/api';
import type { ActivePluginUISlot } from '../../services/plugins';

import styles from './PluginSlots.module.css';

interface Props {
  slotItem: ActivePluginUISlot;
  compact?: boolean;
  height?: number;
}

function collectThemeTokens(): Record<string, string> {
  if (typeof window === 'undefined' || typeof document === 'undefined') return {};
  const cs = getComputedStyle(document.documentElement);
  const keys = [
    '--cd-color-surface',
    '--cd-color-surface-raised',
    '--cd-color-text',
    '--cd-color-text-muted',
    '--cd-color-accent',
    '--cd-color-border',
  ];
  const out: Record<string, string> = {};
  for (const key of keys) {
    const val = cs.getPropertyValue(key).trim();
    if (val) out[key] = val;
  }
  return out;
}

export const PluginSlotFrame: React.FC<Props> = ({ slotItem, compact = false, height }) => {
  const ref = useRef<HTMLIFrameElement | null>(null);
  const locale = useLocale();

  const postInit = () => {
    const frame = ref.current;
    if (!frame?.contentWindow) return;
    frame.contentWindow.postMessage(
      {
        type: 'nomi:plugin-init',
        slot: slotItem.slot,
        id: slotItem.id,
        pluginId: slotItem.pluginId,
        locale,
        themeVars: collectThemeTokens(),
        settings: slotItem.settings ?? {},
      },
      '*',
    );
  };

  useEffect(() => {
    postInit();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [locale, slotItem.pluginId, slotItem.id, slotItem.settings]);

  const resolvedUrl = hostAssetUrl(slotItem.url);

  return (
    <iframe
      ref={ref}
      className={compact ? styles.compactFrame : styles.slotFrame}
      style={height ? { height: `${height}px` } : undefined}
      src={resolvedUrl}
      title={slotItem.title || slotItem.id}
      sandbox="allow-scripts"
      loading="lazy"
      referrerPolicy="no-referrer"
      onLoad={postInit}
      data-testid={`plugin-slot-frame-${slotItem.pluginId}-${slotItem.id}`}
    />
  );
};
