/**
 * 新消息使用会话附件原件的 scoped URL；旧原图地址保留兼容。
 * 原件保存失败必须拒绝发送，不能把没有可恢复原件的记录当成成功。
 */
import { createLogger } from '@nomi-ai/ui';

import type { PendingImage } from '../utils/pendingSends';

import { api, hasTransport } from './api';
import type { HarnessImageInput } from './harnessClient';
import type { ImageAttachment } from './screenClient';

const log = createLogger('chat-images');

type ImportMime = ImageAttachment['mime'];
const IMPORT_MIMES = new Set<string>(['image/jpeg', 'image/png', 'image/webp', 'image/gif']);

/** 返回与 images 一一对应的地址；桌面保存失败抛错 */
export async function importChatImages(
  images: readonly Pick<PendingImage, 'mime' | 'data'>[],
  conversationId: string | undefined,
): Promise<string[]> {
  if (!hasTransport()) return images.map(() => '');
  return Promise.all(
    images.map(async (i) => {
      if (!IMPORT_MIMES.has(i.mime)) return '';
      if (i.data.startsWith('conversation-attachment:') && conversationId) {
        return `chat-asset://attachments/${conversationId}/${i.data.slice('conversation-attachment:'.length)}`;
      }
      try {
        const r = await api.chatAssets.import({
          mime: i.mime as ImportMime,
          data: i.data,
          ...(conversationId ? { conversationId } : {}),
        });
        return typeof r?.url === 'string' ? r.url : '';
      } catch (e) {
        log.warn('图片没能存到本地', e);
        throw e;
      }
    }),
  );
}

/** 为缺少 url 的图片补存原图并转为 HarnessImageInput[]，已有 url 的直接复用 */
export async function ensureHarnessImages(
  images: readonly PendingImage[],
  conversationId?: string,
): Promise<HarnessImageInput[]> {
  if (!images.length) return [];
  const hydrated = await Promise.all(
    images.map(async (i) => {
      if (!i.data.startsWith('conversation-attachment:')) return i;
      if (!conversationId) throw new Error('conversation_required');
      const result = await api.conversations.attachmentRead({
        id: conversationId,
        attachmentId: i.data.slice('conversation-attachment:'.length),
      });
      return { ...i, data: result.data, mime: result.attachment.mime };
    }),
  );
  const missing = hydrated.filter((i) => !i.url);
  const imported = missing.length ? await importChatImages(missing, conversationId) : [];
  let cursor = 0;
  return hydrated.map((i) => {
    const url = i.url || imported[cursor++] || '';
    return {
      mime: i.mime,
      data: i.data,
      ...(i.width !== undefined ? { width: i.width } : {}),
      ...(i.height !== undefined ? { height: i.height } : {}),
      ...(i.thumb !== undefined ? { thumb: i.thumb } : {}),
      ...(i.source !== undefined ? { source: i.source } : {}),
      ...(url ? { url } : {}),
    };
  });
}

/** agents sendTab 附图：带上本地原图地址，气泡预览不再只用 240px 缩略图 */
export async function toHarnessImages(
  images: readonly ImageAttachment[],
  conversationId?: string,
): Promise<HarnessImageInput[]> {
  return ensureHarnessImages(images, conversationId);
}
