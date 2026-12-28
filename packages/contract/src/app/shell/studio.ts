import { z } from 'zod';

import type { EventMap, ProcedureMap } from '../../contract';

const CHAT_AND_SETTINGS = ['chat', 'settings'] as const;

export const StudioLayoutSchema = z.object({
  x: z.number(),
  y: z.number(),
  w: z.number(),
  h: z.number(),
  order: z.number().int(),
  zIndex: z.number().int(),
});

export const StudioProvenanceSchema = z.object({
  sessionId: z.string().optional(),
  messageId: z.string().optional(),
  botRunId: z.string().optional(),
  derivedFromItemIds: z.array(z.string()).optional(),
  tainted: z.boolean().optional(),
});

export const StudioPageSchema = z.object({
  id: z.string(),
  title: z.string(),
  order: z.number().int(),
});

export const StudioItemSchema = z.object({
  id: z.string(),
  pageId: z.string(),
  title: z.string(),
  group: z.string().optional(),
  variant: z.string().optional(),
  layout: StudioLayoutSchema,
  contentType: z.string(),
  payloadRef: z.string(),
  thumbnailRef: z.string().optional(),
  currentHash: z.string(),
  baselineHash: z.string(),
  changed: z.boolean(),
  provenance: StudioProvenanceSchema.optional(),
  meta: z.record(z.string(), z.unknown()).optional(),
  updatedAt: z.number(),
});

export const StudioAnnotationAnchorSchema = z.object({
  xPct: z.number(),
  yPct: z.number(),
  selector: z.string().optional(),
  elementText: z.string().optional(),
});

export const StudioAnnotationReplySchema = z.object({
  id: z.string(),
  author: z.string(),
  body: z.string(),
  createdAt: z.number(),
});

export const StudioAnnotationSchema = z.object({
  id: z.string(),
  itemId: z.string(),
  author: z.string(),
  anchor: StudioAnnotationAnchorSchema.optional(),
  body: z.string(),
  status: z.string(),
  replies: z.array(StudioAnnotationReplySchema),
  resolvedByRunId: z.string().optional(),
  resolutionSummary: z.string().optional(),
  createdAt: z.number(),
  updatedAt: z.number(),
});

export const StudioEdgeSchema = z.object({
  id: z.string(),
  fromItemId: z.string(),
  toItemId: z.string(),
  kind: z.string(),
  label: z.string().optional(),
});

export const ArtifactReference = z.object({
  docId: z.string().min(1).max(128),
  version: z.number().int().positive(),
  intent: z.enum(['reference', 'edit', 'derive']),
});

const artifactFields = {
  contentVersion: z.number().int().optional(),
  deliveries: z
    .array(
      z.object({
        sessionId: z.string(),
        messageId: z.string(),
        action: z.enum(['save', 'create', 'edit', 'reference', 'derive']),
        fromVersion: z.number().int().optional(),
        version: z.number().int(),
        source: ArtifactReference.optional(),
      }),
    )
    .optional(),
};

export const StudioDocumentSchema = z.object({
  ...artifactFields,
  id: z.string(),
  studioType: z.string(),
  title: z.string(),
  projectId: z.string().optional(),
  sessionId: z.string().optional(),
  themePreset: z.string().optional(),
  pages: z.array(StudioPageSchema),
  items: z.record(z.string(), StudioItemSchema),
  edges: z.array(StudioEdgeSchema),
  annotations: z.array(StudioAnnotationSchema),
  headRevision: z.number().int(),
  createdAt: z.number(),
  updatedAt: z.number(),
});

export const StudioDocViewSchema = z.object({
  document: StudioDocumentSchema,
  payloads: z.record(z.string(), z.string()).optional(),
});

export const StudioDocIndexEntrySchema = z.object({
  ...artifactFields,
  id: z.string(),
  studioType: z.string(),
  title: z.string(),
  projectId: z.string().optional(),
  sessionId: z.string().optional(),
  pageCount: z.number().int(),
  itemCount: z.number().int(),
  changedCount: z.number().int(),
  openComments: z.number().int(),
  headRevision: z.number().int(),
  updatedAt: z.number(),
});

export const StudioOutlineSchema = z.object({
  docId: z.string(),
  studioType: z.string(),
  title: z.string(),
  headRevision: z.number().int(),
  totalItems: z.number().int(),
  changedCount: z.number().int(),
  openComments: z.number().int(),
  pages: z.array(
    z.object({
      id: z.string(),
      title: z.string(),
      order: z.number().int(),
      items: z.array(
        z.object({
          id: z.string(),
          pageId: z.string(),
          title: z.string(),
          group: z.string().optional(),
          variant: z.string().optional(),
          layout: StudioLayoutSchema,
          contentType: z.string(),
          changed: z.boolean(),
          openComments: z.number().int(),
          thumbnailRef: z.string().optional(),
        }),
      ),
    }),
  ),
});

export const StudioItemWithPayloadSchema = z.object({
  item: StudioItemSchema,
  payload: z.string(),
  annotations: z.array(StudioAnnotationSchema),
});

export const StudioRevisionSchema = z.object({
  contentVersion: z.number().int().optional(),
  revision: z.number().int(),
  author: z.string(),
  summary: z.string(),
  timestamp: z.number(),
  affectedItemIds: z.array(z.string()),
  itemSnapshots: z.record(z.string(), StudioItemSchema).optional(),
});

export const StudioRevisionDiffSchema = z.object({
  docId: z.string(),
  revision: z.number().int(),
  headRevision: z.number().int(),
  summary: z.string(),
  timestamp: z.number(),
  items: z.array(
    z.object({
      itemId: z.string(),
      title: z.string(),
      currentHash: z.string(),
      baselineHash: z.string(),
      revisionHash: z.string().optional(),
      changed: z.boolean(),
      existsInRevision: z.boolean(),
    }),
  ),
});

export const StudioBucketSummarySchema = z.object({
  docCount: z.number().int(),
  itemCount: z.number().int(),
  changedCount: z.number().int(),
  openComments: z.number().int(),
  latestDocId: z.string().optional(),
  latestStudioType: z.string().optional(),
  latestTitle: z.string().optional(),
});

export const StudioSummarySchema = z.object({
  byProject: z.record(z.string(), StudioBucketSummarySchema),
  bySession: z.record(z.string(), StudioBucketSummarySchema),
  totalDocs: z.number().int(),
});

export const StudioDocChangedEventSchema = z.object({
  docId: z.string(),
  studioType: z.string(),
  projectId: z.string().optional(),
  sessionId: z.string().optional(),
  revision: z.number().int(),
  reason: z.string(),
  updatedItemIds: z.array(z.string()).optional(),
});

export const StudioHandoffRequestedEventSchema = z.object({
  sourceDocId: z.string(),
  targetDocId: z.string(),
  targetStudioType: z.string(),
  targetTitle: z.string(),
  projectId: z.string().optional(),
  sessionId: z.string().optional(),
  copiedItemIds: z.array(z.string()),
});

export const StudioHandoffResultSchema = z.object({
  targetDoc: StudioDocumentSchema,
  sourceDocId: z.string(),
  targetStudioType: z.string(),
  copiedItemIds: z.array(z.string()),
});

export const StudioTemplateItemSchema = z.object({
  id: z.string().optional(),
  pageTitle: z.string().optional(),
  title: z.string(),
  group: z.string().optional(),
  variant: z.string().optional(),
  contentType: z.string(),
  payload: z.string(),
  w: z.number().optional(),
  h: z.number().optional(),
});

export const StudioTemplateSchema = z.object({
  id: z.string(),
  pluginId: z.string().optional(),
  builtin: z.boolean().optional(),
  studioType: z.string(),
  category: z.string().optional(),
  title: z.record(z.string(), z.string()),
  description: z.record(z.string(), z.string()).optional(),
  guidance: z.string().optional(),
  starterBody: z.string().optional(),
  starterItems: z.array(StudioTemplateItemSchema).optional(),
});

export const studioProcedures = {
  'studio.listTemplates': {
    kind: 'query',
    input: z.object({ studioType: z.string().optional() }).optional(),
    output: z.array(StudioTemplateSchema),
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.saveAnswer': {
    kind: 'mutation',
    input: z.object({
      sessionId: z.string().min(1).max(256),
      messageId: z.string().min(1).max(256),
      markdown: z.string().min(1).max(1048576),
      title: z.string().min(1).max(256),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
    dangerous: true,
  },
  'studio.listDocs': {
    kind: 'query',
    input: z
      .object({
        projectId: z.string().optional(),
        sessionId: z.string().optional(),
        studioType: z.string().optional(),
        includeReferences: z.boolean().optional(),
      })
      .optional(),
    output: z.array(StudioDocIndexEntrySchema),
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.getDoc': {
    kind: 'query',
    input: z.object({
      docId: z.string(),
      includePayloads: z.boolean().optional(),
      version: z.number().int().positive().optional(),
    }),
    output: StudioDocViewSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.createDoc': {
    kind: 'mutation',
    input: z.object({
      studioType: z.string(),
      title: z.string(),
      projectId: z.string().optional(),
      sessionId: z.string().optional(),
      themePreset: z.string().optional(),
      pages: z.array(StudioPageSchema).optional(),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
    dangerous: true,
  },
  'studio.deleteDoc': {
    kind: 'mutation',
    input: z.object({ docId: z.string() }),
    output: z.void(),
    surfaces: CHAT_AND_SETTINGS,
    dangerous: true,
  },
  'studio.getOutline': {
    kind: 'query',
    input: z.object({ docId: z.string() }),
    output: StudioOutlineSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.getItems': {
    kind: 'query',
    input: z.object({ docId: z.string(), itemIds: z.array(z.string()).optional() }),
    output: z.array(StudioItemWithPayloadSchema),
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.upsertItems': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      expectedRevision: z.number().int().optional(),
      author: z.string().optional(),
      summary: z.string().optional(),
      items: z.array(
        z.object({
          id: z.string().optional(),
          pageId: z.string().optional(),
          title: z.string(),
          group: z.string().optional(),
          variant: z.string().optional(),
          layout: StudioLayoutSchema.optional(),
          contentType: z.string(),
          payload: z.string(),
          thumbnailRef: z.string().optional(),
          provenance: StudioProvenanceSchema.optional(),
          meta: z.record(z.string(), z.unknown()).optional(),
          markBaseline: z.boolean().optional(),
        }),
      ),
    }),
    output: z.object({ document: StudioDocumentSchema, updatedItemIds: z.array(z.string()) }),
    surfaces: CHAT_AND_SETTINGS,
    dangerous: true,
  },
  'studio.patchItems': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      expectedRevision: z.number().int().optional(),
      author: z.string().optional(),
      summary: z.string().optional(),
      patches: z
        .array(
          z.object({
            id: z.string(),
            pageId: z.string().optional(),
            title: z.string().optional(),
            group: z.string().optional(),
            variant: z.string().optional(),
            layout: StudioLayoutSchema.optional(),
            meta: z.record(z.string(), z.unknown()).optional(),
          }),
        )
        .optional(),
      deleteItemIds: z.array(z.string()).optional(),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.updatePages': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      expectedRevision: z.number().int().optional(),
      pages: z.array(StudioPageSchema),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.upsertEdges': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      expectedRevision: z.number().int().optional(),
      edges: z.array(StudioEdgeSchema),
      replace: z.boolean().optional(),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.arrangeLayout': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      pageId: z.string().optional(),
      mode: z.string(),
      columns: z.number().int().optional(),
      gapX: z.number().optional(),
      gapY: z.number().optional(),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.addComment': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      itemId: z.string(),
      author: z.string().optional(),
      anchor: StudioAnnotationAnchorSchema.optional(),
      body: z.string(),
    }),
    output: z.object({ annotation: StudioAnnotationSchema, document: StudioDocumentSchema }),
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.replyComment': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      annotationId: z.string(),
      author: z.string().optional(),
      body: z.string(),
    }),
    output: z.object({ annotation: StudioAnnotationSchema, document: StudioDocumentSchema }),
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.resolveComment': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      annotationId: z.string(),
      status: z.string().optional(),
      resolvedByRunId: z.string().optional(),
      resolutionSummary: z.string().optional(),
    }),
    output: z.object({ annotation: StudioAnnotationSchema, document: StudioDocumentSchema }),
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.acceptRevision': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      itemIds: z.array(z.string()).optional(),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.listRevisions': {
    kind: 'query',
    input: z.object({ docId: z.string() }),
    output: z.array(StudioRevisionSchema),
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.getRevisionDiff': {
    kind: 'query',
    input: z.object({ docId: z.string(), revision: z.number().int().optional() }),
    output: StudioRevisionDiffSchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.restoreRevision': {
    kind: 'mutation',
    input: z.object({
      docId: z.string(),
      revision: z.number().int().min(1),
      author: z.string().optional(),
    }),
    output: StudioDocumentSchema,
    surfaces: CHAT_AND_SETTINGS,
    dangerous: true,
  },
  'studio.summary': {
    kind: 'query',
    input: z.void(),
    output: StudioSummarySchema,
    surfaces: CHAT_AND_SETTINGS,
  },
  'studio.handoff': {
    kind: 'mutation',
    input: z.object({
      sourceDocId: z.string(),
      targetStudioType: z.string(),
      targetDocId: z.string().optional(),
      targetTitle: z.string().optional(),
      projectId: z.string().optional(),
      sessionId: z.string().optional(),
      itemIds: z.array(z.string()).optional(),
    }),
    output: StudioHandoffResultSchema,
    surfaces: CHAT_AND_SETTINGS,
    dangerous: true,
  },
} as const satisfies ProcedureMap;

export const studioEvents = {
  'studio.docChanged': StudioDocChangedEventSchema,
  'studio.summaryChanged': StudioSummarySchema,
  'studio.handoffRequested': StudioHandoffRequestedEventSchema,
} as const satisfies EventMap;

export const studioEventSurfaces = {
  'studio.docChanged': CHAT_AND_SETTINGS,
  'studio.summaryChanged': CHAT_AND_SETTINGS,
  'studio.handoffRequested': CHAT_AND_SETTINGS,
} as const;
