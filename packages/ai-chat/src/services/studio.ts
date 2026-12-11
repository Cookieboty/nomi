import { createLogger } from '@nomi-ai/ui';
import { useSyncExternalStore } from 'react';

import { api, hasTransport } from './api';
import { broadcastBridgeEvent } from './pluginBridge';
import { getPluginStudios, type ActivePluginStudio } from './plugins';

const log = createLogger('studio');

export interface StudioBucketSummary {
  docCount: number;
  itemCount: number;
  changedCount: number;
  openComments: number;
  latestDocId?: string;
  latestStudioType?: string;
  latestTitle?: string;
}

export interface StudioSummaryState {
  byProject: Record<string, StudioBucketSummary>;
  bySession: Record<string, StudioBucketSummary>;
  totalDocs: number;
}

export interface StudioDocIndexEntry {
  id: string;
  studioType: string;
  title: string;
  projectId?: string;
  sessionId?: string;
  pageCount: number;
  itemCount: number;
  changedCount: number;
  openComments: number;
  headRevision: number;
  updatedAt: number;
}

export interface StudioDocChangedEvent {
  docId: string;
  studioType: string;
  projectId?: string;
  sessionId?: string;
  revision: number;
  reason: string;
  updatedItemIds?: string[];
}

export interface StudioHandoffRequestedEvent {
  sourceDocId: string;
  targetDocId: string;
  targetStudioType: string;
  targetTitle: string;
  projectId?: string;
  sessionId?: string;
  copiedItemIds: string[];
}

const EMPTY_SUMMARY: StudioSummaryState = {
  byProject: {},
  bySession: {},
  totalDocs: 0,
};

let summaryState: StudioSummaryState = EMPTY_SUMMARY;
const summaryListeners = new Set<() => void>();
const docChangedListeners = new Set<(ev: StudioDocChangedEvent) => void>();
const handoffListeners = new Set<(ev: StudioHandoffRequestedEvent) => void>();

function setSummary(next: StudioSummaryState): void {
  summaryState = {
    byProject: next?.byProject ?? {},
    bySession: next?.bySession ?? {},
    totalDocs: next?.totalDocs ?? 0,
  };
  for (const fn of summaryListeners) fn();
}

export function getStudioSummary(): StudioSummaryState {
  return summaryState;
}

export function subscribeStudioSummary(fn: () => void): () => void {
  summaryListeners.add(fn);
  return () => {
    summaryListeners.delete(fn);
  };
}

export function useStudioSummary(): StudioSummaryState {
  return useSyncExternalStore(subscribeStudioSummary, getStudioSummary);
}

export function subscribeStudioDocChanged(fn: (ev: StudioDocChangedEvent) => void): () => void {
  docChangedListeners.add(fn);
  return () => {
    docChangedListeners.delete(fn);
  };
}

export function subscribeStudioHandoff(fn: (ev: StudioHandoffRequestedEvent) => void): () => void {
  handoffListeners.add(fn);
  return () => {
    handoffListeners.delete(fn);
  };
}

let inited = false;
let disposeRef: (() => void) | null = null;

export function initStudio(): () => void {
  if (inited) {
    return () => {
      /* keep singleton listener until reset */
    };
  }
  if (!hasTransport()) {
    return () => undefined;
  }
  inited = true;

  const offSummary = api.on('studio.summaryChanged', (next) => {
    setSummary(next as StudioSummaryState);
  });
  const offDoc = api.on('studio.docChanged', (ev) => {
    const typed = ev as StudioDocChangedEvent;
    const allowedPluginIds = new Set(
      getPluginStudios()
        .filter((s) => s.studioType === typed.studioType)
        .map((s) => s.pluginId),
    );
    const pluginPayload = {
      docId: typed.docId,
      studioType: typed.studioType,
      revision: typed.revision,
      reason: typed.reason,
      ...(typed.updatedItemIds ? { updatedItemIds: typed.updatedItemIds } : {}),
    };
    broadcastBridgeEvent('studio.docChanged', pluginPayload, (mount) => {
      if (!allowedPluginIds.has(mount.pluginId)) return false;
      if (mount.studioType && mount.studioType !== typed.studioType) return false;
      if (mount.docId && mount.docId !== typed.docId) return false;
      return true;
    });
    for (const fn of docChangedListeners) fn(typed);
  });
  const offHandoff = api.on('studio.handoffRequested', (ev) => {
    const typed = ev as StudioHandoffRequestedEvent;
    for (const fn of handoffListeners) fn(typed);
  });

  void api.studio
    .summary()
    .then((res) => {
      setSummary(res as StudioSummaryState);
    })
    .catch((err) => {
      log.warn('failed to fetch studio summary', err);
    });

  disposeRef = () => {
    inited = false;
    offSummary();
    offDoc();
    offHandoff();
  };
  return disposeRef;
}

/** Test helper for resetting singleton subscription state between unit tests. */
export function resetStudioStoreForTests(): void {
  disposeRef?.();
  disposeRef = null;
  inited = false;
  summaryState = EMPTY_SUMMARY;
  summaryListeners.clear();
  docChangedListeners.clear();
  handoffListeners.clear();
}

export async function listStudioDocs(filter?: {
  projectId?: string;
  sessionId?: string;
  studioType?: string;
}): Promise<StudioDocIndexEntry[]> {
  if (!hasTransport()) return [];
  const res = await api.studio.listDocs(filter);
  return (res ?? []) as StudioDocIndexEntry[];
}

export async function createStudioDoc(input: {
  studioType: string;
  title: string;
  projectId?: string;
  sessionId?: string;
  themePreset?: string;
}): Promise<{ id: string; studioType: string; title: string }> {
  const doc = await api.studio.createDoc(input);
  return doc as { id: string; studioType: string; title: string };
}

export async function handoffStudio(input: {
  sourceDocId: string;
  targetStudioType: string;
  targetDocId?: string;
  targetTitle?: string;
  projectId?: string;
  sessionId?: string;
  itemIds?: string[];
}) {
  return api.studio.handoff(input);
}

export function findPluginForStudioType(
  studioType: string,
  preferredPluginId?: string,
): ActivePluginStudio | null {
  const matches = getPluginStudios(studioType);
  if (matches.length === 0) return null;
  if (preferredPluginId) {
    const exact = matches.find((m) => m.pluginId === preferredPluginId);
    if (exact) return exact;
  }
  return matches[0] ?? null;
}

export function pickLocalizedTitle(
  titleMap: Record<string, string> | undefined,
  locale: string,
): string {
  if (!titleMap) return '';
  if (titleMap[locale]) return titleMap[locale];
  const short = locale.split('-')[0];
  if (short && titleMap[short]) return titleMap[short];
  return titleMap.zh || titleMap.en || Object.values(titleMap)[0] || '';
}
