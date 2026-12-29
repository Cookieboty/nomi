/**
 * titlebar.pill / statusbar.pill 原生胶囊宿主：
 * - 初始零常驻 iframe，仅在用户首次点击后创建并 Keep-Alive 保活最近打开过的最多 4 个浮窗；
 * - 再次点击 0ms 瞬开、不重载 iframe、不闪屏，并按内容上报高度自适应贴合。
 */
import { Icon, t, useLocale } from '@nomi-ai/ui';
import { IconPuzzle } from '@tabler/icons-react';
import React, {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';
import { createPortal } from 'react-dom';

import { hostAssetUrl } from '../../services/api';
import {
  getPluginChromeState,
  getPluginChromeStateVersion,
  subscribePluginChromeState,
} from '../../services/pluginBridge';
import {
  getInstalledPlugins,
  getPluginSlots,
  resolvePluginSlotTitle,
  subscribePlugins,
  withPluginRevision,
  type ActivePluginUISlot,
} from '../../services/plugins';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import { PluginSlotFrame } from './PluginSlotFrame';
import styles from './PluginSlots.module.css';

const MAX_WARMED_POPOVERS = 4;
const SWITCHER_BAR_HEIGHT = 36;

function slotKeyOf(item: ActivePluginUISlot): string {
  return `${item.pluginId}:${item.id}`;
}

function formatBadge(badge: number | string | null | undefined): string {
  if (badge === null || badge === undefined || badge === '' || badge === 0) return '';
  if (typeof badge === 'number') return badge > 99 ? '99+' : String(badge);
  return String(badge);
}

function sumBadges(items: readonly ActivePluginUISlot[]): number {
  let total = 0;
  for (const item of items) {
    const b = getPluginChromeState(item.pluginId, item.id)?.badge;
    if (typeof b === 'number' && Number.isFinite(b) && b > 0) {
      total += b;
    }
  }
  return total;
}

function matchesActiveProvider(
  item: ActivePluginUISlot,
  activeProviderHint?: string | null,
): boolean {
  if (!activeProviderHint) return false;
  const hint = activeProviderHint.toLowerCase();
  const pid = item.pluginId.toLowerCase();
  const slug = pid.startsWith('vendor.') ? pid.slice('vendor.'.length) : pid;
  return hint === pid || hint === slug || hint.includes(slug);
}

interface PillHostProps {
  slot: 'titlebar.pill' | 'statusbar.pill';
  /** 当前会话所选模型所属供应商 id/presetId，供多供应商聚合胶囊智能跟随 */
  activeProviderHint?: string | null;
  context?: Record<string, unknown>;
}

export const PluginChromePillHost: React.FC<PillHostProps> = ({
  slot,
  activeProviderHint,
  context,
}) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const chromeVer = useSyncExternalStore(subscribePluginChromeState, getPluginChromeStateVersion);
  const locale = useLocale();
  const btnRef = useRef<HTMLButtonElement | null>(null);
  const [openKey, setOpenKey] = useState<string | null>(null);
  const [lastSelectedKey, setLastSelectedKey] = useState<string | null>(null);
  const [warmedKeys, setWarmedKeys] = useState<string[]>([]);
  const [heights, setHeights] = useState<Record<string, number>>({});
  const [pos, setPos] = useState<{
    top: number;
    left: number;
    width: number;
    height: number;
  } | null>(null);

  const items = useMemo(() => {
    void plugins;
    return getPluginSlots(slot);
  }, [plugins, slot]);

  const aggregated = slot === 'titlebar.pill' && items.length >= 2;
  const primaryItem = useMemo(() => {
    if (items.length === 0) return null;
    if (activeProviderHint) {
      const matched = items.find((i) => matchesActiveProvider(i, activeProviderHint));
      if (matched) return matched;
    }
    if (lastSelectedKey) {
      const chosen = items.find((i) => slotKeyOf(i) === lastSelectedKey);
      if (chosen) return chosen;
    }
    return items[0]!;
  }, [items, activeProviderHint, lastSelectedKey]);

  const activeItem =
    !wb.safeMode && openKey ? (items.find((i) => slotKeyOf(i) === openKey) ?? null) : null;
  const effectiveOpenKey = activeItem ? openKey : null;

  const computePos = useCallback(
    (item: ActivePluginUISlot, key: string, overrideContentH?: number) => {
      const rect = btnRef.current?.getBoundingClientRect();
      const w = Math.max(260, Math.min(560, item.defaultSize?.width ?? 340));
      const baseH =
        overrideContentH ??
        heights[key] ??
        Math.max(180, Math.min(560, item.defaultSize?.height ?? 290));
      const extraH = aggregated ? SWITCHER_BAR_HEIGHT : 0;
      const h = Math.max(160, Math.min(600, baseH + extraH));
      const vw = typeof window !== 'undefined' ? window.innerWidth : 1200;
      const vh = typeof window !== 'undefined' ? window.innerHeight : 800;
      let left = rect ? rect.right - w : vw - w - 16;
      left = Math.max(12, Math.min(vw - w - 12, left));
      let top = rect ? rect.bottom + 8 : 56;
      if (slot === 'statusbar.pill' && rect) {
        top = Math.max(12, rect.top - h - 8);
      } else if (top + h > vh - 12) {
        top = Math.max(12, vh - h - 12);
      }
      return { top, left, width: w, height: h };
    },
    [aggregated, heights, slot],
  );

  const warmAndOpen = useCallback(
    (item: ActivePluginUISlot, key: string) => {
      setWarmedKeys((prev) => {
        const next = [key, ...prev.filter((k) => k !== key)];
        return next.slice(0, MAX_WARMED_POPOVERS);
      });
      setPos(computePos(item, key));
      setOpenKey(key);
    },
    [computePos],
  );

  // Esc 关闭 Popover（保活不销毁 iframe）
  useEffect(() => {
    if (!effectiveOpenKey) return undefined;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        setOpenKey(null);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [effectiveOpenKey]);

  // 支持外部通过 ui.openSurface({ mode: 'popover' }) 触发
  useEffect(() => {
    const onOpenPopover = (ev: Event) => {
      const detail = (ev as CustomEvent<{ pluginId?: string; slotId?: string; slot?: string }>)
        .detail;
      if (!detail?.pluginId || !detail?.slotId) return;
      const hit = items.find((i) => i.pluginId === detail.pluginId && i.id === detail.slotId);
      if (!hit) return;
      const key = slotKeyOf(hit);
      setLastSelectedKey(key);
      warmAndOpen(hit, key);
    };
    window.addEventListener('nomi:plugin-popover-open', onOpenPopover);
    return () => window.removeEventListener('nomi:plugin-popover-open', onOpenPopover);
  }, [items, warmAndOpen]);

  const warmedItems = useMemo(() => {
    const byKey = new Map(items.map((item) => [slotKeyOf(item), item]));
    const out: Array<{ key: string; item: ActivePluginUISlot }> = [];
    for (const key of warmedKeys) {
      const item = byKey.get(key);
      if (item) out.push({ key, item });
    }
    if (activeItem && effectiveOpenKey && !out.some((x) => x.key === effectiveOpenKey)) {
      out.unshift({ key: effectiveOpenKey, item: activeItem });
    }
    return out;
  }, [activeItem, effectiveOpenKey, items, warmedKeys]);

  if (wb.safeMode || items.length === 0 || !primaryItem) return null;

  void chromeVer;
  const primaryState = getPluginChromeState(primaryItem.pluginId, primaryItem.id);
  const pillLabel = primaryState?.label?.trim() || resolvePluginSlotTitle(primaryItem, locale);
  const badgeText = aggregated ? formatBadge(sumBadges(items)) : formatBadge(primaryState?.badge);
  const tone = primaryState?.tone ?? 'neutral';
  const iconSrc = primaryItem.iconUrl
    ? hostAssetUrl(withPluginRevision(primaryItem.iconUrl, primaryItem.runtimeRevision))
    : '';
  const isStatus = slot === 'statusbar.pill';

  const renderPillButton = (item: ActivePluginUISlot, isHub: boolean) => {
    const key = slotKeyOf(item);
    const st = getPluginChromeState(item.pluginId, item.id);
    const label = st?.label?.trim() || resolvePluginSlotTitle(item, locale);
    const badge = isHub ? formatBadge(sumBadges(items)) : formatBadge(st?.badge);
    const curTone = st?.tone ?? 'neutral';
    const src = item.iconUrl
      ? hostAssetUrl(withPluginRevision(item.iconUrl, item.runtimeRevision))
      : '';
    return (
      <button
        key={key}
        ref={isHub || items.length === 1 ? btnRef : undefined}
        type="button"
        className={`${styles.chromePill} ${isStatus ? styles.chromePillStatus : ''}`}
        aria-label={isHub ? t('ui.workbench.pill-hub-aria') : label}
        aria-expanded={effectiveOpenKey === key}
        data-testid={isHub ? `plugin-pill-hub-${slot}` : `plugin-pill-${item.pluginId}-${item.id}`}
        onClick={(e) => {
          btnRef.current = e.currentTarget;
          if (effectiveOpenKey === key) {
            setOpenKey(null);
          } else {
            setLastSelectedKey(key);
            warmAndOpen(item, key);
          }
        }}
      >
        {src ? (
          <img className={styles.chromePillIcon} src={src} alt="" aria-hidden="true" />
        ) : (
          <Icon icon={IconPuzzle} size={13} />
        )}
        <span className={styles.chromePillDot} data-tone={curTone} aria-hidden="true" />
        <span className={styles.chromePillLabel}>{label}</span>
        {badge && <span className={styles.chromePillBadge}>{badge}</span>}
      </button>
    );
  };

  return (
    <div
      className={styles.chromePillWrap}
      data-testid={`plugin-slot-${slot}`}
      data-plugin-slot={slot}
      data-aggregated={aggregated ? 'true' : undefined}
    >
      {aggregated
        ? renderPillButton(primaryItem, true)
        : isStatus
          ? items.map((item) => renderPillButton(item, false))
          : renderPillButton(primaryItem, false)}

      {warmedItems.length > 0 &&
        typeof document !== 'undefined' &&
        createPortal(
          <>
            {effectiveOpenKey && activeItem && (
              <div
                className={styles.popoverBackdrop}
                onClick={() => setOpenKey(null)}
                data-testid="plugin-pill-backdrop"
              />
            )}
            <div
              className={styles.popoverCard}
              style={
                effectiveOpenKey && pos
                  ? {
                      top: `${pos.top}px`,
                      left: `${pos.left}px`,
                      width: `${pos.width}px`,
                      height: `${pos.height}px`,
                    }
                  : { display: 'none' }
              }
              role={effectiveOpenKey && activeItem ? 'dialog' : undefined}
              aria-hidden={!(effectiveOpenKey && activeItem)}
              aria-label={activeItem ? resolvePluginSlotTitle(activeItem, locale) : undefined}
              data-testid={
                effectiveOpenKey && activeItem
                  ? `plugin-pill-popover-${activeItem.pluginId}-${activeItem.id}`
                  : `plugin-pill-popover-cache-${slot}`
              }
            >
              {aggregated && effectiveOpenKey && (
                <div
                  className={styles.popoverSwitcher}
                  role="tablist"
                  aria-label={t('ui.workbench.pill-hub-switch')}
                  data-testid="plugin-pill-switcher"
                >
                  {items.map((item) => {
                    const key = slotKeyOf(item);
                    const selected = key === effectiveOpenKey;
                    const itemBadge = formatBadge(
                      getPluginChromeState(item.pluginId, item.id)?.badge,
                    );
                    const itemSrc = item.iconUrl
                      ? hostAssetUrl(withPluginRevision(item.iconUrl, item.runtimeRevision))
                      : '';
                    return (
                      <button
                        key={key}
                        type="button"
                        role="tab"
                        aria-selected={selected}
                        data-active={selected ? 'true' : undefined}
                        className={styles.popoverSwitchBtn}
                        data-testid={`plugin-pill-switch-${item.pluginId}-${item.id}`}
                        onClick={() => {
                          setLastSelectedKey(key);
                          warmAndOpen(item, key);
                        }}
                      >
                        {itemSrc ? (
                          <img
                            className={styles.chromePillIcon}
                            src={itemSrc}
                            alt=""
                            aria-hidden="true"
                          />
                        ) : (
                          <Icon icon={IconPuzzle} size={13} />
                        )}
                        <span>{resolvePluginSlotTitle(item, locale)}</span>
                        {itemBadge && <span className={styles.chromePillBadge}>{itemBadge}</span>}
                      </button>
                    );
                  })}
                </div>
              )}
              {warmedItems.map(({ key: wKey, item: wItem }) => {
                const isActive = wKey === effectiveOpenKey;
                return (
                  <div
                    key={wKey}
                    className={styles.popoverFrameWrap}
                    style={isActive ? undefined : { display: 'none' }}
                  >
                    <PluginSlotFrame
                      slotItem={wItem}
                      entryMode="popover"
                      fill
                      visible={isActive}
                      context={context}
                      onIntrinsicHeight={(h) => {
                        const clamped = Math.max(136, Math.min(560, Math.ceil(h)));
                        setHeights((prev) =>
                          prev[wKey] === clamped ? prev : { ...prev, [wKey]: clamped },
                        );
                        if (isActive) {
                          setPos(computePos(wItem, wKey, clamped));
                        }
                      }}
                      onRequestClose={() => setOpenKey(null)}
                    />
                  </div>
                );
              })}
            </div>
          </>,
          document.body,
        )}
      {/* 读屏提示：仅保存隐藏状态，不影响布局 */}
      <span className="sr-only" hidden>
        {pillLabel} {tone} {badgeText} {iconSrc}
      </span>
    </div>
  );
};
