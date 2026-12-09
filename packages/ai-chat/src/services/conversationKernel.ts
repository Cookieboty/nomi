/**
 * 会话存储的内核端口（契约 `conversations.*`，内核 userData/conversations/，见 docs/features/chat.md）。
 *
 * - `createContractConversationKernel(api)`：对话窗口里用，走契约；
 * - `createMemoryConversationKernel()`：测试 / 浏览器预览用，行为与内核一致（消息原样保存、导入不覆盖已有 id）。
 *
 * 消息与元信息对内核是不透明的 JSON：内核只认会话 id。
 */

import type { AppClient } from '@nomi-ai/ai-sdk-client';
import { ContractError, isContractError } from '@nomi-ai/contract';
import { isValidConversationId } from '@nomi-ai/contract/app';

import type { ChatMessage, ChatSession } from '../types/chat';

export type ConversationMeta = Omit<ChatSession, 'messages'>;

export interface ConversationSnapshot {
  conversations: ConversationMeta[];
  previews: Record<string, string>;
  counts: Record<string, number>;
  current?: string;
  lastNomi?: string;
  migrated: boolean;
  managed?: string[];
}

export interface ConversationsChangedEvent {
  source?: string;
  ids: string[];
  index: boolean;
}

/** 写入方标记：内核放进 `conversations.changed`，本窗口据此忽略自己写的 */
/** conversations.messages 查询：首屏 display 窗口 / 向上翻页 / 发送用 full */
export type ConversationMessagesQuery = {
  limit?: number;
  beforeId?: string;
  beforeSeq?: number;
  view?: 'display' | 'full';
  maxBytes?: number;
};

export type ConversationMessagesPage = {
  messages: ChatMessage[];
  bytes?: number;
  more?: boolean;
  startSeq?: number;
  total?: number;
  truncated?: boolean;
};

export interface ConversationKernel {
  state(opts?: { signal?: AbortSignal }): Promise<ConversationSnapshot>;
  /**
   * 读消息。limit 数字 = 只要最后这么多条（兼容旧调用）；
   * 对象可带 view / beforeId / maxBytes（首屏 display、向上翻页、发送 full）。
   */
  messages(
    id: string,
    limitOrQuery?: number | ConversationMessagesQuery,
  ): Promise<ConversationMessagesPage>;
  append(input: {
    id: string;
    messages: ChatMessage[];
    meta?: ConversationMeta;
    preview?: string;
    max?: number;
  }): Promise<void>;
  replace(input: {
    id: string;
    messages: ChatMessage[];
    meta?: ConversationMeta;
    preview?: string;
  }): Promise<void>;
  upsertMessage?(input: {
    id: string;
    message: ChatMessage;
    afterId?: string;
    beforeId?: string;
    meta?: ConversationMeta;
    preview?: string;
    max?: number;
  }): Promise<void>;
  removeMessage?(input: {
    id: string;
    messageId: string;
    meta?: ConversationMeta;
    preview?: string;
  }): Promise<void>;
  put(input: { meta: ConversationMeta; messages?: ChatMessage[]; preview?: string }): Promise<void>;
  remove(id: string): Promise<void>;
  detachTab?(id: string): Promise<void>;
  /** undefined = 不变，null = 清空 */
  setPointers(input: { current?: string | null; lastNomi?: string | null }): Promise<void>;
  importConversation(input: {
    meta: ConversationMeta;
    messages: ChatMessage[];
    preview?: string;
    first: boolean;
    final: boolean;
  }): Promise<{ imported: boolean }>;
  markMigrated(count: number): Promise<void>;
  onChanged?(fn: (e: ConversationsChangedEvent) => void): () => void;
  /** 本端口写入时带的标记 */
  readonly source?: string;
}

/**
 * 会话 id 也是内核里的文件名：规则来自契约（与 Go 内核的 convstore.ValidID 一致，含 Windows 保留名）
 */
export { isValidConversationId };

/** 内核说这个会话不在（没建成 / 别处删了 / 索引重建过） */
export function isConversationNotFound(e: unknown): boolean {
  return isContractError(e, 'CONVERSATION_NOT_FOUND');
}

/**
 * 重试也不会成功的写入错误（入参被契约 / 内核拒收、过程不存在、没权限）；其余（连接断了、内核 IO 出错）
 * 当作暂时的，退避重试
 */
export function isManagedWriteError(e: unknown): boolean {
  return isContractError(e) && e.code === 'CONVERSATION_MANAGED';
}

export function isPermanentWriteError(e: unknown): boolean {
  if (!isContractError(e)) return false;
  return [
    'BAD_INPUT',
    'BAD_REQUEST',
    'NOT_FOUND',
    'FORBIDDEN',
    'VERSION_MISMATCH',
    'CONVERSATION_MANAGED',
    'RUNTIME_BUSY',
  ].includes(e.code);
}

export function newSourceId(): string {
  return `w_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 10)}`;
}

type ConversationsApi = Pick<AppClient, 'conversations' | 'on'>;

export function createContractConversationKernel(
  api: ConversationsApi,
  source: string = newSourceId(),
): ConversationKernel {
  const c = api.conversations;
  return {
    source,
    async state(opts) {
      const s = opts?.signal ? await c.state(undefined, { signal: opts.signal }) : await c.state();
      return {
        conversations: s.conversations as unknown as ConversationMeta[],
        previews: s.previews,
        counts: s.counts,
        ...(s.current ? { current: s.current } : {}),
        ...(s.lastNomi ? { lastNomi: s.lastNomi } : {}),
        migrated: s.migrated,
        ...(s.managed ? { managed: s.managed } : {}),
      };
    },
    async messages(id, limitOrQuery) {
      const q =
        typeof limitOrQuery === 'number'
          ? limitOrQuery > 0
            ? { limit: limitOrQuery }
            : {}
          : (limitOrQuery ?? {});
      const r = await c.messages({
        id,
        ...(q.limit ? { limit: q.limit } : {}),
        ...(q.beforeId ? { beforeId: q.beforeId } : {}),
        ...(q.beforeSeq ? { beforeSeq: q.beforeSeq } : {}),
        ...(q.view ? { view: q.view } : {}),
        ...(q.maxBytes ? { maxBytes: q.maxBytes } : {}),
      });
      return {
        messages: r.messages as unknown as ChatMessage[],
        ...(typeof r.bytes === 'number' ? { bytes: r.bytes } : {}),
        ...(typeof r.more === 'boolean' ? { more: r.more } : {}),
        ...(typeof r.startSeq === 'number' ? { startSeq: r.startSeq } : {}),
        ...(typeof r.total === 'number' ? { total: r.total } : {}),
        ...(typeof r.truncated === 'boolean' ? { truncated: r.truncated } : {}),
      };
    },
    async append(input) {
      await c.append({ source, ...input } as never);
    },
    async replace(input) {
      await c.replace({ source, ...input } as never);
    },
    async upsertMessage(input) {
      await c.upsertMessage({ source, ...input } as never);
    },
    async removeMessage(input) {
      await c.removeMessage({ source, ...input } as never);
    },
    async put(input) {
      await c.put({ source, ...input } as never);
    },
    async remove(id) {
      await c.delete({ source, id });
    },
    async detachTab(id) {
      await c.detachTab({ source, id });
    },
    async setPointers(input) {
      await c.setPointers({ source, ...input });
    },
    async importConversation(input) {
      const r = await c.import(input as never);
      return { imported: r.imported };
    },
    async markMigrated(count) {
      await c.markMigrated({ count });
    },
    onChanged(fn) {
      return api.on('conversations.changed', (e) =>
        fn({ ids: e.ids, index: e.index, ...(e.source ? { source: e.source } : {}) }),
      );
    },
  };
}

/** 一条消息 / 元信息按 JSON 存一份（与内核一样：不共享引用，存进去的就是取出来的） */
const clone = <T>(v: T): T => JSON.parse(JSON.stringify(v)) as T;

const isValidCompactionMsg = (m: ChatMessage): boolean =>
  m.origin === 'compaction' && m.content.trim().length > 0;

function stripSteps(m: ChatMessage): ChatMessage {
  if (!('steps' in m) || m.steps === undefined) return m;
  const next = { ...m } as ChatMessage & { steps?: string };
  delete next.steps;
  return next;
}

/** 按 id+role 去重并插在 beforeId / afterId（或末尾），可选剥离压缩前旧 steps 与 max 截断 */
export function applyUpsertMessageToList(
  list: readonly ChatMessage[],
  message: ChatMessage,
  opts?: { afterId?: string; beforeId?: string; max?: number; pruneCompactionSteps?: boolean },
): ChatMessage[] {
  const filtered = message.id
    ? list.filter((m) => !(m.id === message.id && m.role === message.role))
    : [...list];
  let insertAt = filtered.length;
  if (opts?.beforeId) {
    for (let i = filtered.length - 1; i >= 0; i--) {
      if (filtered[i]!.id === opts.beforeId) {
        insertAt = i;
        break;
      }
    }
  } else if (opts?.afterId) {
    for (let i = filtered.length - 1; i >= 0; i--) {
      if (filtered[i]!.id === opts.afterId) {
        insertAt = i + 1;
        break;
      }
    }
  }
  const head =
    opts?.pruneCompactionSteps && isValidCompactionMsg(message) && insertAt > 0
      ? filtered.slice(0, insertAt).map(stripSteps)
      : filtered.slice(0, insertAt);
  const next = [...head, message, ...filtered.slice(insertAt)];
  return opts?.max && opts.max > 0 && next.length > opts.max ? next.slice(-opts.max) : next;
}

/**
 * 内存里的「内核」：测试与浏览器预览用。语义照内核（convstore）：新建的排在末尾、
 * 导入不覆盖已有 id、final 之前不进索引、删除清掉指针。
 */
export function createMemoryConversationKernel(
  opts: { source?: string } = {},
): ConversationKernel & {
  /** 测试用：内核里的原始数据 */
  readonly data: {
    order: string[];
    metas: Map<string, ConversationMeta>;
    messages: Map<string, ChatMessage[]>;
    previews: Record<string, string>;
    current?: string;
    lastNomi?: string;
    migrated?: number;
  };
  /** 测试用：每次调用的名字 */
  readonly calls: string[];
  /** 测试用：让下一次（或某些）调用失败（true = 暂时的错误；也可以给要抛的错误） */
  failNext?: (name: string) => boolean | Error;
  /** 测试用：模拟别的窗口写了（来源不是本端口） */
  emitExternal(ids: string[], index?: boolean): void;
} {
  const data = {
    order: [] as string[],
    metas: new Map<string, ConversationMeta>(),
    messages: new Map<string, ChatMessage[]>(),
    previews: {} as Record<string, string>,
    current: undefined as string | undefined,
    lastNomi: undefined as string | undefined,
    migrated: undefined as number | undefined,
  };
  const staging = new Map<string, ChatMessage[]>();
  const listeners = new Set<(e: ConversationsChangedEvent) => void>();
  const calls: string[] = [];
  const source = opts.source ?? newSourceId();
  const k = {
    source,
    data,
    calls,
    failNext: undefined as ((name: string) => boolean | Error) | undefined,
    emitExternal: (ids: string[], index = true) => emit(ids, index, 'external'),
  };
  const check = (name: string, id?: string) => {
    calls.push(name);
    const fail = k.failNext?.(name);
    if (fail) throw fail === true ? new Error(`${name} failed`) : fail;
    if (id !== undefined && !isValidConversationId(id))
      throw new ContractError('BAD_INPUT', 'invalid conversation id');
  };
  const emit = (ids: string[], index: boolean, from = source) => {
    for (const fn of listeners) fn({ source: from, ids, index });
  };
  const need = (id: string) => {
    if (!data.metas.has(id))
      throw new ContractError('CONVERSATION_NOT_FOUND', `conversation not found: ${id}`);
  };
  const kernel: ConversationKernel = {
    source,
    async state() {
      check('state');
      const counts: Record<string, number> = {};
      for (const id of data.order) counts[id] = data.messages.get(id)?.length ?? 0;
      const previews: Record<string, string> = {};
      for (const id of data.order) if (id in data.previews) previews[id] = data.previews[id]!;
      return clone({
        conversations: data.order.map((id) => data.metas.get(id)!),
        previews,
        counts,
        ...(data.current ? { current: data.current } : {}),
        ...(data.lastNomi ? { lastNomi: data.lastNomi } : {}),
        migrated: data.migrated !== undefined,
      });
    },
    async messages(id, limitOrQuery) {
      check('messages', id);
      const q =
        typeof limitOrQuery === 'number'
          ? limitOrQuery > 0
            ? { limit: limitOrQuery }
            : {}
          : (limitOrQuery ?? {});
      const list = data.metas.has(id) ? (data.messages.get(id) ?? []) : [];
      let end = list.length;
      if (q.beforeId) {
        const at = list.findIndex((m) => m.id === q.beforeId);
        if (at >= 0) end = at;
      } else if (q.beforeSeq && q.beforeSeq > 0) {
        end = Math.min(end, q.beforeSeq - 1);
      }
      const limit = q.limit && q.limit > 0 ? q.limit : 0;
      const start = limit > 0 && end > limit ? end - limit : 0;
      let messages = clone(list.slice(start, end));
      if (q.view === 'display') {
        messages = messages.map((m) => {
          if (!('steps' in m) && !(m as { trace?: unknown }).trace) return m;
          const next = { ...m } as ChatMessage & { steps?: string };
          delete next.steps;
          return next;
        });
      }
      let truncated = false;
      if (q.maxBytes && q.maxBytes > 0) {
        let n = JSON.stringify(messages).length;
        while (messages.length > 1 && n > q.maxBytes) {
          messages = messages.slice(1);
          truncated = true;
          n = JSON.stringify(messages).length;
        }
      }
      const dropped = truncated
        ? Math.max(0, (limit > 0 ? end - start : end) - messages.length)
        : 0;
      const more = start > 0 || truncated;
      return {
        messages,
        bytes: JSON.stringify(messages).length,
        more,
        ...(messages.length ? { startSeq: start + 1 + dropped } : {}),
        total: list.length,
        ...(truncated ? { truncated: true } : {}),
      };
    },
    async append({ id, messages, meta, preview, max }) {
      check('append', id);
      need(id);
      const added = clone(messages);
      let next = [...(data.messages.get(id) ?? []), ...added];
      const lastValidCompIdx = (() => {
        for (let i = next.length - 1; i >= 0; i--) {
          if (isValidCompactionMsg(next[i]!)) return i;
        }
        return -1;
      })();
      if (added.some(isValidCompactionMsg) && lastValidCompIdx > 0) {
        next = [
          ...next.slice(0, lastValidCompIdx).map(stripSteps),
          ...next.slice(lastValidCompIdx),
        ];
      }
      if (max && next.length > max) next = next.slice(-max);
      data.messages.set(id, next);
      if (meta) data.metas.set(id, clone(meta));
      if (preview !== undefined) data.previews[id] = preview;
      emit([id], !!meta);
    },
    async replace({ id, messages, meta, preview }) {
      check('replace', id);
      need(id);
      data.messages.set(id, clone(messages));
      if (meta) data.metas.set(id, clone(meta));
      if (preview !== undefined) data.previews[id] = preview;
      emit([id], !!meta);
    },
    async upsertMessage({ id, message, afterId, beforeId, meta, preview, max }) {
      check('upsertMessage', id);
      need(id);
      const next = applyUpsertMessageToList(data.messages.get(id) ?? [], clone(message), {
        afterId,
        beforeId,
        max,
        pruneCompactionSteps: true,
      });
      data.messages.set(id, next);
      if (meta) data.metas.set(id, clone(meta));
      if (preview !== undefined) data.previews[id] = preview;
      emit([id], !!meta);
    },
    async removeMessage({ id, messageId, meta, preview }) {
      check('removeMessage', id);
      need(id);
      const cur = data.messages.get(id) ?? [];
      const next = cur.filter((m) => m.id !== messageId);
      data.messages.set(id, next);
      if (meta) data.metas.set(id, clone(meta));
      if (preview !== undefined) data.previews[id] = preview;
      emit([id], !!meta);
    },
    async put({ meta, messages, preview }) {
      check('put', meta.id);
      if (!data.metas.has(meta.id)) {
        data.order.push(meta.id);
        data.messages.set(meta.id, []);
      }
      data.metas.set(meta.id, clone(meta));
      if (messages) data.messages.set(meta.id, clone(messages));
      if (preview !== undefined) data.previews[meta.id] = preview;
      emit([meta.id], true);
    },
    async remove(id) {
      check('delete', id);
      if (!data.metas.has(id)) return;
      data.metas.delete(id);
      data.messages.delete(id);
      delete data.previews[id];
      data.order = data.order.filter((x) => x !== id);
      if (data.current === id) data.current = undefined;
      if (data.lastNomi === id) data.lastNomi = undefined;
      emit([id], true);
    },
    async setPointers({ current, lastNomi }) {
      check('setPointers');
      if (current !== undefined) data.current = current ?? undefined;
      if (lastNomi !== undefined) data.lastNomi = lastNomi ?? undefined;
      emit([], true);
    },
    async importConversation({ meta, messages, preview, first, final }) {
      check('import', meta.id);
      if (data.metas.has(meta.id)) {
        staging.delete(meta.id);
        return { imported: false };
      }
      const prev = first ? [] : (staging.get(meta.id) ?? []);
      staging.set(meta.id, [...prev, ...clone(messages)]);
      if (!final) return { imported: false };
      data.order.push(meta.id);
      data.metas.set(meta.id, clone(meta));
      data.messages.set(meta.id, staging.get(meta.id)!);
      staging.delete(meta.id);
      if (preview !== undefined) data.previews[meta.id] = preview;
      return { imported: true };
    },
    async markMigrated(count) {
      check('markMigrated');
      data.migrated = count;
      emit([], true, '');
    },
    onChanged(fn) {
      listeners.add(fn);
      return () => listeners.delete(fn);
    },
  };
  return Object.assign(k, kernel);
}
