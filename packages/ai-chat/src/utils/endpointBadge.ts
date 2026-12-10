import {
  BUILTIN_CLI_ORDER,
  byCli,
  cliFullName,
  cliName,
  isBuiltinCliId,
} from '@nomi-ai/cli-catalog';
/**
 * 端点徽标：短标签 + 与灵动岛一致的色调（claude 橙、codex 蓝、dsh 蓝紫、grok 黑、nomi 珊瑚）。
 */
import { brand } from '@nomi-ai/types';

import type { ConversationBackend } from '../types/chat';
import { isExtAgentBackend } from '../types/chat';

/** Built-in conversation backends used by icon/name tables (external ext.* use 'other'). */
export type BuiltinEndpointBackend = 'nomi' | Exclude<ConversationBackend, `ext.${string}`>;

/** 图标与名称用的端点：对话后端，加上「other」（舰队等处认出的非内置 agent，统称 CLI、画通用终端图标） */
export type EndpointKey = BuiltinEndpointBackend | 'other';

/** 端点名称：统一为 Nomi / Claude Code / Codex / dsh / Grok / Gemini（专有名词不翻译） */
export const ENDPOINT_NAME: Record<EndpointKey, string> = {
  nomi: brand.appName,
  ...byCli(cliName),
  other: 'CLI',
};

export const ENDPOINT_FULL: Record<BuiltinEndpointBackend, () => string> = {
  nomi: () => brand.appName,
  ...byCli((id) => () => cliFullName(id)),
};

/** CSS 变量友好的 data-ep 值，样式见 Sidebar */
export const ENDPOINT_CSS: Record<BuiltinEndpointBackend, string> = {
  nomi: 'nomi',
  ...byCli((id) => id),
};

export const CLI_BACKENDS: readonly BuiltinEndpointBackend[] = BUILTIN_CLI_ORDER;

export function isBuiltinEndpointBackend(b: ConversationBackend): b is BuiltinEndpointBackend {
  return b === 'nomi' || isBuiltinCliId(b);
}

export function endpointKeyOf(b: ConversationBackend): EndpointKey {
  return isExtAgentBackend(b) ? 'other' : b;
}

export function endpointFullName(b: ConversationBackend): string {
  if (isExtAgentBackend(b)) return b.slice(4) || b;
  return ENDPOINT_FULL[b]();
}

export function isCliBackend(b: ConversationBackend): boolean {
  return b !== 'nomi' && !isExtAgentBackend(b);
}

/** 将托管运行时标识（如 'api' / 'claude' / 自定义 id）映射为展示用的端点键。 */
export function runtimeEndpointKey(runtimeBackend: string | undefined): EndpointKey {
  const id = runtimeBackend?.trim();
  if (!id || id === 'api' || id === 'nomi') return 'nomi';
  if (isExtAgentBackend(id)) return 'other';
  return isBuiltinCliId(id) ? id : 'other';
}

export function endpointDisplayName(b: ConversationBackend): string {
  if (isExtAgentBackend(b)) return b.slice(4) || b;
  return ENDPOINT_NAME[b as BuiltinEndpointBackend] ?? b;
}

/** 解析会话在列表中实际使用的执行底座图标键：CLI 会话取自身 backend，Nomi 会话取当前托管底座。 */
export function sessionEndpointKey(meta: {
  backend: ConversationBackend;
  runtimeBackend?: string;
}): EndpointKey {
  if (isExtAgentBackend(meta.backend)) return 'other';
  return meta.backend !== 'nomi'
    ? (meta.backend as BuiltinEndpointBackend)
    : runtimeEndpointKey(meta.runtimeBackend);
}

/** 解析会话底座的展示名称（用于辅助无障碍标签）。 */
export function sessionEndpointLabel(meta: {
  backend: ConversationBackend;
  runtimeBackend?: string;
}): string {
  const key = sessionEndpointKey(meta);
  if (key === 'other') {
    const raw = meta.runtimeBackend?.trim();
    if (raw) return raw;
  }
  return ENDPOINT_NAME[key];
}
