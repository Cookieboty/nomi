import { t } from '@nomi-ai/ui';
import {
  addEdge,
  MarkerType,
  useReactFlow,
  type Connection,
  type Edge,
  type Node,
  type OnEdgesChange,
  type OnNodesChange,
} from '@xyflow/react';
import { useCallback, useMemo, useRef, useState } from 'react';

import type { BotFlowNodeData } from './BotFlowNode';
import { DND_NODE_MIME } from './NodePalette';
import {
  NODE_CATALOG,
  type BotRunDetail,
  type DAGNode,
  type DAGEdge,
  type DagNodeType,
  type NodePosition,
  type PlaybookDAG,
  type ValidationIssue,
} from './types';

function toFlowNodes(
  dag: PlaybookDAG,
  selectedNodeId: string | null,
  dragPos: Record<string, NodePosition>,
  measuredMap: Record<string, Node['measured']>,
  runDetail?: BotRunDetail | null,
  issues?: ValidationIssue[],
  onReplayFromStep?: (nodeId: string) => void,
  onOpenHITL?: () => void,
): Node<BotFlowNodeData>[] {
  const cpByNode = new Map(runDetail?.checkpoints.map((c) => [c.nodeId, c]) ?? []);
  const stepOrderByNode = new Map<string, number>();
  if (runDetail?.checkpoints?.length) {
    const ordered = [...runDetail.checkpoints].sort(
      (a, b) => (a.startedAt ?? 0) - (b.startedAt ?? 0),
    );
    ordered.forEach((cp, idx) => {
      if (!stepOrderByNode.has(cp.nodeId)) stepOrderByNode.set(cp.nodeId, idx + 1);
    });
  }
  const issueNodes = new Set((issues ?? []).map((i) => i.nodeId).filter(Boolean));
  const xrayActive = Boolean(runDetail);
  return dag.nodes.map((n) => ({
    id: n.id,
    type: 'botNode',
    selected: n.id === selectedNodeId,
    measured: measuredMap[n.id],
    position: dragPos[n.id] ?? n.position ?? { x: 80, y: 120 },
    data: {
      label: n.label,
      nodeType: n.type,
      config: n.config,
      checkpoint: cpByNode.get(n.id),
      stepOrder: stepOrderByNode.get(n.id),
      xrayActive,
      hasIssue: issueNodes.has(n.id),
      onReplayFromStep,
      onOpenHITL,
    },
  }));
}

function toFlowEdges(dag: PlaybookDAG, runDetail?: BotRunDetail | null): Edge[] {
  const cpByNode = runDetail ? new Map(runDetail.checkpoints.map((c) => [c.nodeId, c])) : null;
  return dag.edges.map((e) => {
    const base: Edge = {
      id: e.id,
      source: e.source,
      sourceHandle: e.sourceHandle || undefined,
      target: e.target,
      targetHandle: e.targetHandle || undefined,
      label: e.label || e.sourceHandle || undefined,
    };
    if (!cpByNode) {
      return {
        ...base,
        markerEnd: {
          type: MarkerType.ArrowClosed,
          width: 16,
          height: 16,
          color: 'var(--cd-color-border-strong)',
        },
      };
    }
    const srcCp = cpByNode.get(e.source);
    const dstCp = cpByNode.get(e.target);
    const portMatched =
      !e.sourceHandle ||
      !srcCp?.selectedPorts?.length ||
      srcCp.selectedPorts.includes(e.sourceHandle);
    const traversed = Boolean(
      srcCp && srcCp.status === 'completed' && portMatched && dstCp && dstCp.status !== 'skipped',
    );
    if (traversed) {
      const color =
        dstCp?.status === 'failed'
          ? 'var(--cd-color-danger)'
          : dstCp?.status === 'running'
            ? 'var(--cd-color-info)'
            : 'var(--cd-color-success)';
      return {
        ...base,
        animated: dstCp?.status === 'running',
        style: { stroke: color, strokeWidth: 2.25 },
        markerEnd: { type: MarkerType.ArrowClosed, width: 16, height: 16, color },
      };
    }
    return {
      ...base,
      animated: false,
      style: {
        stroke: 'var(--cd-color-border)',
        strokeWidth: 1.5,
        strokeDasharray: '5 4',
        opacity: 0.55,
      },
      markerEnd: {
        type: MarkerType.ArrowClosed,
        width: 14,
        height: 14,
        color: 'var(--cd-color-border)',
      },
    };
  });
}

export function useDagFlowHandlers(
  dag: PlaybookDAG,
  onChange: (next: PlaybookDAG) => void,
  runDetail: BotRunDetail | null,
  validationIssues: ValidationIssue[],
  onReplayFromStep?: (nodeId: string) => void,
  onOpenHITL?: () => void,
) {
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [dragPos, setDragPos] = useState<Record<string, NodePosition>>({});
  const [measuredMap, setMeasuredMap] = useState<Record<string, Node['measured']>>({});
  const edgeSeqRef = useRef(0);

  const { screenToFlowPosition } = useReactFlow();

  const flowNodes = useMemo(
    () =>
      toFlowNodes(
        dag,
        selectedNodeId,
        dragPos,
        measuredMap,
        runDetail,
        validationIssues,
        onReplayFromStep,
        onOpenHITL,
      ),
    [
      dag,
      selectedNodeId,
      dragPos,
      measuredMap,
      runDetail,
      validationIssues,
      onReplayFromStep,
      onOpenHITL,
    ],
  );
  const flowEdges = useMemo(() => toFlowEdges(dag, runDetail), [dag, runDetail]);

  const handleNodesChange: OnNodesChange<Node<BotFlowNodeData>> = useCallback(
    (changes) => {
      const list = changes.toArray();
      let hasStructural = false;
      let nextSelected: string | null | undefined;
      const draggingUpdates: Record<string, NodePosition> = {};
      const clearedDragIds: string[] = [];

      for (const c of list) {
        if (c.type === 'dimensions' && c.dimensions) {
          setMeasuredMap((prev) => {
            const cur = prev[c.id];
            if (cur && cur.width === c.dimensions!.width && cur.height === c.dimensions!.height) {
              return prev;
            }
            return { ...prev, [c.id]: c.dimensions };
          });
        } else if (c.type === 'select') {
          if (c.selected) nextSelected = c.id;
          else if (nextSelected === undefined && c.id === selectedNodeId) nextSelected = null;
        } else if (c.type === 'position') {
          if (c.dragging && c.position) draggingUpdates[c.id] = c.position;
          else {
            clearedDragIds.push(c.id);
            hasStructural = true;
          }
        } else if (c.type === 'add' || c.type === 'remove' || c.type === 'replace') {
          hasStructural = true;
        }
      }

      if (nextSelected !== undefined && nextSelected !== selectedNodeId) {
        setSelectedNodeId(nextSelected);
      }
      if (Object.keys(draggingUpdates).length > 0 || clearedDragIds.length > 0) {
        setDragPos((prev) => {
          const next = { ...prev, ...draggingUpdates };
          for (const cid of clearedDragIds) delete next[cid];
          return next;
        });
      }
      if (!hasStructural) return;

      const curDag = dag;
      const nextDagNodes: DAGNode[] = changes.applyTo(flowNodes).map((fn) => {
        const orig = curDag.nodes.find((d) => d.id === fn.id);
        return {
          id: fn.id,
          type: orig?.type ?? fn.data.nodeType,
          label: orig?.label ?? fn.data.label,
          position: fn.position,
          ...(orig?.config ? { config: orig.config } : {}),
        };
      });
      onChange({ ...curDag, nodes: nextDagNodes });
    },
    [dag, flowNodes, onChange, selectedNodeId],
  );

  const handleEdgesChange: OnEdgesChange<Edge> = useCallback(
    (changes) => {
      const structural = changes
        .toArray()
        .some((c) => c.type === 'add' || c.type === 'remove' || c.type === 'replace');
      if (!structural) return;
      const curDag = dag;
      const origById = new Map(curDag.edges.map((e) => [e.id, e]));
      const nextEdges: DAGEdge[] = changes.applyTo(flowEdges).map((fe) => {
        const orig = origById.get(fe.id);
        return {
          id: fe.id,
          source: fe.source,
          ...(fe.sourceHandle ? { sourceHandle: fe.sourceHandle } : {}),
          target: fe.target,
          ...(fe.targetHandle ? { targetHandle: fe.targetHandle } : {}),
          ...(orig?.label ? { label: orig.label } : {}),
        };
      });
      onChange({ ...curDag, edges: nextEdges });
    },
    [dag, flowEdges, onChange],
  );

  const handleConnect = useCallback(
    (conn: Connection) => {
      if (!conn.source || !conn.target) return;
      const newEdge: Edge = {
        id: `e_${Date.now().toString(36)}_${++edgeSeqRef.current}`,
        source: conn.source,
        sourceHandle: conn.sourceHandle ?? undefined,
        target: conn.target,
        targetHandle: conn.targetHandle ?? undefined,
      };
      const curDag = dag;
      const origById = new Map(curDag.edges.map((e) => [e.id, e]));
      const merged = addEdge(newEdge, flowEdges);
      onChange({
        ...curDag,
        edges: merged.map((fe) => {
          const orig = origById.get(fe.id);
          return {
            id: fe.id,
            source: fe.source,
            ...(fe.sourceHandle ? { sourceHandle: fe.sourceHandle } : {}),
            target: fe.target,
            ...(fe.targetHandle ? { targetHandle: fe.targetHandle } : {}),
            ...(orig?.label ? { label: orig.label } : {}),
          };
        }),
      });
    },
    [dag, flowEdges, onChange],
  );

  const insertNodeAt = useCallback(
    (type: DagNodeType, position?: { x: number; y: number }) => {
      const curDag = dag;
      const meta = NODE_CATALOG.find((c) => c.type === type);
      let idx = curDag.nodes.length + 1;
      let id = `n_${type}_${idx}`;
      while (curDag.nodes.some((n) => n.id === id)) {
        idx++;
        id = `n_${type}_${idx}`;
      }
      const nextNode: DAGNode = {
        id,
        type,
        label: meta?.titleKey ? String(t(meta.titleKey)) : type,
        position: position ?? {
          x: 100 + (curDag.nodes.length % 4) * 220,
          y: 120 + Math.floor(curDag.nodes.length / 4) * 110,
        },
        config: meta ? structuredClone(meta.defaultConfig) : {},
      };
      onChange({ ...curDag, nodes: [...curDag.nodes, nextNode] });
      setSelectedNodeId(id);
    },
    [dag, onChange],
  );

  const handleDrop = useCallback(
    (e: React.DragEvent<HTMLDivElement>) => {
      e.preventDefault();
      const rawType = e.dataTransfer.getData(DND_NODE_MIME) as DagNodeType;
      if (!rawType) return;
      insertNodeAt(rawType, screenToFlowPosition({ x: e.clientX, y: e.clientY }));
    },
    [insertNodeAt, screenToFlowPosition],
  );

  return {
    selectedNodeId,
    setSelectedNodeId,
    setDragPos,
    flowNodes,
    flowEdges,
    handleNodesChange,
    handleEdgesChange,
    handleConnect,
    insertNodeAt,
    handleDrop,
  };
}
