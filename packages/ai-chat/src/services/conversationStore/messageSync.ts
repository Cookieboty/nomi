import { createLogger } from '@nomi-ai/ui';

import type { ChatMessage } from '../../types/chat';
import {
  applyUpsertMessageToList,
  type ConversationKernel,
  type ConversationMeta,
  type ConversationSnapshot,
} from '../conversationKernel';
import { splitFileAttachments } from '../fileAttachments';

import {
  boundDisplayMessages,
  DISPLAY_SESSION_LIMIT,
  fitDisplayMessages,
  slimChatMessageForDisplay,
  slimChatMessagesForDisplay,
} from './displayBounds';
import type { ConversationMessageCache } from './messageCache';
import {
  approxChars,
  approxJsonLength,
  DISPLAY_MAX_BYTES,
  DISPLAY_PAGE_LIMIT,
  notifyConversationsChanged,
  PREVIEW_LEN,
  previewOf,
} from './types';
import type { ConversationWriteQueue } from './writeQueue';

const log = createLogger('conversationStore');

export function computeUpsertAfter(
  cached: readonly ChatMessage[],
  message: ChatMessage,
  afterId?: string,
): { mode: 'append' } | { mode: 'replace'; messages: ChatMessage[] } {
  const same = (m: ChatMessage) => m.id === message.id && m.role === message.role;
  const rest = cached.filter((m) => !same(m));
  const at = afterId ? rest.findIndex((m) => m.id === afterId) : -1;
  // 插在当前最后一条后面（回复还没落盘时，先存的用户消息就是最后一条）= 追加，不必整份 replace
  if (!cached.some(same) && (at < 0 || at === rest.length - 1)) {
    return { mode: 'append' };
  }
  const messages =
    at < 0 ? [...rest, message] : [...rest.slice(0, at + 1), message, ...rest.slice(at + 1)];
  return { mode: 'replace', messages };
}

export function resolveFirstUserPreview(
  id: string,
  maxLen: number,
  previews: Record<string, string>,
  cached: readonly ChatMessage[] | undefined,
  meta: ConversationMeta | undefined,
  onSavePreview: (meta: ConversationMeta, preview: string) => void,
): string {
  const fits = maxLen <= PREVIEW_LEN;
  const known =
    fits && Object.prototype.hasOwnProperty.call(previews, id) ? previews[id] : undefined;
  if (known !== undefined) return known.slice(0, maxLen);
  if (!cached) return '';
  if (fits && meta) {
    // 旧会话还没有预览：算一次记下来（随元信息写进内核）
    const preview = previewOf(cached);
    previews[id] = preview;
    onSavePreview(meta, preview);
    return preview.slice(0, maxLen);
  }
  const text = cached.find((m) => m.role === 'user')?.content ?? '';
  return splitFileAttachments(text).text.slice(0, maxLen);
}

export interface MessageSyncHost {
  readonly kernel: ConversationKernel | undefined;
  readonly cache: ConversationMessageCache;
  readonly queue: ConversationWriteQueue;
  getMaxMessages(): number;
  getMeta(id: string): ConversationMeta | undefined;
  getMessages(id: string): ChatMessage[];
  getCount(id: string): number;
  setCount(id: string, count: number): void;
  hasPreview(id: string): boolean;
  updatePreview(id: string, messages: readonly ChatMessage[]): { preview?: string };
  touchMeta(id: string, message?: ChatMessage): ConversationMeta | undefined;
  assertWritable(id: string): void;
  isDisposed(): boolean;
  applySnapshot(s: ConversationSnapshot): void;
}

/** 协调从内核加载消息与消息读写：并发去重、竞态重读、叠加未落盘写入及缓存/计数同步 */
export class ConversationMessageSync {
  /** 每个会话本地写过几次：加载期间又写了就重新加载，不用过期的结果 */
  private readonly writes = new Map<string, number>();
  private readonly loads = new Map<string, Promise<ChatMessage[]>>();
  /** 缓存窗口之上是否还有更早历史（首屏 display / 字节裁剪） */
  private readonly earlier = new Map<string, boolean>();
  private readonly earlierLoads = new Map<string, Promise<ChatMessage[]>>();
  private readonly host: MessageSyncHost;

  constructor(host: MessageSyncHost) {
    this.host = host;
  }

  bump(id: string): void {
    this.writes.set(id, (this.writes.get(id) ?? 0) + 1);
  }

  hasEarlier(id: string): boolean {
    return this.earlier.get(id) === true;
  }

  /** 缓存被丢掉时清掉 earlier 标记（下次 load 会重算） */
  forgetEarlier(id: string): void {
    this.earlier.delete(id);
  }

  /** 允许外部同步（如托管主对话窗口分页返回）更新 earlier 标记 */
  setEarlier(id: string, value: boolean): void {
    this.earlier.set(id, value);
  }

  /**
   * 向上翻页：按当前缓存首条 beforeId（或显式游标）再向内核取一页 display 消息并拼到前面。
   * 没有 earlier 且未传入显式游标时直接返回已有消息。
   */
  loadEarlier(
    id: string,
    opts?: { beforeId?: string; currentMessages?: readonly ChatMessage[] },
  ): Promise<ChatMessage[]> {
    if (!id || !this.host.kernel) return Promise.resolve(this.host.getMessages(id));
    if (!this.hasEarlier(id) && !opts?.beforeId) {
      return Promise.resolve(this.host.getMessages(id));
    }
    const inflight = this.earlierLoads.get(id);
    if (inflight) return inflight;
    const p = this.fetchEarlier(id, opts).finally(() => this.earlierLoads.delete(id));
    this.earlierLoads.set(id, p);
    return p;
  }

  /** 别的窗口写了：等自己的写完，重新取索引，丢掉变了的会话的缓存 */
  async refreshFromKernel(ids: string[]): Promise<void> {
    if (!this.host.kernel || this.host.isDisposed()) return;
    try {
      await this.host.queue.flush();
      if (this.host.queue.hasPendingWrites()) {
        // 自己还有没写进去的：内核的索引缺这些，先不套用，写进去之后再取
        this.host.queue.queueRefresh(ids);
        return;
      }
      // 写进去的条数：取快照这一个来回里又写进一条（新建会话 / 改元信息），快照就比它旧了
      const applied = this.host.queue.writeCount();
      const s = await this.host.kernel.state();
      if (
        this.host.isDisposed() ||
        this.host.queue.hasPendingWrites() ||
        this.host.queue.writeCount() !== applied
      ) {
        // 自己还有没写进去的 / 快照期间又有写入落地：套用会把刚建的会话从索引里抹掉、把已删的捧回来。
        // 留给队列空闲后那一次重新取索引（queueRefresh 在 drain 末尾触发），不在这里空转。
        if (!this.host.isDisposed()) this.host.queue.queueRefresh(ids);
        return;
      }
      this.host.applySnapshot(s);
      for (const id of ids) {
        this.host.cache.forget(id);
        this.forgetEarlier(id);
      }
      for (const id of [...this.host.cache.keys()]) {
        if (!this.host.getMeta(id)) {
          this.host.cache.forget(id);
          this.forgetEarlier(id);
        }
      }
      notifyConversationsChanged();
    } catch (e) {
      log.warn('conversation index refresh failed', e);
    }
  }

  load(id: string | undefined): Promise<ChatMessage[]> {
    if (!id) return Promise.resolve([]);
    const cached = this.host.cache.peek(id);
    if (cached || !this.host.kernel) return Promise.resolve(this.host.getMessages(id));
    const inflight = this.loads.get(id);
    if (inflight) return inflight;
    const p = this.fetchMessages(id).finally(() => this.loads.delete(id));
    this.loads.set(id, p);
    return p;
  }

  writeAppend(message: ChatMessage, id: string, quiet: boolean): void {
    this.host.assertWritable(id);
    const maxMessages = this.host.getMaxMessages();
    const cached =
      this.host.cache.peek(id) ??
      (!quiet && !this.host.kernel ? this.host.getMessages(id) : undefined);
    let preview: { preview?: string };
    if (cached) {
      // 内核写入仍用完整 message（含 steps）；缓存只留 display 瘦身 + 尾部窗口
      const displayMsg = this.host.kernel ? slimChatMessageForDisplay(message) : message;
      const merged = [...cached, displayMsg];
      const bounded = this.host.kernel
        ? boundDisplayMessages(merged, {
            maxCount: Math.min(DISPLAY_SESSION_LIMIT, maxMessages),
          })
        : { messages: merged.slice(-maxMessages), dropped: 0, slimmed: false };
      if (bounded.dropped > 0) this.earlier.set(id, true);
      const next = bounded.messages;
      const estimate = approxChars(next);
      this.host.cache.remember(id, next, estimate);
      // 条数以「已见窗口 + 丢掉的更早」为准：有 earlier 时至少不低于内核 count
      // 有内核时 earlier 表示还有更早；count 仍反映「展示窗口长度」以外的总量（至少推进 +1）
      this.host.setCount(
        id,
        this.hasEarlier(id) ? Math.max(this.host.getCount(id) + 1, next.length) : next.length,
      );
      preview = this.host.updatePreview(id, next);
    } else {
      // 没加载的会话（在后台回复完、已被淘汰）：只追加，不读整段历史；预览只在还没有时补上
      this.host.setCount(id, Math.min(maxMessages, this.host.getCount(id) + 1));
      preview =
        !quiet && !this.host.hasPreview(id) && message.role === 'user'
          ? this.host.updatePreview(id, [message])
          : {};
    }
    const meta = quiet ? this.host.getMeta(id) : this.host.touchMeta(id, message);
    this.bump(id);
    this.host.queue.enqueue({
      kind: 'append',
      id,
      messages: [message],
      ...(meta ? { meta } : {}),
      ...preview,
      max: maxMessages,
    });
  }

  writeReplace(id: string, messages: ChatMessage[], updateMeta: boolean): void {
    this.host.assertWritable(id);
    const maxMessages = this.host.getMaxMessages();
    // 持久化仍写完整近期历史；渲染缓存单独瘦身 + 裁窗，避免把 steps 又钉回当前会话
    const forKernel = messages.slice(-maxMessages);
    const bounded = this.host.kernel
      ? boundDisplayMessages(forKernel, {
          maxCount: Math.min(DISPLAY_SESSION_LIMIT, maxMessages),
        })
      : { messages: forKernel, dropped: 0, slimmed: false };
    this.earlier.set(id, bounded.dropped > 0);
    const forDisplay = bounded.messages;
    this.host.cache.remember(id, forDisplay, approxChars(forDisplay));
    this.host.setCount(id, forKernel.length);
    const preview = this.host.updatePreview(id, forDisplay);
    const meta = updateMeta ? this.host.touchMeta(id) : this.host.getMeta(id);
    this.bump(id);
    this.host.queue.enqueue({
      kind: 'replace',
      id,
      messages: forKernel,
      ...(meta ? { meta } : {}),
      ...preview,
    });
  }

  private async loadFullForMutation(id: string): Promise<ChatMessage[] | undefined> {
    if (!this.host.kernel) return this.host.cache.peek(id) ?? this.host.getMessages(id);
    try {
      return await this.loadFull(id);
    } catch {
      return undefined;
    }
  }

  private updateDisplayCacheAfterSingleMutation(
    id: string,
    nextRaw: ChatMessage[],
    countDelta: number,
  ): { preview?: string } {
    const maxMessages = this.host.getMaxMessages();
    const bounded = this.host.kernel
      ? boundDisplayMessages(nextRaw, {
          maxCount: Math.min(DISPLAY_SESSION_LIMIT, maxMessages),
        })
      : { messages: nextRaw.slice(-maxMessages), dropped: 0, slimmed: false };
    if (bounded.dropped > 0) this.earlier.set(id, true);
    const next = bounded.messages;
    this.host.cache.remember(id, next, approxChars(next));
    if (this.hasEarlier(id)) {
      this.host.setCount(
        id,
        Math.max(0, Math.max(this.host.getCount(id) + countDelta, next.length)),
      );
    } else {
      this.host.setCount(id, next.length);
    }
    return this.host.updatePreview(id, next);
  }

  private enqueueSingleUpsert(
    id: string,
    message: ChatMessage,
    cached: readonly ChatMessage[] | undefined,
    opts?: { afterId?: string; beforeId?: string; updateMeta?: boolean },
  ): void {
    const maxMessages = this.host.getMaxMessages();
    let preview: { preview?: string };
    if (cached) {
      const same = (m: ChatMessage) => m.id === message.id && m.role === message.role;
      const existed = Boolean(message.id && cached.some(same));
      const displayMsg = this.host.kernel ? slimChatMessageForDisplay(message) : message;
      const merged = applyUpsertMessageToList(cached, displayMsg, {
        afterId: opts?.afterId,
        beforeId: opts?.beforeId,
      });
      preview = this.updateDisplayCacheAfterSingleMutation(id, merged, existed ? 0 : 1);
    } else {
      this.host.setCount(id, Math.min(maxMessages, this.host.getCount(id) + 1));
      preview =
        opts?.updateMeta && !this.host.hasPreview(id) && message.role === 'user'
          ? this.host.updatePreview(id, [message])
          : {};
    }
    const meta = opts?.updateMeta ? this.host.touchMeta(id, message) : this.host.getMeta(id);
    this.bump(id);
    this.host.queue.enqueue({
      kind: 'upsert',
      id,
      message,
      ...(opts?.afterId ? { afterId: opts.afterId } : {}),
      ...(opts?.beforeId ? { beforeId: opts.beforeId } : {}),
      ...(meta ? { meta } : {}),
      ...preview,
      max: maxMessages,
    });
  }

  async upsert(message: ChatMessage, id: string): Promise<void> {
    this.host.assertWritable(id);
    const cached = await this.cachedOrLoaded(id);
    if (!this.host.getMeta(id)) return;
    // id 与角色都相同才算同一条（id 取自时间戳，相邻两条的 id 偶尔会撞上）
    const same = (m: ChatMessage) => m.id === message.id && m.role === message.role;
    if (!cached?.some(same)) {
      this.writeAppend(message, id, false);
      return;
    }
    // 内核支持单条增量 upsertMessage 时直接原地修改并入队 1 条消息，不再触发整包 replace！
    if (this.host.kernel?.upsertMessage) {
      this.enqueueSingleUpsert(id, message, cached, { updateMeta: true });
      return;
    }
    // 旧内核 / 测试桩兜底：先拉完整历史再做整份 replace
    const base = this.host.kernel ? await this.loadFullForMutation(id) : cached;
    if (!base || !this.host.getMeta(id)) return;
    this.writeReplace(id, [...base.filter((m) => !same(m)), message], true);
  }

  async upsertAfter(message: ChatMessage, id: string, afterId?: string): Promise<void> {
    this.host.assertWritable(id);
    const cached = await this.cachedOrLoaded(id);
    if (!cached || !this.host.getMeta(id)) return;
    const plan = computeUpsertAfter(cached, message, afterId);
    if (plan.mode === 'append') {
      this.writeAppend(message, id, true);
      return;
    }
    if (this.host.kernel?.upsertMessage) {
      this.enqueueSingleUpsert(id, message, cached, { afterId, updateMeta: false });
      return;
    }
    if (!this.host.kernel) {
      this.writeReplace(id, plan.messages, false);
      return;
    }
    const full = await this.loadFullForMutation(id);
    if (!full || !this.host.getMeta(id)) return;
    const fullPlan = computeUpsertAfter(full, message, afterId);
    if (fullPlan.mode === 'append') this.writeAppend(message, id, true);
    else this.writeReplace(id, fullPlan.messages, false);
  }

  async upsertBefore(message: ChatMessage, id: string, beforeId: string): Promise<void> {
    this.host.assertWritable(id);
    const cached = await this.cachedOrLoaded(id);
    if (!cached || !this.host.getMeta(id)) return;
    if (this.host.kernel?.upsertMessage) {
      this.enqueueSingleUpsert(id, message, cached, { beforeId, updateMeta: false });
      return;
    }
    if (!this.host.kernel) {
      this.writeReplace(id, applyUpsertMessageToList(cached, message, { beforeId }), false);
      return;
    }
    const full = await this.loadFullForMutation(id);
    if (!full || !this.host.getMeta(id)) return;
    this.writeReplace(id, applyUpsertMessageToList(full, message, { beforeId }), false);
  }

  async removeMessage(messageId: string, id: string): Promise<void> {
    this.host.assertWritable(id);
    const cached = await this.cachedOrLoaded(id);
    if (!cached || !this.host.getMeta(id)) return;
    if (!this.host.kernel) {
      const next = cached.filter((m) => m.id !== messageId);
      if (next.length !== cached.length) this.writeReplace(id, next, false);
      return;
    }
    if (!this.hasEarlier(id) && !cached.some((m) => m.id === messageId)) return;
    if (this.host.kernel.removeMessage) {
      const next = cached.filter((m) => m.id !== messageId);
      const removedDelta = next.length - cached.length;
      const preview = this.updateDisplayCacheAfterSingleMutation(id, next, removedDelta);
      const meta = this.host.getMeta(id);
      this.bump(id);
      this.host.queue.enqueue({
        kind: 'remove',
        id,
        messageId,
        ...(meta ? { meta } : {}),
        ...preview,
      });
      return;
    }
    const full = await this.loadFullForMutation(id);
    if (!full || !this.host.getMeta(id)) return;
    const next = full.filter((m) => m.id !== messageId);
    if (next.length === full.length) return;
    this.writeReplace(id, next, false);
  }

  private async cachedOrLoaded(id: string): Promise<ChatMessage[] | undefined> {
    const cached =
      this.host.cache.peek(id) ?? (this.host.kernel ? undefined : this.host.getMessages(id));
    if (cached) return cached;
    if (!this.host.kernel) return undefined;
    try {
      return await this.load(id);
    } catch {
      return undefined;
    }
  }

  private async fetchMessages(id: string): Promise<ChatMessage[]> {
    const kernel = this.host.kernel!;
    for (let attempt = 0; ; attempt++) {
      // 先等排着的写入写完：读到的总是最新的
      await this.host.queue.flush();
      const before = this.writes.get(id) ?? 0;
      const maxMessages = this.host.getMaxMessages();
      // 首屏：display 尾部窗口 + 字节预算，不把 steps / 大段轨迹一次塞进渲染进程
      const r = await kernel.messages(id, {
        limit: Math.min(DISPLAY_PAGE_LIMIT, maxMessages),
        view: 'display',
        maxBytes: DISPLAY_MAX_BYTES,
      });
      const cached = this.host.cache.peek(id);
      if (cached) return this.host.cache.touch(id, cached);
      if (!this.host.getMeta(id)) return [];
      // 加载期间本地又写了：这次结果过期，重读（写入在队列里，下一轮先等它写完）
      if ((this.writes.get(id) ?? 0) !== before && attempt < 3) continue;
      // 写不进去、还排着的（flush 没等到）：叠上去，缓存里的就是内核写完之后会有的
      const overlay = this.host.queue.overlayPending(id, r.messages).slice(-maxMessages);
      const bounded = boundDisplayMessages(overlay);
      const messages = bounded.messages;
      const total = typeof r.total === 'number' ? r.total : messages.length;
      this.host.setCount(id, Math.max(total, messages.length));
      this.earlier.set(id, Boolean(r.more || r.truncated || bounded.dropped > 0));
      this.host.cache.remember(id, messages, approxChars(messages));
      return messages;
    }
  }

  private async fetchEarlier(
    id: string,
    opts?: { beforeId?: string; currentMessages?: readonly ChatMessage[] },
  ): Promise<ChatMessage[]> {
    const kernel = this.host.kernel!;
    await this.host.queue.flush();
    const cached = this.host.cache.peek(id);
    const base =
      opts?.currentMessages?.length &&
      (!cached?.length || (opts.beforeId && cached[0]?.id !== opts.beforeId))
        ? slimChatMessagesForDisplay(opts.currentMessages)
        : (cached ?? []);
    const cursorId = opts?.beforeId || base[0]?.id;
    if (!cursorId) {
      this.earlier.set(id, false);
      return base;
    }
    const maxMessages = this.host.getMaxMessages();
    const r = await kernel.messages(id, {
      limit: Math.min(DISPLAY_PAGE_LIMIT, maxMessages),
      beforeId: cursorId,
      view: 'display',
      maxBytes: DISPLAY_MAX_BYTES,
    });
    if (!this.host.getMeta(id)) return [];
    const earlier = r.messages;
    if (earlier.length === 0) {
      this.earlier.set(id, false);
      return cached ? this.host.cache.touch(id, base) : base;
    }
    // 去重后拼到前面（游标偶发重叠）
    const seen = new Set(base.map((m) => m.id));
    const prepend = earlier.filter((m) => !seen.has(m.id));
    if (prepend.length === 0) {
      this.earlier.set(id, false);
      return cached ? this.host.cache.touch(id, base) : base;
    }
    const merged = [...prepend, ...base];
    const capped = merged.slice(-maxMessages);
    // 向上翻页允许超出首屏单页预算；设较高渲染硬上限，且避免把刚拉回的 prepend 裁光导致死循环
    const fitted = fitDisplayMessages(capped, {
      maxCount: capped.length,
      maxBytes: DISPLAY_MAX_BYTES * 4,
    });
    const next = fitted.messages;
    const stalledAtCursor = next[0]?.id === cursorId;
    this.earlier.set(id, stalledAtCursor ? false : Boolean(r.more || r.truncated));
    this.host.cache.remember(id, next, approxChars(next));
    if (typeof r.total === 'number') this.host.setCount(id, r.total);
    return next;
  }

  /** 发送 / 压缩：拉 full（含 steps），不走 display 瘦身 */
  async loadFull(id: string): Promise<ChatMessage[]> {
    const kernel = this.host.kernel;
    if (!kernel) return this.host.getMessages(id);
    await this.host.queue.flush();
    const maxMessages = this.host.getMaxMessages();
    const r = await kernel.messages(id, { limit: maxMessages, view: 'full' });
    if (!this.host.getMeta(id)) return [];
    const messages = this.host.queue.overlayPending(id, r.messages).slice(-maxMessages);
    // 不覆盖 display 缓存（避免把大 steps 又塞回首屏缓存）；调用方只用返回值
    return messages;
  }
}
