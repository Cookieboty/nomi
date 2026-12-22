import { Button, Icon, Input, Textarea, t, useLocale } from '@nomi-ai/ui';
import { IconSparkles } from '@tabler/icons-react';
import {
  Background,
  BackgroundVariant,
  Controls,
  MiniMap,
  ReactFlow,
  ReactFlowProvider,
  type NodeTypes,
} from '@xyflow/react';
import '@xyflow/react/dist/style.css';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { hasExecutableSteps } from '../botDefaults';

import { BotFlowNode } from './BotFlowNode';
import styles from './DagEditor.module.css';
import { DagToolbar } from './DagToolbar';
import { NodeInspector } from './NodeInspector';
import { NodePalette } from './NodePalette';
import type {
  Blackboard,
  BotRunDetail,
  BotSpec,
  ConnectorConfig,
  PlaybookDAG,
  ValidationIssue,
} from './types';
import { useDagFlowHandlers } from './useDagFlowHandlers';
import { XRayReplayBar } from './XRayReplayBar';
import { autoLayoutDag, playbookToYaml, yamlToPlaybook } from './yamlCodec';

const nodeTypes: NodeTypes = { botNode: BotFlowNode };
const EMPTY_ISSUES: ValidationIssue[] = [];

export interface DagEditorProps {
  botId?: string;
  dag: PlaybookDAG;
  connectors?: ConnectorConfig[];
  boards?: Blackboard[];
  bots?: BotSpec[];
  onChange: (next: PlaybookDAG) => void;
  validationIssues?: ValidationIssue[];
  runDetail?: BotRunDetail | null;
  onSave?: () => void;
  onTestRun?: () => void;
  onGenerateFromPrompt?: (prompt: string) => Promise<void> | void;
  onReplayFromStep?: (nodeId: string) => void;
  onOpenHITL?: () => void;
  onExitXRay?: () => void;
  onRepairExecutableStep?: () => void;
}

const DagCanvasInner: React.FC<DagEditorProps> = ({
  botId = '',
  dag,
  connectors,
  boards,
  bots,
  onChange,
  validationIssues = EMPTY_ISSUES,
  runDetail = null,
  onSave,
  onTestRun,
  onGenerateFromPrompt,
  onReplayFromStep,
  onOpenHITL,
  onExitXRay,
  onRepairExecutableStep,
}) => {
  useLocale();
  const [viewMode, setViewMode] = useState<'canvas' | 'yaml'>('canvas');
  const [paletteOpen, setPaletteOpen] = useState(true);
  const [yamlDraft, setYamlDraft] = useState<string>(() => playbookToYaml(dag));
  const [yamlError, setYamlError] = useState<string>('');
  const [showIssues, setShowIssues] = useState(false);
  const [nlPrompt, setNlPrompt] = useState('');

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

  const isInteractiveXRay = Boolean(runDetail && onExitXRay);
  const prevXRayRef = useRef(false);

  useEffect(() => {
    if (isInteractiveXRay && !prevXRayRef.current) {
      setPaletteOpen(false);
    } else if (!isInteractiveXRay && prevXRayRef.current) {
      setPaletteOpen(true);
    }
    prevXRayRef.current = isInteractiveXRay;
  }, [isInteractiveXRay]);

  const runId = runDetail?.run.id ?? null;
  const autoFocusedRunIdRef = useRef<string | null>(null);
  const lastYamlSyncKeyRef = useRef<string>('');
  useEffect(() => {
    // Reset local inspector state in the same commit as the selected bot change.
    setSelectedNodeId(null);
    setDragPos({});
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setShowIssues(false);
    autoFocusedRunIdRef.current = null;
  }, [botId, setSelectedNodeId, setDragPos]);

  useEffect(() => {
    if (!runId) {
      autoFocusedRunIdRef.current = null;
      return;
    }
    if (autoFocusedRunIdRef.current === runId) return;
    const detail = runDetail;
    if (!detail || detail.checkpoints.length === 0) return;
    const validIds = new Set(dag.nodes.map((n) => n.id));
    const ordered = [...detail.checkpoints]
      .filter((c) => validIds.has(c.nodeId))
      .sort((a, b) => (a.startedAt ?? 0) - (b.startedAt ?? 0));
    if (ordered.length === 0) return;
    const preferred =
      ordered.find((c) => c.status === 'failed') ??
      ordered.find((c) => c.status === 'waiting_approval' || c.status === 'running') ??
      ordered[ordered.length - 1];
    autoFocusedRunIdRef.current = runId;
    // X-Ray selection is derived from the current checkpoint once per runId so polling never steals focus.
    setSelectedNodeId(preferred.nodeId);
  }, [runId, runDetail, dag.nodes, setSelectedNodeId]);

  useEffect(() => {
    const syncKey = `${botId ?? ''}:${dagSig}`;
    if (lastYamlSyncKeyRef.current === syncKey) return;
    lastYamlSyncKeyRef.current = syncKey;
    // Keep the YAML editor synchronized before the next assertion/paint after a bot switch.
    setYamlDraft(playbookToYaml(dag));
    setYamlError('');
  }, [botId, dag, dagSig]);

  useEffect(() => {
    if (!selectedNodeId) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setSelectedNodeId(null);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [selectedNodeId, setSelectedNodeId]);

  const selectedNode = useMemo(
    () => dag.nodes.find((n) => n.id === selectedNodeId) ?? null,
    [dag.nodes, selectedNodeId],
  );
  const selectedCheckpoint = useMemo(
    () =>
      selectedNode ? runDetail?.checkpoints.find((c) => c.nodeId === selectedNode.id) : undefined,
    [runDetail, selectedNode],
  );
  const missingExecutableStep = useMemo(() => !hasExecutableSteps(dag), [dag]);
  const errorIssues = useMemo(
    () => validationIssues.filter((i) => i.severity === 'error'),
    [validationIssues],
  );
  const warningIssues = useMemo(() => {
    const warnings = validationIssues.filter((i) => i.severity === 'warning');
    if (missingExecutableStep && !warnings.some((i) => i.code === 'no_executable_steps')) {
      const triggerNodeId = dag.nodes.find((n) => n.type === 'trigger')?.id;
      return [
        ...warnings,
        {
          severity: 'warning',
          nodeId: triggerNodeId,
          code: 'no_executable_steps',
          message: String(t('ui.bots.dag-no-executable-steps')),
        },
      ];
    }
    return warnings;
  }, [dag.nodes, missingExecutableStep, validationIssues]);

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

  const triggerGenerate = () => {
    const trimmed = nlPrompt.trim();
    if (!trimmed || !onGenerateFromPrompt) return;
    void onGenerateFromPrompt(trimmed);
  };

  return (
    <div className={styles.root}>
      <DagToolbar
        viewMode={viewMode}
        paletteOpen={paletteOpen}
        errorIssues={errorIssues}
        warningIssues={warningIssues}
        missingExecutableStep={missingExecutableStep}
        showIssues={showIssues}
        onTogglePalette={() => setPaletteOpen((v) => !v)}
        onToggleIssues={() => setShowIssues((v) => !v)}
        onAutoLayout={() => onChange(autoLayoutDag(dag))}
        onSwitchMode={switchMode}
        onSave={onSave}
        onTestRun={onTestRun}
        onRepairExecutableStep={onRepairExecutableStep}
        onFocusNode={(nodeId) => setSelectedNodeId(nodeId)}
      />

      {runDetail && (
        <XRayReplayBar
          runDetail={runDetail}
          dag={dag}
          selectedNodeId={selectedNodeId}
          onSelectNode={(nodeId) => setSelectedNodeId(nodeId)}
          onExitXRay={onExitXRay}
        />
      )}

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
          {paletteOpen && <NodePalette onInsertNode={(type) => insertNodeAt(type)} />}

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
              <Background variant={BackgroundVariant.Dots} gap={18} size={1.2} />
              <Controls position="bottom-left" />
              <MiniMap position="bottom-right" pannable zoomable />
            </ReactFlow>

            {onGenerateFromPrompt && !isInteractiveXRay && (
              <div className={styles.nlFloatingDock}>
                <Icon icon={IconSparkles} size={15} />
                <Input
                  size="sm"
                  type="text"
                  aria-label={t('ui.bots.nl-prompt-placeholder')}
                  className={styles.nlInput}
                  placeholder={t('ui.bots.nl-prompt-placeholder')}
                  value={nlPrompt}
                  onChange={(e) => setNlPrompt(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
                      e.preventDefault();
                      triggerGenerate();
                    }
                  }}
                />
                <Button
                  size="sm"
                  variant="primary"
                  disabled={!nlPrompt.trim()}
                  onClick={triggerGenerate}
                >
                  {t('ui.bots.nl-generate')}
                </Button>
              </div>
            )}
          </div>

          {selectedNode && (
            <NodeInspector
              key={`${selectedNode.id}:${isInteractiveXRay ? 'xray' : 'config'}:${Boolean(selectedCheckpoint)}`}
              node={selectedNode}
              allNodes={dag.nodes}
              checkpoint={selectedCheckpoint}
              xrayMode={isInteractiveXRay}
              onReplayFromStep={onReplayFromStep}
              onOpenHITL={onOpenHITL}
              connectors={connectors}
              boards={boards}
              bots={bots}
              onClose={() => setSelectedNodeId(null)}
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
          )}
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
