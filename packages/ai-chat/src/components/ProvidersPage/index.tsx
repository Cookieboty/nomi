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
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState } from 'react';

import { useProviderEndpoint } from '../../hooks/useProviderEndpoint';
import {
  cliAccountClient,
  type AccountKind,
  type CliAccount,
} from '../../services/cliAccountClient';
import { useLocalLogins } from '../../services/cliLauncherClient';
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
import { CONVERSATION_BACKENDS } from '../../types/chat';
import { hasOfficialAccount, localOnly, thirdPartyOnly } from '../../utils/cliCaps';
import { ENDPOINT_NAME } from '../../utils/endpointBadge';
import { CodingMonitor } from '../CodingMonitor';
import { EndpointIcon } from '../EndpointIcon';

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
type Tone = 'ok' | 'warn' | 'off' | 'plain';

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
  const [installingKind, setInstallingKind] = useState<CliKind | null>(null);
  const [installError, setInstallError] = useState<{ title: string; log?: string } | null>(null);

  const runtime = useCliEnvironment();
  const envBad = envHasProblem(runtime.env);
  const gateway = useGatewayState();
  const localLogins = useLocalLogins();
  const [accountsByKind, setAccountsByKind] = useState<Partial<Record<CliKind, CliAccount[]>>>({});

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

  const activeAgent: CliKind | null = isCliKind(ep) ? ep : localModalCli;
  const envModalOpen = ep === 'general' || localEnvOpen;

  const openAgentModal = (k: CliKind) => {
    setLocalModalCli(k);
    if (isCliKind(ep) && ep !== k) setEp('nomi');
  };

  const closeAgentModal = () => {
    setLocalModalCli(null);
    if (isCliKind(ep)) setEp('nomi');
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
    const off = cliUpdateClient.onEvent((e) => {
      if (isInspectUpdated(e)) {
        if (Array.isArray(e.rows)) setInfos(e.rows);
        else void refresh();
        return;
      }
      if (e.phase === 'done' || e.phase === 'error') void refresh();
    });
    return () => {
      alive = false;
      off();
    };
  }, []);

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
    setInstallingKind(kind);
    setInstallPlan(null);
    setInstallPlanKind(null);
    setInstallError(null);
    try {
      const r = await cliUpdateClient.run(kind, scope);
      if (!r.ok) {
        setInstallError({
          title:
            r.note || t('ui.cli-monitor.could-not-be-installed-updated', t(ENDPOINT_NAME[kind])),
          log: r.log || undefined,
        });
      } else {
        const rows = await cliUpdateClient.inspect(false);
        if (Array.isArray(rows)) setInfos(rows);
      }
    } catch (e) {
      setInstallError({ title: e instanceof Error ? e.message : String(e) });
    } finally {
      setInstallingKind(null);
    }
  };

  const startCatalogInstall = async (kind: CliKind, scope: CliInstallScope = 'global') => {
    setInstallError(null);
    try {
      const plan = await cliUpdateClient.preview(kind, scope);
      if (plan.blockers.length > 0) {
        setInstallPlan(plan);
        setInstallPlanKind(kind);
        return;
      }
      await runCatalogInstall(kind, plan.scope);
    } catch (e) {
      setInstallError({ title: e instanceof Error ? e.message : String(e) });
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

  const defaultSummaryOf = (b: CliKind): string | null => {
    const info = infoOf(b);
    const accs = accountsByKind[b];
    const hasConfigured = Boolean(
      gateway?.clients[b]?.models.main ||
      gateway?.clients[b]?.newTabSource ||
      localLogins[b] ||
      accs?.some((a) => a.loggedIn),
    );
    if (!info?.path && !hasConfigured) return null;
    return formatCliDefaultSummary({
      kind: b,
      gateway,
      localAvailable: Boolean(localLogins[b]),
      accounts: accs,
    });
  };

  const q = query.trim().toLowerCase();
  const matchesQuery = (b: CliKind) => {
    if (!q) return true;
    const display = t(ENDPOINT_NAME[b]).toLowerCase();
    return display.includes(q) || b.toLowerCase().includes(q);
  };

  const { installedClis, catalogClis } = useMemo(() => {
    if (!infos) {
      return { installedClis: orderedClis, catalogClis: [] as CliKind[] };
    }
    const inst: CliKind[] = [];
    const cat: CliKind[] = [];
    for (const b of orderedClis) {
      if (infos.find((x) => x.kind === b)?.path) inst.push(b);
      else cat.push(b);
    }
    return { installedClis: inst, catalogClis: cat };
  }, [infos, orderedClis]);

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

  const showCatalog = q.length > 0 || installedClis.length === 0 || catalogExpanded;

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
                <Input
                  size="sm"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t('ui.models.search-agents-placeholder')}
                  aria-label={t('ui.models.search-agents-placeholder')}
                  data-testid="providers-search"
                />
              </div>
              <div className={styles.toolbarActions}>
                <Button
                  size="sm"
                  variant="secondary"
                  data-testid="providers-open-env"
                  onClick={openEnvModal}
                >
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

            {installError && (
              <Notice tone="danger" data-testid="providers-install-error">
                <div className={styles.installErrorBody}>
                  <div className={styles.installErrorHead}>
                    <span>{installError.title}</span>
                    <Button size="sm" variant="ghost" onClick={() => setInstallError(null)}>
                      {t('ui.cli-monitor.dismiss')}
                    </Button>
                  </div>
                  {installError.log && <pre className={styles.logBox}>{installError.log}</pre>}
                </div>
              </Notice>
            )}

            {filteredInstalled.length > 0 && (
              <section className={styles.groupSection} data-testid="providers-installed-list">
                <header className={styles.groupHead}>
                  <span className={styles.groupTitle}>{t('ui.knowledge-local.installed')}</span>
                  <span className={styles.groupCount}>{filteredInstalled.length}</span>
                </header>
                <div className={styles.agentCardGrid}>
                  {filteredInstalled.map((b) => {
                    const info = infoOf(b);
                    const st = statusOf(b);
                    const defaultSummary = defaultSummaryOf(b);
                    const hasUpdate = Boolean(
                      info?.updateAvailable && info.updateSupported !== false,
                    );
                    const isUpdating = installingKind === b;
                    return (
                      <div
                        key={b}
                        className={styles.agentCard}
                        data-update={hasUpdate ? '1' : undefined}
                        data-testid={`providers-row-${b}`}
                      >
                        <button
                          type="button"
                          className={styles.agentCardMain}
                          data-testid={`providers-endpoint-${b}`}
                          onClick={() => openAgentModal(b)}
                        >
                          <div className={styles.agentCardHead}>
                            <span className={styles.agentIconBox} aria-hidden="true">
                              <EndpointIcon backend={b} size={20} decorative />
                            </span>
                            <span className={styles.agentCardMeta}>
                              <span className={styles.agentCardName}>{t(ENDPOINT_NAME[b])}</span>
                              {st && (
                                <span
                                  className={styles.pickStatus}
                                  data-tone={st.tone}
                                  data-testid={`providers-endpoint-status-${b}`}
                                >
                                  {st.label}
                                </span>
                              )}
                            </span>
                            {!hasUpdate && (
                              <Icon
                                icon={ChevronRight}
                                size={15}
                                className={styles.agentCardArrow}
                              />
                            )}
                          </div>
                          <div className={styles.agentCardFoot}>
                            <span
                              className={styles.agentDefaultSlot}
                              data-unset={defaultSummary ? undefined : '1'}
                              data-testid={
                                defaultSummary
                                  ? `providers-endpoint-default-${b}`
                                  : `providers-endpoint-unset-${b}`
                              }
                            >
                              {defaultSummary ?? t('ui.cli-monitor.not-set')}
                            </span>
                          </div>
                        </button>
                        {hasUpdate && (
                          <div className={styles.agentCardAction}>
                            <Button
                              size="sm"
                              variant="primary"
                              disabled={isUpdating}
                              data-testid={`providers-quick-update-${b}`}
                              onClick={() => void startCatalogInstall(b)}
                            >
                              {isUpdating
                                ? t('ui.cli-monitor.working')
                                : t('ui.provider-link.update')}
                            </Button>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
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
                      const isInstalling = installingKind === b;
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
