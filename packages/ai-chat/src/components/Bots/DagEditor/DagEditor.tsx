import { Button, Textarea, t, useLocale } from '@nomi-ai/ui';
import {
  Background,
  Controls,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  type NodeTypes,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { BotFlowNode } from './BotFlowNode';
import styles from './DagEditor.module.css';
import { DagToolbar } from './DagToolbar';
import { NodeInspector } from './NodeInspector';
import { NodePalette } from './NodePalette';
import type { BotRunDetail, PlaybookDAG, ValidationIssue } from './types';
import { useDagFlowHandlers } from './useDagFlowHandlers';
import { autoLayoutDag, playbookToYaml, yamlToPlaybook } from './yamlCodec';

const nodeTypes: NodeTypes = { botNode: BotFlowNode };
const EMPTY_ISSUES: ValidationIssue[] = [];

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
  const [viewMode, setViewMode] = useState<'canvas' | 'yaml'>('canvas');
  const [yamlDraft, setYamlDraft] = useState<string>(() => playbookToYaml(dag));
  const [yamlError, setYamlError] = useState<string>('');
  const [showIssues, setShowIssues] = useState(false);

  const dagRef = useRef(dag);
  dagRef.current = dag;
  const dagSig = useMemo(() => JSON.stringify(dag), [dag]);

  const {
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
  } = useDagFlowHandlers(dag, onChange, runDetail, validationIssues, onReplayFromStep, onOpenHITL);

  useEffect(() => {
    setSelectedNodeId(null);
    setDragPos({});
    setShowIssues(false);
  }, [botId, setSelectedNodeId, setDragPos]);

  useEffect(() => {
    setYamlDraft(playbookToYaml(dagRef.current));
    setYamlError('');
  }, [botId, dagSig]);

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

  const applyYamlDraft = () => {
    try {
      const parsed = yamlToPlaybook(yamlDraft);
      setYamlError('');
      onChange(parsed);
      setViewMode('canvas');
    } catch (err) {
      setYamlError(err instanceof Error ? err.message : String(err));
    }
  };

  const switchMode = () => {
    if (viewMode === 'canvas') {
      setYamlDraft(playbookToYaml(dag));
      setYamlError('');
      setViewMode('yaml');
    } else {
      applyYamlDraft();
    }
  };

  return (
    <div className={styles.root}>
      <DagToolbar
        viewMode={viewMode}
        errorIssues={errorIssues}
        runDetail={runDetail}
        showIssues={showIssues}
        onToggleIssues={() => setShowIssues((v) => !v)}
        onAutoLayout={() => onChange(autoLayoutDag(dag))}
        onSwitchMode={switchMode}
        onSave={onSave}
        onTestRun={onTestRun}
        onGenerateFromPrompt={onGenerateFromPrompt}
        onExitXRay={onExitXRay}
      />

      {viewMode === 'yaml' ? (
        <div className={styles.yamlWrap}>
          {yamlError && <div className={styles.issueBanner}>{yamlError}</div>}
          <Textarea
            aria-label={t('ui.bots.yaml-source')}
            className={styles.yamlArea}
            value={yamlDraft}
            onChange={(e) => setYamlDraft(e.target.value)}
          />
          <div>
            <Button size="sm" variant="primary" onClick={applyYamlDraft}>
              {t('ui.bots.apply-yaml')}
            </Button>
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
