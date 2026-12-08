import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  importAttachment,
  persistComposerAttachments,
} from '../src/services/conversationAttachments';
import {
  mergeRestoredPending,
  readStoredPendingSends,
  storedPendingSends,
} from '../src/services/pendingSendsStore';
import { attachmentFromFile } from '../src/services/screenClient';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const ID = '0123456789abcdef01234567';
const original = {
  id: ID,
  assetId: 'a'.repeat(64),
  sha256: 'a'.repeat(64),
  kind: 'file',
  name: 'data.csv',
  mime: 'text/csv',
  size: 4,
  source: 'upload',
  createdAt: 1,
};
afterEach(resetFakeApi);
describe('immutable composer snapshots', () => {
  it('persists the original bytes before replacing an external source path', async () => {
    const imported: unknown[] = [];
    installFakeApi({
      'conversations.attachmentImport': (input: unknown) => {
        imported.push(input);
        return original;
      },
    });
    const result = await persistComposerAttachments(
      'c',
      [
        {
          id: 'draft',
          name: 'data.csv',
          path: '/external/data.csv',
          size: 4,
          text: 'x,1\n',
          data: '77u/eCwxCg==',
        },
      ],
      [],
    );
    expect(imported).toEqual([
      { id: 'c', name: 'data.csv', data: '77u/eCwxCg==', source: 'upload' },
    ]);
    expect(result.files[0]?.path).toBe(`attachment:${ID}`);
    expect(result.files[0]?.data).toBeUndefined();
  });
  it('rejects unsupported bitmaps instead of silently replacing their original bytes', async () => {
    await expect(
      attachmentFromFile(new File(['BMP'], 'source.bmp', { type: 'image/bmp' })),
    ).rejects.toThrow();
  });
  it('refuses to pretend a path-only file has an immutable original', async () => {
    installFakeApi({});
    await expect(
      persistComposerAttachments(
        'c',
        [{ id: 'draft', name: 'lost.csv', path: '/external/lost.csv', size: 123 }],
        [],
      ),
    ).rejects.toThrow();
  });
  it('chunks large originals below the WebSocket frame budget without dropping bytes', async () => {
    const calls: Array<{ offset: number; data: string; final: boolean }> = [];
    installFakeApi({
      'conversations.attachmentUpload': (input: unknown) => {
        const frame = input as { offset: number; data: string; final: boolean };
        calls.push(frame);
        return frame.final ? original : null;
      },
    });
    const bytes = Buffer.alloc(2 * 1024 * 1024 + 17, 120);
    expect(
      await importAttachment({
        id: 'c',
        name: 'large.txt',
        data: bytes.toString('base64'),
        source: 'upload',
      }),
    ).toEqual(original);
    expect(calls.length).toBe(3);
    let offset = 0;
    for (const frame of calls) {
      expect(frame.offset).toBe(offset);
      const b = Buffer.from(frame.data, 'base64');
      expect(b.length).toBeLessThanOrEqual(1024 * 1024);
      offset += b.length;
    }
    expect(Buffer.concat(calls.map((c) => Buffer.from(c.data, 'base64')))).toEqual(bytes);
  });
  it('persists and restores queued image refs without raw base64 or original paths', () => {
    const input = [
      {
        id: 'p',
        text: 'look',
        mode: 'queue' as const,
        images: [{ attachmentId: ID, mime: 'image/png', data: 'VERY_PRIVATE_BASE64' }],
      },
    ];
    const stored = storedPendingSends(input);
    expect(stored[0]?.attachmentsMissing).toBeUndefined();
    expect(JSON.stringify(stored)).not.toContain('VERY_PRIVATE_BASE64');
    const restored = mergeRestoredPending([], readStoredPendingSends(stored));
    expect(restored.items[0]?.images?.[0]?.data).toBe(`conversation-attachment:${ID}`);
    expect(restored.items[0]?.attachmentsMissing).toBeUndefined();
  });
});
