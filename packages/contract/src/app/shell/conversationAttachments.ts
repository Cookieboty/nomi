import { z } from 'zod';

const id = z.string().regex(/^[A-Za-z0-9_-]{1,128}$/);
const attachment = z.object({
  id: z.string(),
  assetId: z.string(),
  kind: z.enum(['file', 'image']),
  name: z.string(),
  mime: z.string(),
  size: z.number(),
  sha256: z.string(),
  messageId: z.string().optional(),
  source: z.string(),
  createdAt: z.number(),
});
const chat = ['chat'] as const;
export const conversationAttachmentProcedures = {
  'conversations.attachmentUpload': {
    kind: 'mutation',
    surfaces: chat,
    input: z.object({
      id,
      uploadId: id,
      name: z.string().max(512),
      source: z.string().regex(/^[a-z][a-z0-9_-]{0,31}$/),
      offset: z.number().int().min(0).max(52_428_800),
      final: z.boolean(),
      data: z.string().max(1_400_000),
    }),
    output: attachment.nullable(),
  },
  'conversations.attachmentSaveAs': {
    kind: 'mutation',
    surfaces: chat,
    input: z.object({ id, attachmentId: z.string().max(200) }),
    output: z.object({ ok: z.boolean(), path: z.string().optional() }),
  },
  'conversations.attachmentImport': {
    kind: 'mutation',
    surfaces: chat,
    input: z.object({
      id,
      name: z.string().max(512),
      data: z.string().max(1_400_000),
      source: z.string().regex(/^[a-z][a-z0-9_-]{0,31}$/),
    }),
    output: attachment,
  },
  'conversations.attachmentsFork': {
    kind: 'mutation',
    surfaces: chat,
    input: z.object({ from: id, to: id }),
    output: z.void(),
  },
  'conversations.attachments': {
    kind: 'query',
    surfaces: chat,
    input: z.object({ id }),
    output: z.array(attachment),
  },
  'conversations.attachmentRead': {
    kind: 'query',
    surfaces: chat,
    input: z.object({ id, attachmentId: z.string().max(200) }),
    output: z.object({ attachment, data: z.string() }),
  },
  'conversations.exportArchive': {
    kind: 'mutation',
    surfaces: chat,
    dangerous: true,
    input: z.object({ id, defaultName: z.string().max(512) }),
    output: z.object({ ok: z.boolean(), path: z.string().optional() }),
  },
  'conversations.importArchive': {
    kind: 'mutation',
    surfaces: chat,
    dangerous: true,
    // Destination is selected locally, never restored from archive metadata.
    input: z.object({ projectId: z.string().max(200).optional() }),
    // backend：归档自己的端点（CLI 会话导出的 zip 导回来仍属于那个端点）；
    // name / messages：给调用方决定是当作 Nomi 会话直接打开，还是建一个同端点的标签接上历史。
    output: z.object({
      ok: z.boolean(),
      id: z.string().optional(),
      backend: z.string().max(64).optional(),
      name: z.string().max(512).optional(),
      messages: z.number().int().nonnegative().optional(),
    }),
  },
  'conversations.detachTab': {
    kind: 'mutation',
    surfaces: chat,
    input: z.object({ id, source: z.string().optional() }),
    output: z.void(),
  },
  'conversations.deletionTasks': {
    kind: 'query',
    surfaces: chat,
    input: z.void(),
    output: z.array(
      z.object({ id, status: z.string(), removed: z.number(), retainedShared: z.number() }),
    ),
  },
  'conversations.deletionStatus': {
    kind: 'query',
    surfaces: chat,
    input: z.object({ id }),
    output: z.string(),
  },
} as const;
