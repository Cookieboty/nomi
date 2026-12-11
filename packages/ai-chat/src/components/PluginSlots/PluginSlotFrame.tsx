import { t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useRef, useState } from 'react';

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
  const handshakedRef = useRef(false);
  const [navBlocked, setNavBlocked] = useState(false);
  const locale = useLocale();

  const teardownBridge = () => {
    bridgeRef.current?.dispose();
    bridgeRef.current = null;
  };

  const mountBridge = () => {
    // S4: 同一次挂载只允许首次 load 建立握手，二次 load 说明发生了导航，立即断开并阻断
    if (handshakedRef.current) {
      teardownBridge();
      setNavBlocked(true);
      return;
    }
    const frame = ref.current;
    if (!frame?.contentWindow) return;
    if (getWorkbenchState().safeMode) {
      teardownBridge();
      return;
    }
    teardownBridge();
    handshakedRef.current = true;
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
    bridgeRef.current?.updateContext?.(context);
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
    handshakedRef.current = false;
    setNavBlocked(false);
    return () => {
      handshakedRef.current = false;
      teardownBridge();
    };
  }, [slotItem.pluginId, slotItem.id, slotItem.url]);

  if (navBlocked) {
    return (
      <div
        className={styles.navBlocked}
        data-testid={`plugin-slot-nav-blocked-${slotItem.pluginId}-${slotItem.id}`}
        role="alert"
      >
        {t('ui.chat-settings.plugin-frame-navigation-blocked')}
      </div>
    );
  }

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
