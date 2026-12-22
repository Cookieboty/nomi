import { useEffect, useState, useSyncExternalStore } from 'react';

import { selectIpcClient, useAiChatSelector } from '../contexts/aiChatStore';
import {
  bindNextSwarmConversation,
  getNextSwarm,
  setSwarmModeForConversation,
  subscribeNextSwarm,
  swarmClient,
  type NextSwarmPin,
  type SwarmCluster,
  type SwarmJoinableSession,
  type SwarmNotification,
  type SwarmProposal,
  type SwarmSnapshot,
  type SwarmSummary,
} from '../services/swarmClient';

export function useNextSwarm(): NextSwarmPin | null {
  const ipc = useAiChatSelector(selectIpcClient);
  bindNextSwarmConversation(ipc?.currentConversationId?.());
  return useSyncExternalStore(subscribeNextSwarm, getNextSwarm, () => null);
}

export function useConversationSwarm(conversationId?: string): {
  swarm: SwarmSnapshot | null;
  proposal: SwarmProposal | null;
  notifications: SwarmNotification[];
  clearProposal: () => void;
} {
  const [swarm, setSwarm] = useState<SwarmSnapshot | null>(null);
  const [proposal, setProposal] = useState<SwarmProposal | null>(null);
  const [notifications, setNotifications] = useState<SwarmNotification[]>([]);

  useEffect(() => {
    if (!conversationId || !swarmClient.available()) {
      queueMicrotask(() => {
        setSwarm(null);
        setProposal(null);
        setNotifications([]);
      });
      return;
    }
    let alive = true;
    void swarmClient
      .get(conversationId)
      .then((res) => {
        if (alive) setSwarm((res as SwarmSnapshot | null) ?? null);
      })
      .catch(() => {
        if (alive) setSwarm(null);
      });
    void swarmClient
      .inbox({ conversationId })
      .then((items) => {
        if (alive) setNotifications(Array.isArray(items) ? (items as SwarmNotification[]) : []);
      })
      .catch(() => {
        if (alive) setNotifications([]);
      });
    queueMicrotask(() => setProposal(null));
    const offChanged = swarmClient.onChanged((snap) => {
      if (!alive || snap.conversationId !== conversationId) return;
      setSwarm(snap);
      if (snap.status === 'active') {
        setProposal(null);
        setSwarmModeForConversation(conversationId, true);
      }
    });
    const offProposal = swarmClient.onProposal((prop) => {
      if (!alive || prop.conversationId !== conversationId) return;
      setProposal(prop.status === 'pending' ? prop : null);
    });
    const offNotify = swarmClient.onNotify((note) => {
      if (!alive || note.toConversationId !== conversationId) return;
      setNotifications((prev) => {
        if (note.status !== 'unread') {
          return prev.filter((x) => x.id !== note.id);
        }
        const rest = prev.filter((x) => x.id !== note.id);
        return [note, ...rest];
      });
    });
    return () => {
      alive = false;
      offChanged();
      offProposal();
      offNotify();
    };
  }, [conversationId]);

  return {
    swarm,
    proposal,
    notifications,
    clearProposal: () => setProposal(null),
  };
}

export function useSwarmIndex(): ReadonlyMap<string, SwarmSummary> {
  const [map, setMap] = useState<ReadonlyMap<string, SwarmSummary>>(() => new Map());

  useEffect(() => {
    if (!swarmClient.available()) return;
    let alive = true;
    const refresh = () => {
      void swarmClient
        .list()
        .then((items) => {
          if (!alive) return;
          const next = new Map<string, SwarmSummary>();
          for (const it of items) {
            const s = it as SwarmSummary;
            if (s.conversationId) next.set(s.conversationId, s);
          }
          setMap(next);
        })
        .catch(() => undefined);
    };
    refresh();
    const off = swarmClient.onChanged(() => refresh());
    return () => {
      alive = false;
      off();
    };
  }, []);

  return map;
}

export function useSwarmUnreadInboxCounts(): ReadonlyMap<string, number> {
  const [map, setMap] = useState<ReadonlyMap<string, number>>(() => new Map());

  useEffect(() => {
    if (!swarmClient.available()) return;
    let alive = true;
    const refresh = () => {
      void swarmClient
        .inbox({})
        .then((items) => {
          if (!alive) return;
          const next = new Map<string, number>();
          for (const it of items) {
            const n = it as SwarmNotification;
            if (n.status === 'unread' && n.toConversationId) {
              next.set(n.toConversationId, (next.get(n.toConversationId) ?? 0) + 1);
            }
          }
          setMap(next);
        })
        .catch(() => undefined);
    };
    refresh();
    const off = swarmClient.onNotify(() => refresh());
    return () => {
      alive = false;
      off();
    };
  }, []);

  return map;
}

export function useSwarmClusters(enabled = true): SwarmCluster[] {
  const [clusters, setClusters] = useState<SwarmCluster[]>([]);

  useEffect(() => {
    if (!enabled || !swarmClient.available()) return;
    let alive = true;
    const refresh = () => {
      void swarmClient
        .clusters()
        .then((items) => {
          if (alive) setClusters(Array.isArray(items) ? (items as SwarmCluster[]) : []);
        })
        .catch(() => undefined);
    };
    refresh();
    const offChanged = swarmClient.onChanged(() => refresh());
    const offNotify = swarmClient.onNotify(() => refresh());
    return () => {
      alive = false;
      offChanged();
      offNotify();
    };
  }, [enabled]);

  return clusters;
}

export function useSwarmJoinables(): ReadonlyMap<string, SwarmJoinableSession> {
  const [map, setMap] = useState<ReadonlyMap<string, SwarmJoinableSession>>(() => new Map());

  useEffect(() => {
    if (!swarmClient.available()) return;
    let alive = true;
    const applyList = (items: readonly SwarmJoinableSession[]) => {
      if (!alive) return;
      const next = new Map<string, SwarmJoinableSession>();
      for (const it of items) {
        if (it.joinable && it.conversationId) {
          next.set(it.conversationId, it);
        }
      }
      setMap(next);
    };
    void swarmClient
      .joinables()
      .then((items) => applyList(items as SwarmJoinableSession[]))
      .catch(() => undefined);
    const off = swarmClient.onJoinablesChanged((items) => applyList(items));
    return () => {
      alive = false;
      off();
    };
  }, []);

  return map;
}
