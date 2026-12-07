/**
 * 两栏复合执行器选择器：左栏选 agent（CLI），右栏按实际可用来源展示本机/官方账号，
 * 第三方与本地模型统一复用 @nomi-ai/ui 的 ModelPicker，底部选思考深度。
 */
import { cliName } from '@nomi-ai/cli-catalog';
import {
  BrandIcon,
  Button,
  Icon,
  Input,
  Modal,
  ModalHostContext,
  ModelPicker,
  Select,
  t,
  type PickerProvider,
} from '@nomi-ai/ui';
import {
  IconAlertCircle as AlertCircle,
  IconCheck as Check,
  IconChevronRight as ChevronRight,
  IconTerminal2 as Terminal,
  IconUser as User,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useState } from 'react';

import { useCliAccounts } from '../../hooks/useCliAccounts';
import {
  accountDisplayLabel,
  accountSubtitle,
  isDefaultAccountLabel,
} from '../../services/cliAccountClient';
import { useHasLocalLogin } from '../../services/cliLauncherClient';
import { providerLabel, providerOfRef } from '../../services/cliSource';
import {
  DELEGATE_CLIS,
  formatRunnerSummary,
  type DelegateCli,
  type RunnerEffort,
  type RunnerSource,
} from '../../services/delegateClient';
import type { GatewayState, ProviderView } from '../../services/gatewayClient';
import {
  harnessClient,
  type BackendModelCatalog,
  type ReasoningEffort,
} from '../../services/harnessClient';
import { pickerProviders, splitRef } from '../../services/nomiModel';
import { providerDisplayName } from '../../services/providerClient';
import { isNativeThirdPartyModel, thinkingProfileOf } from '../../services/thinkingDepth';
import { hasOfficialAccount, hasThirdParty, localOnly, thirdPartyOnly } from '../../utils/cliCaps';
import { EndpointIcon } from '../EndpointIcon';
import { thinkingLevelLabel } from '../ModelControls/effortLabel';

import styles from './index.module.css';

export interface RunnerSpecValue {
  cli: DelegateCli;
  source: RunnerSource;
  accountId?: string | null;
  model?: string | null;
  reasoningEffort?: RunnerEffort | null;
}

export interface RunnerModelPickerProps {
  open: boolean;
  title?: string;
  value: RunnerSpecValue;
  /** 仅允许切换来源 / 账号 / 模型 / 思考深度，禁止改选其它 CLI（如已创建任务的执行者） */
  lockCli?: boolean;
  installed?: readonly DelegateCli[];
  localAvailable?: Partial<Record<DelegateCli, boolean>>;
  gateway: GatewayState | null;
  onConfirm: (next: RunnerSpecValue) => void;
  onClose: () => void;
  onOpenProviders?: () => void;
}

const NO_REASONING_BACKENDS = new Set(['gemini', 'dsh']);
const EFFORT_ORDER: readonly ReasoningEffort[] = [
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
  'ultra',
];

interface ModelEffortSpec {
  supported: boolean;
  levels: readonly RunnerEffort[];
  defaultLevel: RunnerEffort | null;
  hint: string | null;
}

function resolveModelEffortSpec(params: {
  draft: RunnerSpecValue;
  gateway: GatewayState | null;
  catalog: BackendModelCatalog | null;
}): ModelEffortSpec {
  const { draft, gateway, catalog } = params;
  if (draft.source === 'thirdParty') {
    if (!draft.model) {
      return { supported: false, levels: [], defaultLevel: null, hint: null };
    }
    const profile = thinkingProfileOf(gateway, draft.model);
    if (!profile) {
      return {
        supported: false,
        levels: [],
        defaultLevel: null,
        hint: t('ui.chat-settings.this-model-has-no-reasoning-effort'),
      };
    }
    const native = isNativeThirdPartyModel(draft.cli, gateway, draft.model);
    return {
      supported: true,
      levels: profile.levels as RunnerEffort[],
      defaultLevel: native ? null : (profile.default as RunnerEffort),
      hint: null,
    };
  }
  if (NO_REASONING_BACKENDS.has(draft.cli)) {
    return {
      supported: false,
      levels: [],
      defaultLevel: null,
      hint: t(
        'ui.chat-settings.has-no-documented-reasoning-effort-control-nomi-will',
        cliName(draft.cli),
      ),
    };
  }
  const info = draft.model
    ? (catalog?.models.find((m) => m.id === draft.model) ?? null)
    : (catalog?.defaultModel ?? null);
  if (info && !info.reasoning) {
    return {
      supported: false,
      levels: [],
      defaultLevel: null,
      hint: t('ui.chat-settings.this-model-has-no-reasoning-effort'),
    };
  }
  if (info && info.efforts.length > 0) {
    const def =
      info.defaultEffort && info.efforts.includes(info.defaultEffort) ? info.defaultEffort : null;
    return {
      supported: true,
      levels: info.efforts as RunnerEffort[],
      defaultLevel: def as RunnerEffort | null,
      hint: null,
    };
  }
  const unionLevels = EFFORT_ORDER.filter((e) =>
    catalog?.models.some((m) => m.efforts.includes(e)),
  );
  return {
    supported: true,
    levels: unionLevels.length > 0 ? unionLevels : (['low', 'medium', 'high'] as const),
    defaultLevel: null,
    hint: null,
  };
}

const ModelEffortRow: React.FC<{
  spec: ModelEffortSpec;
  value: RunnerEffort | null;
  onChange: (next: RunnerEffort | null) => void;
}> = ({ spec, value, onChange }) => {
  if (!spec.supported) {
    if (!spec.hint) return null;
    return (
      <div className={styles.modelEffortRow} data-testid="runner-picker-effort-unavailable">
        <span className={styles.effortLabel}>{t('ui.chat-settings.reasoning-effort')}</span>
        <span className={styles.effortUnavailableHint}>{spec.hint}</span>
      </div>
    );
  }
  const autoLabel = spec.defaultLevel
    ? `${t('ui.providers-schedule.default')} (${thinkingLevelLabel(spec.defaultLevel)})`
    : t('ui.providers-schedule.default');
  return (
    <div
      className={styles.modelEffortRow}
      role="group"
      aria-label={t('ui.chat-settings.reasoning-effort')}
      data-testid="runner-picker-effort-group"
    >
      <span className={styles.effortLabel}>{t('ui.chat-settings.reasoning-effort')}</span>
      <div className={styles.effortPills}>
        <button
          type="button"
          className={styles.effortBtn}
          aria-pressed={value === null}
          data-testid="runner-picker-effort-auto"
          onClick={() => onChange(null)}
        >
          {autoLabel}
        </button>
        {spec.levels.map((lv) => (
          <button
            key={lv}
            type="button"
            className={styles.effortBtn}
            aria-pressed={value === lv}
            data-testid={`runner-picker-effort-${lv}`}
            onClick={() => onChange(lv)}
          >
            {thinkingLevelLabel(lv)}
          </button>
        ))}
      </div>
    </div>
  );
};

interface TpProviderCard {
  id: string;
  name: string;
  brand: string;
  pickerProvider: PickerProvider | null;
  modelCount: number;
}

function resolveEnabledProviderId(
  spec: Pick<RunnerSpecValue, 'source' | 'model'>,
  enabledProviders: readonly ProviderView[],
): string | null {
  if (spec.source !== 'thirdParty' || !spec.model) return null;
  const pid = providerOfRef(spec.model);
  if (!pid) return null;
  return enabledProviders.some((p) => p.id === pid) ? pid : null;
}

export const RunnerModelPicker: React.FC<RunnerModelPickerProps> = ({
  open,
  title,
  value,
  lockCli = false,
  installed,
  localAvailable,
  gateway,
  onConfirm,
  onClose,
  onOpenProviders,
}) => {
  const enabledProviders = useMemo(
    () => (gateway?.providers ?? []).filter((p) => p.enabled),
    [gateway],
  );
  const [draft, setDraft] = useState<RunnerSpecValue>(value);
  const [manualProvider, setManualProvider] = useState<{ set: boolean; id: string | null }>({
    set: false,
    id: null,
  });
  const selectedProviderId = manualProvider.set
    ? manualProvider.id
    : resolveEnabledProviderId(draft, enabledProviders);
  const [catalogState, setCatalogState] = useState<{
    cli: DelegateCli;
    /** 目录按来源缓存：官方与本机登录的模型目录不同 */
    source: 'official' | 'local';
    catalog: BackendModelCatalog | null;
  } | null>(null);

  useEffect(() => {
    if (!open) return;
    setDraft(value);
    setManualProvider({ set: false, id: null });
  }, [open, value]);

  const picker = useMemo<PickerProvider[]>(
    () =>
      pickerProviders(gateway?.providers ?? [])
        .map((p) => ({
          ...p,
          models: p.models.filter((m) => m.toolCalling !== false),
        }))
        .filter((p) => p.models.length > 0),
    [gateway],
  );
  const tpProviderCards = useMemo<TpProviderCard[]>(() => {
    const byId = new Map(picker.map((p) => [p.id, p]));
    return enabledProviders.map((ep) => {
      const pp = byId.get(ep.id) ?? null;
      return {
        id: ep.id,
        name: pp?.name ?? providerDisplayName(ep.name),
        brand: pp?.brand ?? ep.presetId ?? ep.id,
        pickerProvider: pp,
        modelCount: pp?.models.length ?? 0,
      };
    });
  }, [enabledProviders, picker]);

  const isLocalOnly = localOnly(draft.cli);
  const supportsTp = hasThirdParty(draft.cli);
  const supportsOfficial = hasOfficialAccount(draft.cli);
  const launcherLocal = useHasLocalLogin(
    open && (supportsOfficial || isLocalOnly) ? draft.cli : null,
  );
  const hasLocal =
    isLocalOnly ||
    (supportsOfficial &&
      (localAvailable && draft.cli in localAvailable
        ? Boolean(localAvailable[draft.cli])
        : launcherLocal));
  const { accounts, ready: accountsReady } = useCliAccounts(open ? draft.cli : null);
  const loggedInAccounts = useMemo(() => accounts.filter((a) => a.loggedIn), [accounts]);
  const hasOfficial = supportsOfficial && loggedInAccounts.length > 0;

  const defaultOfficialId = useMemo(
    () => (loggedInAccounts.find((a) => a.active) ?? loggedInAccounts[0])?.id ?? null,
    [loggedInAccounts],
  );

  useEffect(() => {
    if (!open || (!isLocalOnly && !accountsReady)) return;
    setDraft((prev) => {
      if (localOnly(prev.cli)) {
        if (prev.source === 'local' && prev.accountId == null) return prev;
        return { ...prev, source: 'local', accountId: null };
      }
      if (!supportsOfficial || (!hasLocal && !hasOfficial)) {
        if (prev.source === 'thirdParty') return prev;
        return {
          ...prev,
          source: 'thirdParty',
          accountId: null,
          model: null,
          reasoningEffort: null,
        };
      }
      if (prev.source === 'local' && !hasLocal) {
        if (hasOfficial) return { ...prev, source: 'official', accountId: defaultOfficialId };
        return {
          ...prev,
          source: 'thirdParty',
          accountId: null,
          model: null,
          reasoningEffort: null,
        };
      }
      if (prev.source === 'official') {
        if (!hasOfficial) {
          if (hasLocal) return { ...prev, source: 'local', accountId: null };
          return {
            ...prev,
            source: 'thirdParty',
            accountId: null,
            model: null,
            reasoningEffort: null,
          };
        }
        if (!prev.accountId || !loggedInAccounts.some((a) => a.id === prev.accountId)) {
          if (defaultOfficialId && prev.accountId !== defaultOfficialId) {
            return { ...prev, accountId: defaultOfficialId };
          }
        }
      }
      return prev;
    });
  }, [
    open,
    isLocalOnly,
    accountsReady,
    supportsOfficial,
    hasLocal,
    hasOfficial,
    defaultOfficialId,
    loggedInAccounts,
  ]);

  const isThirdParty = draft.source === 'thirdParty';
  const activeTpCard = useMemo(
    () =>
      isThirdParty && selectedProviderId
        ? (tpProviderCards.find((p) => p.id === selectedProviderId) ?? null)
        : null,
    [isThirdParty, selectedProviderId, tpProviderCards],
  );
  const activeTpProvider = activeTpCard?.pickerProvider ?? null;
  const validSelectedTpModel = useMemo(() => {
    if (!isThirdParty || !activeTpProvider || !draft.model) return null;
    if (providerOfRef(draft.model) !== activeTpProvider.id) return null;
    const hit = activeTpProvider.models.some(
      (m) => `${activeTpProvider.id}/${m.id}` === draft.model,
    );
    return hit ? draft.model : null;
  }, [isThirdParty, activeTpProvider, draft.model]);

  const staleProviderRef = useMemo(() => {
    if (!isThirdParty || !draft.model || selectedProviderId !== null) return null;
    const pid = providerOfRef(draft.model);
    if (!pid) return null;
    return enabledProviders.some((p) => p.id === pid) ? null : providerLabel(gateway, pid);
  }, [isThirdParty, draft.model, selectedProviderId, enabledProviders, gateway]);

  const staleModelInActiveProvider = useMemo(() => {
    if (!isThirdParty || !activeTpCard || !draft.model) return null;
    if (providerOfRef(draft.model) !== activeTpCard.id || validSelectedTpModel) return null;
    return splitRef(draft.model)?.model ?? draft.model;
  }, [isThirdParty, activeTpCard, draft.model, validSelectedTpModel]);

  const canConfirm = !isThirdParty || Boolean(validSelectedTpModel);

  useEffect(() => {
    if (
      !open ||
      (!supportsOfficial && !isLocalOnly) ||
      (!hasLocal && !hasOfficial) ||
      !harnessClient.available()
    ) {
      return;
    }
    let alive = true;
    const cli = draft.cli;
    // 按草稿当前来源取目录（不是「有没有官方账号」）：两个登录都在时，本机登录与官方账号的模型目录不同
    const source: 'official' | 'local' = draft.source === 'local' ? 'local' : 'official';
    void harnessClient
      .modelCatalog(cli, { source })
      .then((catalog) => {
        // 期间切了来源或 CLI：迟到的结果丢掉，不覆盖当前草稿的目录
        if (alive) setCatalogState({ cli, source, catalog });
      })
      .catch(() => {
        if (alive) setCatalogState({ cli, source, catalog: null });
      });
    return () => {
      alive = false;
    };
  }, [open, supportsOfficial, hasLocal, hasOfficial, draft.cli, draft.source]);

  const officialModels = useMemo(
    () =>
      catalogState?.cli === draft.cli &&
      catalogState.source === (draft.source === 'local' ? 'local' : 'official')
        ? (catalogState.catalog?.models ?? [])
        : [],
    [catalogState, draft.cli, draft.source],
  );
  const officialModelOptions = useMemo(() => {
    if (!officialModels.length) return [];
    const opts = [
      { value: '', label: t('ui.models.runner-picker-default-model') },
      ...officialModels.map((m) => ({ value: m.id, label: m.label ?? m.id })),
    ];
    if (draft.model && !officialModels.some((m) => m.id === draft.model)) {
      opts.push({ value: draft.model, label: draft.model });
    }
    return opts;
  }, [officialModels, draft.model]);

  const switchCli = (nextCli: DelegateCli) => {
    if (nextCli === draft.cli) return;
    if (localOnly(nextCli)) {
      setManualProvider({ set: true, id: null });
      setDraft((d) => ({
        ...d,
        cli: nextCli,
        source: 'local',
        accountId: null,
        model: null,
        reasoningEffort: null,
      }));
      return;
    }
    if (thirdPartyOnly(nextCli)) {
      if (draft.source !== 'thirdParty') {
        setManualProvider({ set: true, id: null });
      }
      setDraft((d) => ({
        ...d,
        cli: nextCli,
        source: 'thirdParty',
        accountId: null,
        model: d.source === 'thirdParty' ? d.model : null,
        reasoningEffort: d.source === 'thirdParty' ? d.reasoningEffort : null,
      }));
      return;
    }
    const nextLocalKnownFalse =
      localAvailable && nextCli in localAvailable && !localAvailable[nextCli];
    if (nextLocalKnownFalse && draft.source === 'local') {
      setManualProvider({ set: true, id: null });
    }
    setDraft((d) => ({
      ...d,
      cli: nextCli,
      source: nextLocalKnownFalse && d.source === 'local' ? 'official' : d.source,
      accountId: d.source === 'official' ? null : d.accountId,
      model: d.source === 'thirdParty' ? d.model : null,
    }));
  };

  const selectLocal = () => {
    setManualProvider({ set: true, id: null });
    setDraft((d) => ({
      ...d,
      source: 'local',
      accountId: null,
      model: d.source === 'thirdParty' ? null : d.model,
      reasoningEffort: d.source === 'thirdParty' ? null : d.reasoningEffort,
    }));
  };

  const selectOfficial = (accountId: string) => {
    setManualProvider({ set: true, id: null });
    setDraft((d) => ({
      ...d,
      source: 'official',
      accountId,
      model: d.source === 'thirdParty' ? null : d.model,
      reasoningEffort: d.source === 'thirdParty' ? null : d.reasoningEffort,
    }));
  };

  const selectThirdPartyProvider = (providerId: string) => {
    if (draft.source === 'thirdParty' && selectedProviderId === providerId) return;
    setManualProvider({ set: true, id: providerId });
    // 切换第三方供应商时不沿用上一家的模型或思考深度
    setDraft((d) => ({
      ...d,
      source: 'thirdParty',
      accountId: null,
      model: null,
      reasoningEffort: null,
    }));
  };

  const selectThirdParty = (ref: string) =>
    setDraft((d) => ({
      ...d,
      source: 'thirdParty',
      accountId: null,
      model: ref,
      reasoningEffort: d.model === ref ? d.reasoningEffort : null,
    }));

  const activeCatalog =
    catalogState?.cli === draft.cli &&
    catalogState.source === (draft.source === 'local' ? 'local' : 'official')
      ? catalogState.catalog
      : null;
  const effortSpec = useMemo(
    () =>
      resolveModelEffortSpec({
        draft: isThirdParty ? { ...draft, model: validSelectedTpModel } : draft,
        gateway,
        catalog: activeCatalog,
      }),
    [isThirdParty, draft, validSelectedTpModel, gateway, activeCatalog],
  );
  const effectiveEffort: RunnerEffort | null =
    effortSpec.supported &&
    draft.reasoningEffort &&
    effortSpec.levels.includes(draft.reasoningEffort)
      ? draft.reasoningEffort
      : null;

  const showAccountGroup = hasLocal || hasOfficial;
  const officialTitle = t('ui.chat-settings.official-accounts');
  const selectedOfficialId =
    draft.source === 'official' && hasOfficial
      ? draft.accountId && loggedInAccounts.some((a) => a.id === draft.accountId)
        ? draft.accountId
        : defaultOfficialId
      : null;

  const summaryText = useMemo(() => {
    if (isThirdParty && !validSelectedTpModel) {
      return t('ui.models.runner-picker-select-model-hint');
    }
    const baseSummary = formatRunnerSummary(
      isThirdParty
        ? { ...draft, model: validSelectedTpModel }
        : { ...draft, accountId: selectedOfficialId ?? draft.accountId },
      gateway,
      accounts,
    );
    const withEffort =
      effectiveEffort && effortSpec.supported
        ? `${baseSummary} · ${thinkingLevelLabel(effectiveEffort)}`
        : baseSummary;
    return t('ui.models.runner-picker-summary-prefix', withEffort);
  }, [
    isThirdParty,
    validSelectedTpModel,
    draft,
    selectedOfficialId,
    gateway,
    accounts,
    effectiveEffort,
    effortSpec.supported,
  ]);

  const footer = (
    <div className={styles.footer}>
      <span className={styles.footerSummary} data-testid="runner-picker-summary">
        {summaryText}
      </span>
      <div className={styles.footerActions}>
        <Button
          type="button"
          size="sm"
          variant="secondary"
          data-testid="runner-picker-cancel"
          onClick={onClose}
        >
          {t('ui.foundation.cancel')}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={!canConfirm}
          data-testid="runner-picker-confirm"
          onClick={() =>
            onConfirm({
              ...draft,
              ...(isThirdParty ? { model: validSelectedTpModel } : {}),
              reasoningEffort: effectiveEffort,
            })
          }
        >
          {t('ui.foundation.ok')}
        </Button>
      </div>
    </div>
  );

  return (
    <ModalHostContext.Provider value={null}>
      <Modal
        open={open}
        onClose={onClose}
        size="lg"
        title={title ?? t('ui.models.runner-picker-title')}
        footer={footer}
        data-testid="runner-model-picker"
      >
        <div className={styles.body} data-locked={lockCli ? 'true' : undefined}>
          {!lockCli && (
            <div className={styles.cliList} data-testid="runner-picker-clis">
              <div className={styles.colHeading}>{t('ui.models.runner-picker-clis')}</div>
              {DELEGATE_CLIS.map((k) => {
                const selected = draft.cli === k;
                const isInstalled = installed ? installed.includes(k) : true;
                return (
                  <button
                    key={k}
                    type="button"
                    className={styles.cliBtn}
                    data-selected={selected || undefined}
                    aria-pressed={selected}
                    data-testid={`runner-picker-cli-${k}`}
                    onClick={() => switchCli(k)}
                  >
                    <EndpointIcon backend={k} size={18} decorative />
                    <span className={styles.cliBtnName}>{cliName(k)}</span>
                    <span className={styles.cliBadge}>
                      {t(
                        isInstalled
                          ? 'ui.knowledge-local.installed'
                          : 'ui.mascot-theme.not-installed',
                      )}
                    </span>
                  </button>
                );
              })}
            </div>
          )}

          <div className={styles.sourcesCol} data-testid="runner-picker-sources">
            <div className={styles.colHeading}>{t('ui.models.runner-picker-sources')}</div>
            {showAccountGroup && (
              <div className={styles.group}>
                <div className={styles.groupTitle}>
                  {t('ui.models.runner-picker-local-official')}
                </div>
                {hasLocal && (
                  <button
                    type="button"
                    className={styles.optionRow}
                    data-selected={draft.source === 'local' || undefined}
                    data-testid="runner-picker-local"
                    onClick={selectLocal}
                  >
                    <Icon icon={Terminal} size={16} />
                    <span className={styles.optionMain}>
                      <span className={styles.optionTitle}>
                        {t('ui.chat-settings.cli-launcher-local')}
                      </span>
                      <span className={styles.optionHint}>
                        {isLocalOnly
                          ? t('ui.models.runner-picker-local-label')
                          : t('ui.models.local-sign-in-detected')}
                      </span>
                    </span>
                    {!isLocalOnly && (
                      <span className={styles.okBadge}>
                        {t('ui.models.local-sign-in-detected')}
                      </span>
                    )}
                    {draft.source === 'local' && <Icon icon={Check} size={14} />}
                  </button>
                )}

                {hasOfficial &&
                  loggedInAccounts.map((acc) => {
                    const active = selectedOfficialId === acc.id;
                    const titleText = accountDisplayLabel(acc);
                    const hintText =
                      accountSubtitle(acc) ||
                      (!isDefaultAccountLabel(titleText) &&
                      !acc.identity?.name &&
                      !acc.identity?.email
                        ? officialTitle
                        : '');
                    return (
                      <button
                        key={acc.id}
                        type="button"
                        className={styles.optionRow}
                        data-selected={active || undefined}
                        data-testid={`runner-picker-official-${acc.id}`}
                        onClick={() => selectOfficial(acc.id)}
                      >
                        <Icon icon={User} size={16} />
                        <span className={styles.optionMain}>
                          <span className={styles.optionTitle}>{titleText}</span>
                          {hintText && <span className={styles.optionHint}>{hintText}</span>}
                        </span>
                        {loggedInAccounts.length > 1 && acc.active && (
                          <span className={styles.okBadge}>
                            {t('ui.providers-schedule.default')}
                          </span>
                        )}
                        {active && <Icon icon={Check} size={14} />}
                      </button>
                    );
                  })}

                {((hasLocal && draft.source === 'local') ||
                  (hasOfficial && draft.source === 'official')) && (
                  <div className={styles.officialModelBox}>
                    <label className={styles.officialModelLabel} htmlFor="runner-official-model">
                      {t('ui.models.runner-picker-official-model')}
                    </label>
                    {officialModelOptions.length > 0 ? (
                      <Select
                        id="runner-official-model"
                        size="sm"
                        value={draft.model ?? ''}
                        options={officialModelOptions}
                        data-testid="runner-picker-official-model"
                        onChange={(e) => setDraft((d) => ({ ...d, model: e.target.value || null }))}
                      />
                    ) : (
                      <Input
                        id="runner-official-model"
                        size="sm"
                        value={draft.model ?? ''}
                        placeholder={t('ui.models.runner-picker-official-model-placeholder')}
                        data-testid="runner-picker-official-model"
                        onChange={(e) => setDraft((d) => ({ ...d, model: e.target.value || null }))}
                      />
                    )}
                    <ModelEffortRow
                      spec={effortSpec}
                      value={effectiveEffort}
                      onChange={(next) => setDraft((d) => ({ ...d, reasoningEffort: next }))}
                    />
                  </div>
                )}
              </div>
            )}

            {supportsTp && (
              <div className={styles.group}>
                <div className={styles.groupTitle}>
                  {t('ui.models.runner-picker-third-party-local')}
                </div>
                {gateway === null ? (
                  <div
                    className={styles.noticeError}
                    role="alert"
                    data-testid="runner-picker-tp-error"
                  >
                    <Icon icon={AlertCircle} size={15} />
                    <span>{t('ui.models.runner-picker-gateway-unavailable')}</span>
                  </div>
                ) : tpProviderCards.length === 0 ? (
                  <>
                    {staleProviderRef && (
                      <div
                        className={styles.noticeWarn}
                        role="status"
                        data-testid="runner-picker-tp-invalid"
                      >
                        <Icon icon={AlertCircle} size={15} />
                        <span>
                          {t('ui.models.runner-picker-provider-unavailable', staleProviderRef)}
                        </span>
                      </div>
                    )}
                    <div className={styles.emptyBox}>
                      <p className={styles.emptyNote}>
                        {t('ui.models.runner-picker-no-third-party')}
                      </p>
                      {onOpenProviders && (
                        <Button
                          type="button"
                          size="sm"
                          variant="secondary"
                          data-testid="runner-picker-add-provider"
                          onClick={onOpenProviders}
                        >
                          {t('ui.models.add-third-party-provider')}
                        </Button>
                      )}
                    </div>
                  </>
                ) : (
                  <>
                    {staleProviderRef && (
                      <div
                        className={styles.noticeWarn}
                        role="status"
                        data-testid="runner-picker-tp-invalid"
                      >
                        <Icon icon={AlertCircle} size={15} />
                        <span>
                          {t('ui.models.runner-picker-provider-unavailable', staleProviderRef)}
                        </span>
                      </div>
                    )}
                    <div className={styles.providerList} data-testid="runner-picker-tp-providers">
                      {tpProviderCards.map((p) => {
                        const active = isThirdParty && selectedProviderId === p.id;
                        return (
                          <button
                            key={p.id}
                            type="button"
                            className={styles.optionRow}
                            data-selected={active || undefined}
                            aria-expanded={active}
                            data-testid={`runner-picker-tp-provider-${p.id}`}
                            onClick={() => selectThirdPartyProvider(p.id)}
                          >
                            <BrandIcon brand={p.brand} name={p.name} size={16} inline />
                            <span className={styles.optionMain}>
                              <span className={styles.optionTitle}>{p.name}</span>
                              <span className={styles.optionHint}>
                                {p.modelCount > 0
                                  ? t(
                                      'ui.models.runner-picker-provider-models-count',
                                      String(p.modelCount),
                                    )
                                  : t('ui.models.runner-picker-provider-no-models')}
                              </span>
                            </span>
                            <Icon icon={active ? Check : ChevronRight} size={14} />
                          </button>
                        );
                      })}
                    </div>

                    {isThirdParty && !activeTpCard && (
                      <p className={styles.chooseProviderHint} data-testid="runner-picker-tp-hint">
                        {t('ui.models.runner-picker-choose-provider')}
                      </p>
                    )}

                    {isThirdParty && activeTpCard && (
                      <div className={styles.tpPickerBox} data-testid="runner-picker-tp-panel">
                        <div
                          className={styles.tpPanelHead}
                          data-testid="runner-picker-tp-panel-header"
                        >
                          <div className={styles.tpPanelTitleRow}>
                            <BrandIcon
                              brand={activeTpCard.brand}
                              name={activeTpCard.name}
                              size={15}
                              inline
                            />
                            <span className={styles.tpPanelTitle}>
                              {t(
                                'ui.models.runner-picker-provider-models-title',
                                activeTpCard.name,
                              )}
                            </span>
                          </div>
                          {validSelectedTpModel && (
                            <div
                              className={styles.tpSelectedBar}
                              data-testid="runner-picker-tp-selected"
                            >
                              <Icon icon={Check} size={14} />
                              <span className={styles.tpSelectedText}>
                                {splitRef(validSelectedTpModel)?.model ?? validSelectedTpModel}
                              </span>
                            </div>
                          )}
                        </div>

                        {staleModelInActiveProvider && (
                          <div
                            className={styles.noticeWarn}
                            role="status"
                            data-testid="runner-picker-tp-invalid"
                          >
                            <Icon icon={AlertCircle} size={15} />
                            <span>
                              {t(
                                'ui.models.runner-picker-model-unavailable',
                                staleModelInActiveProvider,
                              )}
                            </span>
                          </div>
                        )}

                        {activeTpProvider ? (
                          <ModelPicker
                            key={activeTpProvider.id}
                            inline
                            browse
                            purpose="coding"
                            inlineMaxHeight={showAccountGroup ? 220 : 300}
                            providers={[activeTpProvider]}
                            value={validSelectedTpModel}
                            onChange={selectThirdParty}
                            optionTestId={(ref) => `runner-picker-tp-${ref}`}
                            aria-label={activeTpCard.name}
                            data-testid="runner-picker-tp-picker"
                          />
                        ) : (
                          <div className={styles.emptyBox} data-testid="runner-picker-tp-empty">
                            <p className={styles.emptyNote}>
                              {t('ui.models.runner-picker-provider-no-models')}
                            </p>
                            {onOpenProviders && (
                              <Button
                                type="button"
                                size="sm"
                                variant="secondary"
                                data-testid="runner-picker-add-provider"
                                onClick={onOpenProviders}
                              >
                                {t('ui.models.manage-providers')}
                              </Button>
                            )}
                          </div>
                        )}

                        {validSelectedTpModel && (
                          <ModelEffortRow
                            spec={effortSpec}
                            value={effectiveEffort}
                            onChange={(next) => setDraft((d) => ({ ...d, reasoningEffort: next }))}
                          />
                        )}
                      </div>
                    )}
                  </>
                )}
              </div>
            )}
          </div>
        </div>
      </Modal>
    </ModalHostContext.Provider>
  );
};
