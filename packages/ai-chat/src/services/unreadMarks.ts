/**
 * 会话的「未读」标记：侧栏手动「标记为未读 / 已读」，以及标记落盘 / 读回。
 *
 * 内存里的 doneConvos / convoOutcomes 重启就没了；未读状态要跨会话切换、跨重启保留，所以也写进元信息：
 *   · Nomi 对话：内核元信息的 `unreadAt`（`store.setUnread` → `put`；托管会话走 `conversations.runtimeUpdateMeta`）
 *   · CLI 标签：标签上的 `unreadAt`（`harness.tabMarkUnread`，标签保存在内核的 tabs.json 里）
 * 读的一侧在对话状态里：`doneConvos`（刚跑完一轮）与 `unreadConvos`（手动标未读）合起来就是行上的未读。
 *
 * 打开会话 = 已读：清掉内存里的完成点，并把元信息里的 `unreadAt` 删掉（见 Sidebar 的 open 与 ensureRead）。
 */

/** 能读 / 写未读标记的会话存储（Nomi 对话走这里） */
export interface UnreadStore {
  get: (id: string) => { unreadAt?: number } | undefined;
  setUnread: (id: string, unread: boolean) => void;
  isManaged?: (id: string) => boolean;
  /** 托管会话写完补丁后重新取一次元信息 */
  refreshManaged?: (id: string) => Promise<void>;
}

/** 写元信息的通道：侧栏里的 ipcClient → conversationStore()；没有存储时整个标记就是内存里的 */
export interface UnreadChannel {
  store: UnreadStore | undefined;
  api: UnmanagedApi;
  /** 托管会话写到内核（只带 unreadAt 的补丁）；没给时用 api 直接写 */
  updateManaged?: (id: string, patch: { unreadAt: number | null }) => Promise<void>;
  /** 托管会话写完刷新侧栏元信息；没给时退回全量刷新 */
  refreshManaged?: (id: string) => Promise<void> | void;
  /** 写 CLI 标签的未读标记（生产是 harnessClient.markTabUnread） */
  tabMarkUnread?: (input: { id: string; unreadAt: number | null }) => Promise<unknown>;
}

export interface UnmanagedApi {
  harness?: {
    tabMarkUnread?: (input: { id: string; unreadAt?: number | null }) => Promise<unknown>;
  };
}

export interface UnreadTarget {
  id: string;
  tabId?: string;
  /** CLI 标签的后端：委派出去的标签不进侧栏，没有标记入口 */
  backend?: string;
}

/**
 * 标未读（unreadAt = 现在）/ 已读（unreadAt = null）。
 * - 标未读：总是写元信息（已经是未读时 store.setUnread 自己会跳过）
 * - 标已读：只有内存里确实标着未读时才写（每点开一个普通会话不必都落一次盘）
 * 返回「内存里的未读状态」是否应该跟着变。
 */
export async function persistUnreadMark(opts: {
  target: UnreadTarget;
  unread: boolean;
  now: number;
  channel: UnreadChannel;
  /** 内存里的未读：doneConvos 或 unreadConvos 里有没有它 */
  memoryUnread: boolean;
  /** 标签当前的 unreadAt（CLI 标签用：已经是这个状态就不发请求） */
  tabUnreadAt?: number;
  /** 写标签未读的实现（缺省 harness.tabMarkUnread） */
  markTabUnread?: (input: { id: string; unreadAt: number | null }) => Promise<unknown>;
}): Promise<boolean> {
  const { target, unread, now, channel, memoryUnread: mem, markTabUnread } = opts;
  const { store, api, refreshManaged } = channel;
  if (target.tabId) {
    const cur = opts.tabUnreadAt;
    if (cur !== undefined && Boolean(cur) === unread) return unread !== mem;
    // 契约里的 api 只提供 tabRename 这类高层方法：标签的未读标记走 harnessClient 的
    // markTabUnread（没有时回落到 api.harness）
    const mark = markTabUnread ?? api.harness?.tabMarkUnread;
    if (mark)
      await mark({ id: target.tabId, unreadAt: unread ? now : null }).catch(() => undefined);
    return unread !== mem;
  }
  if (!store) return unread !== mem;
  if (!unread && !mem && !store.get(target.id)?.unreadAt) return false;
  if (store.isManaged?.(target.id)) {
    const update =
      channel.updateManaged ??
      (async (id: string, patch: { unreadAt: number | null }) => {
        const fn = (
          api as {
            conversations?: {
              runtimeUpdateMeta?: (input: {
                id: string;
                unreadAt: number | null;
              }) => Promise<unknown>;
            };
          }
        ).conversations?.runtimeUpdateMeta;
        if (fn) await fn({ id, ...patch });
      });
    await update(target.id, { unreadAt: unread ? now : null }).catch(() => undefined);
    if (refreshManaged) await Promise.resolve(refreshManaged(target.id)).catch(() => undefined);
    else await store.refreshManaged?.(target.id);
    return unread !== mem;
  }
  store.setUnread(target.id, unread);
  return unread !== mem;
}

/**
 * 打开会话 = 已读：元信息里记着未读就清掉（Nomi 对话走 put，CLI 标签走 tabMarkUnread）。
 * 内存里的完成点在打开时已经由 CLEAR_DONE 清掉；这里只管落盘的那一份。
 */
export async function markOpenedRead(opts: {
  target: UnreadTarget;
  now: number;
  channel: UnreadChannel;
  tabUnreadAt?: number;
}): Promise<void> {
  const { target, channel, tabUnreadAt } = opts;
  if (target.tabId) {
    if (!tabUnreadAt) return;
  } else if (!channel.store?.get(target.id)?.unreadAt) return;
  await persistUnreadMark({ ...opts, unread: false, memoryUnread: false });
}

/**
 * 元信息里的未读（重启后 / 在别处标过）：Nomi 对话看会话自己的 unreadAt，CLI 会话看标签的。
 * 启动时用它补回 doneConvos / unreadConvos，侧栏一行都不用等用户点开就能显示未读。
 */
export function metaUnread(
  meta: { unreadAt?: number; tabId?: string } | undefined,
  tab?: { unreadAt?: number },
): 'done' | 'manual' | null {
  if (meta?.tabId) return tab?.unreadAt ? 'done' : null;
  return meta?.unreadAt ? 'manual' : null;
}
