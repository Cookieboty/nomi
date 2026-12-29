/**
 * 宿主通用插件 Modal（承载 ui.openSurface({ mode: 'modal' }) 与 onboarding.welcome 首次启用引导）。
 */
import { Button, Modal, t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useRef, useState, useSyncExternalStore } from 'react';

import {
  getInstalledPlugins,
  getPluginSlots,
  resolvePluginSlotTitle,
  subscribePlugins,
  type ActivePluginUISlot,
} from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import { PluginSlotFrame } from './PluginSlotFrame';
import styles from './PluginSlots.module.css';

const ONBOARDED_KEY = 'nomi:plugin-onboarded';

function readOnboarded(): Record<string, string> {
  try {
    const raw = window.localStorage.getItem(ONBOARDED_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw) as unknown;
    return parsed && typeof parsed === 'object' ? (parsed as Record<string, string>) : {};
  } catch {
    return {};
  }
}

function markOnboarded(pluginId: string, version: string): void {
  try {
    const map = readOnboarded();
    map[pluginId] = version;
    window.localStorage.setItem(ONBOARDED_KEY, JSON.stringify(map));
  } catch {
    // Ignore storage quota errors.
  }
}

export interface ActivePluginModalState {
  slotItem: ActivePluginUISlot;
  context?: Record<string, unknown>;
  isOnboarding?: boolean;
}

export const PluginModalHost: React.FC<{
  active: ActivePluginModalState | null;
  onOpen: (next: ActivePluginModalState) => void;
  onClose: () => void;
}> = ({ active, onOpen, onClose }) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const locale = useLocale();
  const seenEnabledRef = useRef<Set<string>>(new Set());
  const [initialized, setInitialized] = useState(false);
  const [intrinsicHeight, setIntrinsicHeight] = useState<number | null>(null);
  const activeKey = active ? `${active.slotItem.pluginId}:${active.slotItem.id}` : '';

  useEffect(() => {
    setIntrinsicHeight(null);
  }, [activeKey]);

  // 检测新授权启用的插件是否声明了 onboarding.welcome
  useEffect(() => {
    if (wb.safeMode || plugins.length === 0) return;
    if (!initialized) {
      const done = readOnboarded();
      const firstBatch = getPluginSlots('onboarding.welcome');
      for (const p of plugins) {
        if (p.enabled && !p.error) {
          seenEnabledRef.current.add(p.id);
        }
      }
      setInitialized(true);
      // 首次加载时，若存在尚未引导过的已启用插件，弹出第一个
      if (!active) {
        const pending = firstBatch.find((item) => !done[item.pluginId]);
        if (pending) {
          onOpen({ slotItem: pending, isOnboarding: true });
        }
      }
      return;
    }

    const done = readOnboarded();
    for (const p of plugins) {
      const activeNow = p.enabled && !p.error;
      if (activeNow && !seenEnabledRef.current.has(p.id)) {
        seenEnabledRef.current.add(p.id);
        const welcome = p.resolvedUISlots?.find((s) => s.slot === 'onboarding.welcome');
        if (welcome && !done[p.id] && !active) {
          onOpen({
            slotItem: {
              ...welcome,
              pluginId: p.id,
              runtimeRevision: p.runtimeRevision,
              settings: p.settings,
            },
            isOnboarding: true,
          });
        }
      } else if (!activeNow) {
        seenEnabledRef.current.delete(p.id);
      }
    }
  }, [plugins, wb.safeMode, initialized, active, onOpen]);

  if (wb.safeMode || !active) return null;

  const { slotItem, context, isOnboarding } = active;
  const fallbackHeight = isOnboarding
    ? Math.min(340, Math.max(240, slotItem.defaultSize?.height ?? 300))
    : Math.max(260, Math.min(640, slotItem.defaultSize?.height ?? 380));
  const height =
    intrinsicHeight !== null ? Math.max(180, Math.min(640, intrinsicHeight)) : fallbackHeight;
  const title = resolvePluginSlotTitle(slotItem, locale);

  const dismissOnboarding = () => {
    const plug = plugins.find((p) => p.id === slotItem.pluginId);
    markOnboarded(slotItem.pluginId, plug?.manifest.version || '1');
    onClose();
  };

  return (
    <Modal
      open
      onClose={isOnboarding ? dismissOnboarding : onClose}
      title={title}
      size="md"
      bodyClassName={styles.modalBodyFlush}
      footer={
        isOnboarding ? (
          <Button
            size="sm"
            variant="ghost"
            onClick={dismissOnboarding}
            data-testid="plugin-onboarding-dismiss"
          >
            {t('ui.workbench.plugin-onboarding-dismiss')}
          </Button>
        ) : undefined
      }
      data-testid={`plugin-modal-${slotItem.pluginId}-${slotItem.id}`}
    >
      <div className={styles.modalFrameWrap} style={{ height: `${height}px` }}>
        <PluginSlotFrame
          slotItem={slotItem}
          entryMode="modal"
          fill
          visible
          context={context}
          onIntrinsicHeight={(h) => setIntrinsicHeight(h)}
          onRequestClose={isOnboarding ? dismissOnboarding : onClose}
        />
      </div>
    </Modal>
  );
};
