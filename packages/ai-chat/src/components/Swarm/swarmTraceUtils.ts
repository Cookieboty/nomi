import type {
  SwarmCluster,
  SwarmNotification,
  SwarmSnapshot,
  SwarmSuperagentNode,
  SwarmTraceAction,
  SwarmTraceHop,
  SwarmWorker,
} from '../../services/swarmClient';

export function nomiNodeId(conversationId: string): string {
  return `nomi:${conversationId}`;
}

export function workerNodeId(conversationId: string, workerName: string): string {
  return `worker:${conversationId}:${workerName.trim().toLowerCase()}`;
}

function truncateText(raw: string, max = 120): string {
  const clean = raw.trim().replace(/\s+/g, ' ');
  return clean.length <= max ? clean : `${clean.slice(0, max)}…`;
}

/**
 * 将当前会话的 SwarmSnapshot 与关联通知/已联结对端在前端直接转换为与后端 `swarm.clusters`
 * 完全同构的 SwarmCluster，供会话抽屉零延迟展示拓扑与调用轨迹。
 */
export function snapshotToCluster(
  swarm: SwarmSnapshot,
  notifications: readonly SwarmNotification[] = [],
  selfTitle?: string,
): SwarmCluster {
  const convTitle = selfTitle?.trim() || swarm.title || 'Nomi';
  const peerMap = new Map<string, string>();
  for (const p of swarm.linkedPeers ?? []) {
    peerMap.set(p.conversationId, p.title || p.conversationId);
  }

  const relatedNotes = notifications.filter(
    (n) =>
      n.fromConversationId === swarm.conversationId || n.toConversationId === swarm.conversationId,
  );
  for (const n of relatedNotes) {
    if (n.fromConversationId !== swarm.conversationId && !peerMap.has(n.fromConversationId)) {
      peerMap.set(n.fromConversationId, n.fromTitle || n.fromConversationId);
    }
    if (n.toConversationId !== swarm.conversationId && !peerMap.has(n.toConversationId)) {
      peerMap.set(n.toConversationId, n.title || n.toConversationId);
    }
  }

  const canonicalWorker = new Map<string, string>();
  for (const w of swarm.workers) {
    canonicalWorker.set(w.name.toLowerCase(), w.name);
  }

  const hops: SwarmTraceHop[] = [];
  for (const p of swarm.board) {
    if (p.toConversationId) continue;
    if (p.kind === 'system') {
      const isGuard = p.mentions.includes('coordinator');
      const isMerge =
        !isGuard &&
        p.seq > 1 &&
        ((swarm.status === 'done' && swarm.endedAt === p.createdAt) ||
          (swarm.mergedFiles?.length ?? 0) > 0 ||
          (swarm.conflictedFiles?.length ?? 0) > 0);
      if (!isGuard && !isMerge) continue;
      hops.push({
        id: p.id,
        at: p.createdAt,
        swarmId: swarm.id,
        conversationId: swarm.conversationId,
        fromId: nomiNodeId(swarm.conversationId),
        fromKind: 'system',
        fromLabel: convTitle,
        toId: nomiNodeId(swarm.conversationId),
        toKind: 'nomi',
        toLabel: convTitle,
        action: isGuard ? 'guard' : 'merge',
        triggered: false,
        summary: truncateText(p.content),
      });
      continue;
    }

    const fromLow = p.from.trim().toLowerCase();
    const fromKind: SwarmTraceHop['fromKind'] =
      fromLow === 'coordinator'
        ? 'nomi'
        : fromLow === 'user'
          ? 'user'
          : fromLow === 'system'
            ? 'system'
            : 'worker';
    const fromId =
      fromKind === 'nomi' || fromKind === 'system'
        ? nomiNodeId(swarm.conversationId)
        : fromKind === 'user'
          ? `user:${swarm.conversationId}`
          : workerNodeId(swarm.conversationId, p.from);
    const fromLabel =
      fromKind === 'nomi' || fromKind === 'system'
        ? convTitle
        : fromKind === 'user'
          ? 'user'
          : `@${p.from}`;

    let action: SwarmTraceAction = 'handoff';
    if (p.kind === 'brief') action = 'dispatch';
    else if (p.kind === 'review') action = 'review';
    else if (p.kind === 'question') action = 'question';
    else if (p.kind === 'decision') action = 'decision';
    else if (p.kind === 'update' && fromKind === 'worker') action = 'report';

    const triggeredSet = new Set((p.triggeredWorkers ?? []).map((x) => x.toLowerCase()));
    const targets = p.mentions.length > 0 ? p.mentions : (p.triggeredWorkers ?? []);
    if (targets.length === 0) {
      hops.push({
        id: p.id,
        at: p.createdAt,
        swarmId: swarm.id,
        conversationId: swarm.conversationId,
        fromId,
        fromKind,
        fromLabel,
        toId:
          fromKind === 'nomi' ? `all:${swarm.conversationId}` : nomiNodeId(swarm.conversationId),
        toKind: fromKind === 'nomi' ? 'all' : 'nomi',
        toLabel: fromKind === 'nomi' ? '@all' : convTitle,
        action,
        triggered: false,
        summary: truncateText(p.content),
      });
      continue;
    }

    targets.forEach((rawTarget, idx) => {
      const tl = rawTarget.trim().toLowerCase();
      let toId: string;
      let toKind: SwarmTraceHop['toKind'];
      let toLabel: string;
      let triggered = triggeredSet.has(tl);
      if (tl === 'coordinator') {
        toId = nomiNodeId(swarm.conversationId);
        toKind = 'nomi';
        toLabel = convTitle;
      } else if (tl === 'all') {
        toId = `all:${swarm.conversationId}`;
        toKind = 'all';
        toLabel = '@all';
        triggered = (p.triggeredWorkers?.length ?? 0) > 0;
      } else {
        const canon = canonicalWorker.get(tl) ?? tl;
        toId = workerNodeId(swarm.conversationId, canon);
        toKind = 'worker';
        toLabel = `@${canon}`;
      }
      const hopAction: SwarmTraceAction =
        fromKind === 'worker' && toKind === 'worker' && p.kind === 'update' ? 'handoff' : action;
      hops.push({
        id: `${p.id}#${idx}`,
        at: p.createdAt,
        swarmId: swarm.id,
        conversationId: swarm.conversationId,
        fromId,
        fromKind,
        fromLabel,
        toId,
        toKind,
        toLabel,
        action: hopAction,
        triggered,
        summary: truncateText(p.content),
      });
    });
  }

  for (const n of relatedNotes) {
    hops.push({
      id: n.id,
      at: n.createdAt,
      swarmId: n.fromSwarmId,
      conversationId: n.fromConversationId,
      fromId: nomiNodeId(n.fromConversationId),
      fromKind: 'nomi',
      fromLabel:
        n.fromConversationId === swarm.conversationId
          ? convTitle
          : n.fromTitle || peerMap.get(n.fromConversationId) || 'Nomi',
      toId: nomiNodeId(n.toConversationId),
      toKind: 'nomi',
      toLabel:
        n.toConversationId === swarm.conversationId
          ? convTitle
          : peerMap.get(n.toConversationId) || n.toConversationId,
      action: 'peer_notify',
      triggered: n.status === 'acknowledged',
      summary: truncateText(n.content),
    });
  }

  hops.sort((a, b) => a.at - b.at || a.id.localeCompare(b.id));

  const superagents: SwarmSuperagentNode[] = [
    {
      conversationId: swarm.conversationId,
      title: convTitle,
      projectId: swarm.projectId,
      swarmId: swarm.id,
      status: swarm.status,
      goal: swarm.goal,
      totalTurns: swarm.totalTurns,
      usage: swarm.usage,
      workers: swarm.workers,
      updatedAt: swarm.updatedAt,
    },
    ...Array.from(peerMap.entries()).map(([id, title]) => ({
      conversationId: id,
      title,
      status: 'idle' as const,
      totalTurns: 0,
      workers: [] as SwarmWorker[],
      updatedAt: 0,
    })),
  ];

  const activeWorkerCount = swarm.workers.filter(
    (w) =>
      w.status === 'working' ||
      w.status === 'queued' ||
      w.status === 'waiting' ||
      w.status === 'paused',
  ).length;

  return {
    clusterId: `cluster_${swarm.conversationId}`,
    title: swarm.title || convTitle,
    status: swarm.status,
    nomiCount: superagents.length,
    workerCount: swarm.workers.length,
    activeWorkerCount,
    hopCount: hops.length,
    totalTurns: swarm.totalTurns,
    usage: swarm.usage,
    superagents,
    hops,
    updatedAt: swarm.updatedAt,
  };
}

export interface TopologyNodeLayout {
  id: string;
  kind: 'nomi' | 'worker';
  conversationId: string;
  label: string;
  sublabel?: string;
  cli?: string;
  status: string;
  tabId?: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface TopologyEdgeLayout {
  key: string;
  fromId: string;
  toId: string;
  count: number;
  lastAction: SwarmTraceAction;
  triggered: boolean;
  live: boolean;
  crossNomi: boolean;
  peerWorker: boolean;
  path: string;
  labelX: number;
  labelY: number;
}

export interface TopologyLayout {
  width: number;
  height: number;
  nodes: TopologyNodeLayout[];
  edges: TopologyEdgeLayout[];
}

function shortModelName(model?: string): string {
  if (!model) return '';
  const idx = model.lastIndexOf('/');
  return idx >= 0 ? model.slice(idx + 1) : model;
}

function quadPoint(
  x0: number,
  y0: number,
  cx: number,
  cy: number,
  x1: number,
  y1: number,
  t: number,
): { x: number; y: number } {
  const mt = 1 - t;
  return {
    x: mt * mt * x0 + 2 * mt * t * cx + t * t * x1,
    y: mt * mt * y0 + 2 * mt * t * cy + t * t * y1,
  };
}

/**
 * 为一组 SwarmCluster 计算确定性双层有向拓扑坐标（上排 Superagent Nomi，下排 Subagents），
 * 并聚合相同起终点的调用次数与当前活跃高亮连线。
 */
export function buildTopologyLayout(
  cluster: SwarmCluster,
  opts?: { compact?: boolean },
): TopologyLayout {
  const compact = Boolean(opts?.compact);
  const nomiW = compact ? 136 : 138;
  const nomiH = 38;
  const workerW = compact ? 108 : 114;
  const workerH = 34;
  const groupGap = compact ? 20 : 26;
  const workerGap = compact ? 10 : 12;
  const padX = compact ? 12 : 20;

  const nodeKinds = new Map<string, 'nomi' | 'worker'>();
  for (const sa of cluster.superagents) {
    nodeKinds.set(nomiNodeId(sa.conversationId), 'nomi');
    for (const w of sa.workers) {
      nodeKinds.set(workerNodeId(sa.conversationId, w.name), 'worker');
    }
  }

  type Agg = {
    fromId: string;
    toId: string;
    count: number;
    lastAction: SwarmTraceAction;
    triggered: boolean;
  };
  const aggMap = new Map<string, Agg>();
  let hasCrossNomi = false;
  let hasPeerWorker = false;
  for (const h of cluster.hops) {
    if (h.fromId === h.toId) continue;
    const fk = nodeKinds.get(h.fromId);
    const tk = nodeKinds.get(h.toId);
    if (!fk || !tk) continue;
    if (fk === 'nomi' && tk === 'nomi') hasCrossNomi = true;
    if (fk === 'worker' && tk === 'worker') hasPeerWorker = true;
    const key = `${h.fromId}->${h.toId}`;
    const cur = aggMap.get(key);
    if (cur) {
      cur.count += 1;
      cur.lastAction = h.action;
      cur.triggered = cur.triggered || h.triggered;
    } else {
      aggMap.set(key, {
        fromId: h.fromId,
        toId: h.toId,
        count: 1,
        lastAction: h.action,
        triggered: h.triggered,
      });
    }
  }

  const topY = hasCrossNomi ? 46 : 26;
  const bottomY = topY + 90;

  const nodes: TopologyNodeLayout[] = [];
  const nodeMap = new Map<string, TopologyNodeLayout>();

  let cursorX = padX;
  for (const sa of cluster.superagents) {
    const wCount = sa.workers.length;
    const workersSpan = wCount > 0 ? wCount * workerW + (wCount - 1) * workerGap : 0;
    const span = Math.max(nomiW, workersSpan);
    const saX = cursorX + (span - nomiW) / 2;
    const nId = nomiNodeId(sa.conversationId);
    const nomiNode: TopologyNodeLayout = {
      id: nId,
      kind: 'nomi',
      conversationId: sa.conversationId,
      label: sa.title || 'Nomi',
      sublabel: wCount > 0 ? `${wCount} agents` : undefined,
      status: sa.status,
      x: saX,
      y: topY,
      w: nomiW,
      h: nomiH,
    };
    nodes.push(nomiNode);
    nodeMap.set(nId, nomiNode);

    let wx = cursorX + (span - workersSpan) / 2;
    for (const w of sa.workers) {
      const wId = workerNodeId(sa.conversationId, w.name);
      const short = shortModelName(w.model);
      const workerNode: TopologyNodeLayout = {
        id: wId,
        kind: 'worker',
        conversationId: sa.conversationId,
        label: `@${w.name}`,
        sublabel: short ? `${w.cli} · ${short}` : w.role || w.cli,
        cli: w.cli,
        status: w.status,
        tabId: w.tabId,
        x: wx,
        y: bottomY,
        w: workerW,
        h: workerH,
      };
      nodes.push(workerNode);
      nodeMap.set(wId, workerNode);
      wx += workerW + workerGap;
    }

    cursorX += span + groupGap;
  }

  const totalWidth = Math.max(360, cursorX - groupGap + padX);
  const hasWorkers = cluster.superagents.some((s) => s.workers.length > 0);
  const totalHeight = hasWorkers
    ? bottomY + workerH + (hasPeerWorker ? 54 : 38)
    : topY + nomiH + 30;

  const edges: TopologyEdgeLayout[] = [];
  for (const [key, agg] of aggMap.entries()) {
    const src = nodeMap.get(agg.fromId)!;
    const dst = nodeMap.get(agg.toId)!;
    const reverseExists = aggMap.has(`${agg.toId}->${agg.fromId}`);
    const crossNomi = src.kind === 'nomi' && dst.kind === 'nomi';
    const peerWorker = src.kind === 'worker' && dst.kind === 'worker';
    const live = dst.status === 'working' && agg.triggered;

    const sx = src.x + src.w / 2;
    const dx = dst.x + dst.w / 2;

    let path: string;
    let labelX: number;
    let labelY: number;

    if (crossNomi) {
      const yStart = src.y;
      const yEnd = dst.y;
      const arcH = reverseExists && sx > dx ? 44 : 16;
      const cx = (sx + dx) / 2;
      const cy = Math.min(yStart, yEnd) - arcH;
      const tPos = reverseExists ? 0.4 : 0.5;
      path = `M ${sx} ${yStart} Q ${cx} ${cy} ${dx} ${yEnd}`;
      const pt = quadPoint(sx, yStart, cx, cy, dx, yEnd, tPos);
      labelX = pt.x;
      labelY = pt.y;
    } else if (peerWorker) {
      const yStart = src.y + src.h;
      const yEnd = dst.y + dst.h;
      const depth = reverseExists && sx > dx ? 44 : 16;
      const cx = (sx + dx) / 2;
      const cy = Math.max(yStart, yEnd) + depth;
      const tPos = reverseExists ? 0.4 : 0.5;
      path = `M ${sx} ${yStart} Q ${cx} ${cy} ${dx} ${yEnd}`;
      const pt = quadPoint(sx, yStart, cx, cy, dx, yEnd, tPos);
      labelX = pt.x;
      labelY = pt.y;
    } else {
      const isDown = src.kind === 'nomi' && dst.kind === 'worker';
      const x0 = sx;
      const y0 = isDown ? src.y + src.h : src.y;
      const x1 = dx;
      const y1 = isDown ? dst.y - 1 : dst.y + dst.h + 1;
      const vx = x1 - x0;
      const vy = y1 - y0;
      const len = Math.hypot(vx, vy) || 1;
      const nx = -vy / len;
      const ny = vx / len;
      const endOffset = reverseExists ? 4 : 0;
      const ctrlOffset = reverseExists ? 20 : 0;
      const sx0 = x0 + nx * endOffset;
      const sy0 = y0 + ny * endOffset;
      const sx1 = x1 + nx * endOffset;
      const sy1 = y1 + ny * endOffset;
      const cx = (sx0 + sx1) / 2 + nx * ctrlOffset;
      const cy = (sy0 + sy1) / 2 + ny * ctrlOffset;
      path = `M ${sx0} ${sy0} Q ${cx} ${cy} ${sx1} ${sy1}`;
      const pt = quadPoint(sx0, sy0, cx, cy, sx1, sy1, 0.5);
      labelX = pt.x;
      labelY = pt.y;
    }

    edges.push({
      key,
      fromId: agg.fromId,
      toId: agg.toId,
      count: agg.count,
      lastAction: agg.lastAction,
      triggered: agg.triggered,
      live,
      crossNomi,
      peerWorker,
      path,
      labelX,
      labelY,
    });
  }

  return {
    width: totalWidth,
    height: totalHeight,
    nodes,
    edges,
  };
}
