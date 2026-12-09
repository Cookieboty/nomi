import { BUILTIN_MANIFESTS, BUILTIN_RENDERER, isBuiltinCliId } from '@nomi-ai/cli-catalog';
import { brand } from '@nomi-ai/types';
import { modelBrandIsNative, t } from '@nomi-ai/ui';

import { isCliKind } from '../../services/cliSource';
import type { GatewayState } from '../../services/gatewayClient';
import {
  harnessClient,
  type BackendModelCatalog,
  type HarnessTabMeta,
  type ReasoningEffort,
} from '../../services/harnessClient';
import { pickerProviders, splitRef } from '../../services/nomiModel';
import { clampThinkingLevel, thinkingProfileOf } from '../../services/thinkingDepth';
import { thirdPartyOnly } from '../../utils/cliCaps';
import type { EndpointKey } from '../../utils/endpointBadge';
import { backendName } from '../ManagedRuntimeDock/panel';
import type { ManagedRuntimeSource, RuntimeChoiceView } from '../ManagedRuntimeDock/types';
import { validCatalog } from '../ModelControls/cliSource';

export const OWN_TAB = '__cli';
export const CUSTOM = '__custom';
export const EFFORT_LEVELS = ['low', 'medium', 'high'] as const;
export const EFFORT_ORDER: readonly ReasoningEffort[] = [
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
  'ultra',
];

/** 底座自家模型的品牌（cli-catalog 清单里的 `branding.modelBrand` 或 `icon`）：不是内置 agent 时为 undefined */
export function nativeModelBrand(endpoint: EndpointKey): string | undefined {
  if (!isBuiltinCliId(endpoint)) return undefined;
  return BUILTIN_RENDERER[endpoint].brand?.modelBrand ?? BUILTIN_MANIFESTS[endpoint].icon;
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

export function cliFallbackBrand(backend: string): string | undefined {
  if (!isBuiltinCliId(backend)) return undefined;
  const m = BUILTIN_MANIFESTS[backend];
  return m.branding?.modelBrand ?? m.icon;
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
  return source === 'local' || source === 'thirdParty' ? source : undefined;
}

export function fetchManagedCatalog(
  backend: string,
  refresh: boolean,
  source: ManagedRuntimeSource,
): Promise<BackendModelCatalog | null> {
  const src = managedCatalogSource(source);
  const opts = {
    ...(refresh ? { refresh: true } : {}),
    ...(src ? { source: src } : {}),
  };
  return harnessClient
    .modelCatalog(backend as HarnessTabMeta['backend'], opts)
    .then(validCatalog)
    .catch(() => null);
}

export function catalogEfforts(catalog: BackendModelCatalog): ReasoningEffort[] {
  const set = new Set(catalog.models.flatMap((m) => m.efforts));
  return EFFORT_ORDER.filter((e) => set.has(e));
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
