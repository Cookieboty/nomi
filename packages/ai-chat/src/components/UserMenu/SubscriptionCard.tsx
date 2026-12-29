/**
 * 统一订阅 / 额度卡片（UserMenu 弹窗内使用）：
 * - 官方 CLI 订阅：严格保留 user-menu-quota-* 既有 data-testid，支持折叠摘要与原地展开；
 * - 三方供应商 Coding Plan / API 余额：使用 BrandIcon，支持定量详情、重置倒计时、余额及配置引导。
 */
import { BrandIcon, t } from '@nomi-ai/ui';
import {
  IconChevronDown as ChevronDown,
  IconChevronUp as ChevronUp,
  IconLoader2 as LoaderCircle,
  IconRefresh as RefreshCw,
} from '@tabler/icons-react';
import React from 'react';

import { AppIcon } from '../AppIcons';
import { quotaWindowShort } from '../UsagePanel/format';
import { compactResetShort } from '../UsagePanel/quotaHelpers';
import { quotaRemainingPct } from '../UsagePanel/QuotaWindows';
import { SourceIcon } from '../UsagePanel/shared';

import styles from './index.module.css';
import type { UnifiedSubscriptionItem } from './useUnifiedSubscriptions';

export interface SubscriptionCardProps {
  item: UnifiedSubscriptionItem;
  now: number;
  collapsible: boolean;
  expanded: boolean;
  onToggleExpand: () => void;
  onManageProvider?: () => void;
}

export const SubscriptionCard: React.FC<SubscriptionCardProps> = ({
  item,
  now,
  collapsible,
  expanded,
  onToggleExpand,
  onManageProvider,
}) => {
  const isCli = item.category === 'cli';
  const idPrefix = isCli ? 'user-menu-quota' : 'user-menu-sub';
  const brandStyle = item.brandColor
    ? ({ '--quota-brand': item.brandColor } as React.CSSProperties)
    : undefined;

  const titleContent = (
    <>
      {item.icon.kind === 'source' ? (
        <SourceIcon source={item.icon.id} size={14} />
      ) : (
        <span className={styles.brandIconWrap} aria-hidden="true">
          <BrandIcon
            brand={item.icon.id}
            name={item.icon.name}
            customSvg={item.icon.customSvg}
            customMono={item.icon.customMono}
            size={15}
          />
        </span>
      )}
      <span className={styles.quotaCardName}>{item.name}</span>
      {item.planBadge ? (
        <span className={styles.planPill} data-category={item.category}>
          {item.planBadge}
        </span>
      ) : item.showLocalBadge ? (
        <span className={styles.planPill} data-testid={`user-menu-quota-local-${item.rawId}`}>
          {t('ui.models.runner-picker-local-label')}
        </span>
      ) : null}
    </>
  );

  const summaryContent = (() => {
    if (!item.summary) return null;
    if (item.summary.kind === 'percent') {
      return (
        <span className={styles.quotaMiniSummary}>
          <span className={styles.quotaMiniBar} data-tone={item.summary.tone} aria-hidden="true">
            <i
              style={{
                width: item.summary.remPct <= 0 ? '0%' : `${Math.max(4, item.summary.remPct)}%`,
              }}
            />
          </span>
          <span className={styles.quotaWinPct} data-tone={item.summary.tone}>
            {t('ui.usage-tools.remaining', item.summary.remPct)}
          </span>
        </span>
      );
    }
    if (item.summary.kind === 'amount') {
      return <span className={styles.balanceValue}>{item.summary.text}</span>;
    }
    return <span className={styles.dimText}>{item.summary.text}</span>;
  })();

  return (
    <div
      className={styles.quotaCard}
      style={brandStyle}
      data-category={item.category}
      data-collapsed={collapsible && !expanded ? 'true' : undefined}
      data-testid={`${idPrefix}-${item.rawId}`}
    >
      <div className={styles.quotaCardHead}>
        {collapsible ? (
          <button
            type="button"
            className={styles.quotaCompactToggle}
            data-keep-open="true"
            aria-expanded={expanded}
            onClick={onToggleExpand}
            data-testid={`${idPrefix}-toggle-${item.rawId}`}
          >
            {titleContent}
            <span className={styles.grow} />
            {!expanded && summaryContent}
            <AppIcon
              icon={expanded ? ChevronUp : ChevronDown}
              size={13}
              className={styles.quotaChevron}
            />
          </button>
        ) : (
          <div className={styles.quotaCardTitle}>
            {titleContent}
            <span className={styles.grow} />
            {item.category === 'balance' && summaryContent}
          </div>
        )}
        {item.refreshable && item.onRefresh && (
          <button
            type="button"
            className={styles.iconActionBtn}
            data-keep-open="true"
            disabled={item.loading}
            onClick={item.onRefresh}
            aria-label={t('ui.usage-tools.refresh-quota', item.name)}
            data-testid={`${idPrefix}-refresh-${item.rawId}`}
          >
            <AppIcon
              icon={item.loading ? LoaderCircle : RefreshCw}
              size={12}
              className={item.loading ? styles.spin : undefined}
            />
          </button>
        )}
      </div>

      {(!collapsible || expanded) && (
        <>
          {(item.accountLabel || item.secondaryAmountText) && (
            <div className={styles.quotaMetaLine}>
              {item.accountLabel && (
                <div
                  className={styles.quotaAccount}
                  data-testid={isCli ? `user-menu-quota-account-${item.rawId}` : undefined}
                >
                  {item.accountLabel}
                </div>
              )}
              <span className={styles.grow} />
              {item.secondaryAmountText && (
                <span className={styles.balanceSubValue}>{item.secondaryAmountText}</span>
              )}
            </div>
          )}

          {item.category === 'balance' ? (
            item.status === 'ok' ? (
              collapsible && summaryContent ? (
                <div className={styles.balanceDetailRow}>
                  <span className={styles.dimText}>{t('ui.usage-tools.filter-balance')}</span>
                  <span className={styles.grow} />
                  {summaryContent}
                </div>
              ) : null
            ) : (
              <span className={styles.dimText}>
                {item.statusHint || t('ui.usage-tools.no-usable-quota-returned-yet')}
              </span>
            )
          ) : item.status === 'ok' && item.windows.length > 0 ? (
            <ul className={styles.quotaWinList}>
              {item.windows.map((w) => {
                const usedPct = Math.round(w.usedPercent);
                const remPct = quotaRemainingPct(w.usedPercent);
                const tone = usedPct >= 90 ? 'high' : usedPct >= 70 ? 'mid' : undefined;
                const winTitle = w.label || quotaWindowShort(w.id, w.windowMinutes);
                return (
                  <li key={w.id} className={styles.quotaWinRow}>
                    <div className={styles.quotaWinMeta}>
                      <span className={styles.quotaWinLabel}>{winTitle}</span>
                      {w.expired ? (
                        <span className={styles.dimText}>
                          {t('ui.usage-tools.window-reset-updates-after-next-use')}
                        </span>
                      ) : (
                        <>
                          {w.detailText && (
                            <span className={styles.quotaWinQty}>{w.detailText}</span>
                          )}
                          {w.resetAt ? (
                            <span className={styles.dimText}>
                              {compactResetShort(w.resetAt, now)}
                            </span>
                          ) : null}
                          <span className={styles.quotaWinPct} data-tone={tone}>
                            {t('ui.usage-tools.remaining', remPct)}
                          </span>
                        </>
                      )}
                    </div>
                    {!w.expired && (
                      <div className={styles.quotaBar} data-tone={tone} aria-hidden="true">
                        <i style={{ width: remPct <= 0 ? '0%' : `${Math.max(2, remPct)}%` }} />
                      </div>
                    )}
                  </li>
                );
              })}
            </ul>
          ) : item.status === 'active-plan' ? (
            <div className={styles.activePlanRow}>
              <span className={styles.dimText}>
                {item.statusHint || t('ui.usage-tools.coding-plan-active')}
              </span>
              {onManageProvider && (
                <button
                  type="button"
                  className={styles.inlineConfigLink}
                  onClick={onManageProvider}
                  data-testid={`user-menu-sub-config-${item.rawId}`}
                >
                  {t('ui.usage-tools.coding-plan-configure-quota')}
                </button>
              )}
            </div>
          ) : (
            <span className={styles.dimText}>
              {item.statusHint || t('ui.usage-tools.no-usable-quota-returned-yet')}
            </span>
          )}
        </>
      )}
    </div>
  );
};
