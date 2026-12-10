import { t, useLocale } from '@nomi-ai/ui';
import {
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  addEdge,
  useReactFlow,
  type Connection,
  type Edge,
  type Node,
  type NodeTypes,
  type OnEdgesChange,
  type OnNodesChange,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { BotFlowNode, type BotFlowNodeData } from './BotFlowNode';
import styles from './DagEditor.module.css';
import { NodeInspector } from './NodeInspector';
import { DND_NODE_MIME, NodePalette } from './NodePalette';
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
import { autoLayoutDag, playbookToYaml, yamlToPlaybook } from './yamlCodec';

const nodeTypes: NodeTypes = {
  botNode: BotFlowNode,
};

const EMPTY_ISSUES: ValidationIssue[] = [];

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
  const issueNodes = new Set((issues ?? []).map((i) => i.nodeId).filter(Boolean));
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
      hasIssue: issueNodes.has(n.id),
      onReplayFromStep,
      onOpenHITL,
    },
  }));
}

function toFlowEdges(dag: PlaybookDAG): Edge[] {
  return dag.edges.map((e) => ({
    id: e.id,
    source: e.source,
    sourceHandle: e.sourceHandle || undefined,
    target: e.target,
    targetHandle: e.targetHandle || undefined,
    label: e.label || e.sourceHandle || undefined,
  }));
}

export interface DagEditorProps {
  botId?: string;
  dag: PlaybookDAG;
  onChange: (next: PlaybookDAG) => void;
  validationIssues?: ValidationIssue[];
  runDetail?: BotRunDetail | null;
  onSave?: () => void;
  onTestRun?: () => void;
  onGenerateFromPrompt?: (prompt: string) => Promise<void> | void;
  onReplayFromStep?: (nodeId: string) => void;
  onOpenHITL?: () => void;
  onExitXRay?: () => void;
}

const DagCanvasInner: React.FC<DagEditorProps> = ({
  botId = '',
  dag,
  onChange,
  validationIssues = EMPTY_ISSUES,
  runDetail = null,
  onSave,
  onTestRun,
  onGenerateFromPrompt,
  onReplayFromStep,
  onOpenHITL,
  onExitXRay,
}) => {
  useLocale();
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [dragPos, setDragPos] = useState<Record<string, NodePosition>>({});
  const [viewMode, setViewMode] = useState<'canvas' | 'yaml'>('canvas');
  const [yamlDraft, setYamlDraft] = useState<string>(() => playbookToYaml(dag));
  const [yamlError, setYamlError] = useState<string>('');
  const [nlPrompt, setNlPrompt] = useState('');
  const [showIssues, setShowIssues] = useState(false);

  const measuredRef = useRef<Record<string, Node['measured']>>({});
  const edgeSeqRef = useRef(0);
  const dagRef = useRef(dag);
  dagRef.current = dag;

  const dagSig = useMemo(() => JSON.stringify(dag), [dag]);

  // Clear selection/drag state when switching Bots.
  useEffect(() => {
    setSelectedNodeId(null);
    setDragPos({});
    setShowIssues(false);
  }, [botId]);

  // Sync YAML draft whenever switching bots or receiving external DAG changes (auto-layout, NL compile).
  useEffect(() => {
    setYamlDraft(playbookToYaml(dagRef.current));
    setYamlError('');
  }, [botId, dagSig]);

  const { screenToFlowPosition } = useReactFlow();

  const flowNodes = useMemo(
    () =>
      toFlowNodes(
        dag,
        selectedNodeId,
        dragPos,
        measuredRef.current,
        runDetail,
        validationIssues,
        onReplayFromStep,
        onOpenHITL,
      ),
    [dag, selectedNodeId, dragPos, runDetail, validationIssues, onReplayFromStep, onOpenHITL],
  );
  const flowEdges = useMemo(() => toFlowEdges(dag), [dag]);

  const selectedNode = useMemo(
    () => dag.nodes.find((n) => n.id === selectedNodeId) ?? null,
    [dag.nodes, selectedNodeId],
  );

  const selectedCheckpoint = useMemo(
    () =>
      selectedNode ? runDetail?.checkpoints.find((c) => c.nodeId === selectedNode.id) : undefined,
    [runDetail, selectedNode],
  );

  const errorIssues = useMemo(
    () => validationIssues.filter((i) => i.severity === 'error'),
    [validationIssues],
  );

  const handleNodesChange: OnNodesChange<Node<BotFlowNodeData>> = useCallback(
    (changes) => {
      const list = changes.toArray();
      let hasStructural = false;
      let nextSelected: string | null | undefined;
      const draggingUpdates: Record<string, NodePosition> = {};
      const clearedDragIds: string[] = [];

      for (const c of list) {
        if (c.type === 'dimensions' && c.dimensions) {
          measuredRef.current[c.id] = c.dimensions;
        } else if (c.type === 'select') {
          if (c.selected) {
            nextSelected = c.id;
          } else if (nextSelected === undefined && c.id === selectedNodeId) {
            nextSelected = null;
          }
        } else if (c.type === 'position') {
          if (c.dragging && c.position) {
            draggingUpdates[c.id] = c.position;
          } else {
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

      const curDag = dagRef.current;
      const nextFlow = changes.applyTo(flowNodes);
      const nextDagNodes: DAGNode[] = nextFlow.map((fn) => {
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
    [flowNodes, onChange, selectedNodeId],
  );

  const handleEdgesChange: OnEdgesChange<Edge> = useCallback(
    (changes) => {
      const list = changes.toArray();
      const structural = list.some(
        (c) => c.type === 'add' || c.type === 'remove' || c.type === 'replace',
      );
      if (!structural) return;
      const curDag = dagRef.current;
      const origById = new Map(curDag.edges.map((e) => [e.id, e]));
      const nextFlow = changes.applyTo(flowEdges);
      const nextEdges: DAGEdge[] = nextFlow.map((fe) => {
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
    [flowEdges, onChange],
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
      const curDag = dagRef.current;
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
    [flowEdges, onChange],
  );

  const insertNodeAt = useCallback(
    (type: DagNodeType, position?: { x: number; y: number }) => {
      const curDag = dagRef.current;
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
        label: meta?.defaultLabel ?? type,
        position: position ?? {
          x: 100 + (curDag.nodes.length % 4) * 220,
          y: 120 + Math.floor(curDag.nodes.length / 4) * 110,
        },
        config: meta ? structuredClone(meta.defaultConfig) : {},
      };
      onChange({ ...curDag, nodes: [...curDag.nodes, nextNode] });
      setSelectedNodeId(id);
    },
    [onChange],
  );

  const handleDrop = useCallback(
    (e: React.DragEvent<HTMLDivElement>) => {
      e.preventDefault();
      const rawType = e.dataTransfer.getData(DND_NODE_MIME) as DagNodeType;
      if (!rawType) return;
      const pos = screenToFlowPosition({ x: e.clientX, y: e.clientY });
      insertNodeAt(rawType, pos);
    },
    [insertNodeAt, screenToFlowPosition],
  );

  const switchMode = () => {
    if (viewMode === 'canvas') {
      setYamlDraft(playbookToYaml(dag));
      setYamlError('');
      setViewMode('yaml');
    } else {
      try {
        const parsed = yamlToPlaybook(yamlDraft);
        setYamlError('');
        onChange(parsed);
        setViewMode('canvas');
      } catch (err) {
        setYamlError(err instanceof Error ? err.message : String(err));
      }
    }
  };

  return (
    <div className={styles.root}>
      <div className={styles.toolbar}>
        {onGenerateFromPrompt && (
          <>
            <input
              type="text"
              aria-label={t('ui.bots.nl-prompt-placeholder')}
              className={styles.nlInput}
              placeholder={t('ui.bots.nl-prompt-placeholder')}
              value={nlPrompt}
              onChange={(e) => setNlPrompt(e.target.value)}
            />
            <button
              type="button"
              className={styles.btn}
              onClick={() => {
                if (nlPrompt.trim()) void onGenerateFromPrompt(nlPrompt.trim());
              }}
            >
              {t('ui.bots.nl-generate')}
            </button>
          </>
        )}

        <button type="button" className={styles.btn} onClick={() => onChange(autoLayoutDag(dag))}>
          {t('ui.bots.auto-layout')}
        </button>

        <button type="button" className={styles.btn} onClick={switchMode}>
          {viewMode === 'canvas' ? t('ui.bots.view-yaml') : t('ui.bots.view-canvas')}
        </button>

        {errorIssues.length === 0 ? (
          <span className={styles.validBadgeOk}>{t('ui.bots.dag-valid')}</span>
        ) : (
          <button
            type="button"
            className={styles.validBadgeErr}
            onClick={() => setShowIssues((v) => !v)}
          >
            {t('ui.bots.dag-issues', errorIssues.length)}
          </button>
        )}

        {runDetail && onExitXRay && (
          <button type="button" className={styles.btn} onClick={onExitXRay}>
            {t('ui.bots.exit-xray')}
          </button>
        )}

        {onTestRun && (
          <button type="button" className={styles.btn} onClick={onTestRun}>
            {t('ui.bots.test-run')}
          </button>
        )}
        {onSave && (
          <button type="button" className={`${styles.btn} ${styles.btnPrimary}`} onClick={onSave}>
            {t('ui.bots.save-bot')}
          </button>
        )}
      </div>

      {showIssues && errorIssues.length > 0 && (
        <div className={styles.issueBanner}>
          {errorIssues.map((iss, idx) => (
            <div key={`${iss.code}-${idx}`}>
              [{iss.code}] {iss.nodeId ? `${iss.nodeId}: ` : ''}
              {iss.message}
            </div>
          ))}
        </div>
      )}

      {viewMode === 'yaml' ? (
        <div className={styles.yamlWrap}>
          {yamlError && <div className={styles.issueBanner}>{yamlError}</div>}
          <textarea
            aria-label={t('ui.bots.yaml-source')}
            className={styles.yamlArea}
            value={yamlDraft}
            onChange={(e) => setYamlDraft(e.target.value)}
          />
          <div>
            <button
              type="button"
              className={`${styles.btn} ${styles.btnPrimary}`}
              onClick={() => {
                try {
                  const parsed = yamlToPlaybook(yamlDraft);
                  setYamlError('');
                  onChange(parsed);
                  setViewMode('canvas');
                } catch (err) {
                  setYamlError(err instanceof Error ? err.message : String(err));
                }
              }}
            >
              {t('ui.bots.apply-yaml')}
            </button>
          </div>
        </div>
      ) : (
        <div className={styles.workspace}>
          <NodePalette onInsertNode={(type) => insertNodeAt(type)} />

          <div
            className={styles.canvasWrap}
            onDragOver={(e) => {
              e.preventDefault();
              e.dataTransfer.dropEffect = 'move';
            }}
            onDrop={handleDrop}
          >
            <ReactFlow
              nodes={flowNodes}
              edges={flowEdges}
              nodeTypes={nodeTypes}
              onNodesChange={handleNodesChange}
              onEdgesChange={handleEdgesChange}
              onConnect={handleConnect}
              onNodeClick={(_, n) => setSelectedNodeId(n.id)}
              onPaneClick={() => setSelectedNodeId(null)}
              fitView
            >
              <Background />
              <Controls />
              <MiniMap />
            </ReactFlow>
          </div>

          <NodeInspector
            node={selectedNode}
            allNodes={dag.nodes}
            checkpoint={selectedCheckpoint}
            onChangeNode={(updated) =>
              onChange({
                ...dag,
                nodes: dag.nodes.map((n) => (n.id === updated.id ? updated : n)),
              })
            }
            onDeleteNode={(id) => {
              onChange({
                ...dag,
                nodes: dag.nodes.filter((n) => n.id !== id),
                edges: dag.edges.filter((e) => e.source !== id && e.target !== id),
              });
              setSelectedNodeId(null);
            }}
          />
        </div>
      )}
    </div>
  );
};

export const DagEditor: React.FC<DagEditorProps> = (props) => (
  <ReactFlowProvider>
    <DagCanvasInner {...props} />
  </ReactFlowProvider>
);
