import { getCliManifest, getCliRenderer, isRegisteredCliId } from '@nomi-ai/cli-catalog';
import { brand } from '@nomi-ai/types';
import { modelBrandIsNative, t } from '@nomi-ai/ui';

import {
  CUSTOM,
  EFFORT_ORDER,
  OWN_TAB,
  catalogEfforts,
  catalogSourceArg,
  cliFallbackBrand,
  fetchCliModelCatalogCached,
} from '../../services/agentModelSelector';
import { isCliKind } from '../../services/cliSource';
import type { GatewayState } from '../../services/gatewayClient';
import type { BackendModelCatalog, ReasoningEffort } from '../../services/harnessClient';
import { pickerProviders, splitRef } from '../../services/nomiModel';
import { clampThinkingLevel, thinkingProfileOf } from '../../services/thinkingDepth';
import { thirdPartyOnly } from '../../utils/cliCaps';
import type { EndpointKey } from '../../utils/endpointBadge';
import { backendName } from '../ManagedRuntimeDock/panel';
import type { ManagedRuntimeSource, RuntimeChoiceView } from '../ManagedRuntimeDock/types';

export { CUSTOM, EFFORT_ORDER, OWN_TAB, catalogEfforts, cliFallbackBrand };
export const EFFORT_LEVELS = ['low', 'medium', 'high'] as const;

/** 底座自家模型的品牌（cli-catalog 清单里的 `branding.modelBrand` 或 `icon`）：不是内置 agent 时为 undefined */
export function nativeModelBrand(endpoint: EndpointKey): string | undefined {
  if (!isRegisteredCliId(endpoint)) return undefined;
  return getCliRenderer(endpoint)?.brand?.modelBrand ?? getCliManifest(endpoint)?.icon;
}

/** 胶囊里要不要再画模型图标（同品牌不重复展示双图标） */
export function chipBrandOf(
  endpoint: EndpointKey,
  modelBrand: string | undefined,
): string | undefined {
  return modelBrand && !modelBrandIsNative(modelBrand, nativeModelBrand(endpoint))
    ? modelBrand
    : undefined;
}

/** 解析网关模型引用为纯模型展示名（已过滤非对话模型）；匹配不到返回空串 */
export function resolveGatewayModelLabel(
  gateway: GatewayState | null,
  ref: string | null | undefined,
): string {
  if (!gateway || !ref) return '';
  const providers = pickerProviders(gateway.providers ?? []);
  const parsed = splitRef(ref);
  if (parsed) {
    const provider = providers.find((p) => p.id === parsed.provider);
    const model = provider?.models.find((m) => m.id === parsed.model);
    if (model) return model.label ?? model.id;
    return '';
  }
  for (const provider of providers) {
    const model = provider.models.find((m) => m.id === ref);
    if (model) return model.label ?? model.id;
  }
  return '';
}

export function runtimeChoiceDesc(choice: RuntimeChoiceView, hasApiProviders: boolean): string {
  if (choice.id === 'api') {
    return hasApiProviders ? '' : t('ui.providers-schedule.not-configured');
  }
  switch (choice.status) {
    case 'ready':
      return '';
    case 'no-project':
      return t('ui.chat-settings.managed-runtime-needs-project');
    case 'missing-executable':
      return t('ui.mascot-theme.not-installed');
    case 'unsupported-platform':
      return t('ui.slash-commands.unsupported');
    default:
      return '';
  }
}

/** 底座矩阵键帽下方的微副标：仅展示状态提示或当前生效/预配的模型名，不输出冗余标签 */
export function resolveRuntimeChoiceSub(args: {
  choice: RuntimeChoiceView;
  hasApiProviders: boolean;
  apiModelLabel?: string;
  activeBackend: string;
  activeCliModel?: string | null;
  gateway: GatewayState | null;
}): string {
  const { choice, hasApiProviders, apiModelLabel, activeBackend, activeCliModel, gateway } = args;
  if (choice.id === 'api') {
    if (!hasApiProviders) return t('ui.providers-schedule.not-configured');
    return apiModelLabel || '';
  }
  if (choice.status !== 'ready') {
    return runtimeChoiceDesc(choice, hasApiProviders);
  }
  if (choice.id === activeBackend && activeCliModel && activeCliModel !== 'cli-default') {
    const gwLabel = resolveGatewayModelLabel(gateway, activeCliModel);
    if (gwLabel) return gwLabel;
    const fromCatalog = choice.models?.find((m) => m.id === activeCliModel);
    return fromCatalog?.label ?? activeCliModel;
  }
  const client = isCliKind(choice.id) ? gateway?.clients?.[choice.id] : undefined;
  if (
    (thirdPartyOnly(choice.id) || client?.newTabSource === 'thirdParty') &&
    client?.models?.main
  ) {
    return resolveGatewayModelLabel(gateway, client.models.main);
  }
  return '';
}

export function sortRuntimeChoices(choices: readonly RuntimeChoiceView[]): RuntimeChoiceView[] {
  const api = choices.filter((c) => c.id === 'api');
  const clis = choices.filter((c) => c.id !== 'api');
  const rank = (c: RuntimeChoiceView) => (c.available ? 0 : c.status === 'no-project' ? 1 : 2);
  clis.sort((a, b) => rank(a) - rank(b));
  return [...api, ...clis];
}

export function managedCatalogSource(
  source: ManagedRuntimeSource,
): 'local' | 'thirdParty' | undefined {
  return catalogSourceArg(source);
}

export function fetchManagedCatalog(
  backend: string,
  refresh: boolean,
  source: ManagedRuntimeSource,
): Promise<BackendModelCatalog | null> {
  return fetchCliModelCatalogCached(backend, refresh, source);
}

export function formatApiRuntimeLabel(id: string): string {
  return id === 'api' ? brand.appName : backendName(id);
}

export function computeThirdPartyEffortPatch(
  gateway: GatewayState | null,
  targetRef: string | null,
  chipEffort: ReasoningEffort | null,
  currentEffort: string | null | undefined,
): { effort?: string } {
  const targetProfile = targetRef ? thinkingProfileOf(gateway, targetRef) : null;
  if (!targetProfile) {
    return currentEffort ? { effort: 'default' } : {};
  }
  if (!chipEffort) return {};
  const clamped = clampThinkingLevel(chipEffort, targetProfile.levels);
  if (!clamped) return {};
  if (currentEffort) {
    return clamped !== currentEffort ? { effort: clamped } : {};
  }
  return clamped !== targetProfile.default ? { effort: clamped } : {};
}
