/**
 * 导入会话（ZIP 归档）。
 *
 * - Nomi 归档：原样导入成一个 Nomi 会话；
 * - CLI 端点归档：导入后**建一个同端点的标签**，把归档里的历史灌进这个标签（标签消息 + 本机日志），
 *   会话挂在这个标签上（tabId），导完就落在该端点视图，接着发消息即在该端点续聊。
 *   导入时先落地的临时会话（`import_*`，附件都在它下面）在附件拷到标签后删掉，侧栏里只剩一条。
 *
 * 原生 sessionId 是本机的，不随归档走（归档里也不带）：续聊是该端点上的一个新原生会话，
 * 历史只作为界面记录与标签日志（和「分叉到 CLI」一样）。
 */
import { t } from '@nomi-ai/ui';

import { markCliTabPending } from '../hooks/useCliTabSync';
import type { ChatMessage, ConversationBackend } from '../types/chat';
import { isConversationBackend } from '../types/chat';
import { isInteractiveOnly } from '../utils/cliCaps';
import { perfTrace } from '../utils/perfTrace';

import { api } from './api';
import { notifyConversationsChanged, type ConversationStore } from './conversationStore';
import { toTabMessages } from './forkConversation';
import { harnessClient, type HarnessBackend } from './harnessClient';

export interface ImportedConversation {
  /** 导入后的会话 id（调用方拿它打开） */
  id: string;
  backend: ConversationBackend;
  /** CLI 归档：接上历史的新标签 */
  tabId?: string;
}

export interface ImportConversationOptions {
  store: ConversationStore;
  /** 导入到哪个项目；不给 = 不放进项目 */
  projectId?: string | null;
}

/**
 * 选一个 zip 并导入。用户取消（没选文件）返回 null。
 * 失败直接抛错（调用方负责提示）。
 *
 * 不在这里切视图：打开与否、怎么打开（焦点面板 / 标签激活）交给调用方，
 * 用返回的 id 走它们本来就有的打开路径。
 */
export async function importConversationArchive(
  opts: ImportConversationOptions,
): Promise<ImportedConversation | null> {
  const trace = perfTrace('import-archive');
  const res = await api.conversations.importArchive(
    opts.projectId ? { projectId: opts.projectId } : {},
  );
  trace.mark('pick-and-read');
  const importedId = res.id;
  if (!res.ok || !importedId) {
    trace.end({ cancelled: true });
    return null;
  }
  const backend: ConversationBackend = isConversationBackend(res.backend) ? res.backend : 'nomi';
  const known = await ensureImportedMeta(opts.store, importedId);
  trace.mark('index');

  const toTab =
    known && backend !== 'nomi' && !isInteractiveOnly(backend) && harnessClient.available();
  if (!toTab) {
    notifyConversationsChanged();
    trace.end({ backend, tab: false });
    return { id: importedId, backend };
  }

  // 归档消息从内核读全量（索引里的条数只是概览，不能拿来灌历史）
  const hasMessages = (res.messages ?? 0) > 0;
  const messages = hasMessages ? await opts.store.loadMessagesForSend(importedId) : [];
  trace.mark('load-messages');
  const title = res.name ?? messages[0]?.content?.slice(0, 40) ?? undefined;
  // 先建空标签：有了 tabId 才能把附件拷到标签名下，再把改写过的历史灌进标签日志
  const tab = await harnessClient.createTab({
    backend: backend as Exclude<HarnessBackend, 'nomi'>,
    ...(title ? { title } : {}),
    ...(opts.projectId ? { projectId: opts.projectId } : {}),
  });
  markCliTabPending(tab.id);
  trace.mark('create-tab');
  try {
    await api.conversations.attachmentsFork({ from: importedId, to: tab.id });
    const tabMessages = toTabMessages(retargetAssets(messages, importedId, tab.id));
    if (tabMessages.length) await harnessClient.seedTabMessages(tab.id, tabMessages);
    trace.mark('seed-tab');
  } catch (error) {
    await harnessClient.closeTab(tab.id).catch(() => undefined);
    opts.store.delete(importedId);
    await opts.store.flush?.().catch(() => undefined);
    throw error;
  }

  // 会话以标签 id 为准（和 useCliTabSync 建出来的一致），临时导入会话删掉
  const created = opts.store.upsertFromTab({
    id: tab.id,
    title: tab.title,
    backend,
    createdAt: tab.createdAt,
    updatedAt: tab.updatedAt,
    cliSessionId: tab.cliSessionId ?? undefined,
    ...(opts.projectId ? { projectId: opts.projectId } : {}),
  });
  opts.store.delete(importedId);
  await opts.store.flush?.();
  notifyConversationsChanged();
  trace.end({ backend, tab: true, messages: messages.length });
  return { id: created.id, backend, tabId: tab.id };
}

/** 导入成功后本机还要提示一句：CLI 归档的历史是这个端点上的新原生会话（不复用原 sessionId） */
export function importedConversationNotice(result: ImportedConversation): string {
  if (!result.backend || result.backend === 'nomi') return t('ui.attachments.import-archive-done');
  return t('ui.attachments.import-archive-cli-done');
}

/** 附件落在归档自己的会话目录下：拷到标签名下后，消息里的引用也要跟着改 */
function retargetAssets(messages: readonly ChatMessage[], from: string, to: string): ChatMessage[] {
  const before = `chat-asset://attachments/${from}/`;
  const after = `chat-asset://attachments/${to}/`;
  return messages.map((message) => ({
    ...message,
    content: message.content.split(before).join(after),
    ...(message.images
      ? {
          images: message.images.map((image) => ({
            ...image,
            ...(image.url?.startsWith(before)
              ? { url: `${after}${image.url.slice(before.length)}` }
              : {}),
          })),
        }
      : {}),
  }));
}

/** 确保导入的会话已进入索引：优先向内核主动拉一次最新索引，兼容无 refreshIndex 的测试桩 */
async function ensureImportedMeta(store: ConversationStore, id: string): Promise<boolean> {
  if (store.get(id)) return true;
  if (typeof store.refreshIndex === 'function') {
    await store.refreshIndex([id]).catch(() => undefined);
    if (store.get(id)) return true;
  }
  for (let attempt = 0; attempt < 20; attempt += 1) {
    if (store.get(id)) return true;
    await new Promise((resolve) => setTimeout(resolve, 25));
    store.invalidate();
  }
  return Boolean(store.get(id));
}
