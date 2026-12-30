import { t } from '@nomi-ai/ui';
import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react';

import { api } from '../services/api';
import { onHostTransportReconnect } from '../services/hostReconnect';
import { getInstalledPlugins, subscribePlugins } from '../services/plugins';
import {
  listStudioDocs,
  subscribeStudioDocChanged,
  type ArtifactRef,
  type StudioDocIndexEntry,
} from '../services/studio';
import { getWorkbenchState, subscribeWorkbench } from '../services/workbench';

export const LIBRARY_ID = 'nomi.artifact-library';

export function useLibraryPlugin() {
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const { safeMode } = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const plugin = plugins.find(
    (p) =>
      p.enabled &&
      !p.error &&
      (p.id === LIBRARY_ID ||
        (p.resolvedUISlots?.some((s) => s.slot === 'workbench.page') &&
          (p.grantedPermissions ?? []).includes('bridge:artifacts.read'))),
  );
  const vaultSlot = plugin?.resolvedUISlots?.find((s) => s.slot === 'workbench.page');
  const slotKey = plugin && vaultSlot ? `${plugin.id}:${vaultSlot.id}` : null;
  return { plugin, safeMode, enabled: !!plugin && !safeMode, slotKey };
}

export type DraftArtifact = ArtifactRef & { title: string };
export type DocumentTarget = Pick<
  StudioDocIndexEntry,
  'id' | 'title' | 'projectId' | 'contentVersion'
>;
type SaveRequest = { sessionId: string; messageId: string; markdown: string };
export type LibraryActions = {
  sessionId?: string;
  projectId?: string;
  enabled: boolean;
  pending: boolean;
  enabledFromMarket: () => Promise<void>;
  openLibrary: () => void;
  openMarket: () => void;
  save: (request: SaveRequest) => Promise<void>;
  refs: DraftArtifact[];
  isCurrent: () => boolean;
  validate: () => Promise<void>;
  setRefs: (refs: DraftArtifact[]) => void;
  attach: (doc: DocumentTarget, intent: ArtifactRef['intent']) => void;
  finish: (snapshot: DraftArtifact[]) => Promise<void>;
};
const Library = createContext<LibraryActions | null>(null);
export const useLibrary = () => useContext(Library);

export function mergeArtifact(draft: DraftArtifact[], next: DraftArtifact) {
  const other = draft.filter(
    (item) =>
      item.docId !== next.docId && (next.intent === 'reference' || item.intent === 'reference'),
  );
  return [...other, next];
}

export function ArtifactLibraryProvider({
  sessionId,
  bindSession,
  projectId,
  active,
  market,
  openMarket,
  openLibrary,
  leave,
  toast,
  attachRef,
  children,
}: React.PropsWithChildren<{
  sessionId?: string;
  bindSession?: () => string | undefined;
  projectId?: string;
  active: boolean;
  market: boolean;
  openMarket: () => void;
  openLibrary: () => void;
  leave: () => void;
  toast: (text: string) => void;
  attachRef?: React.MutableRefObject<
    ((doc: DocumentTarget, intent: ArtifactRef['intent']) => void) | null
  >;
}>) {
  const { safeMode } = useLibraryPlugin();
  const enabled = !safeMode;
  const [pending, setPending] = useState<SaveRequest>();
  const [drafts, setDrafts] = useState<Record<string, DraftArtifact[]>>({});
  const key = active ? JSON.stringify([sessionId, projectId]) : '';
  const refs = useMemo(() => drafts[key] ?? [], [drafts, key]);
  const setRefs = useCallback(
    (items: DraftArtifact[]) => {
      if (!active) return;
      // An untouched welcome page may not have a conversation until the first attachment.
      const owner = sessionId ?? bindSession?.();
      if (!owner) return;
      const target = JSON.stringify([owner, projectId]);
      setDrafts((prev) => ({ ...prev, [target]: items }));
    },
    [active, sessionId, projectId, bindSession],
  );
  const [lastKey, setLastKey] = useState(key);
  if (lastKey !== key) {
    setLastKey(key);
    if (drafts[lastKey]?.some((x) => x.intent !== 'reference')) {
      setDrafts({ ...drafts, [lastKey]: drafts[lastKey]!.filter((x) => x.intent === 'reference') });
    }
  }
  if (pending && (!market || pending.sessionId !== sessionId || !active)) setPending(undefined);
  const current = useRef({ key, refs, enabled, pending });
  useLayoutEffect(() => {
    current.current = { key, refs, enabled, pending };
  }, [key, refs, enabled, pending]);
  const persist = useCallback(
    async (request: SaveRequest) => {
      const first = request.markdown.split(/\r?\n/).find((line) => line.trim()) ?? '';
      const title =
        Array.from(first.replace(/^[\s#>*_-]+/, '').trim())
          .slice(0, 64)
          .join('') || t('ui.session-workspace.studio-untitled');
      await api.studio.saveAnswer({ ...request, title });
      toast(t('ui.media.artifact-saved'));
    },
    [toast],
  );
  const save = useCallback(
    async (request: SaveRequest) => {
      if (!enabled) {
        setPending(request);
        openMarket();
        return;
      }
      try {
        await persist(request);
      } catch (error) {
        toast(error instanceof Error ? error.message : String(error));
      }
    },
    [enabled, openMarket, persist, toast],
  );
  const attach = useCallback(
    (doc: DocumentTarget, intent: ArtifactRef['intent']) => {
      if (!active || (doc.projectId ?? '') !== (projectId ?? '') || !doc.contentVersion) {
        toast(t('ui.media.artifact-scope'));
        return;
      }
      const updated = mergeArtifact(current.current.refs, {
        docId: doc.id,
        version: doc.contentVersion,
        title: doc.title,
        intent,
      });
      if (updated.length > 12) {
        toast(t('ui.media.artifact-limit'));
        return;
      }
      setRefs(updated);
      leave();
    },
    [active, projectId, setRefs, leave, toast],
  );
  const isCurrent = useCallback(
    () => current.current.key === key && current.current.refs === refs && current.current.enabled,
    [key, refs],
  );
  const validate = useCallback(async () => {
    for (const ref of current.current.refs) {
      const view = await api.studio
        .getDoc({ docId: ref.docId, ...(ref.intent !== 'edit' ? { version: ref.version } : {}) })
        .catch(() => null);
      if (!view) throw new Error(t('ui.media.artifact-expired'));
      if ((view.document.projectId ?? '') !== (projectId ?? ''))
        throw new Error(t('ui.media.artifact-scope'));
      if (view.document.contentVersion !== ref.version)
        throw new Error(t('ui.media.artifact-conflict'));
    }
  }, [projectId]);
  const enabledFromMarket = useCallback(async () => {
    // Only complete the request that opened this card. A failed save stays retryable.
    const curPending = current.current.pending;
    if (!curPending || curPending.sessionId !== sessionId) return;
    await persist(curPending);
    if (current.current.pending !== curPending) return;
    setPending(undefined);
    leave();
  }, [sessionId, persist, leave]);
  const finish = useCallback(
    async (snapshot: DraftArtifact[]) => {
      const edit = snapshot.find((x) => x.intent === 'edit');
      const head = edit ? await api.studio.getDoc({ docId: edit.docId }).catch(() => null) : null;
      setDrafts((prev) => {
        if (prev[key] !== snapshot) return prev;
        const updated =
          edit &&
          head?.document.contentVersion &&
          head.document.deliveries?.some(
            (d) =>
              d.action === 'edit' &&
              d.sessionId === sessionId &&
              d.fromVersion === edit.version &&
              d.version === head.document.contentVersion,
          )
            ? [{ ...edit, version: head.document.contentVersion }]
            : edit
              ? [edit]
              : [];
        return { ...prev, [key]: updated };
      });
    },
    [key, sessionId],
  );
  const hasPending = !!pending;
  const activeSessionId = active ? sessionId : undefined;
  const actions = useMemo<LibraryActions>(
    () => ({
      enabled,
      sessionId: activeSessionId,
      projectId,
      refs,
      isCurrent,
      validate,
      setRefs,
      save,
      openMarket,
      openLibrary,
      pending: hasPending,
      enabledFromMarket,
      attach,
      finish,
    }),
    [
      enabled,
      activeSessionId,
      projectId,
      refs,
      isCurrent,
      validate,
      setRefs,
      save,
      openMarket,
      openLibrary,
      hasPending,
      enabledFromMarket,
      attach,
      finish,
    ],
  );
  useEffect(() => {
    if (!attachRef) return;
    attachRef.current = attach;
    return () => {
      attachRef.current = null;
    };
  }, [attachRef, attach]);
  return <Library.Provider value={actions}>{children}</Library.Provider>;
}

export function useDeliveryDocs(sessionId: string | undefined) {
  const [result, setResult] = useState<{ sessionId: string; docs: StudioDocIndexEntry[] }>();
  useEffect(() => {
    if (!sessionId) return;
    let seq = 0;
    const refresh = () => {
      const request = ++seq;
      void listStudioDocs({ sessionId, studioType: 'markdown', includeReferences: true })
        .then((docs) => {
          if (request === seq) setResult({ sessionId, docs });
        })
        .catch(() => undefined);
    };
    refresh();
    const reconnect = onHostTransportReconnect(refresh);
    const off = subscribeStudioDocChanged((ev) => {
      if (ev.studioType === 'markdown') refresh();
    });
    return () => {
      seq++;
      off();
      reconnect();
    };
  }, [sessionId]);
  return result && result.sessionId === sessionId ? result.docs : [];
}
