import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import type { AssetItem } from '../components/AssetLibrary/ImageViewer';
import { useAssets } from '../components/AssetLibrary/useAssets';
import { parseSessionKey } from '../utils/sessionPanes';

import { hasTransport } from './api';
import {
  listStudioDocs,
  subscribeStudioDocChanged,
  subscribeStudioSummary,
  type StudioDocIndexEntry,
} from './studio';

export type ArtifactKind = 'canvas' | 'slides' | 'doc' | 'web' | 'sheet' | 'image' | 'other';

export const ARTIFACT_KINDS: readonly ArtifactKind[] = [
  'canvas',
  'slides',
  'doc',
  'web',
  'sheet',
  'image',
  'other',
];

export const CORE_VAULT_KINDS: readonly ArtifactKind[] = ['doc', 'canvas', 'image'];

export const BUILTIN_STUDIO_TYPES: ReadonlyArray<{
  studioType: string;
  kind: ArtifactKind;
  labelKey: string;
}> = [
  {
    studioType: 'ui-canvas',
    kind: 'canvas',
    labelKey: 'ui.session-workspace.artifacts-kind-canvas',
  },
  {
    studioType: 'slides-ppt',
    kind: 'slides',
    labelKey: 'ui.session-workspace.artifacts-kind-slides',
  },
  { studioType: 'rich-doc', kind: 'doc', labelKey: 'ui.knowledge-local.documents' },
  { studioType: 'web-artifact', kind: 'web', labelKey: 'ui.session-workspace.artifacts-kind-web' },
  { studioType: 'sheet-table', kind: 'sheet', labelKey: 'ui.model-quality.table' },
];

export function studioTypeToArtifactKind(studioType: string): ArtifactKind {
  const norm = studioType.trim().toLowerCase();
  if (!norm) return 'other';
  if (
    norm === 'ui-canvas' ||
    norm === 'whiteboard' ||
    norm === 'canvas' ||
    norm.includes('canvas') ||
    norm.includes('board')
  ) {
    return 'canvas';
  }
  if (
    norm === 'slides-ppt' ||
    norm === 'slides' ||
    norm === 'ppt' ||
    norm.includes('slide') ||
    norm.includes('ppt')
  ) {
    return 'slides';
  }
  if (
    norm === 'rich-doc' ||
    norm === 'word' ||
    norm === 'doc' ||
    norm === 'docx' ||
    norm === 'markdown' ||
    norm.includes('doc')
  ) {
    return 'doc';
  }
  if (norm === 'web-artifact' || norm === 'html' || norm === 'react' || norm.includes('web')) {
    return 'web';
  }
  if (
    norm === 'sheet-table' ||
    norm === 'sheet' ||
    norm === 'table' ||
    norm.includes('sheet') ||
    norm.includes('csv')
  ) {
    return 'sheet';
  }
  return 'other';
}

export function artifactKindLabelKey(kind: ArtifactKind): string {
  switch (kind) {
    case 'canvas':
      return 'ui.session-workspace.artifacts-kind-canvas';
    case 'slides':
      return 'ui.session-workspace.artifacts-kind-slides';
    case 'doc':
      return 'ui.knowledge-local.documents';
    case 'web':
      return 'ui.session-workspace.artifacts-kind-web';
    case 'sheet':
      return 'ui.model-quality.table';
    case 'image':
      return 'ui.providers-schedule.image';
    case 'other':
      return 'ui.mascot-theme.role-other';
  }
}

export function normalizeArtifactSessionId(raw?: string | null): string {
  const trimmed = (raw ?? '').trim();
  if (!trimmed) return '';
  if (trimmed.startsWith('nomi:')) return trimmed.slice('nomi:'.length).trim();
  return trimmed;
}

export interface ArtifactSessionLookupStore {
  findByTabId?: (tabId: string) => { id: string } | undefined;
  findByCliSessionId?: (backend: never, cliSessionId: string) => { id: string } | undefined;
  list?: () => ReadonlyArray<{
    id: string;
    tabId?: string;
    backend?: string;
    cliSessionId?: string;
  }>;
}

/**
 * 统一解析当前激活会话（含 CLI 标签对应的 ConversationStore 镜像会话 meta.id）
 * 的产物查询 sessionId，确保侧栏、标题栏、右侧 DocumentTab 与外部插件宿主口径一致。
 */
export function resolveArtifactSessionId(opts: {
  store?: ArtifactSessionLookupStore | null;
  cliTab?: { id: string; backend: string; cliSessionId?: string | null } | null;
  nomiSessionId?: string | null;
  sessionKey?: string | null;
}): string | null {
  const { store, cliTab, nomiSessionId, sessionKey } = opts;
  const findByTab = (tabId: string) =>
    store?.findByTabId?.(tabId)?.id ?? store?.list?.().find((c) => c.tabId === tabId)?.id;
  const findByCli = (backend: string, cliSessionId: string) =>
    store?.findByCliSessionId?.(backend as never, cliSessionId)?.id ??
    store?.list?.().find((c) => c.backend === backend && c.cliSessionId === cliSessionId)?.id;

  if (cliTab) {
    const byTab = findByTab(cliTab.id);
    if (byTab) return byTab;
    if (cliTab.cliSessionId) {
      const byCli = findByCli(cliTab.backend, cliTab.cliSessionId);
      if (byCli) return byCli;
    }
    return `tab:${cliTab.id}`;
  }

  const parsed = parseSessionKey(sessionKey ?? null);
  if (parsed?.kind === 'tab') {
    return findByTab(parsed.id) ?? `tab:${parsed.id}`;
  }
  if (parsed?.kind === 'cli') {
    return findByCli(parsed.backend, parsed.sessionId) ?? null;
  }
  if (parsed?.kind === 'nomi') {
    return normalizeArtifactSessionId(parsed.id) || null;
  }

  return (
    normalizeArtifactSessionId(nomiSessionId) || normalizeArtifactSessionId(sessionKey) || null
  );
}

export type ArtifactEntry =
  | {
      id: string;
      source: 'studio';
      kind: ArtifactKind;
      title: string;
      updatedAt: number;
      projectId?: string;
      sessionId?: string;
      changedCount: number;
      openComments: number;
      doc: StudioDocIndexEntry;
    }
  | {
      id: string;
      source: 'image';
      kind: 'image';
      title: string;
      updatedAt: number;
      projectId?: string;
      sessionId?: string;
      changedCount: 0;
      openComments: 0;
      image: AssetItem;
    };

export function matchesArtifactQuery(entry: ArtifactEntry, rawQuery: string): boolean {
  const q = rawQuery.trim().toLowerCase();
  if (!q) return true;
  if (entry.source === 'studio') {
    return entry.title.toLowerCase().includes(q) || entry.doc.studioType.toLowerCase().includes(q);
  }
  const img = entry.image;
  return [img.prompt ?? '', img.file, img.model ?? '', ...(img.tags ?? [])]
    .join('\n')
    .toLowerCase()
    .includes(q);
}

export type ArtifactScopeMode = 'session' | 'project' | 'all';

export function useSessionArtifacts(opts: {
  sessionId?: string | null;
  projectId?: string | null;
  scopeMode?: ArtifactScopeMode;
  active?: boolean;
  includeImages?: boolean;
}) {
  const scopeMode = opts.scopeMode ?? 'session';
  const active = opts.active ?? true;
  const includeImages = opts.includeImages ?? true;
  const normSession = normalizeArtifactSessionId(opts.sessionId);
  const projectId = (opts.projectId ?? '').trim();

  const { items: rawImages, reload: reloadImages } = useAssets(active && includeImages);
  const [studioDocs, setStudioDocs] = useState<StudioDocIndexEntry[]>([]);
  const [loading, setLoading] = useState(false);
  const reqSeqRef = useRef(0);

  const loadDocs = useCallback(async () => {
    const seq = ++reqSeqRef.current;
    if (!active || !hasTransport()) {
      setStudioDocs([]);
      setLoading(false);
      return;
    }
    if (scopeMode === 'session' && !normSession) {
      setStudioDocs([]);
      setLoading(false);
      return;
    }
    if (scopeMode === 'project' && !projectId) {
      setStudioDocs([]);
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      let docs: StudioDocIndexEntry[];
      if (scopeMode === 'session' && opts.sessionId && opts.sessionId !== normSession) {
        const [normDocs, rawDocs] = await Promise.all([
          listStudioDocs({ sessionId: normSession }),
          listStudioDocs({ sessionId: opts.sessionId }),
        ]);
        const merged = new Map<string, StudioDocIndexEntry>();
        for (const d of normDocs) merged.set(d.id, d);
        for (const d of rawDocs) if (!merged.has(d.id)) merged.set(d.id, d);
        docs = [...merged.values()];
      } else {
        const filter =
          scopeMode === 'all'
            ? undefined
            : scopeMode === 'project'
              ? { projectId }
              : { sessionId: normSession };
        docs = await listStudioDocs(filter);
      }
      if (seq !== reqSeqRef.current) return;
      setStudioDocs(docs);
    } catch {
      if (seq !== reqSeqRef.current) return;
      setStudioDocs([]);
    } finally {
      if (seq === reqSeqRef.current) {
        setLoading(false);
      }
    }
  }, [active, scopeMode, normSession, projectId, opts.sessionId]);

  useEffect(() => {
    queueMicrotask(() => void loadDocs());
  }, [loadDocs]);

  useEffect(() => {
    if (!active) return;
    const offDoc = subscribeStudioDocChanged(() => void loadDocs());
    const offSummary = subscribeStudioSummary(() => void loadDocs());
    return () => {
      offDoc();
      offSummary();
    };
  }, [active, loadDocs]);

  const images = useMemo(() => {
    const all = rawImages ?? [];
    if (scopeMode === 'all') return all;
    if (scopeMode === 'session') {
      if (!normSession) return [];
      return all.filter((img) => normalizeArtifactSessionId(img.conversationId) === normSession);
    }
    if (!projectId) return [];
    return all.filter((img) => (img.projectId ?? '').trim() === projectId);
  }, [rawImages, scopeMode, normSession, projectId]);

  const entries = useMemo<ArtifactEntry[]>(() => {
    const list: ArtifactEntry[] = [
      ...studioDocs.map((doc) => ({
        id: `studio:${doc.id}`,
        source: 'studio' as const,
        kind: studioTypeToArtifactKind(doc.studioType),
        title: doc.title,
        updatedAt: doc.updatedAt,
        projectId: doc.projectId,
        sessionId: doc.sessionId,
        changedCount: doc.changedCount,
        openComments: doc.openComments,
        doc,
      })),
      ...images.map((image) => ({
        id: `image:${image.file}`,
        source: 'image' as const,
        kind: 'image' as const,
        title: image.prompt || image.file,
        updatedAt: image.createdAt,
        projectId: image.projectId,
        sessionId: image.conversationId,
        changedCount: 0 as const,
        openComments: 0 as const,
        image,
      })),
    ];
    list.sort((a, b) => b.updatedAt - a.updatedAt);
    return list;
  }, [studioDocs, images]);

  const countsByKind = useMemo(() => {
    const map = new Map<ArtifactKind | 'all', number>([['all', entries.length]]);
    for (const k of ARTIFACT_KINDS) map.set(k, 0);
    for (const e of entries) {
      map.set(e.kind, (map.get(e.kind) ?? 0) + 1);
    }
    return map;
  }, [entries]);

  const reload = useCallback(() => {
    void loadDocs();
    reloadImages();
  }, [loadDocs, reloadImages]);

  return {
    entries,
    studioDocs,
    images,
    rawImages,
    countsByKind,
    loading,
    reload,
  };
}
