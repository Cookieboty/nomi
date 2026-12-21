/**
 * @nomi-ai/cli-catalog：内置 agent 的清单与界面信息（docs/development/coding-agents.md）。
 * 只有纯数据与纯函数（清单、界面信息、id、权限档位、终端命令转义），Node 版与 Go 版共用的视图也 import；
 * 内核实现在 apps/desktop-go/internal/cliplugins。
 */

import { manifest as antigravity } from './antigravity/manifest';
import { manifest as claude } from './claude/manifest';
import { manifest as codex } from './codex/manifest';
import { manifest as cursor } from './cursor/manifest';
import { manifest as dsh } from './dsh/manifest';
import { manifest as gemini } from './gemini/manifest';
import { BUILTIN_CLI_IDS, type BuiltinCliId } from './generated/ids';
import { manifest as grok } from './grok/manifest';
import { manifest as kimi } from './kimi/manifest';
import type { CliManifest } from './manifest';
import { manifest as minimax } from './minimax/manifest';
import { rendererInfo, type CliRendererInfo } from './shared/renderer';

export { BUILTIN_CLI_IDS, type BuiltinCliId };
export type { CliRendererInfo };
export * from './manifest';
export * from './shared/permissions';
export * from './shared/terminal';

/**
 * Agents id：内置的是 BuiltinCliId；外部声明式插件（P10）的 id 也是字符串，
 * 所以 CliId 接受任意字符串，同时保留内置 id 的补全。
 */
export type CliId = BuiltinCliId | (string & {});

export function isBuiltinCliId(v: unknown): v is BuiltinCliId {
  return typeof v === 'string' && (BUILTIN_CLI_IDS as readonly string[]).includes(v);
}

export const BUILTIN_MANIFESTS: Readonly<Record<BuiltinCliId, CliManifest>> = {
  antigravity,
  claude,
  codex,
  cursor,
  dsh,
  gemini,
  grok,
  kimi,
  minimax,
};

/**
 * 界面与名单里的顺序（先来的在前，新加的接在后面）；BUILTIN_CLI_IDS 是按 id 排序的。
 * 与 Go 内核的 builtin.Ordered 一致。
 */
export const BUILTIN_CLI_ORDER: readonly BuiltinCliId[] = [
  'claude',
  'codex',
  'dsh',
  'grok',
  'gemini',
  'kimi',
  'minimax',
  'antigravity',
  'cursor',
];

const dynamicManifests = new Map<string, CliManifest>();
const dynamicRenderers = new Map<string, CliRendererInfo>();
let dynamicOrder: string[] = [];
const dynamicManifestListeners = new Set<() => void>();

/** 订阅非内置动态 ACP 插件清单变更 */
export function subscribeDynamicCliManifests(listener: () => void): () => void {
  dynamicManifestListeners.add(listener);
  return () => {
    dynamicManifestListeners.delete(listener);
  };
}

/** 同步内核下发的非内置动态 ACP 插件清单（不会覆盖内置种子） */
export function registerDynamicCliManifests(manifests: readonly CliManifest[]): void {
  const prevSig = JSON.stringify(dynamicOrder.map((id) => [id, dynamicManifests.get(id)]));
  dynamicManifests.clear();
  dynamicRenderers.clear();
  const nextOrder: string[] = [];
  for (const m of manifests) {
    if (!m || typeof m.id !== 'string' || !m.id || isBuiltinCliId(m.id)) continue;
    if (dynamicManifests.has(m.id)) continue;
    dynamicManifests.set(m.id, m);
    dynamicRenderers.set(m.id, rendererInfo(m));
    nextOrder.push(m.id);
  }
  dynamicOrder = nextOrder;
  const nextSig = JSON.stringify(dynamicOrder.map((id) => [id, dynamicManifests.get(id)]));
  if (nextSig !== prevSig) {
    for (const listener of dynamicManifestListeners) listener();
  }
}

export function isRegisteredCliId(v: unknown): v is string {
  return isBuiltinCliId(v) || (typeof v === 'string' && dynamicManifests.has(v));
}

export function getCliManifest(id: string): CliManifest | undefined {
  return isBuiltinCliId(id) ? BUILTIN_MANIFESTS[id] : dynamicManifests.get(id);
}

export function getCliOrder(): readonly string[] {
  return dynamicOrder.length === 0 ? BUILTIN_CLI_ORDER : [...BUILTIN_CLI_ORDER, ...dynamicOrder];
}

export function getCliRenderer(id: string): CliRendererInfo | undefined {
  return isBuiltinCliId(id) ? BUILTIN_RENDERER[id] : dynamicRenderers.get(id);
}

/** 显示名（「Gemini」）；不是内置或动态插件的原样返回 */
export function cliName(id: string): string {
  return getCliManifest(id)?.displayName ?? id;
}

/** 完整名称（看板、用量、灵动岛：「Gemini CLI」；清单 fullName，缺省 = 显示名） */
export function cliFullName(id: string): string {
  return getCliManifest(id)?.fullName || cliName(id);
}

/** 各 CLI 自己的配置文件路径（只用于展示）；没有的返回 undefined */
export function cliConfigPath(id: string): string | undefined {
  return getCliManifest(id)?.configPath;
}

/**
 * Go 内核用的目录（生成到 apps/desktop-go/internal/cliplugins/catalog/catalog.json）：顺序与全部清单。
 * 清单只在本包写一次，内核读这份生成的文件（`pnpm -F @nomi-ai/cli-catalog gen:go`）。
 */
export function goCatalog(): {
  order: readonly BuiltinCliId[];
  manifests: Record<string, CliManifest>;
} {
  return { order: BUILTIN_CLI_ORDER, manifests: { ...BUILTIN_MANIFESTS } };
}

/** 按内置 id 建一张表（顺序同 BUILTIN_CLI_ORDER） */
export function byCli<T>(f: (id: BuiltinCliId) => T): Record<BuiltinCliId, T> {
  return Object.fromEntries(BUILTIN_CLI_ORDER.map((id) => [id, f(id)])) as Record<BuiltinCliId, T>;
}

/** 清单 capabilities 里的布尔能力（officialAccount、thirdParty、usageQuota、terminalCommand……） */
export function cliCapability(id: string, name: keyof CliManifest['capabilities']): boolean {
  return getCliManifest(id)?.capabilities[name] === true;
}

export const BUILTIN_RENDERER: Readonly<Record<BuiltinCliId, CliRendererInfo>> = {
  antigravity: rendererInfo(antigravity),
  claude: rendererInfo(claude),
  codex: rendererInfo(codex),
  cursor: rendererInfo(cursor),
  dsh: rendererInfo(dsh),
  gemini: rendererInfo(gemini),
  grok: rendererInfo(grok),
  kimi: rendererInfo(kimi),
  minimax: rendererInfo(minimax),
};
