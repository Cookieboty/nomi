import { t } from '@nomi-ai/ui';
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
import React, { useCallback, useMemo, useState } from 'react';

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
  type PlaybookDAG,
  type ValidationIssue,
} from './types';
import { autoLayoutDag, playbookToYaml, yamlToPlaybook } from './yamlCodec';

const nodeTypes: NodeTypes = {
  botNode: BotFlowNode,
};

function toFlowNodes(
  dag: PlaybookDAG,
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
    position: n.position ?? { x: 80, y: 120 },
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
  dag: PlaybookDAG;
  onChange: (next: PlaybookDAG) => void;
  validationIssues?: ValidationIssue[];
  runDetail?: BotRunDetail | null;
  onSave?: () => void;
  onTestRun?: () => void;
  onGenerateFromPrompt?: (prompt: string) => Promise<void> | void;
  onReplayFromStep?: (nodeId: string) => void;
  onOpenHITL?: () => void;
}

const DagCanvasInner: React.FC<DagEditorProps> = ({
  dag,
  onChange,
  validationIssues = [],
  runDetail = null,
  onSave,
  onTestRun,
  onGenerateFromPrompt,
  onReplayFromStep,
  onOpenHITL,
}) => {
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [viewMode, setViewMode] = useState<'canvas' | 'yaml'>('canvas');
  const [yamlDraft, setYamlDraft] = useState<string>(() => playbookToYaml(dag));
  const [yamlError, setYamlError] = useState<string>('');
  const [nlPrompt, setNlPrompt] = useState('');
  const [showIssues, setShowIssues] = useState(false);

  const { screenToFlowPosition } = useReactFlow();

  const flowNodes = useMemo(
    () => toFlowNodes(dag, runDetail, validationIssues, onReplayFromStep, onOpenHITL),
    [dag, runDetail, validationIssues, onReplayFromStep, onOpenHITL],
  );
  const flowEdges = useMemo(() => toFlowEdges(dag), [dag]);

  const selectedNode = useMemo(
    () => dag.nodes.find((n) => n.id === selectedNodeId) ?? null,
    [dag.nodes, selectedNodeId],
  );

  const errorIssues = useMemo(
    () => validationIssues.filter((i) => i.severity === 'error'),
    [validationIssues],
  );

  const handleNodesChange: OnNodesChange<Node<BotFlowNodeData>> = useCallback(
    (changes) => {
      const nextFlow = changes.applyTo(flowNodes);
      const nextDagNodes: DAGNode[] = nextFlow.map((fn) => {
        const orig = dag.nodes.find((d) => d.id === fn.id);
        return {
          id: fn.id,
          type: orig?.type ?? fn.data.nodeType,
          label: orig?.label ?? fn.data.label,
          position: fn.position,
          ...(orig?.config ? { config: orig.config } : {}),
        };
      });
      onChange({ ...dag, nodes: nextDagNodes });
    },
    [dag, flowNodes, onChange],
  );

  const handleEdgesChange: OnEdgesChange<Edge> = useCallback(
    (changes) => {
      const nextFlow = changes.applyTo(flowEdges);
      const nextEdges: DAGEdge[] = nextFlow.map((fe) => ({
        id: fe.id,
        source: fe.source,
        ...(fe.sourceHandle ? { sourceHandle: fe.sourceHandle } : {}),
        target: fe.target,
        ...(fe.targetHandle ? { targetHandle: fe.targetHandle } : {}),
        ...(typeof fe.label === 'string' && fe.label ? { label: fe.label } : {}),
      }));
      onChange({ ...dag, edges: nextEdges });
    },
    [dag, flowEdges, onChange],
  );

  const handleConnect = useCallback(
    (conn: Connection) => {
      if (!conn.source || !conn.target) return;
      const newEdge: Edge = {
        id: `e_${Date.now().toString(36)}`,
        source: conn.source,
        sourceHandle: conn.sourceHandle ?? undefined,
        target: conn.target,
        targetHandle: conn.targetHandle ?? undefined,
      };
      const merged = addEdge(newEdge, flowEdges);
      onChange({
        ...dag,
        edges: merged.map((fe) => ({
          id: fe.id,
          source: fe.source,
          ...(fe.sourceHandle ? { sourceHandle: fe.sourceHandle } : {}),
          target: fe.target,
          ...(fe.targetHandle ? { targetHandle: fe.targetHandle } : {}),
        })),
      });
    },
    [dag, flowEdges, onChange],
  );

  const insertNodeAt = useCallback(
    (type: DagNodeType, position?: { x: number; y: number }) => {
      const meta = NODE_CATALOG.find((c) => c.type === type);
      let idx = dag.nodes.length + 1;
      let id = `n_${type}_${idx}`;
      while (dag.nodes.some((n) => n.id === id)) {
        idx++;
        id = `n_${type}_${idx}`;
      }
      const nextNode: DAGNode = {
        id,
        type,
        label: meta?.defaultLabel ?? type,
        position: position ?? {
          x: 100 + (dag.nodes.length % 4) * 220,
          y: 120 + Math.floor(dag.nodes.length / 4) * 110,
        },
        config: meta ? { ...meta.defaultConfig } : {},
      };
      onChange({ ...dag, nodes: [...dag.nodes, nextNode] });
      setSelectedNodeId(id);
    },
    [dag, onChange],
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
