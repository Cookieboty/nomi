/**
 * 顶栏 / 侧栏底部的「用户」入口（加宽单栏 376px 个人控制中心）：
 * - 桌面环境顶部集成「今日消耗」摘要卡（点击从右侧滑出今日详情抽屉）；
 * - 中部为多列紧凑磁贴导航（核心工作台 + 可折叠工作台扩展）与 CLI 模式开关；
 * - 下部为统一「订阅与额度」中心：聚合官方 CLI 订阅、三方供应商 Coding Plan 与 API 余额，
 *   支持自适应分类筛选胶囊、单卡/全局刷新、低余量预警与超量折叠原地展开；
 * - 菜单挂在 body 上（fixed）：避免被侧栏/顶栏 overflow 裁切。
 */
import { t } from '@nomi-ai/ui';
import {
  IconChevronRight as ChevronRight,
  IconLoader2 as LoaderCircle,
  IconLogout as LeaveIcon,
  IconRefresh as RefreshCw,
} from '@tabler/icons-react';
import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { useChatMode } from '../../hooks/useChatMode';
import { useComputerName } from '../../hooks/useComputerName';
import { useTodayUsage } from '../../hooks/useTodayUsage';
import { useAccountState } from '../../services/accountClient';
import { useRemotePeersState } from '../../services/remotePeersClient';
import { usageClient } from '../../services/usageClient';
import { AppIcon } from '../AppIcons';
import { RemoteConnectModal } from '../RemoteHost/RemoteConnectModal';
import type { SettingsTab } from '../SettingsView/sections';
import { changePct, convert, formatMoney, formatPct, formatTokens } from '../UsagePanel/format';
import { moneyOf } from '../UsagePanel/shared';

import { AccountMenuSection } from './AccountMenuSection';
import { HostSwitcherSection } from './HostSwitcherSection';
import styles from './index.module.css';
import { ModeSwitchRow } from './ModeSwitchRow';
import { SubscriptionCard } from './SubscriptionCard';
import { TodayUsageModal } from './TodayUsageModal';
import {
  resetUserMenuAutoRefreshMemo,
  useUnifiedSubscriptions,
  type SubscriptionFilter,
} from './useUnifiedSubscriptions';

export { resetUserMenuAutoRefreshMemo };

const GAP = 6;
const EDGE = 8;
const HOVER_CLOSE_DELAY_MS = 160;

const FILTER_ORDER: readonly SubscriptionFilter[] = ['all', 'cli', 'coding-plan', 'balance'];

const FILTER_LABEL: Record<SubscriptionFilter, string> = {
  all: 'ui.providers-schedule.all',
  cli: 'ui.usage-tools.filter-cli',
  'coding-plan': 'ui.usage-tools.coding-plan-badge',
  balance: 'ui.usage-tools.filter-balance',
};

/** 从显示名中提取圆形头像首字符（支持英文大写、数字与汉字，空值或纯符号兜底 'U'）。 */
export function userAvatarInitial(name: string): string {
  const trimmed = name.trim();
  for (const ch of trimmed) {
    if (/\p{L}|\p{N}/u.test(ch)) {
      return ch.toUpperCase();
    }
  }
  return 'U';
}

export interface UserMenuProps {
  /** 任务 / Agents / Bots / 工作台扩展的磁贴入口（由 useMainPages 生成） */
  nav?: React.ReactNode;
  /** 跳到「设置 → 用量与分析」的指定标签（如 'overview' / 'quota'） */
  onOpenUsage?: (tab?: SettingsTab) => void;
  /** 跳到「设置 → 模型与 Agents」（管理三方供应商与 Coding Plan） */
  onOpenModels?: () => void;
  /** 跳到「设置 → 插件市场」 */
  onOpenMarketplace?: () => void;
  /** 跳到「设置 → 常规」账号卡片 */
  onOpenAccount?: () => void;
  /** 菜单开合（顶栏据此避让 / 上报） */
  onOpenChange?: (open: boolean) => void;
  /** 菜单弹出方向（底栏用 top 向上展开，顶栏默认 bottom 向下展开） */
  placement?: 'bottom' | 'top';
  /** 触发按钮形态：icon 仅图标；footer 带圆形头像与计算机名 */
  variant?: 'icon' | 'footer';
  /** 是否支持鼠标移上去自动展开浮层 */
  hoverOpen?: boolean;
  /** footer 形态显示的名称标签 */
  label?: string;
}

export const UserMenu: React.FC<UserMenuProps> = ({
  nav,
  onOpenUsage,
  onOpenModels,
  onOpenMarketplace: _onOpenMarketplace,
  onOpenAccount,
  onOpenChange,
  placement = 'bottom',
  variant = 'icon',
  hoverOpen = false,
  label: triggerText,
}) => {
  const [open, setOpen] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);
  const [connectOpen, setConnectOpen] = useState(false);
  const [expandedIds, setExpandedIds] = useState<Record<string, boolean>>({});
  const [selectedFilter, setSelectedFilter] = useState<SubscriptionFilter>('all');
  const [pos, setPos] = useState<React.CSSProperties>({ visibility: 'hidden' });
  const trigger = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const closeTimerRef = useRef<number | null>(null);

  const hasUsage = usageClient.available();
  const accountState = useAccountState();
  const remoteState = useRemotePeersState();
  // 开关本身没装 agent 时返回 null；分隔线要跟着它一起消失，所以这里也订阅一次
  const { hasAgents } = useChatMode();
  const {
    data: todayData,
    state: usageState,
    fx,
    refresh: refreshToday,
  } = useTodayUsage({
    enabled: hasUsage,
  });

  const {
    items: subItems,
    counts: subCounts,
    now,
    lowQuotaLevel,
    anyLoading,
    refreshAll,
  } = useUnifiedSubscriptions({
    enabled: hasUsage,
    open,
  });

  const availableCategories = useMemo(
    () => FILTER_ORDER.filter((f) => f !== 'all' && subCounts[f] > 0),
    [subCounts],
  );
  const showFilter = availableCategories.length >= 2;
  const activeFilter: SubscriptionFilter =
    selectedFilter !== 'all' && subCounts[selectedFilter] === 0 ? 'all' : selectedFilter;

  const visibleItems = useMemo(
    () =>
      activeFilter === 'all' ? subItems : subItems.filter((item) => item.category === activeFilter),
    [subItems, activeFilter],
  );
  const collapsible = visibleItems.length >= 3;

  const clearCloseTimer = useCallback(() => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
      closeTimerRef.current = null;
    }
  }, []);

  useEffect(() => () => clearCloseTimer(), [clearCloseTimer]);

  const show = useCallback(
    (next: boolean) => {
      clearCloseTimer();
      setOpen(next);
      onOpenChange?.(next);
    },
    [clearCloseTimer, onOpenChange],
  );

  const scheduleHoverClose = useCallback(() => {
    if (!hoverOpen) return;
    clearCloseTimer();
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null;
      setOpen(false);
      onOpenChange?.(false);
    }, HOVER_CLOSE_DELAY_MS);
  }, [clearCloseTimer, hoverOpen, onOpenChange]);

  const handleHoverEnter = useCallback(() => {
    if (!hoverOpen) return;
    clearCloseTimer();
    setOpen(true);
    onOpenChange?.(true);
  }, [clearCloseTimer, hoverOpen, onOpenChange]);

  // 贴着按钮上方（top）或下方（bottom）展开（左对齐按钮）；右边放不下就往左推，上下不超出窗口
  useLayoutEffect(() => {
    if (!open) return;
    const el = pop.current;
    const btn = trigger.current;
    if (!el || !btn) return;
    const b = btn.getBoundingClientRect();
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    const left = Math.max(EDGE, Math.min(b.left, window.innerWidth - EDGE - w));
    const rawTop = placement === 'top' ? b.top - GAP - h : b.bottom + GAP;
    const top = Math.max(EDGE, Math.min(rawTop, window.innerHeight - EDGE - h));
    setPos({ left, top });
  }, [
    open,
    placement,
    todayData,
    visibleItems.length,
    activeFilter,
    expandedIds,
    remoteState.peers.length,
  ]);

  // 点外面 / Esc / 窗口缩放时关掉（位置会失效）
  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node;
      if (pop.current?.contains(target) || trigger.current?.contains(target)) return;
      show(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        show(false);
        trigger.current?.focus();
      }
    };
    const onResize = () => show(false);
    window.addEventListener('pointerdown', onDown, true);
    window.addEventListener('keydown', onKey);
    window.addEventListener('resize', onResize);
    return () => {
      window.removeEventListener('pointerdown', onDown, true);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', onResize);
    };
  }, [open, show]);

  // 点菜单里的整页入口后自动收起；带 data-keep-open="true" 的按钮（刷新/展开/筛选）保持菜单展开
  const onPopClick = (e: React.MouseEvent) => {
    const btn = (e.target as HTMLElement).closest('button');
    if (btn && btn.dataset.keepOpen !== 'true') show(false);
  };

  // 底部那一行显示这台电脑的名字（内核给的电脑名，见 services/computerName）；
  // 取不到时（旧内核 / 内核还没起来）回退到原来的「本地」；切换到远程主机时显示当前远程主机名
  const computerName = useComputerName();
  const localDisplayText = triggerText ?? (computerName || t('ui.providers-schedule.local'));
  const isRemoteHost = Boolean(remoteState.activeHostId && remoteState.activeHostId !== 'local');
  const activeRemotePeer = isRemoteHost
    ? remoteState.peers.find((p) => p.id === remoteState.activeHostId)
    : undefined;
  const signedInName =
    accountState.status === 'signed_in' && accountState.user ? accountState.user.displayName : '';
  const footerDisplayText =
    triggerText ??
    (isRemoteHost
      ? activeRemotePeer?.name || activeRemotePeer?.hostname || remoteState.activeHostId
      : signedInName || localDisplayText);
  const avatarInitial = userAvatarInitial(footerDisplayText);
  const baseLabel = variant === 'footer' ? footerDisplayText : t('ui.foundation.app-menu');
  const label = lowQuotaLevel
    ? `${baseLabel} · ${t('ui.usage-tools.quota-low-warning')}`
    : baseLabel;

  const money = moneyOf(fx);
  const costOf = (usd: number) => convert(usd, fx.currency, fx.rate);
  const s = todayData?.summary;
  // 今日尚无消耗（$0.00）时不展示毫无意义的「-100%」环比
  const costDelta =
    s && s.calls > 0 && s.costUsd > 0 ? changePct(s.costUsd, todayData?.prev.costUsd ?? 0) : null;
  const dailyBudget = usageState?.settings.dailyBudget ?? 0;
  const budgetPct =
    s && dailyBudget > 0 ? Math.min(100, Math.round((costOf(s.costUsd) / dailyBudget) * 100)) : 0;

  const canManage =
    activeFilter === 'coding-plan' || activeFilter === 'balance'
      ? Boolean(onOpenModels || onOpenUsage)
      : Boolean(onOpenUsage);

  const handleManageClick = () => {
    show(false);
    if ((activeFilter === 'coding-plan' || activeFilter === 'balance') && onOpenModels) {
      onOpenModels();
    } else {
      onOpenUsage?.('quota');
    }
  };

  const handleManageProvider = onOpenModels
    ? () => {
        show(false);
        onOpenModels();
      }
    : undefined;

  return (
    <>
      <button
        ref={trigger}
        type="button"
        className={variant === 'footer' ? styles.triggerFooter : styles.trigger}
        onClick={() => show(!open)}
        onMouseEnter={hoverOpen ? handleHoverEnter : undefined}
        onMouseLeave={hoverOpen ? scheduleHoverClose : undefined}
        aria-label={label}
        aria-expanded={open}
        aria-haspopup="menu"
        data-testid="user-menu-toggle"
        data-open={open || undefined}
      >
        {variant === 'footer' ? (
          <>
            <span className={styles.avatarCircle} aria-hidden="true">
              <span className={styles.avatarInitial} data-testid="user-avatar-initial">
                {avatarInitial}
              </span>
              {isRemoteHost ? (
                <span
                  className={styles.hostDot}
                  data-status={activeRemotePeer?.status ?? 'disconnected'}
                  data-testid="user-menu-host-dot"
                  aria-hidden="true"
                />
              ) : (
                lowQuotaLevel && (
                  <span
                    className={styles.warnDot}
                    data-level={lowQuotaLevel}
                    data-testid="user-menu-quota-dot"
                    aria-hidden="true"
                  />
                )
              )}
            </span>
            <span className={styles.triggerLabel}>{footerDisplayText}</span>
          </>
        ) : (
          <>
            <span
              className={`${styles.avatarCircle} ${styles.avatarCircleCompact}`}
              aria-hidden="true"
            >
              <span className={styles.avatarInitial} data-testid="user-avatar-initial">
                {avatarInitial}
              </span>
            </span>
            {isRemoteHost ? (
              <span
                className={styles.hostDot}
                data-status={activeRemotePeer?.status ?? 'disconnected'}
                data-testid="user-menu-host-dot"
                aria-hidden="true"
              />
            ) : (
              lowQuotaLevel && (
                <span
                  className={styles.warnDot}
                  data-level={lowQuotaLevel}
                  data-testid="user-menu-quota-dot"
                  aria-hidden="true"
                />
              )
            )}
          </>
        )}
      </button>
      {open &&
        createPortal(
          <div
            ref={pop}
            className={styles.menu}
            style={pos}
            role="menu"
            aria-label={baseLabel}
            data-testid="user-menu"
            onClick={onPopClick}
            onMouseEnter={hoverOpen ? handleHoverEnter : undefined}
            onMouseLeave={hoverOpen ? scheduleHoverClose : undefined}
          >
            <AccountMenuSection onOpenAccount={onOpenAccount} />
            {hasUsage && (
              <button
                type="button"
                className={styles.todayCard}
                onClick={() => {
                  show(false);
                  setModalOpen(true);
                }}
                data-testid="user-menu-today-usage"
              >
                <div className={styles.todayHead}>
                  <span className={styles.todayTitle}>{t('ui.usage-tools.today-usage')}</span>
                  {costDelta !== null && (
                    <span
                      className={
                        costDelta > 0
                          ? styles.deltaUp
                          : costDelta < 0
                            ? styles.deltaDown
                            : styles.dimText
                      }
                      data-testid="user-menu-today-delta"
                    >
                      {t('ui.usage-tools.vs-yesterday')} {formatPct(costDelta)}
                    </span>
                  )}
                  <span className={styles.grow} />
                  <AppIcon icon={ChevronRight} size={14} className={styles.todayArrow} />
                </div>
                <div className={styles.todayMetrics}>
                  <span className={styles.todayMoney} data-testid="user-menu-today-cost">
                    {s ? money(s.costUsd) : money(0)}
                  </span>
                  <span className={styles.todayTokens} data-testid="user-menu-today-tokens">
                    {s ? `${formatTokens(s.total)} Token` : '0 Token'}
                  </span>
                </div>
                {s && dailyBudget > 0 && (
                  <div className={styles.todayBudget} data-testid="user-menu-today-budget">
                    <div
                      className={styles.quotaBar}
                      data-tone={budgetPct >= 100 ? 'high' : undefined}
                    >
                      <i style={{ width: `${Math.max(2, budgetPct)}%` }} />
                    </div>
                    <span className={styles.dimText}>
                      {t(
                        'ui.usage-tools.today-budget-progress',
                        money(s.costUsd),
                        formatMoney(dailyBudget / costOf(1), fx.currency, fx.rate),
                      )}
                    </span>
                  </div>
                )}
              </button>
            )}

            {nav}
            {nav && (hasAgents || hasUsage) ? (
              <div className={styles.divider} role="separator" />
            ) : null}

            <ModeSwitchRow />
            {hasAgents && hasUsage ? <div className={styles.divider} role="separator" /> : null}

            {hasUsage && (
              <div className={styles.quotaSection} data-testid="user-menu-quotas">
                <div className={styles.quotaSectionHead}>
                  <span className={styles.quotaSectionTitle}>
                    {t('ui.usage-tools.account-quotas')}
                  </span>
                  {subItems.length > 0 && (
                    <span className={styles.sectionCount}>{subItems.length}</span>
                  )}
                  <span className={styles.grow} />
                  {subItems.length > 0 && (
                    <button
                      type="button"
                      className={styles.iconActionBtn}
                      data-keep-open="true"
                      disabled={anyLoading}
                      onClick={() => void refreshAll()}
                      aria-label={t('ui.usage-tools.refresh-all-quotas')}
                      data-testid="user-menu-quota-refresh-all"
                    >
                      <AppIcon
                        icon={anyLoading ? LoaderCircle : RefreshCw}
                        size={12}
                        className={anyLoading ? styles.spin : undefined}
                      />
                    </button>
                  )}
                  {canManage && (
                    <button
                      type="button"
                      className={styles.manageLink}
                      onClick={handleManageClick}
                      data-testid="user-menu-quota-manage"
                    >
                      {t('ui.usage-tools.manage')}
                    </button>
                  )}
                </div>

                {showFilter && (
                  <div
                    className={styles.filterTabs}
                    role="tablist"
                    aria-label={t('ui.usage-tools.account-quotas')}
                    data-testid="user-menu-quota-filter"
                  >
                    {FILTER_ORDER.filter((f) => f === 'all' || subCounts[f] > 0).map((f) => {
                      const activeTab = activeFilter === f;
                      return (
                        <button
                          key={f}
                          type="button"
                          role="tab"
                          aria-selected={activeTab}
                          data-active={activeTab || undefined}
                          data-keep-open="true"
                          className={styles.filterTab}
                          onClick={() => setSelectedFilter(f)}
                          data-testid={`user-menu-quota-filter-${f}`}
                        >
                          <span>{t(FILTER_LABEL[f])}</span>
                          <span className={styles.filterTabCount}>{subCounts[f]}</span>
                        </button>
                      );
                    })}
                  </div>
                )}

                {visibleItems.length > 0 ? (
                  <div className={styles.quotaScroll}>
                    {visibleItems.map((item) => (
                      <SubscriptionCard
                        key={item.key}
                        item={item}
                        now={now}
                        collapsible={collapsible}
                        expanded={Boolean(expandedIds[item.key])}
                        onToggleExpand={() =>
                          setExpandedIds((p) => ({ ...p, [item.key]: !p[item.key] }))
                        }
                        onManageProvider={handleManageProvider}
                      />
                    ))}
                  </div>
                ) : (
                  <p className={styles.quotaEmpty} data-testid="user-menu-quotas-empty">
                    {t('ui.usage-tools.no-subscription-accounts')}
                  </p>
                )}
              </div>
            )}

            {(hasUsage || hasAgents || Boolean(nav)) && (
              <div className={styles.divider} role="separator" />
            )}
            <HostSwitcherSection
              localName={localDisplayText}
              onOpenConnect={() => setConnectOpen(true)}
              onSwitched={() => show(false)}
            />
          </div>,
          document.body,
        )}

      <RemoteConnectModal open={connectOpen} onClose={() => setConnectOpen(false)} />

      {hasUsage && (
        <TodayUsageModal
          open={modalOpen}
          onClose={() => setModalOpen(false)}
          data={todayData}
          state={usageState}
          fx={fx}
          onRefresh={refreshToday}
          onOpenFull={onOpenUsage ? () => onOpenUsage('overview') : undefined}
        />
      )}
    </>
  );
};

/** 菜单里给「退出 / 离开当前页」这类次要动作留的图标（其他入口按需复用） */
export const USER_MENU_LEAVE_ICON = LeaveIcon;
