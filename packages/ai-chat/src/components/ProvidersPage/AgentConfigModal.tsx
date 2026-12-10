/**
 * 单焦点 Agent 配置弹窗：从 Agents 主列表点击某行后打开。
 * - 头部：品牌图标 + 名称 + 版本/路径/更新 + 「⋯」菜单（检查更新 / 自定义启动命令 / 复制路径 / 重装）
 * - 多源 CLI：顶部三选一模式卡（第三方模型 / 官方账号 / 本机终端），下方仅呈现激活模式的单焦点面板；
 *   第三方区域严格遵循「先选供应商胶囊 → 再展示仅限该供应商的模型选择器与折叠高级档位」。
 * - `thirdPartyOnly`（如 Gemini / dsh）：省略三选一模式卡，直接渲染第三方两步面板。
 * - `localOnly`（如 Antigravity）：直接渲染 CliLocalAuthCard 本机官方登录与额度面板。
 */
import {
  Badge,
  BrandIcon,
  Button,
  Icon,
  IconButton,
  Modal,
  ModalHostContext,
  ModelPicker,
  Notice,
  t,
  type PickerProvider,
} from '@nomi-ai/ui';
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconCloud as Cloud,
  IconDots as MoreHorizontal,
  IconTerminal2 as Terminal,
  IconUserCircle as UserRound,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { usePrismRim } from '../../hooks/usePrismRim';
import { isQuotaTool } from '../../hooks/useToolQuota';
import {
  accountDisplayLabel,
  cliAccountClient,
  type AccountKind,
  type CliAccount,
} from '../../services/cliAccountClient';
import {
  cliLauncherClient,
  launcherManagesLogin,
  supportsCustomLauncher,
  useHasLocalLogin,
} from '../../services/cliLauncherClient';
import { codingProviders, providerOfRef, type CliKind } from '../../services/cliSource';
import { gatewayClient, type ClientModels } from '../../services/gatewayClient';
import { pickerProviders, useGatewayState } from '../../services/nomiModel';
import { hasOfficialAccount, hasThirdParty, localOnly, thirdPartyOnly } from '../../utils/cliCaps';
import { ENDPOINT_NAME } from '../../utils/endpointBadge';
import { ENDPOINT_COLOR, EndpointIcon } from '../EndpointIcon';

import modalStyles from './AgentModal.module.css';
import { CliLauncherModal } from './CliLauncherCard';
import { CliLocalAuthCard } from './CliLocalAuthCard';
import { CliVersionFeedback, useCliVersion } from './CliVersionCard';
import styles from './index.module.css';
import { InlineAccountQuota } from './InlineAccountQuota';
import { OfficialAccounts } from './OfficialAccounts';

const UNSET = 'unset';
const FOLLOW = 'follow';
const NOT_SET = [{ value: UNSET, label: 'ui.cli-monitor.not-set' }];
const FOLLOW_MAIN = [{ value: FOLLOW, label: 'ui.models.follow-main-model' }];

type SourceMode = 'thirdParty' | 'official' | 'local';
type TierId = keyof NonNullable<ClientModels['tiers']>;
type ModelsPatch = Partial<Omit<Record<keyof ClientModels, string | null>, 'tiers'>> & {
  tiers?: Partial<Record<TierId, string | null>>;
};
type CliAssignPatch = {
  models?: ModelsPatch;
  newTabSource?: SourceMode;
  newTabAccountId?: string | null;
};

const isAccountKind = (k: CliKind): k is AccountKind => !thirdPartyOnly(k);

const CLAUDE_TIERS: ReadonlyArray<{ id: TierId; label: string }> = [
  { id: 'opus', label: 'ui.models.opus-tier' },
  { id: 'sonnet', label: 'ui.models.sonnet-tier' },
  { id: 'haiku', label: 'ui.models.haiku-tier-background-tasks' },
  { id: 'fable', label: 'ui.models.fable-tier' },
];

const AgentConfigContent: React.FC<{
  kind: CliKind;
  onOpenModels?: () => void;
}> = ({ kind, onOpenModels }) => {
  const gateway = useGatewayState();
  const versionCtrl = useCliVersion(kind);
  const {
    name,
    info,
    state,
    loaded,
    checking,
    running,
    canCustomLauncher,
    customCommandActive,
    hasNpm,
    statusText,
    statusTone,
    actionLabel,
    load,
    start,
  } = versionCtrl;

  const isLocalOnly = localOnly(kind);
  const supportsOfficial = hasOfficialAccount(kind);
  const supportsTp = hasThirdParty(kind);
  const supportsLocal = supportsOfficial && supportsCustomLauncher(kind);
  const hasLocal = useHasLocalLogin(supportsLocal ? kind : null);

  const [accounts, setAccounts] = useState<CliAccount[]>([]);
  const [focusedProviderId, setFocusedProviderId] = useState<string | null>(null);
  const [modeOverride, setModeOverride] = useState<SourceMode | null>(null);
  const [tiersOpen, setTiersOpen] = useState(false);
  const [saveErr, setSaveErr] = useState<string | null>(null);
  const [launcherOpen, setLauncherOpen] = useState(false);
  const [moreMenuOpen, setMoreMenuOpen] = useState(false);
  const [copiedPath, setCopiedPath] = useState(false);
  const {
    ref: wellRef,
    onPointerMove: handleWellMove,
    onPointerLeave: handleWellLeave,
  } = usePrismRim<HTMLDivElement>();
  const moreWrapRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!supportsOfficial || isLocalOnly) return;
    let alive = true;
    const syncAccounts = () =>
      void cliAccountClient
        .list(kind)
        .then((list) => alive && setAccounts(list))
        .catch(() => undefined);
    syncAccounts();
    const off = cliAccountClient.onChanged(syncAccounts);
    return () => {
      alive = false;
      off();
    };
  }, [kind, supportsOfficial, isLocalOnly]);

  useEffect(() => {
    if (!moreMenuOpen) return;
    const onDown = (e: MouseEvent) => {
      if (moreWrapRef.current && !moreWrapRef.current.contains(e.target as Node)) {
        setMoreMenuOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setMoreMenuOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [moreMenuOpen]);

  const client = gateway?.clients[kind];
  const m = client?.models ?? {};
  const mainProviderId = providerOfRef(m.main);
  // eslint-disable-next-line nomi/no-cli-literal -- 各档模型（opus / sonnet / haiku / fable / subagent）是 Claude Code 独有的配置
  const claude = kind === 'claude';

  const activeNewTabSource: SourceMode = !supportsOfficial
    ? 'thirdParty'
    : (client?.newTabSource ?? (launcherManagesLogin(kind) ? 'local' : 'official'));
  const displayMode: SourceMode = thirdPartyOnly(kind)
    ? 'thirdParty'
    : (modeOverride ?? activeNewTabSource);

  const tpProviders = useMemo<PickerProvider[]>(() => {
    const raw = gateway?.providers ?? [];
    const codingIds = new Set(codingProviders(gateway).map((p) => p.id));
    return pickerProviders(raw)
      .filter((p) => codingIds.has(p.id))
      .map((p) => ({
        ...p,
        models: p.models.filter((item) => item.toolCalling !== false),
      }))
      .filter((p) => p.models.length > 0);
  }, [gateway]);

  const activeTpProvider = useMemo<PickerProvider | null>(() => {
    if (focusedProviderId) {
      const hit = tpProviders.find((p) => p.id === focusedProviderId);
      if (hit) return hit;
    }
    if (mainProviderId) {
      const hit = tpProviders.find((p) => p.id === mainProviderId);
      if (hit) return hit;
    }
    if (tpProviders.length === 1) return tpProviders[0] ?? null;
    return null;
  }, [focusedProviderId, mainProviderId, tpProviders]);

  const assign = (patch: CliAssignPatch) => {
    setSaveErr(null);
    gatewayClient
      .setAssignment(kind, patch as Parameters<typeof gatewayClient.setAssignment>[1])
      .catch((e: unknown) => setSaveErr(e instanceof Error ? e.message : String(e)));
  };

  const setMain = (v: string) => {
    if (v !== UNSET) {
      assign(
        thirdPartyOnly(kind) || displayMode === 'thirdParty'
          ? { models: { main: v }, newTabSource: 'thirdParty', newTabAccountId: null }
          : { models: { main: v } },
      );
      return;
    }
    assign({
      models: { main: null },
      ...(activeNewTabSource === 'thirdParty' && supportsOfficial
        ? { newTabSource: 'official' }
        : {}),
    });
  };

  const handleSelectThirdPartyProvider = (providerId: string) => {
    setFocusedProviderId(providerId);
  };

  const switchMode = (mode: SourceMode) => {
    setModeOverride(mode);
    if (mode === 'local') {
      assign({ newTabSource: 'local', newTabAccountId: null });
    } else if (mode === 'official') {
      assign({ newTabSource: 'official', newTabAccountId: null });
    } else if (m.main) {
      assign({ newTabSource: 'thirdParty', newTabAccountId: null });
    }
  };

  const tierValue = (id: TierId) => m.tiers?.[id] ?? (id === 'haiku' ? m.small : undefined);
  const setTier = (id: TierId, v: string) =>
    assign({
      models: {
        tiers: { ...m.tiers, [id]: v === FOLLOW ? null : v },
        ...(id === 'haiku' && m.small ? { small: null } : {}),
      },
    });

  const activeMainForFocused =
    activeTpProvider &&
    mainProviderId === activeTpProvider.id &&
    activeTpProvider.models.some(
      (item) => `${activeTpProvider.id}/${item.id}` === m.main || item.id === m.main,
    )
      ? (m.main ?? UNSET)
      : UNSET;

  const mainSummary = useMemo(() => {
    if (!m.main || !mainProviderId) return t('ui.cli-monitor.not-set');
    const p = tpProviders.find((item) => item.id === mainProviderId);
    const model = p?.models.find((item) => `${p.id}/${item.id}` === m.main || item.id === m.main);
    if (p && model) return `${p.name} · ${model.label ?? model.id}`;
    return t('ui.cli-monitor.not-set');
  }, [m.main, mainProviderId, tpProviders]);

  const officialSummary = useMemo(() => {
    const active = accounts.find((a) => a.active && a.loggedIn) ?? accounts.find((a) => a.loggedIn);
    if (active) return accountDisplayLabel(active);
    if (accounts.length > 0) return t('ui.models.accounts-count', String(accounts.length));
    return t('ui.providers-schedule.no-official-accounts-yet');
  }, [accounts]);

  const needsProminentAction =
    loaded && info?.updateSupported !== false && (state === 'missing' || state === 'outdated');

  const thirdPartyPanel = supportsTp && (
    <section className={modalStyles.focusPane} data-testid={`cli-third-party-${kind}`}>
      {tpProviders.length === 0 ? (
        <div className={modalStyles.tpEmptyWell}>
          <p className={modalStyles.sub}>{t('ui.models.configure-a-provider-first')}</p>
          {onOpenModels && (
            <Button
              size="sm"
              variant="secondary"
              onClick={onOpenModels}
              data-testid="cli-open-models"
            >
              {t('ui.models.add-third-party-provider')}
            </Button>
          )}
        </div>
      ) : (
        <>
          <div className={modalStyles.tpChipGrid} data-testid={`cli-tp-providers-${kind}`}>
            {tpProviders.map((p) => {
              const focused = activeTpProvider?.id === p.id;
              return (
                <button
                  key={p.id}
                  type="button"
                  className={`${modalStyles.tpChip} ${focused ? modalStyles.tpChipActive : ''}`}
                  aria-pressed={focused}
                  data-testid={`cli-tp-provider-${kind}-${p.id}`}
                  onClick={() => handleSelectThirdPartyProvider(p.id)}
                >
                  <BrandIcon brand={p.brand} name={p.name} size={16} inline />
                  <span className={modalStyles.tpProviderName}>{p.name}</span>
                  <span className={modalStyles.tpProviderCount}>
                    {t('ui.models.runner-picker-provider-models-count', String(p.models.length))}
                  </span>
                  {focused && <Icon icon={Check} size={14} />}
                </button>
              );
            })}
          </div>

          {activeTpProvider ? (
            <div className={modalStyles.tpScopedWell} data-testid={`cli-tp-models-panel-${kind}`}>
              <div className={modalStyles.tpScopedHead}>
                <span className={modalStyles.tpScopedTitle}>
                  <BrandIcon
                    brand={activeTpProvider.brand}
                    name={activeTpProvider.name}
                    size={15}
                    inline
                  />
                  {t('ui.models.active-provider-models-label', activeTpProvider.name)}
                </span>
                <div className={styles.tpMainCtrl}>
                  <ModelPicker
                    key={activeTpProvider.id}
                    providers={[activeTpProvider]}
                    modelOnly
                    purpose="coding"
                    size="sm"
                    browse
                    className={styles.tpPicker}
                    extraOptions={NOT_SET}
                    value={activeMainForFocused}
                    onChange={setMain}
                    aria-label={t('ui.models.third-party-model', name)}
                    data-testid={`cli-main-${kind}`}
                  />
                  <IconButton
                    size="sm"
                    aria-expanded={tiersOpen}
                    label={`${name} · ${claude ? t('ui.models.per-tier-models') : t('ui.voice-mascot.more')}`}
                    data-testid={claude ? 'cli-tiers-toggle' : `cli-more-${kind}`}
                    onClick={() => setTiersOpen((v) => !v)}
                    icon={<Icon icon={tiersOpen ? ChevronDown : ChevronRight} size={14} />}
                  />
                </div>
              </div>

              {!m.main && !thirdPartyOnly(kind) && (
                <p className={modalStyles.sub}>
                  {t('ui.models.select-model-to-enable-third-party')}
                </p>
              )}

              {tiersOpen && (
                <div className={styles.cliTiers} data-testid={`cli-tiers-panel-${kind}`}>
                  {claude &&
                    CLAUDE_TIERS.map((tier) => (
                      <div className={styles.tierField} key={tier.id}>
                        <span className={styles.tierLabel}>{t(tier.label)}</span>
                        <ModelPicker
                          providers={[activeTpProvider]}
                          modelOnly
                          purpose="coding"
                          size="sm"
                          browse
                          className={styles.tpPicker}
                          extraOptions={FOLLOW_MAIN}
                          value={tierValue(tier.id) ?? FOLLOW}
                          onChange={(v) => setTier(tier.id, v)}
                          aria-label={t('ui.models.claude-code', t(tier.label))}
                          data-testid={`cli-tier-${tier.id}`}
                        />
                      </div>
                    ))}
                  {claude && (
                    <div className={styles.tierField}>
                      <span className={styles.tierLabel}>{t('ui.usage-tools.subagent')}</span>
                      <ModelPicker
                        providers={[activeTpProvider]}
                        modelOnly
                        purpose="coding"
                        size="sm"
                        browse
                        className={styles.tpPicker}
                        extraOptions={FOLLOW_MAIN}
                        value={m.subagent ?? FOLLOW}
                        onChange={(v) => assign({ models: { subagent: v === FOLLOW ? null : v } })}
                        aria-label={t('ui.models.claude-code-subagent-model')}
                        data-testid="cli-subagent"
                      />
                    </div>
                  )}
                  <div className={styles.tierField}>
                    <span className={styles.tierLabel}>{t('ui.usage-tools.helper-model')}</span>
                    <ModelPicker
                      providers={[activeTpProvider]}
                      modelOnly
                      purpose="coding"
                      size="sm"
                      browse
                      className={styles.tpPicker}
                      extraOptions={FOLLOW_MAIN}
                      value={m.summary ?? FOLLOW}
                      onChange={(v) => assign({ models: { summary: v === FOLLOW ? null : v } })}
                      aria-label={t('ui.models.helper-model-titles-summaries-etc', name)}
                      data-testid={`cli-helper-${kind}`}
                    />
                  </div>
                </div>
              )}
            </div>
          ) : (
            <p className={modalStyles.sub} data-testid={`cli-tp-choose-hint-${kind}`}>
              {t('ui.models.runner-picker-choose-provider')}
            </p>
          )}
        </>
      )}
      {onOpenModels && tpProviders.length > 0 && (
        <div className={modalStyles.tpFooterLink}>
          <Button size="sm" variant="ghost" onClick={onOpenModels} data-testid="cli-open-models">
            {t('ui.models.manage-providers')}
          </Button>
        </div>
      )}
    </section>
  );

  return (
    <div
      className={modalStyles.body}
      style={{ '--agent-brand': ENDPOINT_COLOR[kind] } as React.CSSProperties}
    >
      <header className={modalStyles.hero} data-testid={`agent-modal-hero-${kind}`}>
        <div className={modalStyles.heroMain}>
          <span className={modalStyles.heroIconTile} aria-hidden="true">
            <EndpointIcon backend={kind} size={24} decorative />
          </span>
          <div className={modalStyles.heroMeta}>
            <div className={modalStyles.heroTitle}>
              <span
                className={modalStyles.heroVersion}
                data-testid={`cli-version-installed-${kind}`}
              >
                {info?.version ?? '—'}
              </span>
              {info?.latest && info.latest !== info.version && (
                <span className={modalStyles.verLatest}>
                  {'-> '}
                  <span data-testid={`cli-version-latest-${kind}`}>{info.latest}</span>
                </span>
              )}
              <Badge tone={statusTone} data-testid={`cli-version-state-${kind}`} data-state={state}>
                {statusText}
              </Badge>
              {customCommandActive && (
                <Badge tone="accent" data-testid={`cli-launcher-custom-badge-${kind}`}>
                  {t('ui.providers-schedule.custom')}
                </Badge>
              )}
            </div>
            {info?.path && (
              <span className={modalStyles.heroPath} title={info.path}>
                {info.path}
              </span>
            )}
          </div>
        </div>
        <div className={modalStyles.heroActions}>
          {needsProminentAction && (
            <Button
              size="sm"
              variant="primary"
              disabled={checking || running || !info}
              data-testid={`cli-version-action-${kind}`}
              onClick={() => void start()}
            >
              {running ? t('ui.cli-monitor.working') : actionLabel}
            </Button>
          )}
          <div className={modalStyles.menuAnchor} ref={moreWrapRef}>
            <Button
              size="sm"
              variant="ghost"
              aria-label={t('ui.cli-monitor.more-actions')}
              aria-expanded={moreMenuOpen}
              data-testid={`agent-modal-more-${kind}`}
              onClick={() => setMoreMenuOpen((v) => !v)}
            >
              <Icon icon={MoreHorizontal} size={14} />
            </Button>
            {moreMenuOpen && (
              <div className={modalStyles.glassMenu} role="menu">
                <button
                  type="button"
                  role="menuitem"
                  className={modalStyles.glassMenuItem}
                  disabled={checking || running}
                  data-testid={`cli-version-check-${kind}`}
                  onClick={() => {
                    setMoreMenuOpen(false);
                    void load(true);
                  }}
                >
                  {checking ? t('ui.cli-monitor.checking') : t('ui.mascot-theme.check-for-updates')}
                </button>
                {canCustomLauncher && (
                  <button
                    type="button"
                    role="menuitem"
                    className={modalStyles.glassMenuItem}
                    data-testid={`cli-launcher-open-${kind}`}
                    onClick={() => {
                      setMoreMenuOpen(false);
                      setLauncherOpen(true);
                    }}
                  >
                    {t('ui.chat-settings.cli-launcher-command')}
                  </button>
                )}
                {info?.path && (
                  <button
                    type="button"
                    role="menuitem"
                    className={modalStyles.glassMenuItem}
                    data-testid={`agent-copy-path-${kind}`}
                    onClick={() => {
                      void navigator.clipboard?.writeText(info.path!).then(() => {
                        setCopiedPath(true);
                        window.setTimeout(() => setCopiedPath(false), 1800);
                      });
                      setMoreMenuOpen(false);
                    }}
                  >
                    {copiedPath ? t('ui.usage-tools.copied') : t('ui.models.copy-binary-path')}
                  </button>
                )}
                {loaded && info?.updateSupported !== false && !needsProminentAction && (
                  <button
                    type="button"
                    role="menuitem"
                    className={modalStyles.glassMenuItem}
                    disabled={checking || running || !info}
                    data-testid={`cli-version-action-${kind}`}
                    onClick={() => {
                      setMoreMenuOpen(false);
                      void start();
                    }}
                  >
                    {running
                      ? t('ui.cli-monitor.working')
                      : hasNpm
                        ? t('ui.cli-monitor.reinstall-latest')
                        : t('ui.provider-link.update')}
                  </button>
                )}
              </div>
            )}
          </div>
        </div>
      </header>

      <CliVersionFeedback ctrl={versionCtrl} />
      {saveErr && (
        <Notice tone="danger" role="alert">
          {saveErr}
        </Notice>
      )}

      {isLocalOnly ? (
        <CliLocalAuthCard kind={kind} />
      ) : thirdPartyOnly(kind) ? (
        thirdPartyPanel
      ) : (
        <div className={modalStyles.sourceWrap} data-testid={`cli-sources-card-${kind}`}>
          <div className={modalStyles.sourceHead}>
            <span className={modalStyles.sourceLabel}>{t('ui.models.new-sessions-use')}</span>
          </div>
          <div
            ref={wellRef}
            className={modalStyles.modeWell}
            onPointerMove={handleWellMove}
            onPointerLeave={handleWellLeave}
          >
            <div
              className={modalStyles.modeGrid}
              role="radiogroup"
              aria-label={t('ui.models.access-sources-and-default')}
            >
              <button
                type="button"
                role="radio"
                aria-checked={displayMode === 'thirdParty'}
                data-default={activeNewTabSource === 'thirdParty' ? '1' : undefined}
                className={`${modalStyles.modeKeycap} ${displayMode === 'thirdParty' ? modalStyles.modeKeycapActive : ''}`}
                data-testid={`cli-mode-thirdParty-${kind}`}
                onClick={() => switchMode('thirdParty')}
              >
                <div className={modalStyles.modeTop}>
                  <span className={modalStyles.modeIconTile} aria-hidden="true">
                    <Icon icon={Cloud} size={14} />
                  </span>
                  <span className={modalStyles.modeTitle}>{t('ui.models.third-party-models')}</span>
                  {activeNewTabSource === 'thirdParty' && (
                    <span className={modalStyles.modeCheck} aria-hidden="true">
                      <Icon icon={Check} size={10} />
                    </span>
                  )}
                </div>
                <span className={modalStyles.modeSub}>{mainSummary}</span>
              </button>

              <button
                type="button"
                role="radio"
                aria-checked={displayMode === 'official'}
                data-default={activeNewTabSource === 'official' ? '1' : undefined}
                className={`${modalStyles.modeKeycap} ${displayMode === 'official' ? modalStyles.modeKeycapActive : ''}`}
                data-testid={`cli-mode-official-${kind}`}
                onClick={() => switchMode('official')}
              >
                <div className={modalStyles.modeTop}>
                  <span className={modalStyles.modeIconTile} aria-hidden="true">
                    <Icon icon={UserRound} size={14} />
                  </span>
                  <span className={modalStyles.modeTitle}>
                    {t('ui.chat-settings.official-accounts')}
                  </span>
                  {activeNewTabSource === 'official' && (
                    <span className={modalStyles.modeCheck} aria-hidden="true">
                      <Icon icon={Check} size={10} />
                    </span>
                  )}
                </div>
                <span className={modalStyles.modeSub}>{officialSummary}</span>
              </button>

              <button
                type="button"
                role="radio"
                aria-checked={displayMode === 'local'}
                data-default={activeNewTabSource === 'local' ? '1' : undefined}
                className={`${modalStyles.modeKeycap} ${displayMode === 'local' ? modalStyles.modeKeycapActive : ''}`}
                data-testid={`cli-mode-local-${kind}`}
                onClick={() => switchMode('local')}
              >
                <div className={modalStyles.modeTop}>
                  <span className={modalStyles.modeIconTile} aria-hidden="true">
                    <Icon icon={Terminal} size={14} />
                  </span>
                  <span className={modalStyles.modeTitle}>
                    {t('ui.models.local-terminal-source')}
                  </span>
                  {activeNewTabSource === 'local' && (
                    <span className={modalStyles.modeCheck} aria-hidden="true">
                      <Icon icon={Check} size={10} />
                    </span>
                  )}
                </div>
                <span className={modalStyles.modeSub}>
                  {t(
                    hasLocal
                      ? 'ui.models.local-logged-in-short'
                      : 'ui.models.local-not-logged-in-short',
                  )}
                </span>
              </button>
            </div>
          </div>

          {displayMode === 'thirdParty' && thirdPartyPanel}
          {displayMode === 'official' && isAccountKind(kind) && (
            <OfficialAccounts
              kind={kind}
              embedded
              compactModal
              isDefaultSource={activeNewTabSource === 'official'}
              onUseForNewTab={(accountId) =>
                assign({ newTabSource: 'official', newTabAccountId: accountId })
              }
            />
          )}
          {displayMode === 'local' && (
            <section className={modalStyles.localCard} data-testid={`cli-source-local-${kind}`}>
              <div className={modalStyles.localHead}>
                <div className={modalStyles.localTitleLine}>
                  <span className={modalStyles.localIconTile} aria-hidden="true">
                    <Icon icon={Terminal} size={15} />
                  </span>
                  <span className={modalStyles.localTitle}>
                    {t('ui.chat-settings.cli-launcher-local')}
                  </span>
                  <Badge
                    tone={hasLocal ? 'success' : 'neutral'}
                    data-testid={`cli-local-status-${kind}`}
                  >
                    {t(
                      hasLocal
                        ? 'ui.models.local-sign-in-detected'
                        : 'ui.models.local-sign-in-undetected',
                    )}
                  </Badge>
                </div>
                <Button
                  size="sm"
                  variant="ghost"
                  data-testid={`cli-local-redetect-${kind}`}
                  onClick={() => {
                    cliLauncherClient.resetCache();
                    void cliLauncherClient.get();
                    void load(false);
                  }}
                >
                  {t('ui.models.detect-again')}
                </Button>
              </div>
              <p className={modalStyles.sub}>
                {t('ui.chat-settings.cli-launcher-local-coexist-hint')}
              </p>
              {hasLocal && isQuotaTool(kind) && <InlineAccountQuota kind={kind} />}
            </section>
          )}
        </div>
      )}

      {canCustomLauncher && (
        <CliLauncherModal kind={kind} open={launcherOpen} onClose={() => setLauncherOpen(false)} />
      )}
    </div>
  );
};

export const AgentConfigModal: React.FC<{
  kind: CliKind | null;
  onClose: () => void;
  onOpenModels?: () => void;
}> = ({ kind, onClose, onOpenModels }) => (
  <ModalHostContext.Provider value={null}>
    <Modal
      open={Boolean(kind)}
      onClose={onClose}
      size="lg"
      title={kind ? t(ENDPOINT_NAME[kind]) : ''}
      data-testid={kind ? `agent-config-modal-${kind}` : 'agent-config-modal'}
    >
      {kind && <AgentConfigContent key={kind} kind={kind} onOpenModels={onOpenModels} />}
    </Modal>
  </ModalHostContext.Provider>
);
