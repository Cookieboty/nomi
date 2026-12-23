import { defineStudioPlugin, type NomiPluginClient } from '@nomi-ai/plugin-sdk/client';

import type {
  StudioAnnotationAnchor,
  StudioDocView,
  StudioDocument,
  StudioEdge,
  StudioLayout,
  StudioPage,
} from './types';

export interface UpsertCanvasItemInput {
  id?: string;
  pageId?: string;
  title: string;
  contentType: string;
  payload: string;
  layout?: StudioLayout;
  markBaseline?: boolean;
}

export interface PatchCanvasItemInput {
  id: string;
  pageId?: string;
  title?: string;
  layout?: StudioLayout;
}

export interface CanvasViewportState {
  x: number;
  y: number;
  zoom: number;
  pageId?: string;
  showGrid?: boolean;
}

export interface CanvasHostBridge {
  readonly isDemo: boolean;
  readonly docId: string;
  readonly locale: string;
  getDoc: (docId: string) => Promise<StudioDocView>;
  readAssetDataUrl?: (docId: string, ref: string) => Promise<string | null>;
  upsertItems: (input: {
    docId: string;
    summary?: string;
    items: UpsertCanvasItemInput[];
  }) => Promise<{ document: StudioDocument; updatedItemIds: string[] }>;
  patchItems: (input: {
    docId: string;
    summary?: string;
    patches?: PatchCanvasItemInput[];
    deleteItemIds?: string[];
  }) => Promise<StudioDocument>;
  updatePages: (docId: string, pages: StudioPage[]) => Promise<StudioDocument>;
  upsertEdges: (docId: string, edges: StudioEdge[], replace?: boolean) => Promise<StudioDocument>;
  arrangeLayout: (docId: string, pageId?: string) => Promise<StudioDocument>;
  addComment: (input: {
    docId: string;
    itemId: string;
    body: string;
    anchor?: StudioAnnotationAnchor;
  }) => Promise<void>;
  replyComment: (docId: string, annotationId: string, body: string) => Promise<void>;
  resolveComment: (docId: string, annotationId: string, summary?: string) => Promise<void>;
  acceptRevision: (docId: string, itemIds?: string[]) => Promise<StudioDocument>;
  attachContext: (input: {
    docId: string;
    title: string;
    items?: Array<{ id: string; title: string }>;
    comments?: Array<{ itemId?: string; body: string; author?: string }>;
    summary?: string;
  }) => Promise<void>;
  sendPrompt: (input: {
    docId: string;
    title: string;
    prompt: string;
    items?: Array<{ id: string; title: string }>;
    comments?: Array<{ itemId?: string; body: string; author?: string }>;
  }) => Promise<void>;
  exportFile: (input: {
    defaultName: string;
    filterName: string;
    contentText?: string;
    contentBase64?: string;
  }) => Promise<void>;
  loadViewport: (docId: string) => Promise<CanvasViewportState | null>;
  saveViewport: (docId: string, state: CanvasViewportState) => Promise<void>;
  confirm: (message: string, opts?: { title?: string; danger?: boolean }) => Promise<boolean>;
  prompt: (
    message: string,
    opts?: { title?: string; defaultValue?: string; placeholder?: string },
  ) => Promise<string | null>;
  onDocChanged: (fn: () => void) => () => void;
  onLocaleChange: (fn: (locale: string) => void) => () => void;
  onContextChange: (fn: (docId: string) => void) => () => void;
  dispose: () => void;
}

export function createHostBridge(client: NomiPluginClient): CanvasHostBridge {
  const ctxDocId = typeof client.init.context?.docId === 'string' ? client.init.context.docId : '';
  return {
    isDemo: false,
    docId: ctxDocId,
    locale: client.init.locale || 'zh-CN',
    getDoc: (docId) =>
      client.call<StudioDocView>('studio.getDoc', { docId, includePayloads: true }),
    readAssetDataUrl: async (docId, ref) => {
      const res = await client.call<{ dataUrl?: string }>('studio.readAssetDataUrl', {
        docId,
        ref,
      });
      return typeof res?.dataUrl === 'string' && res.dataUrl ? res.dataUrl : null;
    },
    upsertItems: (input) =>
      client.call<{ document: StudioDocument; updatedItemIds: string[] }>(
        'studio.upsertItems',
        input,
      ),
    patchItems: (input) => client.call<StudioDocument>('studio.patchItems', input),
    updatePages: (docId, pages) =>
      client.call<StudioDocument>('studio.updatePages', { docId, pages }),
    upsertEdges: (docId, edges, replace = true) =>
      client.call<StudioDocument>('studio.upsertEdges', { docId, edges, replace }),
    arrangeLayout: (docId, pageId) =>
      client.call<StudioDocument>('studio.arrangeLayout', {
        docId,
        ...(pageId ? { pageId } : {}),
        mode: 'grid',
        columns: 4,
        gapX: 48,
        gapY: 48,
      }),
    addComment: async (input) => {
      await client.call('studio.addComment', input);
    },
    replyComment: async (docId, annotationId, body) => {
      await client.call('studio.replyComment', { docId, annotationId, body });
    },
    resolveComment: async (docId, annotationId, resolutionSummary) => {
      await client.call('studio.resolveComment', {
        docId,
        annotationId,
        status: 'resolved',
        ...(resolutionSummary ? { resolutionSummary } : {}),
      });
    },
    acceptRevision: (docId, itemIds) =>
      client.call<StudioDocument>('studio.acceptRevision', {
        docId,
        ...(itemIds && itemIds.length > 0 ? { itemIds } : {}),
      }),
    attachContext: async (input) => {
      await client.call('chat.attachContext', { ...input, target: 'main' });
    },
    sendPrompt: async (input) => {
      await client.call('chat.sendPrompt', { ...input, target: 'main' });
    },
    exportFile: async (input) => {
      await client.call('export.saveFile', input);
    },
    loadViewport: async (docId) => {
      if (!docId) return null;
      const res = await client.kv.get<CanvasViewportState>('viewport', docId).catch(() => null);
      return res?.found && res.value ? res.value : null;
    },
    saveViewport: async (docId, state) => {
      if (!docId) return;
      await client.kv.set('viewport', state, docId).catch(() => undefined);
    },
    confirm: (message, opts) => client.ui.confirm(message, opts),
    prompt: (message, opts) => client.ui.prompt(message, opts),
    onDocChanged: (fn) => client.on('studio.docChanged', () => fn()),
    onLocaleChange: (fn) =>
      client.on<{ locale?: string }>('locale.changed', (p) => {
        if (typeof p?.locale === 'string') fn(p.locale);
      }),
    onContextChange: (fn) =>
      client.on<{ docId?: string }>('context.changed', (p) => {
        if (typeof p?.docId === 'string' && p.docId) fn(p.docId);
      }),
    dispose: () => client.dispose(),
  };
}

export function createStandaloneDemoBridge(docId = 'demo-canvas'): CanvasHostBridge {
  const now = Date.now();
  const state: StudioDocView = {
    document: {
      id: docId,
      studioType: 'ui-canvas',
      title: 'Spatial Canvas',
      pages: [{ id: 'page_1', title: 'Page 1', order: 0 }],
      items: {
        itm_welcome: {
          id: 'itm_welcome',
          pageId: 'page_1',
          title: 'Welcome Sticky',
          contentType: 'custom-json',
          payloadRef: 'items/itm_welcome.json',
          currentHash: 'h1',
          baselineHash: 'h1',
          changed: false,
          layout: { x: 120, y: 120, w: 240, h: 160, order: 0, zIndex: 1 },
          updatedAt: now,
        },
      },
      edges: [],
      annotations: [],
      headRevision: 1,
      createdAt: now,
      updatedAt: now,
    },
    payloads: {
      itm_welcome: JSON.stringify({
        kind: 'sticky',
        text: 'Spatial Canvas Ready',
        fill: '#fef3c7',
        stroke: '#f59e0b',
        textColor: '#451a03',
        fontSize: 15,
      }),
    },
  };

  return {
    isDemo: true,
    docId,
    locale: 'zh-CN',
    getDoc: async () => structuredClone(state),
    readAssetDataUrl: async (_docId, ref) => (ref.startsWith('data:image/') ? ref : null),
    upsertItems: async (input) => {
      const updatedIds: string[] = [];
      for (const spec of input.items) {
        const id = spec.id || `itm_${Math.random().toString(36).slice(2, 8)}`;
        updatedIds.push(id);
        state.document.items[id] = {
          id,
          pageId: spec.pageId || state.document.pages[0]!.id,
          title: spec.title,
          contentType: spec.contentType,
          payloadRef: `items/${id}.json`,
          currentHash: String(Date.now()),
          baselineHash: spec.markBaseline ? String(Date.now()) : 'base',
          changed: !spec.markBaseline,
          layout: spec.layout ?? { x: 160, y: 160, w: 220, h: 140, order: 1, zIndex: 2 },
          updatedAt: Date.now(),
        };
        if (!state.payloads) state.payloads = {};
        state.payloads[id] = spec.payload;
      }
      state.document.headRevision += 1;
      return { document: structuredClone(state.document), updatedItemIds: updatedIds };
    },
    patchItems: async (input) => {
      for (const p of input.patches ?? []) {
        const prev = state.document.items[p.id];
        if (!prev) continue;
        state.document.items[p.id] = {
          ...prev,
          ...(p.title !== undefined ? { title: p.title } : {}),
          ...(p.pageId !== undefined ? { pageId: p.pageId } : {}),
          ...(p.layout ? { layout: p.layout } : {}),
        };
      }
      for (const delId of input.deleteItemIds ?? []) {
        delete state.document.items[delId];
        delete state.payloads?.[delId];
      }
      state.document.headRevision += 1;
      return structuredClone(state.document);
    },
    updatePages: async (_docId, pages) => {
      state.document.pages = pages;
      return structuredClone(state.document);
    },
    upsertEdges: async (_docId, edges, replace = true) => {
      state.document.edges = replace ? edges : [...state.document.edges, ...edges];
      return structuredClone(state.document);
    },
    arrangeLayout: async () => structuredClone(state.document),
    addComment: async (input) => {
      state.document.annotations.push({
        id: `ann_${Math.random().toString(36).slice(2, 8)}`,
        itemId: input.itemId,
        author: 'user',
        anchor: input.anchor,
        body: input.body,
        status: 'open',
        replies: [],
        createdAt: Date.now(),
        updatedAt: Date.now(),
      });
    },
    replyComment: async (_docId, annotationId, body) => {
      const target = state.document.annotations.find((a) => a.id === annotationId);
      target?.replies.push({
        id: `rep_${Date.now()}`,
        author: 'user',
        body,
        createdAt: Date.now(),
      });
    },
    resolveComment: async (_docId, annotationId) => {
      const target = state.document.annotations.find((a) => a.id === annotationId);
      if (target) target.status = 'resolved';
    },
    acceptRevision: async () => {
      for (const k of Object.keys(state.document.items)) {
        state.document.items[k]!.changed = false;
      }
      return structuredClone(state.document);
    },
    attachContext: async () => undefined,
    sendPrompt: async () => undefined,
    exportFile: async () => undefined,
    loadViewport: async () => null,
    saveViewport: async () => undefined,
    confirm: async () => true,
    prompt: async (_msg, opts) => opts?.defaultValue ?? 'Item',
    onDocChanged: () => () => undefined,
    onLocaleChange: () => () => undefined,
    onContextChange: () => () => undefined,
    dispose: () => undefined,
  };
}

export async function connectCanvasBridge(): Promise<CanvasHostBridge> {
  try {
    const client = await defineStudioPlugin({}, { handshakeTimeoutMs: 1200 });
    return createHostBridge(client);
  } catch {
    return createStandaloneDemoBridge();
  }
}
