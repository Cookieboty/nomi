/**
 * 会话进行中的渲染侧边界：当前会话不能无限堆积完整 steps / 大段轨迹，
 * 否则用着用着主线程与内存会被拖死（与首屏分页互补）。
 */
import type { ChatMessage } from '../../types/chat';
import { coalesceTraceEvents } from '../../utils/toolTrace';
import type { HarnessTabMessage, HarnessTraceEvent } from '../harnessClient';

import { DISPLAY_MAX_BYTES, DISPLAY_PAGE_LIMIT, approxChars, approxJsonLength } from './types';

/** 进行中会话在渲染进程里最多保留的消息条数（尾部窗口；更早的可再 load-earlier） */
export const DISPLAY_SESSION_LIMIT = Math.max(DISPLAY_PAGE_LIMIT * 2, 80);

/** display 轨迹里单个大字段最多保留的字符（与 Go displayTraceFieldMax 对齐量级） */
export const DISPLAY_TRACE_FIELD_MAX = 2048;

/** 存入渲染侧缓存的单条消息最大轨迹事件数（先合并相邻 thinking 碎片后再截尾） */
export const DISPLAY_CACHE_TRACE_EVENTS = 1000;

/** 已结束消息在界面上参与 reduce / 时间线的轨迹事件上限（超出保留尾部） */
export const DISPLAY_SETTLED_TRACE_EVENTS = 120;

function truncateText(s: string, max: number): string {
  if (s.length <= max) return s;
  return `${s.slice(0, max)}…`;
}

const slimTraceCache = new WeakMap<
  readonly HarnessTraceEvent[],
  Map<string, HarnessTraceEvent[]>
>();

/**
 * 合并相邻同段 thinking 碎片、按 maxEvents 取尾，并截断轨迹事件里可能巨大的字段
 * （就地复制需要修改的事件，不改动入参对象）。结果按输入数组引用缓存，
 * 避免同一帧内多次调用破坏下游 WeakMap 缓存。
 */
export function slimTraceForDisplay(
  trace: readonly HarnessTraceEvent[] | undefined,
  maxField = DISPLAY_TRACE_FIELD_MAX,
  maxEvents?: number,
): HarnessTraceEvent[] | undefined {
  if (!trace?.length) return trace as HarnessTraceEvent[] | undefined;
  const cacheKey = `${maxField}:${maxEvents ?? 'all'}`;
  let byOpts = slimTraceCache.get(trace);
  const cached = byOpts?.get(cacheKey);
  if (cached) return cached;
  const coalesced = coalesceTraceEvents(trace);
  const src =
    maxEvents && coalesced.length > maxEvents
      ? coalesced.slice(coalesced.length - maxEvents)
      : coalesced;
  let changed = coalesced !== trace || src.length !== coalesced.length;
  const out = src.map((ev) => {
    let next: HarnessTraceEvent | undefined;
    for (const key of ['input', 'output', 'detail', 'text', 'markdown'] as const) {
      const v = (ev as Record<string, unknown>)[key];
      if (typeof v !== 'string' || v.length <= maxField) continue;
      if (!next) next = { ...ev };
      (next as Record<string, unknown>)[key] = truncateText(v, maxField);
      changed = true;
    }
    return next ?? ev;
  });
  const result = changed ? out : (trace as HarnessTraceEvent[]);
  if (!byOpts) {
    byOpts = new Map();
    slimTraceCache.set(trace, byOpts);
  }
  byOpts.set(cacheKey, result);
  return result;
}

const slimmedMessages = new WeakSet<ChatMessage>();

/**
 * 渲染用消息：去掉 steps（发送时再取 full），并合并、限量与截断轨迹大字段。
 * 不碰 content / id / role 等展示必需字段。
 */
export function slimChatMessageForDisplay(message: ChatMessage): ChatMessage {
  if (slimmedMessages.has(message)) return message;
  const hasSteps = message.steps != null && message.steps !== '';
  const slimTrace = slimTraceForDisplay(
    message.trace,
    DISPLAY_TRACE_FIELD_MAX,
    DISPLAY_CACHE_TRACE_EVENTS,
  );
  if (!hasSteps && slimTrace === message.trace) {
    slimmedMessages.add(message);
    return message;
  }
  const next: ChatMessage = { ...message };
  if (hasSteps) delete next.steps;
  if (slimTrace !== message.trace) {
    if (slimTrace) next.trace = slimTrace;
    else delete next.trace;
  }
  slimmedMessages.add(next);
  return next;
}

export function slimChatMessagesForDisplay(messages: readonly ChatMessage[]): ChatMessage[] {
  let changed = false;
  const out = messages.map((m) => {
    const s = slimChatMessageForDisplay(m);
    if (s !== m) changed = true;
    return s;
  });
  return changed ? out : (messages as ChatMessage[]);
}

/**
 * 保留尾部窗口：条数与字节预算双约束。dropped > 0 时调用方应标记 hasEarlier。
 */
export function fitDisplayMessages(
  messages: readonly ChatMessage[],
  opts?: { maxCount?: number; maxBytes?: number },
): { messages: ChatMessage[]; dropped: number } {
  const maxCount = opts?.maxCount ?? DISPLAY_SESSION_LIMIT;
  const maxBytes = opts?.maxBytes ?? DISPLAY_MAX_BYTES;
  if (messages.length === 0) return { messages: messages as ChatMessage[], dropped: 0 };
  let start = 0;
  if (messages.length > maxCount) start = messages.length - maxCount;
  let n = 0;
  for (let i = start; i < messages.length; i++) n += approxJsonLength(messages[i]!) + 1;
  while (start < messages.length - 1 && n > maxBytes) {
    n -= approxJsonLength(messages[start]!) + 1;
    start++;
  }
  if (start === 0) return { messages: messages as ChatMessage[], dropped: 0 };
  return { messages: messages.slice(start) as ChatMessage[], dropped: start };
}

/** 瘦身 + 尾部裁剪（会话进行中写入缓存 / UI 状态时用） */
export function boundDisplayMessages(
  messages: readonly ChatMessage[],
  opts?: { maxCount?: number; maxBytes?: number },
): { messages: ChatMessage[]; dropped: number; slimmed: boolean } {
  const slimmedList = slimChatMessagesForDisplay(messages);
  const slimmed = slimmedList !== messages;
  const fitted = fitDisplayMessages(slimmedList, opts);
  return { messages: fitted.messages, dropped: fitted.dropped, slimmed };
}

/** CLI 标签消息显示瘦身：截断 trace 里超大工具输出并限制单条轨迹事件数 */
export function slimHarnessMessageForDisplay(message: HarnessTabMessage): HarnessTabMessage {
  if (!message || typeof message !== 'object') return message;
  const slimTrace = slimTraceForDisplay(
    message.trace,
    DISPLAY_TRACE_FIELD_MAX,
    DISPLAY_CACHE_TRACE_EVENTS,
  );
  if (slimTrace === message.trace) return message;
  const next: HarnessTabMessage = { ...message };
  if (slimTrace) next.trace = slimTrace;
  else delete next.trace;
  return next;
}

export function slimHarnessMessagesForDisplay(
  messages: readonly HarnessTabMessage[],
): HarnessTabMessage[] {
  if (!Array.isArray(messages)) return [] as HarnessTabMessage[];
  let changed = false;
  const out = messages.map((m) => {
    const s = slimHarnessMessageForDisplay(m);
    if (s !== m) changed = true;
    return s;
  });
  return changed ? out : (messages as HarnessTabMessage[]);
}

export { approxChars, DISPLAY_MAX_BYTES, DISPLAY_PAGE_LIMIT };
