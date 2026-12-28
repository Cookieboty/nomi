import type { AppContract } from '@nomi-ai/contract/app';
import { createLogger } from '@nomi-ai/ui';
import { useSyncExternalStore } from 'react';

import { api, hasTransport, type AppClient } from './api';
import { onHostTransportReconnect } from './hostReconnect';
import { broadcastBridgeEvent, hasEffectivePluginPermission } from './pluginBridge';
import { getPluginStudios, type ActivePluginStudio } from './plugins';

const log = createLogger('studio');

export type StudioSummaryState = Awaited<ReturnType<AppClient['studio']['summary']>>;
export type StudioBucketSummary = StudioSummaryState['byProject'][string];
export type StudioDocIndexEntry = Awaited<ReturnType<AppClient['studio']['listDocs']>>[number];
export type StudioDocView = Awaited<ReturnType<AppClient['studio']['getDoc']>>;
export type ArtifactRef = NonNullable<
  Parameters<AppClient['conversations']['runtimeSend']>[0]['artifactRefs']
>[number];
export type StudioRevision = Awaited<ReturnType<AppClient['studio']['listRevisions']>>[number];
export type StudioTemplate = Awaited<ReturnType<AppClient['studio']['listTemplates']>>[number];
export type StudioDocChangedEvent = AppContract['events']['studio.docChanged']['_output'];
export type StudioHandoffRequestedEvent =
  AppContract['events']['studio.handoffRequested']['_output'];

const EMPTY_SUMMARY: StudioSummaryState = {
  byProject: {},
  bySession: {},
  totalDocs: 0,
};

let summaryState: StudioSummaryState = EMPTY_SUMMARY;
let summarySeq = 0;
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

export async function refreshStudioSummary(): Promise<StudioSummaryState> {
  if (!hasTransport()) return summaryState;
  const seq = ++summarySeq;
  const res = await api.studio.summary();
  if (seq === summarySeq) {
    setSummary(res);
  }
  return summaryState;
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
    summarySeq += 1;
    setSummary(next);
  });
  const offDoc = api.on('studio.docChanged', (ev) => {
    const allowedPluginIds = new Set(
      getPluginStudios()
        .filter((s) => s.studioType === ev.studioType)
        .map((s) => s.pluginId),
    );
    const pluginPayload = {
      docId: ev.docId,
      studioType: ev.studioType,
      revision: ev.revision,
      reason: ev.reason,
      ...(ev.updatedItemIds ? { updatedItemIds: ev.updatedItemIds } : {}),
    };
    broadcastBridgeEvent('studio.docChanged', pluginPayload, (mount) => {
      if (hasEffectivePluginPermission(mount.pluginId, 'bridge:artifacts.read')) {
        return true;
      }
      if (!allowedPluginIds.has(mount.pluginId)) return false;
      if (mount.studioType && mount.studioType !== ev.studioType) return false;
      if (mount.docId && mount.docId !== ev.docId) return false;
      return true;
    });
    for (const fn of docChangedListeners) fn(ev);
  });
  const offHandoff = api.on('studio.handoffRequested', (ev) => {
    for (const fn of handoffListeners) fn(ev);
  });
  const offReconnect = onHostTransportReconnect(() => {
    void refreshStudioSummary().catch((err) => log.warn('failed to refresh studio summary', err));
  });

  void refreshStudioSummary().catch((err) => {
    log.warn('failed to fetch studio summary', err);
  });

  disposeRef = () => {
    inited = false;
    offSummary();
    offDoc();
    offHandoff();
    offReconnect();
  };
  return disposeRef;
}

/** Test helper for resetting singleton subscription state between unit tests. */
export function resetStudioStoreForTests(): void {
  disposeRef?.();
  disposeRef = null;
  inited = false;
  summarySeq = 0;
  summaryState = EMPTY_SUMMARY;
  summaryListeners.clear();
  docChangedListeners.clear();
  handoffListeners.clear();
}

export async function listStudioDocs(filter?: {
  includeReferences?: boolean;
  projectId?: string;
  sessionId?: string;
  studioType?: string;
}): Promise<StudioDocIndexEntry[]> {
  if (!hasTransport()) return [];
  const res = await api.studio.listDocs(filter);
  return res ?? [];
}

export async function listStudioTemplates(studioType?: string): Promise<StudioTemplate[]> {
  if (!hasTransport()) return [];
  const res = await api.studio.listTemplates(studioType ? { studioType } : undefined);
  return res ?? [];
}

export async function createStudioDoc(input: {
  studioType: string;
  title: string;
  projectId?: string;
  sessionId?: string;
  themePreset?: string;
}): Promise<Awaited<ReturnType<AppClient['studio']['createDoc']>>> {
  return await api.studio.createDoc(input);
}

export async function getStudioDoc(docId: string, includePayloads = true): Promise<StudioDocView> {
  return await api.studio.getDoc({ docId, includePayloads });
}

export async function deleteStudioDoc(docId: string): Promise<void> {
  await api.studio.deleteDoc({ docId });
}

export async function listStudioRevisions(docId: string): Promise<StudioRevision[]> {
  if (!hasTransport()) return [];
  const res = await api.studio.listRevisions({ docId });
  return res ?? [];
}

export async function restoreStudioRevision(docId: string, revision: number) {
  return await api.studio.restoreRevision({ docId, revision, author: 'user' });
}

export async function acceptStudioRevision(docId: string, itemIds?: string[]) {
  return await api.studio.acceptRevision({
    docId,
    ...(itemIds && itemIds.length > 0 ? { itemIds } : {}),
  });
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
