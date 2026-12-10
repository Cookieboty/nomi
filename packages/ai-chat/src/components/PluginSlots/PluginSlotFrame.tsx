import { useLocale } from '@nomi-ai/ui';
import React, { useEffect, useRef } from 'react';

import { hostAssetUrl } from '../../services/api';
import {
  attachPluginBridge,
  collectThemeTokens,
  type AttachedPluginBridge,
} from '../../services/pluginBridge';
import type { ActivePluginUISlot } from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import styles from './PluginSlots.module.css';

interface Props {
  slotItem: ActivePluginUISlot;
  compact?: boolean;
  fill?: boolean;
  height?: number;
  visible?: boolean;
  context?: Record<string, unknown>;
}

export const PluginSlotFrame: React.FC<Props> = ({
  slotItem,
  compact = false,
  fill = false,
  height,
  visible = true,
  context,
}) => {
  const ref = useRef<HTMLIFrameElement | null>(null);
  const bridgeRef = useRef<AttachedPluginBridge | null>(null);
  const locale = useLocale();

  const teardownBridge = () => {
    bridgeRef.current?.dispose();
    bridgeRef.current = null;
  };

  const mountBridge = () => {
    const frame = ref.current;
    if (!frame?.contentWindow) return;
    if (getWorkbenchState().safeMode) {
      teardownBridge();
      return;
    }
    teardownBridge();
    bridgeRef.current = attachPluginBridge({
      frame,
      pluginId: slotItem.pluginId,
      slot: slotItem.slot,
      slotId: slotItem.id,
      locale,
      themeVars: collectThemeTokens(),
      settings: slotItem.settings ?? {},
      context,
    });
  };

  useEffect(() => {
    bridgeRef.current?.postEvent('locale.changed', { locale });
  }, [locale]);

  useEffect(() => {
    bridgeRef.current?.postEvent('settings.changed', { settings: slotItem.settings ?? {} });
  }, [slotItem.settings]);

  useEffect(() => {
    bridgeRef.current?.postEvent('context.changed', context ?? {});
  }, [context]);

  useEffect(() => {
    bridgeRef.current?.postEvent('visibility.changed', { visible });
  }, [visible]);

  useEffect(() => {
    return subscribeWorkbench(() => {
      if (getWorkbenchState().safeMode) {
        teardownBridge();
      } else {
        bridgeRef.current?.postEvent('theme.changed', collectThemeTokens());
      }
    });
  }, []);

  useEffect(() => {
    return () => {
      teardownBridge();
    };
  }, [slotItem.pluginId, slotItem.id, slotItem.url]);

  const resolvedUrl = hostAssetUrl(slotItem.url);

  return (
    <iframe
      ref={ref}
      className={compact ? styles.compactFrame : fill ? styles.fillFrame : styles.slotFrame}
      style={height ? { height: `${height}px` } : undefined}
      src={resolvedUrl}
      title={slotItem.title || slotItem.id}
      sandbox="allow-scripts"
      loading="lazy"
      referrerPolicy="no-referrer"
      onLoad={mountBridge}
      data-testid={`plugin-slot-frame-${slotItem.pluginId}-${slotItem.id}`}
    />
  );
};
