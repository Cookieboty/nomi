import { describe, expect, it, vi } from 'vitest';

import {
  buildFlushPendingBatches,
  canAutoDispatchHead,
  resolveEnqueueMode,
  resolvePendingDispatchText,
  restoreFailedQueueHead,
  safePersistPending,
  unlockTextOnlyPendingItem,
} from '../src/services/pendingQueueEngine';
import type { PendingSendStore } from '../src/services/pendingSendsStore';
import type { PendingSend } from '../src/utils/pendingSends';

describe('pendingQueueEngine', () => {
  it('resolves enqueue mode safely', () => {
    expect(
      resolveEnqueueMode({
        hasImages: false,
        requestedMode: 'steer',
        canSteerNow: true,
        hasWaiting: false,
      }),
    ).toBe('steer');
    expect(
      resolveEnqueueMode({
        hasImages: true,
        requestedMode: 'steer',
        canSteerNow: true,
        hasWaiting: false,
      }),
    ).toBe('queue');
    expect(
      resolveEnqueueMode({
        hasImages: false,
        requestedMode: 'steer',
        canSteerNow: true,
        hasWaiting: true,
      }),
    ).toBe('queue');
    expect(
      resolveEnqueueMode({
        hasImages: false,
        requestedMode: 'queue',
        canSteerNow: true,
        hasWaiting: false,
      }),
    ).toBe('queue');
    expect(
      resolveEnqueueMode({
        hasImages: false,
        requestedMode: 'steer',
        canSteerNow: false,
        hasWaiting: false,
      }),
    ).toBe('queue');
  });

  it('guards auto dispatch head', () => {
    const ok: PendingSend = { id: '1', text: 'hi', mode: 'queue' };
    const missing: PendingSend = { id: '2', text: 'hi', mode: 'queue', attachmentsMissing: true };
    expect(canAutoDispatchHead({ queue: [], blocked: false, hasFailure: false })).toBe(false);
    expect(canAutoDispatchHead({ queue: [ok], blocked: true, hasFailure: false })).toBe(false);
    expect(canAutoDispatchHead({ queue: [ok], blocked: false, hasFailure: true })).toBe(false);
    expect(canAutoDispatchHead({ queue: [missing], blocked: false, hasFailure: false })).toBe(
      false,
    );
    expect(canAutoDispatchHead({ queue: [ok], blocked: false, hasFailure: false })).toBe(true);
  });

  it('unlocks text-only items with missing attachments', () => {
    const items: PendingSend[] = [
      { id: '1', text: 'hello', mode: 'queue', attachmentsMissing: true, images: [] },
      { id: '2', text: '', mode: 'queue', attachmentsMissing: true, imageOnly: true },
    ];
    const unlocked = unlockTextOnlyPendingItem(items, '1');
    expect(unlocked.changed).toBe(true);
    expect(unlocked.next[0]).toEqual({ id: '1', text: 'hello', mode: 'queue' });
    expect(unlockTextOnlyPendingItem(items, '2').changed).toBe(false);
    expect(unlockTextOnlyPendingItem(items, 'missing').changed).toBe(false);
  });

  it('restores failed head without duplicating', () => {
    const a: PendingSend = { id: 'a', text: 'A', mode: 'queue' };
    const b: PendingSend = { id: 'b', text: 'B', mode: 'queue' };
    expect(restoreFailedQueueHead([b], a)).toEqual([a, b]);
    expect(restoreFailedQueueHead([a, b], a)).toEqual([a, b]);
  });

  it('blocks flush when any item has missing attachments', () => {
    const a: PendingSend = { id: 'a', text: 'A', mode: 'queue' };
    const m: PendingSend = { id: 'm', text: 'M', mode: 'queue', attachmentsMissing: true };
    expect(buildFlushPendingBatches([], 6)).toBeNull();
    expect(buildFlushPendingBatches([a, m], 6)).toBeNull();
    expect(buildFlushPendingBatches([a], 6)?.length).toBe(1);
  });

  it('uses fallback prompt for image-only dispatch and swallows persist failures', async () => {
    const img = { id: 'i1', name: 'x.png', dataUrl: 'data:image/png;base64,AA==' } as never;
    expect(resolvePendingDispatchText('  ', [img])).not.toBe('  ');
    expect(resolvePendingDispatchText('keep me', [img])).toBe('keep me');

    const save = vi.fn();
    const persist = vi.fn().mockRejectedValue(new Error('disk full'));
    const store = { save, persist } as unknown as PendingSendStore;
    safePersistPending(store, 'k', [], 'update');
    expect(save).toHaveBeenCalledWith('k', []);
    await Promise.resolve();
    expect(persist).toHaveBeenCalledWith('update', []);
  });
});
