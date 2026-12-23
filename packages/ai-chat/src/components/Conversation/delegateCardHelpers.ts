/**
 * DelegateCard 纯解析与兜底工具：
 * - 兼容历史被 400 字硬截断的 delegate_to_cli 入参/输出 JSON；
 * - 标签复用导致失去汇报时，按任务目标从子任务消息中定位对应轮次的回复；
 * - 统一解析卡片展示用的模型 / 上游实际模型 / 思考深度。
 */
import type { DelegateResult } from '../../services/delegateClient';
import type { HarnessTabMessage, HarnessTabMeta } from '../../services/harnessClient';
import { parseInput } from '../../utils/toolTrace';

/**
 * 内核只保留回复的结尾（开头换成「…」）：截断点落在代码块中间时，剩下的第一个 ``` 其实是收尾，
 * 原样渲染会把后面的正文全当成代码。在开头补回一个围栏。
 */
export function balanceCutFence(s: string): string {
  if (!s.startsWith('…')) return s;
  const fences = s.split('\n').filter((l) => /^\s*(```|~~~)/.test(l)).length;
  if (fences % 2 === 0) return s;
  return `…\n\n\`\`\`\n${s.slice(1)}`;
}

/** 交给模型时包的 <cli-output> 边界与说明行去掉，只留 agent 的原话 */
export function plainSummary(s: string): string {
  const trimmed = s.trim();
  const full = /^<cli-output>\n[^\n]*\n([\s\S]*)\n<\/cli-output>$/.exec(trimmed);
  if (full) return balanceCutFence(full[1]!.trim());
  const headOnly = /^<cli-output>\n[^\n]*\n([\s\S]*)$/.exec(trimmed);
  if (headOnly) {
    return balanceCutFence(headOnly[1]!.replace(/\n?<\/cli-output>\s*$/, '').trim());
  }
  return balanceCutFence(trimmed);
}

/** 从可能被截断的 JSON 对象文本中按 key 提取字符串值（支持未闭合尾部与基本转义） */
function extractJsonStringField(raw: string, key: string): string | undefined {
  const re = new RegExp(`"${key}"\\s*:\\s*"`);
  const match = re.exec(raw);
  if (!match) return undefined;
  let i = match.index + match[0].length;
  let out = '';
  while (i < raw.length) {
    const ch = raw[i]!;
    if (ch === '\\') {
      if (i + 1 >= raw.length) break;
      const next = raw[i + 1]!;
      switch (next) {
        case '"':
          out += '"';
          i += 2;
          break;
        case '\\':
          out += '\\';
          i += 2;
          break;
        case '/':
          out += '/';
          i += 2;
          break;
        case 'b':
          out += '\b';
          i += 2;
          break;
        case 'f':
          out += '\f';
          i += 2;
          break;
        case 'n':
          out += '\n';
          i += 2;
          break;
        case 'r':
          out += '\r';
          i += 2;
          break;
        case 't':
          out += '\t';
          i += 2;
          break;
        case 'u': {
          const hex = raw.slice(i + 2, i + 6);
          if (/^[0-9a-fA-F]{4}$/.test(hex)) {
            out += String.fromCharCode(parseInt(hex, 16));
            i += 6;
          } else {
            i = raw.length;
          }
          break;
        }
        default:
          out += next;
          i += 2;
          break;
      }
      continue;
    }
    if (ch === '"') return out;
    out += ch;
    i++;
  }
  return out || undefined;
}

/** 从可能截断的 JSON 对象片段中提取 report 子对象里的字符串字段 */
function extractNestedObjectSlice(raw: string, key: string): string | undefined {
  const re = new RegExp(`"${key}"\\s*:\\s*\\{`);
  const m = re.exec(raw);
  if (!m) return undefined;
  return raw.slice(m.index + m[0].length - 1);
}

/** 解析 delegate_to_cli 入参，兼容历史被截断的 JSON 文本 */
export function parseDelegateInputFallback(
  raw: string | undefined,
): Record<string, unknown> | null {
  const parsed = parseInput(raw);
  if (parsed) return parsed;
  if (!raw || !raw.trimStart().startsWith('{')) return null;
  const out: Record<string, unknown> = {};
  for (const key of ['goal', 'cli', 'model', 'preset', 'reasoning_effort'] as const) {
    const val = extractJsonStringField(raw, key);
    if (val !== undefined) out[key] = val;
  }
  return Object.keys(out).length ? out : null;
}

/** 解析 delegate_to_cli 输出，兼容历史被 400 字硬截断的非法 JSON */
export function parseDelegateOutputFallback(output: string | undefined): {
  result?: DelegateResult;
  error?: { code: string; message: string };
  partial?: boolean;
} {
  if (!output) return {};
  try {
    const o = JSON.parse(output) as {
      ok?: boolean;
      data?: DelegateResult;
      error?: { code: string; message: string };
    };
    if (o.ok && o.data) return { result: o.data };
    if (o.ok === false && o.error) return { error: o.error };
  } catch {
    /* 历史轨迹可能被截断：继续做容错字段提取 */
  }
  const trimmed = output.trimStart();
  if (!trimmed.startsWith('{')) return {};

  if (/"ok"\s*:\s*false/.test(trimmed)) {
    const errSlice = extractNestedObjectSlice(trimmed, 'error') ?? trimmed;
    const code = extractJsonStringField(errSlice, 'code') ?? 'error';
    const message = extractJsonStringField(errSlice, 'message') ?? '';
    if (message) return { error: { code, message }, partial: true };
  }

  const taskId = extractJsonStringField(trimmed, 'taskId');
  const tabId = extractJsonStringField(trimmed, 'tabId');
  const cli = extractJsonStringField(trimmed, 'cli');
  const model = extractJsonStringField(trimmed, 'model');
  const responseModel = extractJsonStringField(trimmed, 'responseModel');
  const reasoningEffort = extractJsonStringField(trimmed, 'reasoningEffort');
  const statusRaw = extractJsonStringField(trimmed, 'status');
  const errorText = extractJsonStringField(trimmed, 'error');
  const summary = extractJsonStringField(trimmed, 'summary');
  const reportSlice = extractNestedObjectSlice(trimmed, 'report');
  const reportDone = reportSlice ? extractJsonStringField(reportSlice, 'done') : undefined;
  const reportUnfinished = reportSlice
    ? extractJsonStringField(reportSlice, 'unfinished')
    : undefined;
  const reportNeedsUser = reportSlice
    ? extractJsonStringField(reportSlice, 'needsUser')
    : undefined;

  const hasSignal = Boolean(
    taskId || tabId || cli || statusRaw || errorText || summary || reportDone,
  );
  if (!hasSignal) return {};

  const status: DelegateResult['status'] =
    statusRaw === 'running' ||
    statusRaw === 'done' ||
    statusRaw === 'error' ||
    statusRaw === 'cancelled'
      ? statusRaw
      : errorText
        ? 'error'
        : 'done';

  const result: DelegateResult = {
    taskId: taskId ?? tabId ?? '',
    // 历史截断 JSON 未留 cli 字段时留空，交给外层从 openTab.backend 兜底，绝不伪造成 claude
    cli: (cli ?? '') as DelegateResult['cli'],
    status,
    summary: summary ?? '',
    filesVerified: false,
    approvals: { asked: 0, denied: 0, timedOut: 0 },
    durationMs: 0,
    ...(tabId ? { tabId } : {}),
    ...(model ? { model } : {}),
    ...(responseModel ? { responseModel } : {}),
    ...(reasoningEffort ? { reasoningEffort } : {}),
    ...(errorText ? { error: errorText } : {}),
    ...(reportDone !== undefined
      ? {
          report: {
            done: reportDone,
            changedFiles: [],
            ...(reportUnfinished ? { unfinished: reportUnfinished } : {}),
            ...(reportNeedsUser ? { needsUser: reportNeedsUser } : {}),
          },
        }
      : {}),
  };
  return { result, partial: true };
}

/**
 * 从子任务标签的消息列表中定位对应 goal 那一轮的助手回复。
 * 多轮复用且 goal 为空或过短时返回 null，避免串台到别的轮次。
 */
export function matchChildReplyForGoal(
  messages: readonly HarnessTabMessage[] | null | undefined,
  goal: string,
): string | null {
  if (!messages?.length) return null;
  const cleanGoal = goal.trim().replace(/[…]+$/, '').trim();

  const replyAfterUser = (userIdx: number): string | null => {
    let last = '';
    for (let i = userIdx + 1; i < messages.length; i++) {
      const m = messages[i]!;
      if (m.role === 'user') break;
      if (m.role === 'assistant' && m.content.trim()) last = m.content.trim();
    }
    return last || null;
  };

  if (cleanGoal.length >= 6) {
    const anchor = cleanGoal.slice(0, Math.min(cleanGoal.length, 48));
    for (let i = 0; i < messages.length; i++) {
      const m = messages[i]!;
      if (m.role !== 'user') continue;
      if (m.content.includes(anchor)) {
        const hit = replyAfterUser(i);
        if (hit) return hit;
      }
    }
  }

  // 单轮对话且 goal 为空时才安全回退
  const users = messages.filter((m) => m.role === 'user');
  if (!cleanGoal && users.length === 1) {
    const idx = messages.findIndex((m) => m.role === 'user');
    return idx >= 0 ? replyAfterUser(idx) : null;
  }
  return null;
}

export interface DelegateModelInfo {
  model: string | null;
  responseModel: string | null;
  reasoningEffort: string | null;
}

/** 统一解析委派卡片展示用的模型、上游实际返回模型与思考深度 */
export function resolveDelegateModelInfo(opts: {
  result?: DelegateResult;
  followUp?: DelegateResult;
  tab?: HarnessTabMeta | null;
  openTab?: HarnessTabMeta | null;
  input?: Record<string, unknown> | null;
}): DelegateModelInfo {
  const { result, followUp, tab, openTab, input } = opts;
  const inputModel =
    typeof input?.model === 'string' && input.model.trim() ? input.model.trim() : null;
  const inputEffort =
    typeof input?.reasoning_effort === 'string' && input.reasoning_effort.trim()
      ? input.reasoning_effort.trim()
      : null;

  const pick = (...vals: Array<string | null | undefined>): string | null => {
    for (const v of vals) {
      if (typeof v === 'string' && v.trim()) return v.trim();
    }
    return null;
  };

  const model = pick(
    result?.model,
    result?.usage?.model,
    followUp?.model,
    followUp?.usage?.model,
    tab?.lastServedRef,
    tab?.modelOverride,
    openTab?.lastServedRef,
    openTab?.modelOverride,
    inputModel,
  );
  const responseModel = pick(
    result?.responseModel,
    result?.usage?.responseModel,
    followUp?.responseModel,
    followUp?.usage?.responseModel,
  );
  const reasoningEffort = pick(
    result?.reasoningEffort,
    tab?.reasoningEffort,
    openTab?.reasoningEffort,
    inputEffort,
  );
  return { model, responseModel, reasoningEffort };
}
