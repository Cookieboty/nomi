/**
 * 统一的 Agent 模型 / 思考深度选择器核心数据层：
 * 收口 ModelControls/cliSource、NomiModelSwitch/managedHelpers、managedAdapter
 * 与 RunnerModelPicker/ModelEffortRow 间重复的常量、目录校验、缓存请求与推导逻辑。
 */
import { getCliManifest } from '@nomi-ai/cli-catalog';
import { useCallback, useEffect, useRef, useState } from 'react';

import { gatewayClient, gatewayClientAvailable } from './gatewayClient';
import {
  harnessClient,
  type BackendModelCatalog,
  type HarnessTabMeta,
  type ModelCatalogModel,
  type ReasoningEffort,
} from './harnessClient';

/** 官方来源标签的模型页里，CLI 自己那一页的标签 id（不会与网关供应商 id 冲突） */
export const OWN_TAB = '__cli';
/** 模型页里的特殊选项（值不含 `/`，与 `供应商/模型` 区分） */
export const CUSTOM = '__custom';

/** 思考深度档位由浅到深的统一顺序 */
export const EFFORT_ORDER: readonly ReasoningEffort[] = [
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
  'ultra',
];

/** 没有文档化思考深度控制的内置后端 */
const KNOWN_NO_REASONING_BACKENDS = new Set(['gemini', 'dsh']);

export function supportsReasoningEffort(backendId: string): boolean {
  if (KNOWN_NO_REASONING_BACKENDS.has(backendId)) return false;
  return Boolean(getCliManifest(backendId) || backendId);
}

/** 底座默认品牌图标（同时支持内置清单与动态 ACP 插件清单） */
export function cliFallbackBrand(backend: string): string | undefined {
  const m = getCliManifest(backend);
  if (!m) return undefined;
  return m.branding?.modelBrand ?? m.icon;
}

/** 将来源字符串归一化为目录查询接口接受的 `source` 参数 */
export function catalogSourceArg(source: string | undefined): 'local' | 'thirdParty' | undefined {
  return source === 'local' || source === 'thirdParty' ? source : undefined;
}

/** 主进程返回的模型目录结构校验：无效 / 空后端一律视为不支持 */
export function validCatalog(c: unknown): BackendModelCatalog | null {
  if (!c || typeof c !== 'object') return null;
  const cat = c as Partial<BackendModelCatalog>;
  if (typeof cat.backend !== 'string' || !Array.isArray(cat.models)) return null;
  const okModel = (m: unknown) =>
    !!m &&
    typeof (m as ModelCatalogModel).id === 'string' &&
    Array.isArray((m as ModelCatalogModel).efforts);
  if (!cat.models.every(okModel)) return null;
  if (cat.defaultModel && !okModel(cat.defaultModel)) return null;
  return { ...cat, defaultModel: cat.defaultModel ?? null } as BackendModelCatalog;
}

/** 目录里所有模型档位的并集（按 EFFORT_ORDER 排序） */
export function catalogEfforts(catalog: BackendModelCatalog): ReasoningEffort[] {
  const set = new Set(catalog.models.flatMap((m) => m.efforts));
  return EFFORT_ORDER.filter((e) => set.has(e));
}

const inflightCatalogs = new Map<string, Promise<BackendModelCatalog | null>>();

/** 带模块级并发去重的模型目录请求（已完成的结果仍由 harnessClient.cachedModelCatalog 统一管理） */
export function fetchCliModelCatalogCached(
  backend: string,
  refresh: boolean,
  source: string | undefined,
): Promise<BackendModelCatalog | null> {
  const src = catalogSourceArg(source);
  const key = `${backend}|${src ?? 'default'}`;
  if (!refresh) {
    const existing = inflightCatalogs.get(key);
    if (existing) return existing;
  }
  const opts = {
    ...(refresh ? { refresh: true } : {}),
    ...(src ? { source: src } : {}),
  };
  const promise = harnessClient
    .modelCatalog(backend as HarnessTabMeta['backend'], opts)
    .then(validCatalog)
    .catch(() => null)
    .finally(() => {
      if (inflightCatalogs.get(key) === promise) {
        inflightCatalogs.delete(key);
      }
    });
  inflightCatalogs.set(key, promise);
  return promise;
}

/** 统一订阅某个「后端 + 来源」的模型目录；第三方来源在网关变更时自动重拉 */
export function useCliModelCatalog(backend: string | null, source: string | undefined) {
  const key = backend ? `${backend}|${source ?? ''}` : '';
  const src = catalogSourceArg(source);
  const memCached = backend
    ? harnessClient.cachedModelCatalog(
        backend as HarnessTabMeta['backend'],
        src ? { source: src } : {},
      )
    : undefined;
  const cached = memCached === undefined ? undefined : validCatalog(memCached);
  const refreshSeqRef = useRef(0);
  const [st, setSt] = useState<{ key: string; catalog: BackendModelCatalog | null } | null>(null);
  const [refreshState, setRefreshState] = useState<{ key: string; value: boolean } | null>(null);
  const refreshing = refreshState?.key === key && refreshState.value;
  const catalog = key ? (st?.key === key ? st.catalog : cached) : undefined;

  useEffect(() => {
    refreshSeqRef.current += 1;
    if (!backend) {
      return;
    }
    let alive = true;
    const reqKey = `${backend}|${source ?? ''}`;
    const load = (force = false) =>
      void fetchCliModelCatalogCached(backend, force, source).then((c) => {
        if (alive) setSt({ key: reqKey, catalog: c });
      });
    load(false);
    const off =
      source === 'thirdParty' && gatewayClientAvailable()
        ? gatewayClient.onChanged(() => load(true))
        : () => undefined;
    return () => {
      alive = false;
      off();
    };
  }, [backend, source]);

  const refresh = useCallback(() => {
    if (!backend) return;
    const reqKey = key;
    const seq = ++refreshSeqRef.current;
    setRefreshState({ key: reqKey, value: true });
    void fetchCliModelCatalogCached(backend, true, source).then((c) => {
      if (refreshSeqRef.current !== seq) return;
      if (c) setSt({ key: reqKey, catalog: c });
      setRefreshState({ key: reqKey, value: false });
    });
  }, [backend, source, key]);

  return { catalog, refreshing, refresh };
}
