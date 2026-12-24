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

const SAFE_BOT_ID_RE = /^[A-Za-z0-9_-]+$/;

function bytesHex(bytes: Uint8Array): string {
  let out = '';
  for (let i = 0; i < bytes.length; i++) {
    out += bytes[i]!.toString(16).padStart(2, '0');
  }
  return out;
}

const SHA256_K = new Uint32Array([
  0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
  0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
  0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
  0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
  0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
  0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
  0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
  0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

function sha256Hex(bytes: Uint8Array): string {
  const bitLen = bytes.length * 8;
  const paddedLen = Math.ceil((bytes.length + 9) / 64) * 64;
  const buf = new Uint8Array(paddedLen);
  buf.set(bytes);
  buf[bytes.length] = 0x80;
  const view = new DataView(buf.buffer);
  view.setUint32(paddedLen - 8, Math.floor(bitLen / 0x100000000), false);
  view.setUint32(paddedLen - 4, bitLen >>> 0, false);

  let h0 = 0x6a09e667;
  let h1 = 0xbb67ae85;
  let h2 = 0x3c6ef372;
  let h3 = 0xa54ff53a;
  let h4 = 0x510e527f;
  let h5 = 0x9b05688c;
  let h6 = 0x1f83d9ab;
  let h7 = 0x5be0cd19;
  const w = new Uint32Array(64);
  const rotr = (x: number, n: number) => (x >>> n) | (x << (32 - n));

  for (let offset = 0; offset < paddedLen; offset += 64) {
    for (let i = 0; i < 16; i++) w[i] = view.getUint32(offset + i * 4, false);
    for (let i = 16; i < 64; i++) {
      const s0 = rotr(w[i - 15]!, 7) ^ rotr(w[i - 15]!, 18) ^ (w[i - 15]! >>> 3);
      const s1 = rotr(w[i - 2]!, 17) ^ rotr(w[i - 2]!, 19) ^ (w[i - 2]! >>> 10);
      w[i] = (w[i - 16]! + s0 + w[i - 7]! + s1) >>> 0;
    }
    let a = h0;
    let b = h1;
    let c = h2;
    let d = h3;
    let e = h4;
    let f = h5;
    let g = h6;
    let h = h7;
    for (let i = 0; i < 64; i++) {
      const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25);
      const ch = (e & f) ^ (~e & g);
      const temp1 = (h + S1 + ch + SHA256_K[i]! + w[i]!) >>> 0;
      const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22);
      const maj = (a & b) ^ (a & c) ^ (b & c);
      const temp2 = (S0 + maj) >>> 0;
      h = g;
      g = f;
      f = e;
      e = (d + temp1) >>> 0;
      d = c;
      c = b;
      b = a;
      a = (temp1 + temp2) >>> 0;
    }
    h0 = (h0 + a) >>> 0;
    h1 = (h1 + b) >>> 0;
    h2 = (h2 + c) >>> 0;
    h3 = (h3 + d) >>> 0;
    h4 = (h4 + e) >>> 0;
    h5 = (h5 + f) >>> 0;
    h6 = (h6 + g) >>> 0;
    h7 = (h7 + h) >>> 0;
  }

  return [h0, h1, h2, h3, h4, h5, h6, h7].map((v) => v.toString(16).padStart(8, '0')).join('');
}

/**
 * Bot chat attachments are stored in a private owner namespace instead of the
 * runtime conversation id, which contains a colon and is rejected by the
 * attachment store's id validator. Mirrors Go `botAttachmentOwnerID`.
 */
export function botAttachmentConversationId(botId: string): string {
  if (!botId) return 'bot_manual_unknown';
  if (
    botId.length <= 180 &&
    SAFE_BOT_ID_RE.test(botId) &&
    botId !== 'unknown' &&
    !botId.startsWith('u_') &&
    !botId.startsWith('h_')
  ) {
    return `bot_manual_${botId}`;
  }
  const bytes = new TextEncoder().encode(botId);
  if (bytes.length <= 93) {
    return `bot_manual_u_${bytesHex(bytes)}`;
  }
  return `bot_manual_h_${sha256Hex(bytes)}`;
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

/** 原图查阅说明（按附件编号 view_image）：发送时拼在正文末尾，显示 / 找回时要从正文里拆出去 */
export const IMAGE_ATTACHMENT_NOTE_RE =
  /\n*\[Original image attachments — use view_image with attachment_id: [^\]]*\]/g;

/** 去掉正文末尾的原图查阅说明（用户正文 / 输入框里不应出现这段内部标记） */
export function stripImageAttachmentNote(text: string): string {
  return text.replace(IMAGE_ATTACHMENT_NOTE_RE, '');
}
