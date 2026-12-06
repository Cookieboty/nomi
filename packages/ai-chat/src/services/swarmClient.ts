import { isBuiltinCliId } from '@nomi-ai/cli-catalog';

import type { EndpointKey } from '../utils/endpointBadge';

import { api, hasTransport } from './api';
import type { DelegateCli, RunnerEffort, RunnerSource } from './delegateClient';
import { onDelegatePinActivated, setNextDelegate } from './delegateClient';

export function swarmEndpointKey(cli: string): EndpointKey {
  return isBuiltinCliId(cli) ? cli : 'other';
}

export type SwarmWorkspaceMode = 'inherit' | 'worktree';
export type SwarmStatus =
  'proposing' | 'active' | 'paused' | 'merging' | 'done' | 'stopped' | 'error';
export type SwarmWorkerStatus =
  'queued' | 'working' | 'waiting' | 'paused' | 'done' | 'stopped' | 'error';
export type SwarmBoardKind =
  'brief' | 'update' | 'review' | 'handoff' | 'question' | 'decision' | 'system';

export interface SwarmUsage {
  inputTokens?: number;
  outputTokens?: number;
  cacheReadTokens?: number;
  cacheWriteTokens?: number;
  costUsd?: number;
}

export interface SwarmLinkedPeer {
  conversationId: string;
  title: string;
}

export type SwarmNotificationKind = 'handoff' | 'info' | 'request';
export type SwarmNotificationStatus = 'unread' | 'acknowledged' | 'dismissed';

export interface SwarmNotification {
  id: string;
  fromSwarmId?: string;
  fromConversationId: string;
  fromTitle: string;
  fromActor: string;
  toConversationId: string;
  title?: string;
  content: string;
  kind: SwarmNotificationKind;
  status: SwarmNotificationStatus;
  autoWake?: boolean;
  hopDepth?: number;
  createdAt: number;
}

export interface SwarmJoinableSession {
  conversationId: string;
  title: string;
  projectId?: string;
  joinable: boolean;
  brief?: string;
  rolePrompt?: string;
  updatedAt: number;
}

export interface SwarmFileOverlap {
  swarmId: string;
  conversationId: string;
  title: string;
  files: string[];
}

export interface SwarmRunnerSpec {
  id?: string;
  label?: string;
  cli: DelegateCli;
  source?: RunnerSource;
  accountId?: string | null;
  model?: string | null;
  reasoningEffort?: RunnerEffort | null;
}

export interface SwarmWorker {
  name: string;
  role: string;
  cli: string;
  source?: RunnerSource;
  accountId?: string;
  model?: string;
  reasoningEffort?: RunnerEffort;
  workspaceMode: SwarmWorkspaceMode;
  status: SwarmWorkerStatus;
  tabId?: string;
  taskId?: string;
  worktreePath?: string;
  branch?: string;
  brief: string;
  changedFiles: string[];
  turns: number;
  reviewRound: number;
  usage?: SwarmUsage;
  summary?: string;
  error?: string;
  updatedAt: number;
}

export interface SwarmBoardPost {
  id: string;
  seq: number;
  swarmId: string;
  from: string;
  mentions: string[];
  triggeredWorkers?: string[];
  toConversationId?: string;
  toConversationTitle?: string;
  kind: SwarmBoardKind;
  content: string;
  createdAt: number;
}

export interface SwarmSnapshot {
  id: string;
  conversationId: string;
  projectId?: string;
  title: string;
  goal: string;
  status: SwarmStatus;
  preferredCLIs: string[];
  preferredRunners?: SwarmRunnerSpec[];
  linkedPeers?: SwarmLinkedPeer[];
  maxReviewRounds: number;
  totalTurns: number;
  usage?: SwarmUsage;
  workers: SwarmWorker[];
  board: SwarmBoardPost[];
  mergedFiles?: string[];
  conflictedFiles?: string[];
  overlappingSwarms?: SwarmFileOverlap[];
  createdAt: number;
  updatedAt: number;
  endedAt?: number;
}

export interface SwarmSummary {
  id: string;
  conversationId: string;
  title: string;
  status: SwarmStatus;
  workerCount: number;
  activeWorkerCount: number;
  totalTurns: number;
  updatedAt: number;
}

export interface SwarmProposedWorker {
  name: string;
  role: string;
  cli?: string;
  source?: RunnerSource;
  model?: string;
  reasoningEffort?: RunnerEffort;
  workspaceMode: SwarmWorkspaceMode;
}

export interface SwarmProposal {
  proposalId: string;
  conversationId: string;
  title: string;
  goal: string;
  summary: string;
  suggestedWorkers: SwarmProposedWorker[];
  status: 'pending' | 'accepted' | 'declined' | 'expired';
  createdAt: number;
}

export interface SwarmMergeResult {
  ok: boolean;
  swarmId: string;
  mergedFiles: string[];
  conflictedFiles: string[];
  checkpointId?: string;
  summary: string;
  error?: string;
}

export type SwarmTraceAction =
  | 'dispatch'
  | 'handoff'
  | 'review'
  | 'report'
  | 'question'
  | 'decision'
  | 'consult'
  | 'peer_notify'
  | 'guard'
  | 'merge';

export interface SwarmTraceHop {
  id: string;
  at: number;
  swarmId?: string;
  conversationId: string;
  fromId: string;
  fromKind: 'nomi' | 'worker' | 'user' | 'system';
  fromLabel: string;
  toId: string;
  toKind: 'nomi' | 'worker' | 'all';
  toLabel: string;
  action: SwarmTraceAction;
  triggered: boolean;
  round?: number;
  summary: string;
}

export interface SwarmSuperagentNode {
  conversationId: string;
  title: string;
  projectId?: string;
  swarmId?: string;
  status: SwarmStatus | 'idle';
  goal?: string;
  totalTurns: number;
  usage?: SwarmUsage;
  workers: SwarmWorker[];
  updatedAt: number;
}

export interface SwarmCluster {
  clusterId: string;
  title: string;
  status: SwarmStatus;
  nomiCount: number;
  workerCount: number;
  activeWorkerCount: number;
  hopCount: number;
  totalTurns: number;
  usage?: SwarmUsage;
  superagents: SwarmSuperagentNode[];
  hops: SwarmTraceHop[];
  updatedAt: number;
}

export const swarmClient = {
  available: () => hasTransport() && Boolean((api as { swarm?: unknown } | undefined)?.swarm),
  get: (conversationId: string) => api.swarm.get({ conversationId }),
  list: () => api.swarm.list(),
  clusters: () => api.swarm.clusters(),
  start: (input: {
    conversationId: string;
    projectId?: string;
    title?: string;
    goal: string;
    preferredCLIs?: string[];
    preferredRunners?: Array<{
      id?: string;
      label?: string;
      cli: string;
      source?: RunnerSource;
      accountId?: string;
      model?: string;
      reasoningEffort?: string;
    }>;
    linkedPeerIds?: string[];
  }) => api.swarm.start(input),
  respondProposal: (input: {
    proposalId: string;
    accept: boolean;
    preferredCLIs?: string[];
    preferredRunners?: Array<{
      id?: string;
      label?: string;
      cli: string;
      source?: RunnerSource;
      accountId?: string;
      model?: string;
      reasoningEffort?: string;
    }>;
  }) => api.swarm.respondProposal(input),
  post: (input: { swarmId: string; content: string; mentions?: string[] }) => api.swarm.post(input),
  pauseAll: (swarmId: string) => api.swarm.pauseAll({ swarmId }),
  resumeAll: (swarmId: string) => api.swarm.resumeAll({ swarmId }),
  stop: (swarmId: string, workerName?: string) =>
    api.swarm.stop(workerName ? { swarmId, workerName } : { swarmId }),
  merge: (swarmId: string) => api.swarm.merge({ swarmId }),
  linkPeer: (input: {
    swarmId?: string;
    fromConversationId?: string;
    conversationId: string;
    title?: string;
    unlink?: boolean;
  }) => api.swarm.linkPeer(input),
  notifyPeer: (input: {
    fromConversationId: string;
    toConversationId: string;
    title?: string;
    content: string;
    kind?: SwarmNotificationKind;
    autoWake?: boolean;
    hopDepth?: number;
  }) => api.swarm.notifyPeer(input),
  inbox: (input?: { conversationId?: string; includeHandled?: boolean }) => api.swarm.inbox(input),
  ackNotification: (input: {
    notificationId: string;
    status: 'acknowledged' | 'dismissed';
    autoTriggered?: boolean;
  }) => api.swarm.ackNotification(input),
  setJoinable: (input: { conversationId: string; joinable: boolean; rolePrompt?: string }) =>
    api.swarm.setJoinable(input),
  joinables: (input?: { projectId?: string }) =>
    api?.swarm?.joinables ? api.swarm.joinables(input) : Promise.resolve([]),
  onChanged: (fn: (s: SwarmSnapshot) => void) =>
    hasTransport() ? api.on('swarm.changed', (s) => fn(s as SwarmSnapshot)) : () => undefined,
  onProposal: (fn: (p: SwarmProposal) => void) =>
    hasTransport() ? api.on('swarm.proposal', (p) => fn(p as SwarmProposal)) : () => undefined,
  onNotify: (fn: (n: SwarmNotification) => void) =>
    hasTransport() ? api.on('swarm.notify', (n) => fn(n as SwarmNotification)) : () => undefined,
  onJoinablesChanged: (fn: (items: SwarmJoinableSession[]) => void) =>
    hasTransport()
      ? api.on('swarm.joinablesChanged', (items) => fn(items as SwarmJoinableSession[]))
      : () => undefined,
};

// ───────────────────────── 下一次发送进入蜂群模式（按会话，与 nextDelegate 双向互斥） ─────────────────────────

export interface NextSwarmPin {
  preferredCLIs: DelegateCli[];
  preferredRunners?: SwarmRunnerSpec[];
}

const nextSwarmPins = new Map<string, NextSwarmPin>();
let activeConversationId = '';
const listeners = new Set<() => void>();

function notify(): void {
  for (const l of listeners) l();
}

onDelegatePinActivated(() => {
  if (nextSwarmPins.delete(activeConversationId)) {
    notify();
  }
});

export function bindNextSwarmConversation(conversationId: string | null | undefined): void {
  const id = conversationId ?? '';
  if (id === activeConversationId) return;
  activeConversationId = id;
  notify();
}

export function getNextSwarm(): NextSwarmPin | null {
  return nextSwarmPins.get(activeConversationId) ?? null;
}

export function setNextSwarm(pin: NextSwarmPin | null): void {
  const id = activeConversationId;
  if (pin) {
    setNextDelegate(null);
    const runners = pin.preferredRunners?.map((r) => ({ ...r }));
    const clis = pin.preferredCLIs.length
      ? [...pin.preferredCLIs]
      : runners
        ? [...new Set(runners.map((r) => r.cli))]
        : [];
    nextSwarmPins.set(id, {
      preferredCLIs: clis,
      ...(runners ? { preferredRunners: runners } : {}),
    });
  } else {
    if (!nextSwarmPins.has(id)) return;
    nextSwarmPins.delete(id);
  }
  notify();
}

export function subscribeNextSwarm(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function consumeNextSwarm(): NextSwarmPin | null {
  const id = activeConversationId;
  const pin = nextSwarmPins.get(id) ?? null;
  if (!pin) return null;
  nextSwarmPins.delete(id);
  notify();
  return pin;
}

/** 切换当前会话在「编排 ↔ 蜂群」之间的持久模式；开启时自动清除单代理委派。 */
export function toggleNextSwarm(): boolean {
  const cur = getNextSwarm();
  if (cur) {
    setNextSwarm(null);
    return false;
  }
  setNextSwarm({ preferredCLIs: [] });
  return true;
}

/** 为指定会话同步蜂群开关状态（如蜂群启动或停止事件回写）。 */
export function setSwarmModeForConversation(conversationId: string, on: boolean): void {
  if (!conversationId) return;
  const existed = nextSwarmPins.has(conversationId);
  if (on) {
    if (existed) return;
    nextSwarmPins.set(conversationId, { preferredCLIs: [] });
  } else {
    if (!existed) return;
    nextSwarmPins.delete(conversationId);
  }
  if (conversationId === activeConversationId) notify();
}

// ───────────────────────── 输入框 @对话 即引即联：按会话暂存待联结对端 ID ─────────────────────────

const pendingPeerMap = new Map<string, string[]>();

export function addPendingSwarmPeer(peerConversationId: string, convoId?: string): void {
  const peer = peerConversationId.trim();
  const key = convoId ?? activeConversationId;
  if (!peer || peer === key) return;
  const list = pendingPeerMap.get(key) ?? [];
  if (!list.includes(peer)) {
    pendingPeerMap.set(key, [...list, peer]);
  }
}

export function consumePendingSwarmPeers(convoId?: string): string[] {
  const key = convoId ?? activeConversationId;
  const list = pendingPeerMap.get(key);
  if (!list?.length) return [];
  pendingPeerMap.delete(key);
  return list;
}
