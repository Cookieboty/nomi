import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';

import type { ParsedStudioQuoteRef } from '../utils/studioQuoteRef';

import { api, hasTransport, hostAssetUrl } from './api';
import { subscribeStudioDocChanged } from './studio';

export interface StudioQuotePreviewItem {
  id: string;
  title: string;
  rawSrc: string;
  src: string;
  contentType: 'image' | 'svg';
}

interface PreviewSourceItem {
  id: string;
  title?: string;
  contentType: string;
  thumbnailRef?: string;
}

const MAX_CACHE_ENTRIES = 200;
const MAX_DOC_COVER_ITEMS = 4;

const cache = new Map<string, StudioQuotePreviewItem[]>();
const inFlight = new Map<string, Promise<StudioQuotePreviewItem[]>>();
const listeners = new Set<() => void>();
let cacheVersion = 0;
let unsubscribeDocChanged: (() => void) | null = null;

function notifyListeners(): void {
  cacheVersion += 1;
  for (const fn of listeners) fn();
}

function subscribeCacheVersion(fn: () => void): () => void {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

function getCacheVersion(): number {
  return cacheVersion;
}

function ensureDocChangedSubscription(): void {
  if (unsubscribeDocChanged) return;
  unsubscribeDocChanged = subscribeStudioDocChanged((ev) => {
    const prefix = `${ev.docId}\0`;
    let changed = false;
    for (const key of [...cache.keys()]) {
      if (key.startsWith(prefix)) {
        cache.delete(key);
        changed = true;
      }
    }
    for (const key of [...inFlight.keys()]) {
      if (key.startsWith(prefix)) {
        inFlight.delete(key);
        changed = true;
      }
    }
    if (changed) notifyListeners();
  });
}

function setCache(key: string, items: StudioQuotePreviewItem[]): void {
  if (cache.has(key)) {
    cache.delete(key);
  } else if (cache.size >= MAX_CACHE_ENTRIES) {
    const oldest = cache.keys().next().value;
    if (oldest !== undefined) cache.delete(oldest);
  }
  cache.set(key, items);
}

function hasPathTraversal(raw: string): boolean {
  if (raw.includes('\\') || raw.includes('\0')) return true;
  let decoded: string;
  try {
    decoded = decodeURIComponent(raw);
  } catch {
    return true;
  }
  if (decoded.includes('\\') || decoded.includes('\0')) return true;
  return decoded.split('/').some((seg) => seg === '..');
}

function normalizeCandidateSrc(
  docId: string,
  contentType: 'image' | 'svg',
  candidate: string,
  isPayload: boolean,
): string | null {
  const trimmed = candidate.trim();
  if (!trimmed) return null;

  if (trimmed.startsWith('data:image/')) {
    return trimmed;
  }

  const expectedPrefix = `studio-asset://${docId}/`;
  if (trimmed.startsWith('studio-asset://')) {
    if (!trimmed.startsWith(expectedPrefix)) return null;
    const rel = trimmed.slice(expectedPrefix.length);
    if (!rel || hasPathTraversal(rel)) return null;
    return hostAssetUrl(trimmed);
  }

  if (trimmed.startsWith('assets/')) {
    if (hasPathTraversal(trimmed)) return null;
    return hostAssetUrl(`${expectedPrefix}${trimmed}`);
  }

  if (trimmed.startsWith('chat-asset://images/')) {
    const file = trimmed.slice('chat-asset://images/'.length);
    if (!file || file.includes('/') || file.includes('\\') || file.includes('..')) return null;
    return hostAssetUrl(trimmed);
  }

  if (isPayload && contentType === 'svg') {
    if (trimmed.startsWith('<svg') || trimmed.startsWith('<?xml')) {
      return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(trimmed)}`;
    }
  }

  return null;
}

/**
 * 校验并解析单个 Studio 节点的安全缩略图地址。
 * 仅允许同文档 `studio-asset://` / `assets/`、`chat-asset://images/`、`data:image/` 与内联 SVG。
 */
export function resolveSafeStudioImagePreview(
  docId: string,
  item: PreviewSourceItem,
  payload?: string,
  fallbackTitle?: string,
): StudioQuotePreviewItem | null {
  if (!docId) return null;
  if (item.contentType !== 'image' && item.contentType !== 'svg') return null;

  const candidates: Array<{ value: string; isPayload: boolean }> = [];
  if (typeof item.thumbnailRef === 'string' && item.thumbnailRef.trim()) {
    candidates.push({ value: item.thumbnailRef, isPayload: false });
  }
  if (typeof payload === 'string' && payload.trim()) {
    candidates.push({ value: payload, isPayload: true });
  }

  for (const cand of candidates) {
    const src = normalizeCandidateSrc(docId, item.contentType, cand.value, cand.isPayload);
    if (src) {
      return {
        id: item.id,
        title: item.title?.trim() || fallbackTitle?.trim() || item.id,
        rawSrc: cand.value.trim(),
        src,
        contentType: item.contentType,
      };
    }
  }
  return null;
}

export function studioQuoteCacheKey(ref: ParsedStudioQuoteRef): string {
  return `${ref.docId}\0${ref.items.map((x) => x.id).join(',')}`;
}

export async function loadStudioQuotePreviews(
  ref: ParsedStudioQuoteRef,
): Promise<StudioQuotePreviewItem[]> {
  if (!hasTransport()) return [];
  ensureDocChangedSubscription();

  const key = studioQuoteCacheKey(ref);
  const hit = cache.get(key);
  if (hit) return hit;

  const pending = inFlight.get(key);
  if (pending) return pending;

  const versionAtStart = cacheVersion;
  const holder: { task?: Promise<StudioQuotePreviewItem[]> } = {};
  const run = (async (): Promise<StudioQuotePreviewItem[]> => {
    try {
      const out: StudioQuotePreviewItem[] = [];
      if (ref.items.length > 0) {
        const res = await api.studio.getItems({
          docId: ref.docId,
          itemIds: ref.items.map((x) => x.id),
        });
        const byId = new Map<string, { item: PreviewSourceItem; payload: string }>();
        for (const entry of res ?? []) {
          if (entry?.item?.id) {
            byId.set(entry.item.id, { item: entry.item, payload: entry.payload ?? '' });
          }
        }
        for (const refItem of ref.items) {
          const found = byId.get(refItem.id);
          if (!found) continue;
          const preview = resolveSafeStudioImagePreview(
            ref.docId,
            found.item,
            found.payload,
            refItem.title,
          );
          if (preview) out.push(preview);
        }
      } else {
        const view = await api.studio.getDoc({
          docId: ref.docId,
          includePayloads: true,
        });
        const docItems = Object.values(view?.document?.items ?? {}).sort(
          (a, b) => (a.layout?.order ?? 0) - (b.layout?.order ?? 0),
        );
        const payloads = view?.payloads ?? {};
        for (const item of docItems) {
          const preview = resolveSafeStudioImagePreview(ref.docId, item, payloads[item.id]);
          if (preview) {
            out.push(preview);
            if (out.length >= MAX_DOC_COVER_ITEMS) break;
          }
        }
      }
      if (cacheVersion === versionAtStart) {
        setCache(key, out);
      }
      return out;
    } catch {
      return [];
    } finally {
      if (holder.task && inFlight.get(key) === holder.task) {
        inFlight.delete(key);
      }
    }
  })();

  holder.task = run;
  inFlight.set(key, run);
  return run;
}

const EMPTY_PREVIEWS: StudioQuotePreviewItem[] = [];

export function useStudioQuotePreviews(ref: ParsedStudioQuoteRef | null): StudioQuotePreviewItem[] {
  const version = useSyncExternalStore(subscribeCacheVersion, getCacheVersion);
  const key = ref ? studioQuoteCacheKey(ref) : '';
  const refStable = useMemo(
    () => ref,
    // eslint-disable-next-line react-hooks/exhaustive-deps -- keyed by serialized docId + itemIds
    [key],
  );
  const [loaded, setLoaded] = useState<{
    key: string;
    version: number;
    items: StudioQuotePreviewItem[];
  } | null>(null);

  const cached = key ? cache.get(key) : undefined;

  useEffect(() => {
    if (!refStable || !key) return;
    if (cache.has(key)) return;
    let active = true;
    void loadStudioQuotePreviews(refStable).then((items) => {
      if (active) {
        setLoaded({ key, version, items });
      }
    });
    return () => {
      active = false;
    };
  }, [refStable, key, version]);

  if (!key) return EMPTY_PREVIEWS;
  if (cached) return cached;
  if (loaded && loaded.key === key && loaded.version === version) return loaded.items;
  return EMPTY_PREVIEWS;
}

export function useStudioQuoteListPreviews(
  refs: readonly ParsedStudioQuoteRef[],
): StudioQuotePreviewItem[] {
  const version = useSyncExternalStore(subscribeCacheVersion, getCacheVersion);
  const listKey = refs.map(studioQuoteCacheKey).join('\n');
  const stableRefs = useMemo(
    () => refs,
    // eslint-disable-next-line react-hooks/exhaustive-deps -- keyed by serialized listKey
    [listKey],
  );
  const [loaded, setLoaded] = useState<{
    key: string;
    version: number;
    items: StudioQuotePreviewItem[];
  } | null>(null);

  useEffect(() => {
    if (!listKey || stableRefs.length === 0) return;
    let active = true;
    void Promise.all(stableRefs.map((ref) => loadStudioQuotePreviews(ref))).then((groups) => {
      if (!active) return;
      const merged: StudioQuotePreviewItem[] = [];
      const seen = new Set<string>();
      for (let i = 0; i < groups.length; i++) {
        const docId = stableRefs[i]!.docId;
        for (const item of groups[i]!) {
          const dedupKey = `${docId}:${item.id}`;
          if (seen.has(dedupKey)) continue;
          seen.add(dedupKey);
          merged.push(item);
        }
      }
      setLoaded({ key: listKey, version, items: merged });
    });
    return () => {
      active = false;
    };
  }, [stableRefs, listKey, version]);

  if (!listKey) return EMPTY_PREVIEWS;
  if (loaded && loaded.key === listKey && loaded.version === version) return loaded.items;
  return EMPTY_PREVIEWS;
}

/** 单元测试辅助：重置缩略图缓存与事件订阅 */
export function resetStudioQuoteThumbnailCacheForTests(): void {
  cache.clear();
  inFlight.clear();
  cacheVersion = 0;
  unsubscribeDocChanged?.();
  unsubscribeDocChanged = null;
}
