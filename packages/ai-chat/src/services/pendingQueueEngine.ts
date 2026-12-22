import { t as tr } from '@nomi-ai/ui';

import {
  mergePendingBatches,
  type PendingImage,
  type PendingMode,
  type PendingSend,
} from '../utils/pendingSends';

import type { PendingSendStore, PersistWhy } from './pendingSendsStore';

export function resolveEnqueueMode(args: {
  hasImages: boolean;
  requestedMode?: PendingMode;
  canSteerNow: boolean;
  hasWaiting: boolean;
}): PendingMode {
  if (args.hasImages || args.requestedMode === 'queue' || !args.canSteerNow || args.hasWaiting) {
    return 'queue';
  }
  return 'steer';
}

export function canAutoDispatchHead(args: {
  queue: readonly PendingSend[] | undefined;
  blocked: boolean;
  hasFailure: boolean;
}): boolean {
  const head = args.queue?.[0];
  if (!head || args.blocked || head.attachmentsMissing || args.hasFailure) {
    return false;
  }
  return true;
}

export function unlockTextOnlyPendingItem(
  list: readonly PendingSend[],
  id: string,
): { next: PendingSend[]; changed: boolean } {
  const target = list.find((i) => i.id === id);
  if (!target || !target.attachmentsMissing || target.imageOnly || !target.text.trim()) {
    return { next: list as PendingSend[], changed: false };
  }
  const next = list.map((i) => {
    if (i.id !== id) return i;
    const { attachmentsMissing: _m, images: _imgs, imageOnly: _io, ...clean } = i;
    return clean;
  });
  return { next, changed: true };
}

export function restoreFailedQueueHead(
  list: readonly PendingSend[],
  item: PendingSend,
): PendingSend[] {
  return list.some((i) => i.id === item.id) ? (list as PendingSend[]) : [item, ...list];
}

export function resolvePendingDispatchText(text: string, images?: readonly PendingImage[]): string {
  return !text.trim() && images?.length
    ? tr('ui.knowledge-local.please-take-a-look-at-this-image')
    : text;
}

export function buildFlushPendingBatches(
  all: readonly PendingSend[],
  maxImages: number,
): PendingSend[] | null {
  if (!all.length || all.some((i) => i.attachmentsMissing)) return null;
  return mergePendingBatches(all, maxImages);
}

export function safePersistPending(
  store: PendingSendStore | undefined,
  key: string | undefined,
  list: readonly PendingSend[],
  why: PersistWhy = 'update',
  saveFirst = true,
): void {
  if (!store) return;
  if (saveFirst) store.save(key, list);
  void Promise.resolve(store.persist(why, list)).catch(() => undefined);
}
