/**
 * 工具调用的文件 diff 提取、统计与带容量限制的 LRU 缓存。
 */
import { t } from '@nomi-ai/ui';

import {
  parseJsonObject as parseInput,
  PATH_KEYS,
  pickFirstString as firstString,
} from '../focusSummary';
import { diffAllAdded, diffStrings, parsePatch, type DiffResult } from '../lineDiff';

import { classifyTool } from './classify';
import type { ToolCall } from './types';

// ───────────────────────── diff ─────────────────────────

export interface FileDiff {
  file: string;
  /** 变更类型（来自 codex file_change） */
  changeKind?: string;
  diff: DiffResult;
  /** 没有可展示的行内容（只知道改了哪些文件） */
  summaryOnly?: boolean;
  /** 增删行数 / 补丁不能精确重建（如 replaceAll 但没拿到替换次数）：统计不完整，界面应提示 */
  statsIncomplete?: boolean;
  /**
   * 单行 replaceAll 且替换了多次：按「单次行差 × 次数」给出启发式增删数。
   * 同一行可能有多处匹配，所以次数不一定等于行数；界面仍显示这个增删数，并提示统计不完整。
   */
  statsApproximate?: boolean;
}

/** diff 缓存上限：会话聚合每次会按序走完全部编辑调用，上限过小时 LRU 也会整轮失效 */
export const DIFF_CACHE_MAX = 1000;
/** 再按键长（写入 / 编辑的整段文件内容）限总量：条数上限挡不住大文件，否则关掉的会话也一直占着几百 MB */
export const DIFF_CACHE_MAX_CHARS = 2_000_000;
/**
 * 按参数字符串缓存（LRU：命中时移到末尾，满了淘汰最久未用的）。
 * 不按 ToolCall 对象缓存：reduceTrace 每次都新建调用对象，且运行中的调用会被就地补全。
 * 键直接用 input 原串（与 trace 事件共享同一个字符串对象，哈希只算一次、相等比较走指针），
 * 不再拼 `name + input` 这种每次都要重新哈希整段文件内容的新串；name 存在值里校验。
 */
const diffCache = new Map<
  string,
  { name: string; output: string | undefined; diffs: FileDiff[] }
>();
let diffCacheChars = 0;

/** 编辑 / 写入类调用 → 每个文件一份 diff；识别不了返回空数组（按名称 + 参数缓存，避免每次渲染重算 LCS） */
export function diffsOf(call: ToolCall): FileDiff[] {
  const key = call.input ?? '';
  const hit = diffCache.get(key);
  if (hit && hit.name === call.name && hit.output === call.output) {
    diffCache.delete(key);
    diffCache.set(key, hit);
    return hit.diffs;
  }
  const diffs = computeDiffs(call);
  if (hit) {
    diffCache.delete(key);
    diffCacheChars -= key.length;
  }
  while (
    diffCache.size > 0 &&
    (diffCache.size >= DIFF_CACHE_MAX || diffCacheChars + key.length > DIFF_CACHE_MAX_CHARS)
  ) {
    const oldest = diffCache.keys().next().value as string;
    diffCache.delete(oldest);
    diffCacheChars -= oldest.length;
  }
  diffCache.set(key, { name: call.name, output: call.output, diffs });
  diffCacheChars += key.length;
  return diffs;
}

function parseUnifiedDiffOutput(output: string | undefined): FileDiff[] {
  if (!output || !/^---\s+/m.test(output) || !/^\+\+\+\s+/m.test(output)) return [];
  const chunks = output
    .split(/(?=^---\s+)/m)
    .filter((c) => /^---\s+/m.test(c) && /^\+\+\+\s+/m.test(c));
  const out: FileDiff[] = [];
  for (const chunk of chunks) {
    const plusMatch = /^\+\+\+\s+(?:b\/)?(.+?)(?:\t.*)?$/m.exec(chunk);
    const minusMatch = /^---\s+(?:a\/)?(.+?)(?:\t.*)?$/m.exec(chunk);
    const rawFile = (plusMatch?.[1] ?? minusMatch?.[1] ?? '').trim();
    const file = rawFile === '/dev/null' ? (minusMatch?.[1]?.trim() ?? '') : rawFile;
    const diff = parsePatch(chunk);
    if (
      diff.lines.length > 0 &&
      (diff.added > 0 || diff.removed > 0 || diff.lines.some((l) => l.type === 'hunk'))
    ) {
      out.push({ file, diff });
    }
  }
  return out;
}

/** 内置 fs_edit 的返回值 `{ path, replacements, undoId }` 里替换了多少次；拿不到返回 undefined */
export function replacementCount(output: string | undefined): number | undefined {
  if (!output) return undefined;
  let n: unknown;
  try {
    n = (JSON.parse(output) as { replacements?: unknown } | null)?.replacements;
  } catch {
    const m = /"replacements"\s*:\s*(\d+)/.exec(output);
    n = m ? Number(m[1]) : undefined;
  }
  return typeof n === 'number' && Number.isFinite(n) && n >= 1 ? Math.floor(n) : undefined;
}

function computeDiffs(call: ToolCall): FileDiff[] {
  const kind = classifyTool(call.name);
  if (kind !== 'edit' && kind !== 'write') {
    return [];
  }
  const o = parseInput(call.input);
  const rawPatch = !o && call.input ? call.input : undefined;
  if (rawPatch) {
    const diff = parsePatch(rawPatch);
    const file =
      /^\*\*\* (?:Update|Add|Delete) File: (.+)$/m.exec(rawPatch)?.[1] ?? t('ui.usage-tools.patch');
    if (diff.lines.length) return [{ file, diff }];
    return parseUnifiedDiffOutput(call.output);
  }
  if (!o) return parseUnifiedDiffOutput(call.output);
  const file = firstString(o, PATH_KEYS) ?? '';

  const changes = o.changes;
  if (Array.isArray(changes) && changes.length) {
    return changes.map((c) => {
      const row = (c ?? {}) as { path?: unknown; kind?: unknown; diff?: unknown };
      const diff =
        typeof row.diff === 'string' ? parsePatch(row.diff) : { lines: [], added: 0, removed: 0 };
      return {
        file: typeof row.path === 'string' ? row.path : '',
        changeKind: typeof row.kind === 'string' ? row.kind : undefined,
        diff,
        summaryOnly: diff.lines.length === 0,
      };
    });
  }

  const patch = firstString(o, ['patch', 'diff', 'unified_diff']);
  if (patch) return [{ file, diff: parsePatch(patch) }];

  const edits = Array.isArray(o.edits) ? (o.edits as Array<Record<string, unknown>>) : null;
  const pairs = edits ?? [o];
  /** replaceAll 一次调用替换了多少次（内置 fs_edit 的返回值里有 replacements；其它来源没有） */
  const replacements = replacementCount(call.output);
  const results: DiffResult[] = [];
  /** 单行 old/new 的 replaceAll：同一行可能有多处匹配，次数≠行数，只能给出启发式并标不完整 */
  let replaceAllLineAmbiguous = false;
  for (const e of pairs) {
    const oldS = firstString(e, [
      'old_string',
      'old_str',
      'oldText',
      'old_text',
      'old',
      'search',
      'Target',
    ]);
    const newS =
      typeof e.new_string === 'string'
        ? e.new_string
        : typeof e.new_str === 'string'
          ? e.new_str
          : typeof e.newText === 'string'
            ? e.newText
            : typeof e.new_text === 'string'
              ? e.new_text
              : typeof e.replace === 'string'
                ? e.replace
                : typeof e.Replacement === 'string'
                  ? e.Replacement
                  : undefined;
    if (newS === undefined) continue;
    const one = diffStrings(oldS ?? '', newS);
    // replaceAll=true：参数只有一组 old/new，但工具实际替换了多次（replacements）。
    // 按「单次替换的行差 × 次数」放大（不是把匹配次数直接当行数：一次 old 两行、new 三行
    // 且 replacements=2 → +6 −4）。只有一对编辑且返回了 replacements 时才能确定次数。
    // 单行 token 时同一行可出现多处匹配，次数不能当行数 → 仍按次数给出启发式增删数，并另标近似。
    const replaceAll = e.replaceAll === true || e.replace_all === true;
    const repeat =
      replaceAll && pairs.length === 1 && replacements !== undefined ? replacements : 1;
    if (
      replaceAll &&
      replacements !== undefined &&
      replacements > 1 &&
      !(oldS ?? '').includes('\n') &&
      !newS.includes('\n')
    ) {
      replaceAllLineAmbiguous = true;
    }
    for (let k = 0; k < Math.max(1, repeat); k++) results.push(one);
  }
  if (results.length) {
    const merged: DiffResult = { lines: [], added: 0, removed: 0 };
    results.forEach((r, i) => {
      if (i > 0) merged.lines.push({ type: 'hunk', text: '…' });
      merged.lines.push(...r.lines);
      merged.added += r.added;
      merged.removed += r.removed;
    });
    const replaceAllIncomplete =
      pairs.some((e) => e.replaceAll === true || e.replace_all === true) &&
      (replacements === undefined || pairs.length > 1);
    return [
      {
        file,
        diff: merged,
        ...(replaceAllIncomplete ? { statsIncomplete: true } : {}),
        ...(!replaceAllIncomplete && replaceAllLineAmbiguous ? { statsApproximate: true } : {}),
      },
    ];
  }
  const content =
    typeof o.content === 'string'
      ? o.content
      : typeof o.text === 'string'
        ? o.text
        : typeof o.Content === 'string'
          ? o.Content
          : undefined;
  if (content !== undefined && (kind === 'write' || kind === 'edit'))
    return [{ file, diff: diffAllAdded(content) }];
  return parseUnifiedDiffOutput(call.output);
}

export function diffStats(
  call: ToolCall,
): { added: number; removed: number; files: number } | null {
  const d = diffsOf(call);
  if (!d.length) return null;
  return {
    added: d.reduce((n, x) => n + x.diff.added, 0),
    removed: d.reduce((n, x) => n + x.diff.removed, 0),
    files: d.length,
  };
}
