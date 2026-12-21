import {
  Icon,
  IconButton,
  t,
  type PickerModel,
  type PickerProvider,
  type SelectOption,
} from '@nomi-ai/ui';
import { IconRefresh as RefreshCw } from '@tabler/icons-react';
import React from 'react';

import { accountDisplayLabel, type CliAccount } from '../../services/cliAccountClient';
import { providerOfRef, type CodingProvider } from '../../services/cliSource';
import type { GatewayState } from '../../services/gatewayClient';
import type { BackendModelCatalog } from '../../services/harnessClient';
import { providerBrand } from '../../services/nomiModel';

import menuStyles from './index.module.css';

/** Strip leading `"Provider / "` prefix from third-party display labels. */
export function stripProviderPrefixLabel(raw: string | undefined): string | undefined {
  if (!raw) return undefined;
  const sepIdx = raw.indexOf(' / ');
  return sepIdx >= 0 ? raw.slice(sepIdx + 3).trim() || raw : raw;
}

/** Shared official account display metadata for model/effort popovers. */
export function resolveOfficialAccountView(
  allAccounts: readonly CliAccount[],
  selectableAccounts: readonly CliAccount[],
  pinnedAccountId: string | null | undefined,
  defaultAccount: CliAccount | undefined,
): {
  label: string;
  value: string;
  options: SelectOption[];
} {
  const pinnedAccount = pinnedAccountId
    ? allAccounts.find((a) => a.id === pinnedAccountId)
    : undefined;
  const label = pinnedAccountId
    ? pinnedAccount
      ? accountDisplayLabel(pinnedAccount)
      : t('ui.models.removed-account')
    : defaultAccount
      ? accountDisplayLabel(defaultAccount)
      : t('ui.chat-settings.official-accounts');
  const value =
    (pinnedAccountId && selectableAccounts.some((a) => a.id === pinnedAccountId)
      ? pinnedAccountId
      : defaultAccount?.id) ?? '';
  const options: SelectOption[] = selectableAccounts.map((a) => {
    const display = accountDisplayLabel(a);
    return {
      value: a.id,
      label: display,
      description: a.identity?.plan ?? '',
      hint: [a.identity?.name, a.identity?.email].find(
        (x) => x && x.trim().toLowerCase() !== display.toLowerCase(),
      ),
      testId: `account-${a.id}`,
    };
  });
  return { label, value, options };
}

/** Shared refresh button shown in model picker headers. */
export const ModelCatalogRefreshButton: React.FC<{
  sourceName: string;
  refreshing: boolean;
  onRefresh: () => void;
}> = ({ sourceName, refreshing, onRefresh }) => (
  <IconButton
    size="sm"
    data-testid="model-refresh"
    disabled={refreshing}
    label={t('ui.chat-settings.reload-the-model-list-from', sourceName)}
    onClick={onRefresh}
    icon={
      <span className={refreshing ? menuStyles.spin : undefined}>
        <Icon icon={RefreshCw} size={13} />
      </span>
    }
  />
);

/** Shared catalog fetch error notice banner. */
export const ModelCatalogErrorNotice: React.FC<{
  sourceName: string;
  error: string | null | undefined;
}> = ({ sourceName, error }) => {
  if (!error) return null;
  return (
    <div className="cd-model-picker__notice" role="status" data-testid="model-error">
      {t('ui.chat-settings.couldn-t-read-the-model-list-from', sourceName, error)}
    </div>
  );
};

/** Build PickerProvider[] from gateway codingProviders intersected with optional catalog entries. */
export function buildFilteredThirdPartyProviders(args: {
  gateway: GatewayState | null;
  baseProviders: readonly CodingProvider[];
  catalog: BackendModelCatalog | null | undefined;
  filterByCatalog: boolean;
  gwMetaMap: ReadonlyMap<string, PickerModel>;
}): { providers: PickerProvider[]; catalogMap: Map<string, string> } {
  const { gateway, baseProviders, catalog, filterByCatalog, gwMetaMap } = args;
  const catalogMap = new Map((catalog?.models ?? []).map((m) => [m.id, m]));
  const hasCatalogModels = Boolean(filterByCatalog && catalog?.models.length);

  const mappedProviders: PickerProvider[] = [];
  for (const p of baseProviders) {
    const models: PickerModel[] = [];
    for (const m of p.models) {
      const cm = hasCatalogModels ? catalogMap.get(m.ref) : undefined;
      if (hasCatalogModels && !cm) continue;
      const gm = gwMetaMap.get(m.ref);
      models.push({
        ...gm,
        id: m.model,
        label: cm?.label ?? gm?.label ?? m.model,
        reasoning: gm?.reasoning ?? cm?.reasoning,
      });
    }
    if (models.length > 0) {
      mappedProviders.push({
        id: p.id,
        name: p.name,
        brand: providerBrand(gateway, p.id),
        models,
      });
    }
  }

  const providers: PickerProvider[] =
    mappedProviders.length > 0
      ? mappedProviders
      : baseProviders.map((p) => ({
          id: p.id,
          name: p.name,
          brand: providerBrand(gateway, p.id),
          models: p.models.map((m) => ({
            ...gwMetaMap.get(m.ref),
            id: m.model,
            label: gwMetaMap.get(m.ref)?.label ?? m.model,
          })),
        }));

  const tpCatalogMap = new Map<string, string>();
  for (const p of providers) {
    for (const m of p.models) {
      tpCatalogMap.set(`${p.id}/${m.id}`, `${p.id}/${m.id}`);
    }
  }
  return { providers, catalogMap: tpCatalogMap };
}

/** Build PickerProvider[] from catalog models grouped by provider tabs (used by CLI tab picker). */
export function buildCatalogGroupedProviders(args: {
  gateway: GatewayState | null;
  catalog: BackendModelCatalog;
  provider: { id: string; name: string } | null;
  thirdPartyTabs: readonly { id: string; name: string; hint?: string }[] | null;
  modelMeta: ReadonlyMap<string, PickerModel> | null;
}): { pickerList: PickerProvider[]; toCatalog: Map<string, string> } {
  const { gateway, catalog, provider, thirdPartyTabs, modelMeta } = args;
  const toCatalog = new Map<string, string>();
  const split = (thirdPartyTabs?.length ?? 0) > 1;
  const one = provider?.id ?? 'gateway';
  const byPid = new Map<string, PickerModel[]>();
  for (const m of catalog.models) {
    const pid = (split && providerOfRef(m.id)) || one;
    const id = split && providerOfRef(m.id) ? m.id.slice(pid.length + 1) : m.id;
    const g = modelMeta?.get(m.id);
    toCatalog.set(`${pid}/${id}`, m.id);
    if (!byPid.has(pid)) byPid.set(pid, []);
    byPid.get(pid)!.push({
      ...g,
      id,
      label: m.label ?? g?.label,
      reasoning: g?.reasoning ?? m.reasoning,
    });
  }
  const named = new Map((thirdPartyTabs ?? []).map((p) => [p.id, p]));
  const pickerList: PickerProvider[] = [...byPid].map(([pid, models]) => ({
    id: pid,
    name: named.get(pid)?.name ?? provider?.name ?? pid,
    brand: providerBrand(gateway, pid),
    ...(named.get(pid)?.hint ? { hint: named.get(pid)!.hint } : {}),
    models,
  }));
  const order = new Map((thirdPartyTabs ?? []).map((p, i) => [p.id, i]));
  pickerList.sort((a, b) => (order.get(a.id) ?? 1e9) - (order.get(b.id) ?? 1e9));
  return { pickerList, toCatalog };
}
