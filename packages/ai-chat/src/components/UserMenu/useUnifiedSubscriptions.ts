/**
 * 统一订阅与额度聚合层（供 UserMenu 弹窗使用）：
 * - 官方 CLI 订阅（Claude Code / Codex / Grok / Antigravity 等）
 * - 三方供应商 Coding Plan（含声明式 quota 多窗口配额及已启用未配接口的套餐）
 * - 三方 API 供应商余额（field / subtract / deepseek）
 *
 * 所有按需静默刷新冷却与缓存均保存在模块级，测试可通过 resetUserMenuAutoRefreshMemo() 彻底清空。
 */
import { brand } from '@nomi-ai/types';
import { t } from '@nomi-ai/ui';
import { useCallback, useEffect, useMemo, useState } from 'react';

import { useActiveCliAccounts } from '../../hooks/useActiveCliAccounts';
import { isQuotaTool, useToolQuota } from '../../hooks/useToolQuota';
import { isCliKind } from '../../services/cliSource';
import { gatewayClient, type BalanceResult } from '../../services/gatewayClient';
import { resetGatewayStateCache, useGatewayState } from '../../services/nomiModel';
import {
  providerClient,
  providerDisplayName,
  type ProviderPreset,
} from '../../services/providerClient';
import { USAGE_SOURCE_LABEL, type UsageQuotaEntry } from '../../services/usageClient';
import { localOnly } from '../../utils/cliCaps';
import { ENDPOINT_COLOR } from '../EndpointIcon';
import { formatBalanceAmount, providerUsedBy } from '../ModelsPage/balanceFormat';
import { getLowestRemainingPct, isSignedInSubscriptionEntry } from '../UsagePanel/quotaHelpers';
import { quotaRemainingPct } from '../UsagePanel/QuotaWindows';

export type SubscriptionCategory = 'cli' | 'coding-plan' | 'balance';
export type SubscriptionFilter = 'all' | SubscriptionCategory;

export interface UnifiedQuotaWindow {
  id: string;
  label?: string;
  usedPercent: number;
  windowMinutes?: number;
  resetAt?: number;
  expired?: boolean;
  /** 定量详情文本（如 125/500 req） */
  detailText?: string;
}

export type UnifiedSummary =
  | { kind: 'percent'; remPct: number; tone?: 'mid' | 'high' }
  | { kind: 'amount'; text: string; tone?: 'mid' | 'high' }
  | { kind: 'status'; text: string };

export interface UnifiedIconSpec {
  kind: 'source' | 'brand';
  id: string;
  name: string;
  customSvg?: string;
  customMono?: boolean;
}

export interface UnifiedSubscriptionItem {
  key: string;
  rawId: string;
  category: SubscriptionCategory;
  name: string;
  planBadge?: string;
  accountLabel?: string;
  showLocalBadge?: boolean;
  brandColor?: string;
  icon: UnifiedIconSpec;
  status: 'ok' | 'unavailable' | 'active-plan' | 'error' | 'no_key';
  statusHint?: string;
  windows: UnifiedQuotaWindow[];
  summary: UnifiedSummary | null;
  /** 在配额卡展开态附带显示的余额文本（若上游同时返回了 amount） */
  secondaryAmountText?: string;
  refreshable: boolean;
  loading: boolean;
  onRefresh?: () => void;
  manageTarget: 'quota' | 'models';
  updatedAt?: number;
}

const AUTO_REFRESH_COOLDOWN_MS = 60_000;
const CACHE_STALE_MS = 5 * 60_000;

const cliAutoRefreshedAt = new Map<string, number>();
let gwAutoRefreshedAt = 0;
let gwBalancesMemo: Record<string, BalanceResult> = {};
let presetsMemo: ProviderPreset[] | null = null;
let presetsPromise: Promise<ProviderPreset[]> | null = null;

/** 测试用：清空个人菜单自动刷新冷却记录、网关缓存与预设缓存 */
export function resetUserMenuAutoRefreshMemo(): void {
  cliAutoRefreshedAt.clear();
  gwAutoRefreshedAt = 0;
  gwBalancesMemo = {};
  presetsMemo = null;
  presetsPromise = null;
  resetGatewayStateCache();
}

function toneOfUsedPct(usedPct: number): 'high' | 'mid' | undefined {
  return usedPct >= 90 ? 'high' : usedPct >= 70 ? 'mid' : undefined;
}

function formatQty(v: number): string {
  if (!Number.isFinite(v)) return '0';
  if (Number.isInteger(v)) return String(v);
  if (Math.abs(v) >= 100) return String(Math.round(v));
  return String(Math.round(v * 100) / 100);
}

function formatWindowDetail(used?: number, total?: number, unit?: string): string | undefined {
  if (typeof used !== 'number' || typeof total !== 'number') return undefined;
  const suffix = unit ? ` ${unit}` : '';
  return `${formatQty(used)}/${formatQty(total)}${suffix}`;
}

function getCliQuotaSummary(e: UsageQuotaEntry): UnifiedSummary | null {
  if (e.status !== 'ok') return null;
  // Antigravity 的 Claude / GPT 额度只在展开明细里显示，摘要优先取 Gemini 周额度。
  const active = e.windows.filter((w) => !w.expired && !w.id.startsWith('3p-'));
  if (!active.length) return null;
  const selected =
    active.find((w) => w.id === 'gemini-weekly') ??
    active.reduce((a, b) => (a.usedPercent >= b.usedPercent ? a : b));
  const usedPct = Math.round(selected.usedPercent);
  return {
    kind: 'percent',
    remPct: quotaRemainingPct(usedPct),
    tone: toneOfUsedPct(usedPct),
  };
}

function getWindowsSummary(windows: UnifiedQuotaWindow[]): UnifiedSummary | null {
  const active = windows.filter((w) => !w.expired);
  if (!active.length) return null;
  const worst = active.reduce((a, b) => (a.usedPercent >= b.usedPercent ? a : b));
  const usedPct = Math.round(worst.usedPercent);
  return {
    kind: 'percent',
    remPct: quotaRemainingPct(usedPct),
    tone: toneOfUsedPct(usedPct),
  };
}

export function useUnifiedSubscriptions(opts: { enabled: boolean; open: boolean }) {
  const { enabled, open } = opts;

  const activeAccounts = useActiveCliAccounts({ enabled });
  const {
    rows: quotaRows,
    cards: quotaCards,
    active,
    now,
    refreshTool,
    refreshAll: refreshAllCli,
    anyLoading: cliAnyLoading,
  } = useToolQuota({ poll: false });

  const gwState = useGatewayState();
  const [gwBalances, setGwBalances] = useState<Record<string, BalanceResult>>(() => gwBalancesMemo);
  const [gwLoadingIds, setGwLoadingIds] = useState<Record<string, boolean>>({});
  const [gwRefreshingAll, setGwRefreshingAll] = useState(false);
  const [presets, setPresets] = useState<ProviderPreset[] | null>(() => presetsMemo);

  const hasGatewayProviders = Boolean(enabled && gwState && gwState.providers.length > 0);

  // 仅在网关已有供应商时按需加载一次预设列表，避免多余 IPC
  useEffect(() => {
    if (!hasGatewayProviders || presetsMemo !== null) return;
    if (!presetsPromise) {
      presetsPromise = providerClient
        .presets()
        .then((list) => {
          const next = Array.isArray(list) ? list : [];
          presetsMemo = next;
          return next;
        })
        .catch(() => {
          presetsMemo = [];
          return [];
        });
    }
    let cancelled = false;
    void presetsPromise.then((list) => {
      if (!cancelled) setPresets(list);
    });
    return () => {
      cancelled = true;
    };
  }, [hasGatewayProviders]);

  const presetsById = useMemo(() => {
    const map = new Map<string, ProviderPreset>();
    if (!presets) return map;
    for (const p of presets) map.set(p.id, p);
    return map;
  }, [presets]);

  const refreshProvider = useCallback(async (providerId: string) => {
    setGwLoadingIds((prev) => ({ ...prev, [providerId]: true }));
    try {
      const map = await gatewayClient.refreshBalances(providerId, true);
      if (map && typeof map === 'object') {
        gwBalancesMemo = { ...gwBalancesMemo, ...map };
        setGwBalances(gwBalancesMemo);
      }
    } catch {
      // 错误由网关返回的 balanceCache / error 状态承载，这里不阻断界面
    } finally {
      setGwLoadingIds((prev) => {
        if (!prev[providerId]) return prev;
        const next = { ...prev };
        delete next[providerId];
        return next;
      });
    }
  }, []);

  const refreshAllGateway = useCallback(async (force: boolean) => {
    setGwRefreshingAll(true);
    try {
      const map = await gatewayClient.refreshBalances(undefined, force);
      if (map && typeof map === 'object') {
        gwBalancesMemo = { ...gwBalancesMemo, ...map };
        setGwBalances(gwBalancesMemo);
      }
    } catch {
      // 忽略静默拉取异常
    } finally {
      setGwRefreshingAll(false);
    }
  }, []);

  const cliEntries = useMemo(
    () => (quotaRows ?? []).filter(isSignedInSubscriptionEntry),
    [quotaRows],
  );

  const enabledProviders = useMemo(
    () => (enabled && gwState ? gwState.providers.filter((p) => p.enabled) : []),
    [enabled, gwState],
  );

  const refreshableProviderCount = useMemo(
    () => enabledProviders.filter((p) => p.balanceSupported).length,
    [enabledProviders],
  );

  // 打开个人菜单时，对无缓存或过期（> 5 分钟）的 CLI 订阅账号静默拉取（60 秒冷却）
  useEffect(() => {
    if (!open || !enabled || !active || quotaRows === null) return;
    const ts = Date.now();
    for (const e of cliEntries) {
      if (!isQuotaTool(e.id)) continue;
      if (quotaCards[e.id]?.phase === 'loading') continue;
      const hasUsableWindow =
        e.status === 'ok' && e.windows.length > 0 && e.windows.some((w) => !w.expired);
      const cacheFresh = hasUsableWindow && (!e.updatedAt || ts - e.updatedAt <= CACHE_STALE_MS);
      if (cacheFresh) continue;
      const prev = cliAutoRefreshedAt.get(e.id) ?? 0;
      if (ts - prev < AUTO_REFRESH_COOLDOWN_MS) continue;
      cliAutoRefreshedAt.set(e.id, ts);
      void refreshTool(e.id);
    }
  }, [open, enabled, active, quotaRows, cliEntries, quotaCards, refreshTool]);

  // 打开个人菜单时，对支持查询但无缓存或过期的网关供应商静默拉取（60 秒冷却）
  useEffect(() => {
    if (!open || !enabled || !active || refreshableProviderCount === 0) return;
    const ts = Date.now();
    if (ts - gwAutoRefreshedAt < AUTO_REFRESH_COOLDOWN_MS) return;
    const hasStale = enabledProviders.some((p) => {
      if (!p.balanceSupported) return false;
      const bal = gwBalances[p.id] ?? p.balanceCache;
      if (!bal || bal.status !== 'ok') return true;
      return ts - bal.checkedAt > CACHE_STALE_MS;
    });
    if (!hasStale) return;
    gwAutoRefreshedAt = ts;
    let cancelled = false;
    void gatewayClient
      .refreshBalances(undefined, false)
      .then((map) => {
        if (map && typeof map === 'object') {
          gwBalancesMemo = { ...gwBalancesMemo, ...map };
          if (!cancelled) setGwBalances(gwBalancesMemo);
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, [open, enabled, active, enabledProviders, refreshableProviderCount, gwBalances]);

  const items = useMemo<UnifiedSubscriptionItem[]>(() => {
    const out: UnifiedSubscriptionItem[] = [];

    // 1. 官方 CLI 订阅
    for (const e of cliEntries) {
      const k = USAGE_SOURCE_LABEL[e.id];
      const name = k ? t(k) : e.label;
      const account = activeAccounts[e.id];
      const plan = e.plan || account?.plan;
      const showLocalBadge = !plan && isCliKind(e.id) && localOnly(e.id);
      const accountLabel =
        account?.label && account.label.trim().toLowerCase() !== name.trim().toLowerCase()
          ? account.label
          : undefined;
      const windows: UnifiedQuotaWindow[] =
        e.status === 'ok'
          ? e.windows.slice(0, 4).map((w) => ({
              id: w.id,
              usedPercent: w.usedPercent,
              windowMinutes: w.windowMinutes,
              resetAt: w.resetAt,
              expired: w.expired,
            }))
          : [];
      const quotaToolId = isQuotaTool(e.id) ? e.id : null;
      out.push({
        key: `cli:${e.id}`,
        rawId: e.id,
        category: 'cli',
        name,
        planBadge: plan || undefined,
        accountLabel,
        showLocalBadge,
        brandColor: isCliKind(e.id) ? ENDPOINT_COLOR[e.id] : undefined,
        icon: { kind: 'source', id: e.id, name },
        status: e.status === 'ok' ? 'ok' : 'unavailable',
        windows,
        summary: getCliQuotaSummary(e),
        refreshable: quotaToolId !== null,
        loading: quotaCards[e.id]?.phase === 'loading',
        onRefresh: quotaToolId ? () => void refreshTool(quotaToolId) : undefined,
        manageTarget: 'quota',
        updatedAt: e.updatedAt,
      });
    }

    // 2. 三方供应商（Coding Plan 与 API 余额）
    for (const p of enabledProviders) {
      const bal = gwBalances[p.id] ?? p.balanceCache;
      const preset = p.presetId ? presetsById.get(p.presetId) : undefined;
      const isCodingPlan = Boolean(
        p.codingPlan ||
        preset?.codingPlan ||
        p.balance?.mode === 'quota' ||
        bal?.windows?.length ||
        typeof bal?.usedPercent === 'number',
      );
      if (!isCodingPlan && !p.balanceSupported) continue;

      const name = providerDisplayName(p.name);
      const usedBy = providerUsedBy(p.id, gwState?.clients, brand.appName);
      const firstKey = p.keys.find((k) => k.enabled);
      const accountLabel =
        usedBy.length > 0
          ? t('ui.models.used-in', usedBy.join('、'))
          : firstKey?.note || firstKey?.name || firstKey?.masked || undefined;
      const icon: UnifiedIconSpec = {
        kind: 'brand',
        id: preset?.icon ?? p.presetId ?? p.id,
        name: p.name,
        customSvg: preset?.iconSvg,
        customMono: preset?.iconMono,
      };
      const loading = Boolean(gwLoadingIds[p.id] || (gwRefreshingAll && p.balanceSupported));

      if (isCodingPlan) {
        const windows: UnifiedQuotaWindow[] = [];
        if (bal?.status === 'ok') {
          if (bal.windows && bal.windows.length > 0) {
            for (const w of bal.windows.slice(0, 6)) {
              const expired = Boolean(w.resetAt && w.resetAt <= now);
              windows.push({
                id: w.id,
                label: w.label,
                usedPercent: w.usedPercent,
                windowMinutes: w.windowMinutes,
                resetAt: w.resetAt,
                expired,
                detailText: formatWindowDetail(w.used, w.total, w.unit ?? bal.unit),
              });
            }
          } else if (
            typeof bal.usedPercent === 'number' ||
            (typeof bal.total === 'number' && typeof bal.used === 'number')
          ) {
            const usedPct =
              typeof bal.usedPercent === 'number'
                ? bal.usedPercent
                : bal.total && bal.total > 0 && typeof bal.used === 'number'
                  ? Math.max(0, Math.min(100, (bal.used / bal.total) * 100))
                  : 0;
            const expired = Boolean(bal.resetAt && bal.resetAt <= now);
            windows.push({
              id: 'plan',
              label: bal.plan || t('ui.usage-tools.coding-plan-badge'),
              usedPercent: usedPct,
              resetAt: bal.resetAt,
              expired,
              detailText: formatWindowDetail(bal.used, bal.total, bal.unit),
            });
          }
        }

        const hasAmount =
          bal?.status === 'ok' && typeof bal.amount === 'number' && Number.isFinite(bal.amount);
        const secondaryAmountText = hasAmount ? formatBalanceAmount(bal) : undefined;

        let status: UnifiedSubscriptionItem['status'] = 'unavailable';
        let statusHint: string | undefined;
        let summary: UnifiedSummary | null = null;
        if (!p.balanceSupported) {
          status = 'active-plan';
          summary = { kind: 'status', text: t('ui.usage-tools.coding-plan-active') };
          statusHint = t('ui.usage-tools.coding-plan-no-endpoint-hint');
        } else if (bal?.status === 'error') {
          status = 'error';
          statusHint = bal.error ? t('ui.models.balance-error', bal.error) : undefined;
        } else if (bal?.status === 'no_key') {
          status = 'no_key';
          statusHint = t('ui.models.balance-no-key');
        } else if (bal?.status === 'ok' && windows.length > 0) {
          status = 'ok';
          summary = getWindowsSummary(windows);
        } else if (bal?.status === 'ok' && secondaryAmountText) {
          status = 'ok';
          summary = { kind: 'amount', text: secondaryAmountText };
        }

        out.push({
          key: `provider:${p.id}`,
          rawId: p.id,
          category: 'coding-plan',
          name,
          planBadge: bal?.plan || t('ui.usage-tools.coding-plan-badge'),
          accountLabel,
          icon,
          status,
          statusHint,
          windows,
          summary,
          secondaryAmountText: windows.length > 0 ? secondaryAmountText : undefined,
          refreshable: Boolean(p.balanceSupported),
          loading,
          onRefresh: p.balanceSupported ? () => void refreshProvider(p.id) : undefined,
          manageTarget: 'models',
          updatedAt: bal?.checkedAt,
        });
      } else {
        const amtText = formatBalanceAmount(bal);
        const status: UnifiedSubscriptionItem['status'] =
          bal?.status === 'ok'
            ? 'ok'
            : bal?.status === 'error'
              ? 'error'
              : bal?.status === 'no_key'
                ? 'no_key'
                : 'unavailable';
        const statusHint =
          bal?.status === 'error' && bal.error
            ? t('ui.models.balance-error', bal.error)
            : bal?.status === 'no_key'
              ? t('ui.models.balance-no-key')
              : undefined;

        out.push({
          key: `provider:${p.id}`,
          rawId: p.id,
          category: 'balance',
          name,
          accountLabel,
          icon,
          status,
          statusHint,
          windows: [],
          summary: status === 'ok' ? { kind: 'amount', text: amtText } : null,
          refreshable: true,
          loading,
          onRefresh: () => void refreshProvider(p.id),
          manageTarget: 'models',
          updatedAt: bal?.checkedAt,
        });
      }
    }

    return out;
  }, [
    cliEntries,
    activeAccounts,
    quotaCards,
    refreshTool,
    enabledProviders,
    gwBalances,
    gwState?.clients,
    gwLoadingIds,
    gwRefreshingAll,
    presetsById,
    now,
    refreshProvider,
  ]);

  const counts = useMemo(() => {
    const c: Record<SubscriptionFilter, number> = {
      all: items.length,
      cli: 0,
      'coding-plan': 0,
      balance: 0,
    };
    for (const item of items) c[item.category] += 1;
    return c;
  }, [items]);

  const lowestPct = useMemo(() => {
    let min = getLowestRemainingPct(quotaRows);
    for (const item of items) {
      if (item.category !== 'coding-plan' || item.status !== 'ok') continue;
      for (const w of item.windows) {
        if (w.expired) continue;
        const rem = quotaRemainingPct(w.usedPercent);
        if (min === null || rem < min) min = rem;
      }
    }
    return min;
  }, [quotaRows, items]);

  const lowQuotaLevel =
    lowestPct !== null && lowestPct <= 10
      ? 'high'
      : lowestPct !== null && lowestPct <= 20
        ? 'mid'
        : null;

  const refreshAll = useCallback(async () => {
    const jobs: Array<Promise<unknown>> = [refreshAllCli()];
    if (refreshableProviderCount > 0) jobs.push(refreshAllGateway(true));
    await Promise.all(jobs);
  }, [refreshAllCli, refreshAllGateway, refreshableProviderCount]);

  return {
    items,
    counts,
    now,
    lowestPct,
    lowQuotaLevel,
    anyLoading: cliAnyLoading || gwRefreshingAll || Object.keys(gwLoadingIds).length > 0,
    refreshAll,
  };
}
