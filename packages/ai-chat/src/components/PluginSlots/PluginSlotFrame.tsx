import { t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useRef, useState } from 'react';

import { hostAssetUrl } from '../../services/api';
import {
  attachPluginBridge,
  collectThemeTokens,
  type AttachedPluginBridge,
} from '../../services/pluginBridge';
import { withPluginRevision, type ActivePluginUISlot } from '../../services/plugins';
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

// View state belongs to this tab and document, never a global plugin cache.
export const PluginSlotFrame: React.FC<Props> = (props) => {
  const { pluginId, slot, id } = props.slotItem;
  const { docId, projectId, sessionId, studioType } = props.context ?? {};
  const scope = JSON.stringify([pluginId, slot, id, docId, projectId, sessionId, studioType]);
  return <FrameSession key={scope} {...props} />;
};

const FrameSession: React.FC<Props> = (props) => {
  const viewState = useRef<Record<string, unknown> | undefined>(undefined);
  const { url, runtimeRevision } = props.slotItem;
  // Reset the iframe, navigation guard and bridge together, including same-URL reloads.
  return (
    <MountedFrame key={JSON.stringify([url, runtimeRevision])} viewState={viewState} {...props} />
  );
};

const MountedFrame: React.FC<
  Props & { viewState: React.RefObject<Record<string, unknown> | undefined> }
> = ({ viewState, slotItem, compact = false, fill = false, height, visible = true, context }) => {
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
      runtimeRevision: slotItem.runtimeRevision,
      viewState,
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

  useEffect(() => () => teardownBridge(), []);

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

  const resolvedUrl = hostAssetUrl(withPluginRevision(slotItem.url, slotItem.runtimeRevision));

  return (
    <iframe
      ref={ref}
      className={compact ? styles.compactFrame : fill ? styles.fillFrame : styles.slotFrame}
      style={height ? { height: `${height}px` } : undefined}
      src={resolvedUrl}
      title={slotItem.title || slotItem.id}
      sandbox="allow-scripts"
      loading={fill ? 'eager' : 'lazy'}
      referrerPolicy="no-referrer"
      onLoad={mountBridge}
      data-testid={`plugin-slot-frame-${slotItem.pluginId}-${slotItem.id}`}
    />
  );
};
