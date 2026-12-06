import { t } from '@nomi-ai/ui';
import { useCallback, useEffect, useRef } from 'react';

import {
  selectBusyConvos,
  selectIpcClient,
  selectIsLoading,
  selectViewConvoId,
  shallowArrayEqual,
  useAiChatActions,
  useAiChatSelector,
} from '../contexts/aiChatStore';
import { swarmClient, type SwarmNotification } from '../services/swarmClient';

/** 模块级单实例与 Actor 队列状态：防止分屏多列同时重复唤醒同一通知 */
let activeOwner: symbol | null = null;
const inFlight = new Set<string>();
const queues = new Map<string, SwarmNotification[]>();
const seenIds = new Set<string>();

export function __resetSwarmMailboxForTests(): void {
  activeOwner = null;
  inFlight.clear();
  queues.clear();
  seenIds.clear();
}

function enqueueNotification(note: SwarmNotification): void {
  if (!note.autoWake || note.status !== 'unread' || !note.toConversationId) return;
  if (seenIds.has(note.id)) return;
  seenIds.add(note.id);
  const q = queues.get(note.toConversationId) ?? [];
  q.push(note);
  queues.set(note.toConversationId, q);
}

function removeFromQueue(note: SwarmNotification): void {
  seenIds.delete(note.id);
  const q = queues.get(note.toConversationId);
  if (!q) return;
  const next = q.filter((x) => x.id !== note.id);
  if (next.length) queues.set(note.toConversationId, next);
  else queues.delete(note.toConversationId);
}

function buildWakePrompt(batch: readonly SwarmNotification[]): string {
  if (batch.length === 1) {
    const n = batch[0]!;
    return t(
      'ui.session-workspace.swarm-handoff-wake-prompt',
      n.fromTitle || n.fromConversationId,
      n.fromConversationId,
      n.content,
    );
  }
  const items = batch
    .map((n, idx) =>
      t(
        'ui.session-workspace.swarm-handoff-wake-item',
        idx + 1,
        n.fromTitle || n.fromConversationId,
        n.fromConversationId,
        n.content,
      ),
    )
    .join('\n\n');
  return t('ui.session-workspace.swarm-handoff-wake-batch', batch.length, items);
}

/**
 * 通用 Actor 信箱调度器：
 * 订阅全部未读跨主 Nomi `autoWake` 通知；目标空闲时自动注入续接轮次，目标正忙时先排队，变空闲后自动合批唤醒。
 */
export function useSwarmMailbox(): void {
  const ownerRef = useRef<symbol>(Symbol('swarm-mailbox'));
  const busyConvos = useAiChatSelector(selectBusyConvos, shallowArrayEqual);
  const isLoading = useAiChatSelector(selectIsLoading);
  const viewConvoId = useAiChatSelector(selectViewConvoId);
  const ipc = useAiChatSelector(selectIpcClient);
  const { actions } = useAiChatActions();

  const busyRef = useRef<{
    busyConvos: readonly string[];
    isLoading: boolean;
    viewConvoId: string | undefined;
    sendHandoff: ((targetConvoId: string, content: string) => Promise<void>) | undefined;
  }>({
    busyConvos: busyConvos ?? [],
    isLoading: Boolean(isLoading),
    viewConvoId: viewConvoId ?? ipc?.currentConversationId?.(),
    sendHandoff: actions.sendSwarmHandoffMessage,
  });

  busyRef.current = {
    busyConvos: busyConvos ?? [],
    isLoading: Boolean(isLoading),
    viewConvoId: viewConvoId ?? ipc?.currentConversationId?.(),
    sendHandoff: actions.sendSwarmHandoffMessage,
  };

  const isTargetBusy = useCallback((targetId: string): boolean => {
    const cur = busyRef.current;
    if (inFlight.has(targetId)) return true;
    if (cur.busyConvos.includes(targetId)) return true;
    if (cur.isLoading && cur.viewConvoId === targetId) return true;
    return false;
  }, []);

  const drainTarget = useCallback(
    async (targetId: string): Promise<void> => {
      if (activeOwner !== ownerRef.current) return;
      const sendHandoff = busyRef.current.sendHandoff;
      if (!sendHandoff || isTargetBusy(targetId)) return;
      const batch = queues.get(targetId);
      if (!batch || batch.length === 0) return;
      queues.delete(targetId);
      inFlight.add(targetId);
      try {
        for (const n of batch) {
          await swarmClient
            .ackNotification({
              notificationId: n.id,
              status: 'acknowledged',
              autoTriggered: true,
            })
            .catch(() => undefined);
        }
        const prompt = buildWakePrompt(batch);
        await sendHandoff(targetId, prompt);
      } finally {
        inFlight.delete(targetId);
        if (queues.has(targetId) && !isTargetBusy(targetId)) {
          void drainTarget(targetId);
        }
      }
    },
    [isTargetBusy],
  );

  const drainAll = useCallback(() => {
    for (const targetId of [...queues.keys()]) {
      void drainTarget(targetId);
    }
  }, [drainTarget]);

  useEffect(() => {
    if (!swarmClient.available()) return;
    if (activeOwner === null) {
      activeOwner = ownerRef.current;
    }
    if (activeOwner !== ownerRef.current) return;

    let alive = true;
    void swarmClient
      .inbox({})
      .then((items) => {
        if (!alive || !Array.isArray(items)) return;
        for (const raw of items) {
          const note = raw as SwarmNotification;
          if (note.status === 'unread' && note.autoWake) {
            enqueueNotification(note);
          }
        }
        drainAll();
      })
      .catch(() => undefined);

    const off = swarmClient.onNotify((note) => {
      if (!alive) return;
      if (note.status !== 'unread') {
        removeFromQueue(note);
        return;
      }
      if (!note.autoWake) return;
      enqueueNotification(note);
      void drainTarget(note.toConversationId);
    });

    return () => {
      alive = false;
      off();
      if (activeOwner === ownerRef.current) {
        activeOwner = null;
      }
    };
  }, [drainAll, drainTarget]);

  useEffect(() => {
    if (activeOwner === ownerRef.current && queues.size > 0) {
      drainAll();
    }
  }, [busyConvos, isLoading, viewConvoId, drainAll]);
}
