/**
 * 「Agents 与账号」页的单个 Agent 光学切面卡片组件与排序纯函数：
 * - 导出 `agentSortRank` / `sortInstalledAgents` / `buildAgentAccountProfile` 等纯函数：
 *   配置了官方已登录账号或本机登录（尤其带有实时订阅额度窗口）的 Agent 自动排在最前面；
 * - 卡片上直接展示官方账号身份（用户名 / 套餐徽章）或本机已登录态与实时订阅额度窗口进度条，
 *   并在卡片右上角提供独立的一键刷新额度与一键更新操作（与主点击区分离，不冒泡误触配置弹窗）；
 * - 严格保持 `providers-endpoint-status-*`、`providers-endpoint-default-*`、
 *   `providers-endpoint-unset-*` 的纯文本内容不被多余图标或徽标污染。
 */
import { BrandIcon, Button, Icon, isNonChatModel, modelBrandOf, t } from '@nomi-ai/ui';
import {
  IconChevronRight as ChevronRight,
  IconCloud as Cloud,
  IconGauge as Gauge,
  IconLoader2 as LoaderCircle,
  IconRefresh as RefreshCw,
  IconTerminal2 as Terminal,
  IconUserCheck as UserCheck,
} from '@tabler/icons-react';
import React from 'react';

import { usePrismRim } from '../../hooks/usePrismRim';
import { isQuotaTool } from '../../hooks/useToolQuota';
import { accountDisplayLabel, type CliAccount } from '../../services/cliAccountClient';
import type { LocalAuthStatus } from '../../services/cliLocalAuthClient';
import { codingModelChoices, type CliKind } from '../../services/cliSource';
import type { GatewayState } from '../../services/gatewayClient';
import { splitRef } from '../../services/nomiModel';
import { USAGE_SOURCE_LABEL, type UsageQuotaEntry } from '../../services/usageClient';
import { hasOfficialAccount, localOnly, thirdPartyOnly } from '../../utils/cliCaps';
import { ENDPOINT_NAME } from '../../utils/endpointBadge';
import { AppIcon } from '../AppIcons';
import { ENDPOINT_COLOR, EndpointIcon } from '../EndpointIcon';
import { quotaWindowShort } from '../UsagePanel/format';
import { compactResetShort, isSignedInSubscriptionEntry } from '../UsagePanel/quotaHelpers';
import { quotaRemainingPct } from '../UsagePanel/QuotaWindows';

import cardStyles from './AgentCard.module.css';

export type AgentStatusTone = 'ok' | 'warn' | 'off' | 'plain';

export interface AgentAccountProfile {
  /** 已登录官方账号列表 */
  loggedInAccounts: CliAccount[];
  /** 主展示官方账号（优先默认/指定账号） */
  primaryAccount: CliAccount | null;
  /** 是否检测到本机终端登录 */
  localSignedIn: boolean;
  /** 是否存在官方账号或本机登录 */
  hasAccount: boolean;
  /** 套餐名称（优先实时额度套餐，其次账号身份套餐） */
  plan: string | null;
  /** 是否有可用的实时订阅额度窗口 */
  hasLiveQuota: boolean;
  /** 当前默认源是否指向第三方模型 */
  isThirdPartyDefault: boolean;
  /** 当前默认源是否指向本机终端 */
  isLocalDefault: boolean;
  /** 卡片视觉层级 */
  tier: 'account' | 'configured' | 'unset';
}

export interface AgentProfileInput {
  kind: CliKind;
  gateway: GatewayState | null;
  accounts: readonly CliAccount[] | undefined;
  localLogin: boolean;
  localAuth?: LocalAuthStatus;
  quotaEntry?: UsageQuotaEntry | null;
  defaultSummary: string | null;
}

/** 构造单张 Agent 卡片的账号、本机登录与订阅额度汇总档案 */
export function buildAgentAccountProfile({
  kind,
  gateway,
  accounts,
  localLogin,
  localAuth,
  quotaEntry,
  defaultSummary,
}: AgentProfileInput): AgentAccountProfile {
  const loggedInAccounts = (accounts ?? []).filter((a) => a.loggedIn);
  const client = gateway?.clients[kind];
  const assignedId = client?.newTabAccountId;
  const primaryAccount =
    (assignedId && loggedInAccounts.find((a) => a.id === assignedId)) ||
    loggedInAccounts.find((a) => a.active) ||
    loggedInAccounts[0] ||
    null;

  const isLocalOnlyCli = localOnly(kind);
  const localAuthSigned =
    localAuth?.state === 'official' || (localAuth ? localAuth.loggedIn : false);
  const quotaSigned = Boolean(quotaEntry && isSignedInSubscriptionEntry(quotaEntry));
  const localSignedIn = isLocalOnlyCli
    ? Boolean(localAuthSigned || localLogin || quotaSigned)
    : Boolean(
        hasOfficialAccount(kind) && (localLogin || (loggedInAccounts.length === 0 && quotaSigned)),
      );

  const hasAccount = loggedInAccounts.length > 0 || localSignedIn;
  const plan = quotaEntry?.plan?.trim() || primaryAccount?.identity?.plan?.trim() || null;
  const hasLiveQuota = Boolean(
    quotaEntry && quotaEntry.status === 'ok' && quotaEntry.windows.length > 0,
  );

  const isTp =
    thirdPartyOnly(kind) ||
    ((client?.newTabSource ?? 'official') === 'thirdParty' && Boolean(client?.models.main));
  const isLocalDefault =
    Boolean(defaultSummary) &&
    !isTp &&
    (isLocalOnlyCli ||
      client?.newTabSource === 'local' ||
      (!client?.newTabSource && loggedInAccounts.length === 0 && localSignedIn));

  const tier: AgentAccountProfile['tier'] = hasAccount
    ? 'account'
    : defaultSummary
      ? 'configured'
      : 'unset';

  return {
    loggedInAccounts,
    primaryAccount,
    localSignedIn,
    hasAccount,
    plan,
    hasLiveQuota,
    isThirdPartyDefault: Boolean(defaultSummary && isTp),
    isLocalDefault,
    tier,
  };
}

/**
 * 卡片排序权重：
 * 0 = 已连官方/本机账号且有实时订阅额度窗口（最靠前）
 * 1 = 已连官方/本机账号（尚无额度窗口）
 * 2 = 已配置第三方默认模型
 * 3 = 已安装但未配置
 */
export function agentSortRank(input: {
  hasAccount: boolean;
  hasLiveQuota: boolean;
  hasDefault: boolean;
}): number {
  if (input.hasAccount && input.hasLiveQuota) return 0;
  if (input.hasAccount) return 1;
  if (input.hasDefault) return 2;
  return 3;
}

/** 按配置优先级稳定排序已安装 Agent（同级保持原有顺序） */
export function sortInstalledAgents(
  clis: readonly CliKind[],
  rankOf: (kind: CliKind) => number,
): CliKind[] {
  return clis
    .map((kind, index) => ({ kind, rank: rankOf(kind), index }))
    .sort((a, b) => a.rank - b.rank || a.index - b.index)
    .map((item) => item.kind);
}

/** 解析当前默认第三方模型对应的品牌图标 key（用于左侧视觉徽标） */
export function resolveThirdPartyBrand(
  kind: CliKind,
  gateway: GatewayState | null,
  defaultSummary: string | null,
): string | null {
  if (!defaultSummary || !gateway) return null;
  const client = gateway.clients[kind];
  if (!client) return null;
  const isTp = thirdPartyOnly(kind) || (client.newTabSource ?? 'official') === 'thirdParty';
  if (!isTp) return null;

  const rawMain = client.models.main;
  if (!rawMain) return null;
  const choices = codingModelChoices(gateway);
  const valid =
    choices.length > 0 ? choices.some((c) => c.ref === rawMain) : !isNonChatModel(rawMain);
  if (!valid) return null;

  const parsed = splitRef(rawMain);
  const modelId = parsed?.model ?? rawMain;
  const byModel = modelBrandOf(modelId);
  if (byModel) return byModel;
  const provider = parsed ? gateway.providers.find((p) => p.id === parsed.provider) : undefined;
  return provider ? (modelBrandOf(provider.name) ?? null) : null;
}

export interface AgentCardProps {
  kind: CliKind;
  status: { label: string; tone: AgentStatusTone } | null;
  defaultSummary: string | null;
  profile: AgentAccountProfile;
  thirdPartyBrand: string | null;
  quotaEntry: UsageQuotaEntry | null;
  quotaEnabled: boolean;
  quotaLoading: boolean;
  quotaNow: number;
  hasUpdate: boolean;
  isUpdating: boolean;
  onOpen: () => void;
  onQuickUpdate: () => void;
  onRefreshQuota: () => void;
}

export const AgentCard: React.FC<AgentCardProps> = ({
  kind,
  status,
  defaultSummary,
  profile,
  thirdPartyBrand,
  quotaEntry,
  quotaEnabled,
  quotaLoading,
  quotaNow,
  hasUpdate,
  isUpdating,
  onOpen,
  onQuickUpdate,
  onRefreshQuota,
}) => {
  const {
    ref: rimRef,
    onPointerMove: handleRimMove,
    onPointerLeave: handleRimLeave,
  } = usePrismRim<HTMLDivElement>();
  const name = t(ENDPOINT_NAME[kind]);
  const quotaNameKey = USAGE_SOURCE_LABEL[kind];
  const quotaDisplayName = quotaNameKey ? t(quotaNameKey) : name;

  const supportsQuota = Boolean(quotaEnabled && profile.hasAccount && isQuotaTool(kind));
  const isApiBilled = quotaEntry?.status === 'api' || quotaEntry?.auth === 'api';
  const showQuotaPanel = supportsQuota && !isApiBilled;
  const windows = quotaEntry && quotaEntry.status === 'ok' ? quotaEntry.windows.slice(0, 4) : [];

  const actionMode =
    hasUpdate && showQuotaPanel
      ? 'both'
      : hasUpdate
        ? 'update'
        : showQuotaPanel
          ? 'refresh'
          : undefined;

  const accountTitle = profile.primaryAccount
    ? accountDisplayLabel(profile.primaryAccount)
    : profile.localSignedIn
      ? t('ui.models.local-logged-in-short')
      : null;

  const extraAccountCount =
    profile.loggedInAccounts.length > 1 ? profile.loggedInAccounts.length : 0;

  const mergeDefaultIntoAccountPanel = Boolean(
    profile.hasAccount && !profile.isThirdPartyDefault && defaultSummary,
  );
  const displayAccountTitle = mergeDefaultIntoAccountPanel ? defaultSummary : accountTitle;

  return (
    <div
      ref={rimRef}
      className={cardStyles.card}
      data-tier={profile.tier}
      data-update={hasUpdate ? '1' : undefined}
      data-actions={actionMode}
      data-testid={`providers-row-${kind}`}
      style={{ '--agent-brand': ENDPOINT_COLOR[kind] } as React.CSSProperties}
      onPointerMove={handleRimMove}
      onPointerLeave={handleRimLeave}
    >
      <button
        type="button"
        className={cardStyles.cardMain}
        data-testid={`providers-endpoint-${kind}`}
        onClick={onOpen}
      >
        <div className={cardStyles.head}>
          <span className={cardStyles.iconTile} aria-hidden="true">
            <EndpointIcon backend={kind} size={22} decorative />
            {profile.hasAccount && <span className={cardStyles.liveBadge} />}
          </span>
          <span className={cardStyles.meta}>
            <span className={cardStyles.titleRow}>
              <span className={cardStyles.name}>{name}</span>
              {profile.plan && (
                <span className={cardStyles.planPill} data-testid={`providers-card-plan-${kind}`}>
                  {profile.plan}
                </span>
              )}
            </span>
            {status && (
              <span
                className={cardStyles.status}
                data-tone={status.tone}
                data-testid={`providers-endpoint-status-${kind}`}
              >
                {status.label}
              </span>
            )}
          </span>
          {!actionMode && <Icon icon={ChevronRight} size={15} className={cardStyles.headArrow} />}
        </div>

        {profile.hasAccount && (
          <div
            className={cardStyles.accountPanel}
            data-merged-foot={mergeDefaultIntoAccountPanel ? '1' : undefined}
            data-testid={`providers-card-account-${kind}`}
          >
            {displayAccountTitle && (
              <div className={cardStyles.accountHead}>
                <span className={cardStyles.accountIdentity}>
                  <AppIcon
                    icon={profile.primaryAccount ? UserCheck : Terminal}
                    size={13}
                    className={cardStyles.accountIcon}
                  />
                  <span
                    className={cardStyles.accountLabel}
                    data-testid={
                      mergeDefaultIntoAccountPanel
                        ? `providers-endpoint-default-${kind}`
                        : undefined
                    }
                  >
                    {displayAccountTitle}
                  </span>
                </span>
                <span className={cardStyles.accountMetaBadges}>
                  {extraAccountCount > 0 && (
                    <span className={cardStyles.miniBadge}>
                      {t('ui.models.accounts-count', String(extraAccountCount))}
                    </span>
                  )}
                  {profile.primaryAccount && profile.localSignedIn && (
                    <span className={cardStyles.miniBadge}>
                      {t('ui.models.local-logged-in-short')}
                    </span>
                  )}
                </span>
              </div>
            )}

            {showQuotaPanel && (
              <div className={cardStyles.quotaWrap} data-testid={`providers-card-quota-${kind}`}>
                {windows.length > 0 ? (
                  <ul
                    className={cardStyles.quotaGrid}
                    data-multi={windows.length > 1 ? '1' : undefined}
                  >
                    {windows.map((w) => {
                      const usedPct = Math.round(w.usedPercent);
                      const remPct = quotaRemainingPct(w.usedPercent);
                      const tone = usedPct >= 90 ? 'high' : usedPct >= 70 ? 'mid' : undefined;
                      return (
                        <li
                          key={w.id}
                          className={cardStyles.quotaItem}
                          data-expired={w.expired ? '1' : undefined}
                        >
                          <div className={cardStyles.quotaMeta}>
                            <span className={cardStyles.quotaWindow}>
                              {quotaWindowShort(w.id, w.windowMinutes)}
                            </span>
                            {w.expired ? (
                              <span className={cardStyles.quotaDim}>
                                {t('ui.usage-tools.window-reset-updates-after-next-use')}
                              </span>
                            ) : (
                              <span className={cardStyles.quotaNums}>
                                {w.resetAt ? (
                                  <span className={cardStyles.quotaReset}>
                                    {compactResetShort(w.resetAt, quotaNow)}
                                  </span>
                                ) : null}
                                <span className={cardStyles.quotaPct} data-tone={tone}>
                                  {t('ui.usage-tools.remaining', remPct)}
                                </span>
                              </span>
                            )}
                          </div>
                          {!w.expired && (
                            <div
                              className={cardStyles.quotaBar}
                              data-tone={tone}
                              aria-hidden="true"
                            >
                              <i
                                style={{
                                  width: remPct <= 0 ? '0%' : `${Math.max(3, remPct)}%`,
                                }}
                              />
                            </div>
                          )}
                        </li>
                      );
                    })}
                  </ul>
                ) : (
                  <div className={cardStyles.quotaEmpty}>
                    <AppIcon
                      icon={quotaLoading ? LoaderCircle : Gauge}
                      size={12}
                      className={quotaLoading ? cardStyles.spin : undefined}
                    />
                    <span>
                      {quotaLoading
                        ? t('ui.chat-settings.refreshing')
                        : t('ui.usage-tools.no-quota-data-yet')}
                    </span>
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        {!mergeDefaultIntoAccountPanel && (
          <div className={cardStyles.foot}>
            {defaultSummary ? (
              <span
                className={cardStyles.sourcePill}
                data-source-kind={profile.isThirdPartyDefault ? 'third-party' : 'account'}
              >
                {thirdPartyBrand ? (
                  <BrandIcon brand={thirdPartyBrand} name={defaultSummary} size={14} inline />
                ) : profile.isThirdPartyDefault ? (
                  <Icon icon={Cloud} size={13} className={cardStyles.sourceIcon} />
                ) : profile.isLocalDefault ? (
                  <Icon icon={Terminal} size={13} className={cardStyles.sourceIcon} />
                ) : (
                  <span className={cardStyles.sourceDot} aria-hidden="true" />
                )}
                <span
                  className={cardStyles.sourceText}
                  data-testid={`providers-endpoint-default-${kind}`}
                >
                  {defaultSummary}
                </span>
                <Icon icon={ChevronRight} size={13} className={cardStyles.footArrow} />
              </span>
            ) : (
              <span className={cardStyles.unsetRow}>
                <span
                  className={cardStyles.unsetText}
                  data-testid={`providers-endpoint-unset-${kind}`}
                >
                  {t('ui.cli-monitor.not-set')}
                </span>
                <span className={cardStyles.unsetAction}>
                  <span>{t('ui.models.configure-action')}</span>
                  <Icon icon={ChevronRight} size={12} />
                </span>
              </span>
            )}
          </div>
        )}
      </button>

      {actionMode && (
        <div className={cardStyles.cardActions}>
          {showQuotaPanel && (
            <button
              type="button"
              className={cardStyles.quotaRefreshBtn}
              disabled={quotaLoading}
              aria-label={t('ui.usage-tools.refresh-quota', quotaDisplayName)}
              data-testid={`providers-card-quota-refresh-${kind}`}
              onClick={onRefreshQuota}
            >
              <AppIcon
                icon={quotaLoading ? LoaderCircle : RefreshCw}
                size={13}
                className={quotaLoading ? cardStyles.spin : undefined}
              />
            </button>
          )}
          {hasUpdate && (
            <Button
              size="sm"
              variant="primary"
              disabled={isUpdating}
              data-testid={`providers-quick-update-${kind}`}
              onClick={onQuickUpdate}
            >
              {isUpdating ? t('ui.cli-monitor.working') : t('ui.provider-link.update')}
            </Button>
          )}
        </div>
      )}
    </div>
  );
};
