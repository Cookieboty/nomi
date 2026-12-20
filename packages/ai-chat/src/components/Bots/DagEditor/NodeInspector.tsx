import { Button, Icon, IconButton, Input, t, useLocale } from '@nomi-ai/ui';
import { IconTrash, IconX } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import { NodeActionForms } from './NodeActionForms';
import { appendUpstreamVar, type NodeProjectOption } from './nodeConfigHelpers';
import { NodeFlowForms } from './NodeFlowForms';
import styles from './NodeInspector.module.css';
import { NodeStateForms } from './NodeStateForms';
import { nodeIconOf, nodeTypeTitle } from './nodeVisuals';
import type { Blackboard, BotSpec, ConnectorConfig, DAGNode, StepCheckpoint } from './types';
import { XRayCheckpointCard } from './XRayCheckpointCard';

export const NodeInspector: React.FC<{
  node: DAGNode | null;
  allNodes: DAGNode[];
  checkpoint?: StepCheckpoint;
  xrayMode?: boolean;
  onReplayFromStep?: (nodeId: string) => void;
  onOpenHITL?: () => void;
  connectors?: ConnectorConfig[];
  boards?: Blackboard[];
  bots?: BotSpec[];
  projects?: NodeProjectOption[];
  onChangeNode: (updated: DAGNode) => void;
  onDeleteNode: (nodeId: string) => void;
  onClose?: () => void;
}> = ({
  node,
  allNodes,
  checkpoint,
  xrayMode = false,
  onReplayFromStep,
  onOpenHITL,
  connectors,
  boards,
  bots,
  projects,
  onChangeNode,
  onDeleteNode,
  onClose,
}) => {
  useLocale();
  const [jsonDrafts, setJsonDrafts] = useState<Record<string, string>>({});
  const [jsonErr, setJsonErr] = useState<string>('');
  const [numDrafts, setNumDrafts] = useState<Record<string, string>>({});
  const [activeTab, setActiveTab] = useState<'replay' | 'config'>(
    xrayMode && checkpoint ? 'replay' : 'config',
  );

  useEffect(() => {
    setJsonDrafts({});
    setJsonErr('');
    setNumDrafts({});
  }, [node?.id]);

  useEffect(() => {
    if (xrayMode && checkpoint) {
      setActiveTab('replay');
    } else if (!checkpoint) {
      setActiveTab('config');
    }
  }, [xrayMode, node?.id, Boolean(checkpoint)]);

  if (!node) {
    return (
      <aside className={styles.inspector} aria-label={t('ui.bots.node-inspector')}>
        <div className={styles.empty}>{t('ui.bots.select-node-hint')}</div>
      </aside>
    );
  }

  const cfg = node.config ?? {};
  const setCfg = (patch: Record<string, unknown>) => {
    onChangeNode({ ...node, config: { ...cfg, ...patch } });
  };

  const upstreamTokens = [
    '{{ trigger.payload }}',
    ...allNodes.filter((n) => n.id !== node.id).map((n) => `{{ steps.${n.id}.output }}`),
  ];

  const clearJsonDraft = (fieldKey: string) => {
    setJsonDrafts((prev) => {
      if (!(fieldKey in prev)) return prev;
      const next = { ...prev };
      delete next[fieldKey];
      return next;
    });
    setJsonErr('');
  };

  const formProps = {
    node,
    cfg,
    setCfg,
    jsonDrafts,
    setJsonDrafts,
    numDrafts,
    setNumDrafts,
    setJsonErr,
    connectors,
    boards,
    bots,
    projects,
  };

  const NodeIcon = nodeIconOf(node.type);
  const showReplayTabs = xrayMode && Boolean(checkpoint);
  const showingReplayOnly = showReplayTabs && activeTab === 'replay';

  return (
    <aside
      className={`${styles.inspector} cd-motion-slide-right`}
      data-xray={xrayMode || undefined}
      aria-label={t('ui.bots.node-inspector')}
    >
      <div className={styles.heading}>
        <div className={styles.headingTitle}>
          <span className={styles.headingIcon} aria-hidden="true">
            <Icon icon={NodeIcon} size={15} />
          </span>
          <div className={styles.headingMeta}>
            <span className={styles.headingName}>{node.label || nodeTypeTitle(node.type)}</span>
            <span className={styles.headingType}>{nodeTypeTitle(node.type)}</span>
          </div>
        </div>
        {onClose && (
          <IconButton
            size="sm"
            variant="ghost"
            label={t('ui.bots.close-inspector')}
            icon={<Icon icon={IconX} size={15} />}
            onClick={onClose}
          />
        )}
      </div>

      {showReplayTabs && (
        <div className={styles.tabBar} role="tablist">
          <button
            type="button"
            role="tab"
            className={styles.tabBtn}
            aria-selected={activeTab === 'replay'}
            data-testid="inspector-tab-replay"
            onClick={() => setActiveTab('replay')}
          >
            {t('ui.bots.xray-tab-replay')}
          </button>
          <button
            type="button"
            role="tab"
            className={styles.tabBtn}
            aria-selected={activeTab === 'config'}
            data-testid="inspector-tab-config"
            onClick={() => setActiveTab('config')}
          >
            {t('ui.bots.xray-tab-config')}
          </button>
        </div>
      )}

      <div className={styles.bodyScroll}>
        {jsonErr && !showingReplayOnly && <div className={styles.xrayErrorBox}>{jsonErr}</div>}

        {showingReplayOnly && checkpoint ? (
          <XRayCheckpointCard
            checkpoint={checkpoint}
            onReplayFromStep={onReplayFromStep}
            onOpenHITL={onOpenHITL}
          />
        ) : (
          <>
            {checkpoint && !showReplayTabs && (
              <XRayCheckpointCard
                checkpoint={checkpoint}
                onReplayFromStep={onReplayFromStep}
                onOpenHITL={onOpenHITL}
              />
            )}

            <div className={styles.field}>
              <label className={styles.label} htmlFor={`node-label-${node.id}`}>
                {t('ui.bots.node-label')}
              </label>
              <Input
                size="sm"
                id={`node-label-${node.id}`}
                value={node.label}
                onChange={(e) => onChangeNode({ ...node, label: e.target.value })}
              />
            </div>

            <NodeFlowForms {...formProps} />
            <NodeActionForms {...formProps} />
            <NodeStateForms {...formProps} />

            <div className={styles.field}>
              <div className={styles.label}>{t('ui.bots.upstream-vars')}</div>
              <div className={styles.varChips}>
                {upstreamTokens.map((tok) => (
                  <button
                    key={tok}
                    type="button"
                    className={styles.varChip}
                    onClick={() => appendUpstreamVar(node, tok, setCfg, clearJsonDraft)}
                  >
                    {tok}
                  </button>
                ))}
              </div>
            </div>
          </>
        )}
      </div>

      {!showingReplayOnly && (
        <div className={styles.footer}>
          <Button size="sm" variant="danger" block onClick={() => onDeleteNode(node.id)}>
            <Icon icon={IconTrash} size={14} />
            {t('ui.bots.delete-node')}
          </Button>
        </div>
      )}
    </aside>
  );
};
