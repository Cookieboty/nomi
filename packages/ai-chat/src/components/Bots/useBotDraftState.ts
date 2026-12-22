import { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import type { BotSpec, PlaybookDAG, ValidationIssue } from './DagEditor/types';
import type { BotsDataController } from './useBotsData';

export interface BotDraftEntry {
  draft: BotSpec;
  dirty: boolean;
  baseUpdatedAt?: number;
  baseSignature: string;
  hasRemoteConflict: boolean;
}

export function editableBotSignature(bot: BotSpec): string {
  const { enabled: _enabled, createdAt: _createdAt, updatedAt: _updatedAt, ...rest } = bot;
  return JSON.stringify(rest);
}

export function useBotDraftState(
  activeBot: BotSpec | null,
  effectiveBotId: string,
  data: BotsDataController,
  onError: (msg: string) => void,
) {
  const [draftByBot, setDraftByBot] = useState<Record<string, BotDraftEntry>>({});
  const [pendingEnabledByBot, setPendingEnabledByBot] = useState<Record<string, boolean>>({});
  const [issues, setIssues] = useState<ValidationIssue[]>([]);

  const valTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const valSeqRef = useRef(0);

  useEffect(() => {
    valSeqRef.current += 1;
    // Validation belongs to the selected bot. Clear it immediately when the selection changes.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setIssues([]);
    if (valTimerRef.current) {
      clearTimeout(valTimerRef.current);
      valTimerRef.current = null;
    }
  }, [effectiveBotId]);

  useEffect(() => {
    return () => {
      valSeqRef.current += 1;
      if (valTimerRef.current) clearTimeout(valTimerRef.current);
    };
  }, []);

  useEffect(() => {
    if (!activeBot?.id) return;
    const botId = activeBot.id;
    const remoteSig = editableBotSignature(activeBot);
    // Remote updates must be visible in the same commit so the conflict banner and draft
    // controls stay in sync with the bot list.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setDraftByBot((prev) => {
      const entry = prev[botId];
      if (!entry) return prev;
      if (!entry.dirty) {
        const next = { ...prev };
        delete next[botId];
        return next;
      }
      if (!entry.hasRemoteConflict && remoteSig !== entry.baseSignature) {
        return { ...prev, [botId]: { ...entry, hasRemoteConflict: true } };
      }
      return prev;
    });
  }, [activeBot]);

  const draftEntry = effectiveBotId ? draftByBot[effectiveBotId] : undefined;
  const displayedEnabled =
    effectiveBotId && effectiveBotId in pendingEnabledByBot
      ? pendingEnabledByBot[effectiveBotId]!
      : (activeBot?.enabled ?? true);

  const draftBot = useMemo(() => {
    if (!activeBot) return null;
    const base = draftEntry?.draft ?? activeBot;
    return { ...base, enabled: displayedEnabled };
  }, [activeBot, draftEntry, displayedEnabled]);

  const updateDraftBot = useCallback(
    (updater: (prev: BotSpec) => BotSpec) => {
      if (!effectiveBotId) return;
      setDraftByBot((prev) => {
        const existing = prev[effectiveBotId];
        const base = activeBot;
        const cur = existing?.draft ?? base;
        if (!cur) return prev;
        return {
          ...prev,
          [effectiveBotId]: {
            draft: updater(cur),
            dirty: true,
            baseUpdatedAt: existing ? existing.baseUpdatedAt : base?.updatedAt,
            baseSignature: existing ? existing.baseSignature : editableBotSignature(base ?? cur),
            hasRemoteConflict: existing?.hasRemoteConflict ?? false,
          },
        };
      });
    },
    [activeBot, effectiveBotId],
  );

  const clearDraftForBot = useCallback((botId: string) => {
    setDraftByBot((prev) => {
      if (!(botId in prev)) return prev;
      const next = { ...prev };
      delete next[botId];
      return next;
    });
  }, []);

  const keepLocalDraftOverRemote = useCallback(
    (botId: string) => {
      const base = activeBot;
      setDraftByBot((prev) => {
        const cur = prev[botId];
        if (!cur) return prev;
        return {
          ...prev,
          [botId]: {
            ...cur,
            baseUpdatedAt: base?.updatedAt,
            baseSignature: base ? editableBotSignature(base) : cur.baseSignature,
            hasRemoteConflict: false,
          },
        };
      });
    },
    [activeBot],
  );

  const handleToggleEnabled = useCallback(
    (enabledVal: boolean) => {
      const targetBotId = activeBot?.id;
      if (!targetBotId) return;
      setPendingEnabledByBot((prev) => ({ ...prev, [targetBotId]: enabledVal }));
      void data
        .setBotEnabled(targetBotId, enabledVal)
        .then(() => {
          setPendingEnabledByBot((prev) => {
            if (!(targetBotId in prev)) return prev;
            const next = { ...prev };
            delete next[targetBotId];
            return next;
          });
        })
        .catch((err: unknown) => {
          setPendingEnabledByBot((prev) => {
            if (!(targetBotId in prev)) return prev;
            const next = { ...prev };
            delete next[targetBotId];
            return next;
          });
          onError(err instanceof Error ? err.message : String(err));
        });
    },
    [activeBot, data, onError],
  );

  const scheduleValidate = useCallback(
    (dag: PlaybookDAG, botSnapshot: BotSpec) => {
      if (valTimerRef.current) clearTimeout(valTimerRef.current);
      const seq = ++valSeqRef.current;
      valTimerRef.current = setTimeout(() => {
        void data
          .validateDag(dag, botSnapshot.budget, botSnapshot.capabilities)
          .then((res) => {
            if (seq === valSeqRef.current) setIssues(res.issues);
          })
          .catch((err: unknown) => {
            if (seq === valSeqRef.current) {
              onError(err instanceof Error ? err.message : String(err));
            }
          });
      }, 250);
    },
    [data, onError],
  );

  return {
    draftEntry,
    draftBot,
    displayedEnabled,
    issues,
    setIssues,
    updateDraftBot,
    clearDraftForBot,
    keepLocalDraftOverRemote,
    handleToggleEnabled,
    scheduleValidate,
  };
}
