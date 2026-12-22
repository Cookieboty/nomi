import { t } from '@nomi-ai/ui';

import { api, hasTransport } from './api';
import type { FileAttachment } from './fileAttachments';
import type { ImageAttachment } from './screenClient';

export function bytesBase64(bytes: Uint8Array): string {
  let binary = '';
  for (let i = 0; i < bytes.length; i += 32768) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 32768));
  }
  return btoa(binary);
}

/**
 * Bot chat attachments are stored in a private owner namespace instead of the
 * runtime conversation id, which contains a colon and is rejected by the
 * attachment store's id validator.
 */
export function botAttachmentConversationId(botId: string): string {
  const safeBotId = botId.replace(/[^A-Za-z0-9_-]/g, '_');
  return `bot_manual_${safeBotId || 'unknown'}`.slice(0, 200);
}

/** Chunk frames stay below the contract WebSocket's 16 MiB read limit. */
export async function importAttachment(input: {
  id: string;
  name: string;
  data: string;
  source: string;
}) {
  if (input.data.length <= 1_398_104) return api.conversations.attachmentImport(input);
  const uploadId = `upload_${crypto.randomUUID().replace(/-/g, '')}`;
  const chunkChars = 1_398_100; // divisible by four; decoded size is below 1 MiB
  let offset = 0;
  for (let position = 0; position < input.data.length; position += chunkChars) {
    const data = input.data.slice(position, position + chunkChars);
    const final = position + chunkChars >= input.data.length;
    const result = await api.conversations.attachmentUpload({
      ...input,
      data,
      uploadId,
      offset,
      final,
    });
    offset += atob(data).length;
    if (final && result) return result;
  }
  throw new Error('attachment_upload_incomplete');
}

/** Persist BEFORE enqueue/send. A failed snapshot leaves the composer intact. */
export async function persistComposerAttachments(
  conversationId: string | undefined,
  files: FileAttachment[],
  images: ImageAttachment[],
): Promise<{ files: FileAttachment[]; images: ImageAttachment[]; imageNote: string }> {
  if (!hasTransport() || (!files.length && !images.length)) return { files, images, imageNote: '' };
  if (!conversationId) throw new Error(t('ui.attachments.conversation-required'));
  const saved: FileAttachment[] = [];
  for (const f of files) {
    if (f.path.startsWith('attachment:')) {
      saved.push(f);
      continue;
    }
    const data =
      f.data ?? (f.text !== undefined ? bytesBase64(new TextEncoder().encode(f.text)) : undefined);
    if (data === undefined) throw new Error(t('ui.attachments.original-unavailable', f.name));
    const a = await importAttachment({
      id: conversationId,
      name: f.name,
      data,
      source: 'upload',
    });
    saved.push({ ...f, path: `attachment:${a.id}`, data: undefined });
  }
  const refs: string[] = [];
  const savedImages: ImageAttachment[] = [];
  for (const i of images) {
    if (i.data.startsWith('conversation-attachment:')) {
      const existingId = i.attachmentId || i.data.slice('conversation-attachment:'.length);
      if (existingId) {
        const existing = await api.conversations.attachmentRead({
          id: conversationId,
          attachmentId: existingId,
        });
        refs.push(`${existing.attachment.name}: ${existingId}`);
        savedImages.push(i.attachmentId ? i : { ...i, attachmentId: existingId });
        continue;
      }
    }
    const a = await importAttachment({
      id: conversationId,
      name: i.originalName ?? `${i.id}.${i.mime.split('/')[1]}`,
      data: i.originalData ?? i.data,
      source: i.source,
    });
    refs.push(`${a.name}: ${a.id}`);
    savedImages.push({ ...i, attachmentId: a.id, data: `conversation-attachment:${a.id}` });
  }
  return {
    files: saved,
    images: savedImages,
    imageNote: refs.length
      ? `\n\n[Original image attachments — use view_image with attachment_id: ${refs.join('; ')}]`
      : '',
  };
}
