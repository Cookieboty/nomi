/**
 * 「Agents 与账号」主视图：
 * - 无内层左栏，全宽单栏展现所有 coding agent 的运行状态、版本与当前默认接入源，
 *   可同时容纳十余个 agents 一屏扫视对比；
 * - 顶部操作栏：即时搜索过滤 + 全局「运行环境与代理」弹窗入口（环境异常自动标黄提示）+「检查全部更新」；
 * - 已安装主力分组（按安装状态置顶）：每行展示品牌图标、名称、版本/更新状态、默认接入源摘要胶囊；
 *   点击任意行打开单焦点 AgentConfigModal；有更新时可直接行内一键更新；
 * - 可安装目录分组：以紧凑网格收容未安装的 CLI，支持折叠与直接发起一键安装或查看安装指引；
 * - 外部通过 `setProviderEndpoint(cliKind | 'general')` 跳转到本页时自动弹出对应配置/环境弹窗。
 */
import { Badge, Button, Icon, Input, ModalHostContext, Notice, Tabs, t } from '@nomi-ai/ui';
import {
  IconAdjustments as Settings2,
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconRefresh as RefreshCw,
  IconSearch as Search,
  IconX as ClearIcon,
} from '@tabler/icons-react';
import React, { useCallback, useEffect, useMemo, useState } from 'react';

import { useProviderEndpoint } from '../../hooks/useProviderEndpoint';
import { isQuotaTool, useToolQuota } from '../../hooks/useToolQuota';
import {
  cliAccountClient,
  type AccountKind,
  type CliAccount,
} from '../../services/cliAccountClient';
import { useLocalLogins } from '../../services/cliLauncherClient';
import { cliLocalAuthClient, type LocalAuthStatus } from '../../services/cliLocalAuthClient';
import { formatCliDefaultSummary, isCliKind, type CliKind } from '../../services/cliSource';
import {
  cliUpdateClient,
  isInspectUpdated,
  type CliInstallInfo,
  type CliInstallPlan,
  type CliInstallScope,
} from '../../services/cliUpdateClient';
import { harnessClient } from '../../services/harnessClient';
import { useGatewayState } from '../../services/nomiModel';
import { usageClient, type UsageQuotaEntry } from '../../services/usageClient';
import { CONVERSATION_BACKENDS } from '../../types/chat';
import { hasOfficialAccount, localOnly, thirdPartyOnly } from '../../utils/cliCaps';
import { ENDPOINT_NAME } from '../../utils/endpointBadge';
import { CodingMonitor } from '../CodingMonitor';
import { EndpointIcon } from '../EndpointIcon';

import {
  AgentCard,
  agentSortRank,
  buildAgentAccountProfile,
  resolveThirdPartyBrand,
  sortInstalledAgents,
  type AgentAccountProfile,
  type AgentStatusTone,
} from './AgentCard';
import { AgentConfigModal } from './AgentConfigModal';
import { CliPlanDialog } from './CliPlanDialog';
import styles from './index.module.css';
import { envHasProblem, useCliEnvironment } from './RuntimeEnvironment';
import { RuntimeEnvModal } from './RuntimeEnvModal';

/** 需要列出多官方账号的 CLI（排除仅三方或仅本机授权） */
const isAccountKind = (k: CliKind): k is AccountKind =>
  hasOfficialAccount(k) && !localOnly(k) && !thirdPartyOnly(k);

/** 所有支持的 coding agents 顺序：去掉 Nomi 主对话端（Nomi 模型在「三方供应商」页） */
const CLIS = CONVERSATION_BACKENDS.filter((b): b is CliKind => b !== 'nomi');

/**
 * 按安装状态稳定排序：已安装（有可执行路径）排在前面，未安装或未报告的排在后面，
 * 各自保持默认相对顺序；探测尚未返回时维持原顺序。
 */
export function sortClisByInstalled(
  clis: readonly CliKind[],
  infos: readonly CliInstallInfo[] | null,
): CliKind[] {
  if (!infos || infos.length === 0) return [...clis];
  const installed = new Set<CliKind>();
  for (const info of infos) {
    if (info.path && isCliKind(info.kind)) {
      installed.add(info.kind);
    }
  }
  if (installed.size === 0) return [...clis];
  const head: CliKind[] = [];
  const tail: CliKind[] = [];
  for (const cli of clis) {
    if (installed.has(cli)) head.push(cli);
    else tail.push(cli);
  }
  return [...head, ...tail];
}

/** plain：只是一行说明，不带状态点 */
type Tone = AgentStatusTone;

export const ProvidersPage: React.FC<{
  onOpenedTab?: () => void;
  onOpenNotify?: () => void;
  onOpenModels?: () => void;
  hideViewTabs?: boolean;
}> = ({ onOpenedTab, onOpenNotify, onOpenModels, hideViewTabs = false }) => {
  const [ep, setEp] = useProviderEndpoint();
  const cliOk = harnessClient.available();
  const [infos, setInfos] = useState<CliInstallInfo[] | null>(() => cliUpdateClient.cached());
  const orderedClis = useMemo(() => sortClisByInstalled(CLIS, infos), [infos]);
  const view = hideViewTabs ? 'assistants' : ep === 'monitor' ? ep : 'assistants';

  const [query, setQuery] = useState('');
  const [catalogExpanded, setCatalogExpanded] = useState(true);
  const [localModalCli, setLocalModalCli] = useState<CliKind | null>(null);
  const [localEnvOpen, setLocalEnvOpen] = useState(false);
  const [checkingAll, setCheckingAll] = useState(false);

  const [installPlan, setInstallPlan] = useState<CliInstallPlan | null>(null);
  const [installPlanKind, setInstallPlanKind] = useState<CliKind | null>(null);
  const [busyKinds, setBusyKinds] = useState<ReadonlySet<CliKind>>(() => new Set());
  const [installErrors, setInstallErrors] = useState<
    Partial<Record<CliKind, { title: string; log?: string }>>
  >({});

  const markBusy = useCallback((kind: CliKind, on: boolean) => {
    setBusyKinds((cur) => {
      if (cur.has(kind) === on) return cur;
      const next = new Set(cur);
      if (on) next.add(kind);
      else next.delete(kind);
      return next;
    });
  }, []);

  const setKindError = useCallback((kind: CliKind, err: { title: string; log?: string } | null) => {
    setInstallErrors((cur) => {
      if (!err) {
        if (!(kind in cur)) return cur;
        const next = { ...cur };
        delete next[kind];
        return next;
      }
      return { ...cur, [kind]: err };
    });
  }, []);

  const runtime = useCliEnvironment();
  const envBad = envHasProblem(runtime.env);
  const gateway = useGatewayState();
  const localLogins = useLocalLogins();
  const [accountsByKind, setAccountsByKind] = useState<Partial<Record<CliKind, CliAccount[]>>>({});
  const [localAuthByKind, setLocalAuthByKind] = useState<Partial<Record<CliKind, LocalAuthStatus>>>(
    {},
  );
  const quotaEnabled = usageClient.available();
  const {
    rows: quotaRows,
    cards: quotaCards,
    now: quotaNow,
    refreshTool: refreshQuotaTool,
  } = useToolQuota({ poll: false });

  const quotaByKind = useMemo(() => {
    const out: Record<string, UsageQuotaEntry> = {};
    for (const row of quotaRows ?? []) {
      out[row.id] = row;
    }
    return out;
  }, [quotaRows]);

  useEffect(() => {
    if (!cliOk) return;
    let alive = true;
    const kinds = CLIS.filter(isAccountKind);
    const loadAccounts = () => {
      for (const k of kinds) {
        void cliAccountClient
          .list(k)
          .then((list) => {
            if (!alive) return;
            setAccountsByKind((prev) => ({ ...prev, [k]: list }));
          })
          .catch(() => undefined);
      }
    };
    loadAccounts();
    const off = cliAccountClient.onChanged(loadAccounts);
    return () => {
      alive = false;
      off();
    };
  }, [cliOk]);

  useEffect(() => {
    if (!cliOk || !cliLocalAuthClient.available()) return;
    let alive = true;
    const localKinds = CLIS.filter(localOnly);
    const loadOne = (k: CliKind) => {
      void cliLocalAuthClient
        .status(k, false)
        .then((st) => {
          if (!alive) return;
          setLocalAuthByKind((prev) => ({ ...prev, [k]: st }));
        })
        .catch(() => undefined);
    };
    for (const k of localKinds) loadOne(k);
    const off = cliLocalAuthClient.onEvent((ev) => {
      if (ev.state === 'done' && isCliKind(ev.kind) && localOnly(ev.kind)) {
        loadOne(ev.kind);
      }
    });
    return () => {
      alive = false;
      off();
    };
  }, [cliOk]);

  const activeAgent: CliKind | null = isCliKind(ep) ? ep : localModalCli;
  const envModalOpen = ep === 'general' || localEnvOpen;

  const openAgentModal = (k: CliKind) => {
    setLocalModalCli(k);
    if (isCliKind(ep) && ep !== k) setEp('nomi');
  };

  const closeAgentModal = () => {
    const closing = activeAgent;
    setLocalModalCli(null);
    if (isCliKind(ep)) setEp('nomi');
    if (closing && localOnly(closing) && cliOk && cliLocalAuthClient.available()) {
      void cliLocalAuthClient
        .status(closing, false)
        .then((st) => setLocalAuthByKind((prev) => ({ ...prev, [closing]: st })))
        .catch(() => undefined);
    }
  };

  const openEnvModal = () => {
    setLocalEnvOpen(true);
  };

  const closeEnvModal = () => {
    setLocalEnvOpen(false);
    if (ep === 'general') setEp('nomi');
  };

  useEffect(() => {
    if (!cliUpdateClient.available()) return;
    let alive = true;
    const refresh = () =>
      cliUpdateClient
        .inspect(false)
        .then((rows) => alive && setInfos(Array.isArray(rows) ? rows : []))
        .catch(() => undefined);
    void refresh();
    void cliUpdateClient
      .busy()
      .then((kinds) => {
        if (!alive || !Array.isArray(kinds) || kinds.length === 0) return;
        setBusyKinds((cur) => new Set([...cur, ...kinds]));
      })
      .catch(() => undefined);
    const off = cliUpdateClient.onEvent((e) => {
      if (isInspectUpdated(e)) {
        if (Array.isArray(e.rows)) setInfos(e.rows);
        else void refresh();
        return;
      }
      if (e.phase === 'start') {
        markBusy(e.kind, true);
      } else if (e.phase === 'done' || e.phase === 'error') {
        markBusy(e.kind, false);
        void refresh();
      }
    });
    return () => {
      alive = false;
      off();
    };
  }, [markBusy]);

  const checkAllUpdates = async () => {
    if (!cliUpdateClient.available() || checkingAll) return;
    setCheckingAll(true);
    try {
      const rows = await cliUpdateClient.inspect(true);
      if (Array.isArray(rows)) setInfos(rows);
    } catch {
      // 个别 CLI 探测异常由单行状态或具体卡片报错处理
    } finally {
      setCheckingAll(false);
    }
  };

  const runCatalogInstall = async (kind: CliKind, scope: CliInstallScope) => {
    markBusy(kind, true);
    if (installPlanKind === kind) {
      setInstallPlan(null);
      setInstallPlanKind(null);
    }
    setKindError(kind, null);
    try {
      const r = await cliUpdateClient.run(kind, scope);
      if (!r.ok) {
        setKindError(kind, {
          title:
            r.note || t('ui.cli-monitor.could-not-be-installed-updated', t(ENDPOINT_NAME[kind])),
          log: r.log || undefined,
        });
      } else {
        const rows = await cliUpdateClient.inspect(false);
        if (Array.isArray(rows)) setInfos(rows);
      }
    } catch (e) {
      setKindError(kind, { title: e instanceof Error ? e.message : String(e) });
    } finally {
      markBusy(kind, false);
    }
  };

  const startCatalogInstall = async (kind: CliKind, scope: CliInstallScope = 'global') => {
    if (busyKinds.has(kind)) return;
    setKindError(kind, null);
    markBusy(kind, true);
    try {
      const plan = await cliUpdateClient.preview(kind, scope);
      if (plan.blockers.length > 0) {
        markBusy(kind, false);
        setInstallPlan(plan);
        setInstallPlanKind(kind);
        return;
      }
      await runCatalogInstall(kind, plan.scope);
    } catch (e) {
      markBusy(kind, false);
      setKindError(kind, { title: e instanceof Error ? e.message : String(e) });
    }
  };

  const infoOf = (b: CliKind): CliInstallInfo | undefined => infos?.find((x) => x.kind === b);

  const statusOf = (b: CliKind): { label: string; tone: Tone } | null => {
    const info = infoOf(b);
    if (!info) return null;
    if (!info.path) return { label: t('ui.mascot-theme.not-installed'), tone: 'off' };
    if (info.updateAvailable) return { label: t('ui.cli-monitor.update-available'), tone: 'warn' };
    return {
      label: info.version
        ? t('ui.chat-settings.installed', info.version)
        : t('ui.knowledge-local.installed'),
      tone: 'ok',
    };
  };

  const cardMetaByKind = useMemo(() => {
    const map = new Map<
      CliKind,
      {
        defaultSummary: string | null;
        profile: AgentAccountProfile;
        thirdPartyBrand: string | null;
        quotaEntry: UsageQuotaEntry | null;
        rank: number;
      }
    >();
    for (const b of CLIS) {
      const info = infos?.find((x) => x.kind === b);
      const accs = accountsByKind[b];
      const localAuth = localAuthByKind[b];
      const localLogin = Boolean(localLogins[b]);
      const quotaEntry = quotaByKind[b] ?? null;
      const hasConfigured = Boolean(
        gateway?.clients[b]?.models.main ||
        gateway?.clients[b]?.newTabSource ||
        localLogin ||
        localAuth?.state === 'official' ||
        localAuth?.loggedIn ||
        accs?.some((a) => a.loggedIn),
      );
      const defaultSummary =
        info?.path || hasConfigured
          ? formatCliDefaultSummary({
              kind: b,
              gateway,
              localAvailable: Boolean(
                localLogin || localAuth?.state === 'official' || localAuth?.loggedIn,
              ),
              accounts: accs,
            })
          : null;
      const profile = buildAgentAccountProfile({
        kind: b,
        gateway,
        accounts: accs,
        localLogin,
        localAuth,
        quotaEntry,
        defaultSummary,
      });
      const thirdPartyBrand = resolveThirdPartyBrand(b, gateway, defaultSummary);
      const rank = agentSortRank({
        hasAccount: profile.hasAccount,
        hasLiveQuota: profile.hasLiveQuota,
        hasDefault: Boolean(defaultSummary),
      });
      map.set(b, { defaultSummary, profile, thirdPartyBrand, quotaEntry, rank });
    }
    return map;
  }, [infos, accountsByKind, localAuthByKind, localLogins, quotaByKind, gateway]);

  const { installedClis, catalogClis } = useMemo(() => {
    if (!infos) {
      const ranked = sortInstalledAgents(orderedClis, (b) => cardMetaByKind.get(b)?.rank ?? 3);
      return { installedClis: ranked, catalogClis: [] as CliKind[] };
    }
    const inst: CliKind[] = [];
    const cat: CliKind[] = [];
    for (const b of orderedClis) {
      if (infos.find((x) => x.kind === b)?.path) inst.push(b);
      else cat.push(b);
    }
    return {
      installedClis: sortInstalledAgents(inst, (b) => cardMetaByKind.get(b)?.rank ?? 3),
      catalogClis: cat,
    };
  }, [infos, orderedClis, cardMetaByKind]);

  const q = query.trim().toLowerCase();
  const matchesQuery = (b: CliKind) => {
    if (!q) return true;
    const display = t(ENDPOINT_NAME[b]).toLowerCase();
    return display.includes(q) || b.toLowerCase().includes(q);
  };

  const filteredInstalled = useMemo(
    () => installedClis.filter(matchesQuery),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- matchesQuery 仅依赖 query，已在 q 中体现
    [installedClis, q],
  );
  const filteredCatalog = useMemo(
    () => catalogClis.filter(matchesQuery),
    // eslint-disable-next-line react-hooks/exhaustive-deps -- matchesQuery 仅依赖 query，已在 q 中体现
    [catalogClis, q],
  );

  const { accountInstalled, otherInstalled } = useMemo(() => {
    const acct: CliKind[] = [];
    const rest: CliKind[] = [];
    for (const b of filteredInstalled) {
      if (cardMetaByKind.get(b)?.profile.tier === 'account') acct.push(b);
      else rest.push(b);
    }
    return { accountInstalled: acct, otherInstalled: rest };
  }, [filteredInstalled, cardMetaByKind]);

  const showCatalog = q.length > 0 || installedClis.length === 0 || catalogExpanded;

  const renderAgentCard = (b: CliKind) => {
    const info = infoOf(b);
    const st = statusOf(b);
    const meta = cardMetaByKind.get(b);
    const hasUpdate = Boolean(info?.updateAvailable && info.updateSupported !== false);
    const isUpdating = busyKinds.has(b);
    const qCard = quotaCards[b];
    const quotaLoading = qCard?.phase === 'loading';
    return (
      <AgentCard
        key={b}
        kind={b}
        status={st}
        defaultSummary={meta?.defaultSummary ?? null}
        profile={
          meta?.profile ??
          buildAgentAccountProfile({
            kind: b,
            gateway,
            accounts: accountsByKind[b],
            localLogin: Boolean(localLogins[b]),
            localAuth: localAuthByKind[b],
            quotaEntry: quotaByKind[b] ?? null,
            defaultSummary: null,
          })
        }
        thirdPartyBrand={meta?.thirdPartyBrand ?? null}
        quotaEntry={meta?.quotaEntry ?? null}
        quotaEnabled={quotaEnabled}
        quotaLoading={quotaLoading}
        quotaNow={quotaNow}
        hasUpdate={hasUpdate}
        isUpdating={isUpdating}
        onOpen={() => openAgentModal(b)}
        onQuickUpdate={() => void startCatalogInstall(b)}
        onRefreshQuota={() => {
          if (isQuotaTool(b)) void refreshQuotaTool(b);
        }}
      />
    );
  };

  return (
    <div className={styles.page} data-testid="providers-page" data-endpoint={ep}>
      {!hideViewTabs && (
        <Tabs
          aria-label={t('ui.cli-monitor.coding-assistant-sections')}
          value={view}
          onChange={(v) => setEp(v === 'monitor' ? 'monitor' : 'nomi')}
          items={[
            {
              value: 'assistants',
              label: t('ui.providers-schedule.assistants'),
              testId: 'providers-view-assistants',
            },
            {
              value: 'monitor',
              label: t('ui.cli-monitor.monitor-sessions'),
              testId: 'providers-endpoint-monitor',
            },
          ]}
        />
      )}

      <div className={styles.body}>
        {view === 'monitor' ? (
          <div data-testid="providers-section-monitor">
            <CodingMonitor onOpenedTab={onOpenedTab} onOpenNotify={onOpenNotify} />
          </div>
        ) : !cliOk ? (
          <p className={styles.sub}>
            {t('ui.mascot-theme.coding-agent-harness-requires-the-desktop-app')}
          </p>
        ) : (
          <div className={styles.fullWidthLayout}>
            <div className={styles.toolbar} data-testid="providers-toolbar">
              <div className={styles.searchWrap}>
                <Icon icon={Search} size={14} className={styles.searchIcon} />
                <Input
                  size="sm"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  className={styles.searchInput}
                  placeholder={t('ui.models.search-agents-placeholder')}
                  aria-label={t('ui.models.search-agents-placeholder')}
                  data-testid="providers-search"
                />
                {query.length > 0 && (
                  <button
                    type="button"
                    className={styles.searchClear}
                    aria-label={t('ui.knowledge-local.clear')}
                    data-testid="providers-search-clear"
                    onClick={() => setQuery('')}
                  >
                    <Icon icon={ClearIcon} size={13} />
                  </button>
                )}
              </div>
              <div className={styles.toolbarActions}>
                <Button
                  size="sm"
                  variant="secondary"
                  data-testid="providers-open-env"
                  onClick={openEnvModal}
                >
                  <span
                    className={styles.envDot}
                    data-status={envBad ? 'warn' : 'ok'}
                    aria-hidden="true"
                  />
                  <Icon icon={Settings2} size={14} />
                  <span>{t('ui.cli-monitor.runtime-environment')}</span>
                  {envBad && (
                    <Badge tone="warning" data-testid="providers-env-alert-badge">
                      {t('ui.providers-schedule.runtime-needs-attention')}
                    </Badge>
                  )}
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={checkingAll || !cliUpdateClient.available()}
                  data-testid="providers-check-all"
                  onClick={() => void checkAllUpdates()}
                >
                  <Icon
                    icon={RefreshCw}
                    size={14}
                    className={checkingAll ? styles.spin : undefined}
                  />
                  <span>
                    {checkingAll ? t('ui.cli-monitor.checking') : t('ui.models.check-all-updates')}
                  </span>
                </Button>
              </div>
            </div>

            {envBad && (
              <Notice tone="warning" data-testid="providers-runtime-warning">
                {t('ui.providers-schedule.runtime-problem-notice')}{' '}
                <Button size="sm" variant="ghost" onClick={openEnvModal}>
                  {t('ui.providers-schedule.open-general')}
                </Button>
              </Notice>
            )}

            {Object.entries(installErrors).map(([errKind, err]) =>
              err ? (
                <Notice
                  key={errKind}
                  tone="danger"
                  data-testid="providers-install-error"
                  data-kind={errKind}
                >
                  <div className={styles.installErrorBody}>
                    <div className={styles.installErrorHead}>
                      <span>{err.title}</span>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => setKindError(errKind as CliKind, null)}
                      >
                        {t('ui.cli-monitor.dismiss')}
                      </Button>
                    </div>
                    {err.log && <pre className={styles.logBox}>{err.log}</pre>}
                  </div>
                </Notice>
              ) : null,
            )}

            {filteredInstalled.length > 0 && (
              <section className={styles.groupSection} data-testid="providers-installed-list">
                <header className={styles.groupHead}>
                  <span className={styles.groupTitle}>{t('ui.knowledge-local.installed')}</span>
                  <span className={styles.groupCount}>{filteredInstalled.length}</span>
                </header>
                {accountInstalled.length > 0 && (
                  <div className={styles.accountCardGrid} data-testid="providers-account-grid">
                    {accountInstalled.map(renderAgentCard)}
                  </div>
                )}
                {otherInstalled.length > 0 && (
                  <div className={styles.agentCardGrid}>{otherInstalled.map(renderAgentCard)}</div>
                )}
              </section>
            )}

            {filteredCatalog.length > 0 && (
              <section className={styles.groupSection} data-testid="providers-catalog">
                <header className={styles.groupHead}>
                  <span className={styles.groupTitle}>
                    {t('ui.models.installable-catalog-count', String(filteredCatalog.length))}
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    data-testid="providers-catalog-toggle"
                    onClick={() => setCatalogExpanded((v) => !v)}
                  >
                    <Icon icon={showCatalog ? ChevronDown : ChevronRight} size={14} />
                    <span>
                      {showCatalog ? t('ui.knowledge-local.collapse') : t('ui.models.expand-group')}
                    </span>
                  </Button>
                </header>
                {showCatalog && (
                  <div className={styles.catalogGrid}>
                    {filteredCatalog.map((b) => {
                      const info = infoOf(b);
                      const st = statusOf(b);
                      const isInstalling = busyKinds.has(b);
                      const supportsOneClick = info?.updateSupported !== false;
                      return (
                        <div
                          key={b}
                          className={styles.catalogCard}
                          data-testid={`providers-catalog-item-${b}`}
                        >
                          <button
                            type="button"
                            className={styles.catalogCardMain}
                            data-testid={`providers-endpoint-${b}`}
                            onClick={() => openAgentModal(b)}
                          >
                            <span className={styles.agentIconBox} aria-hidden="true">
                              <EndpointIcon backend={b} size={20} decorative />
                            </span>
                            <span className={styles.catalogCardInfo}>
                              <span className={styles.catalogCardName}>{t(ENDPOINT_NAME[b])}</span>
                              {st && (
                                <span
                                  className={styles.catalogCardSub}
                                  data-testid={`providers-endpoint-status-${b}`}
                                >
                                  {st.label}
                                </span>
                              )}
                            </span>
                          </button>
                          {supportsOneClick ? (
                            <Button
                              size="sm"
                              variant="primary"
                              disabled={isInstalling}
                              data-testid={`providers-install-${b}`}
                              onClick={() => void startCatalogInstall(b)}
                            >
                              {isInstalling
                                ? t('ui.foundation.getting-started-installing')
                                : t('ui.models.install')}
                            </Button>
                          ) : (
                            <Button size="sm" variant="secondary" onClick={() => openAgentModal(b)}>
                              {t('ui.models.configure-action')}
                            </Button>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </section>
            )}

            {filteredInstalled.length === 0 && filteredCatalog.length === 0 && (
              <div className={styles.emptySearch} data-testid="providers-search-empty">
                <p className={styles.sub}>{t('ui.models.no-matching-agents')}</p>
                {q && (
                  <Button size="sm" variant="ghost" onClick={() => setQuery('')}>
                    {t('ui.knowledge-local.clear')}
                  </Button>
                )}
              </div>
            )}
          </div>
        )}
      </div>

      <AgentConfigModal kind={activeAgent} onClose={closeAgentModal} onOpenModels={onOpenModels} />
      <RuntimeEnvModal open={envModalOpen} onClose={closeEnvModal} env={runtime} />
      <ModalHostContext.Provider value={null}>
        <CliPlanDialog
          plan={installPlan}
          name={installPlanKind ? t(ENDPOINT_NAME[installPlanKind]) : ''}
          testKind={installPlanKind ?? ''}
          onClose={() => {
            setInstallPlan(null);
            setInstallPlanKind(null);
          }}
          onConfirm={() =>
            installPlan &&
            installPlanKind &&
            void runCatalogInstall(installPlanKind, installPlan.scope)
          }
          onUserScope={() => installPlanKind && void startCatalogInstall(installPlanKind, 'user')}
        />
      </ModalHostContext.Provider>
    </div>
  );
};
