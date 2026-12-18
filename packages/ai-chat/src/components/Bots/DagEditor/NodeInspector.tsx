import { Button, Icon, IconButton, Input, t, useLocale } from '@nomi-ai/ui';
import { IconTrash, IconX } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import { NodeActionForms } from './NodeActionForms';
import { appendUpstreamVar, prettyJson, type NodeProjectOption } from './nodeConfigHelpers';
import { NodeFlowForms } from './NodeFlowForms';
import styles from './NodeInspector.module.css';
import { NodeStateForms } from './NodeStateForms';
import { nodeIconOf, nodeTypeTitle } from './nodeVisuals';
import type { Blackboard, BotSpec, ConnectorConfig, DAGNode, StepCheckpoint } from './types';

export const NodeInspector: React.FC<{
  node: DAGNode | null;
  allNodes: DAGNode[];
  checkpoint?: StepCheckpoint;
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

  useEffect(() => {
    setJsonDrafts({});
    setJsonErr('');
    setNumDrafts({});
  }, [node?.id]);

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

  return (
    <aside
      className={`${styles.inspector} cd-motion-slide-right`}
      aria-label={t('ui.bots.node-inspector')}
    >
      <div className={styles.heading}>
        <div className={styles.headingTitle}>
          <span className={styles.headingIcon} aria-hidden="true">
            <Icon icon={NodeIcon} size={15} />
          </span>
          <span>{nodeTypeTitle(node.type)}</span>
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

      <div className={styles.bodyScroll}>
        {jsonErr && <div className={styles.xrayBox}>{jsonErr}</div>}

        {checkpoint && (
          <div className={styles.xrayBox} data-testid="xray-checkpoint-detail">
            <strong>{t('ui.bots.xray-inspector')}</strong>
            <div>
              {t('ui.cli-monitor.status')}: {checkpoint.status} · {t('ui.bots.xray-duration')}:{' '}
              {checkpoint.durationMs}ms · {t('ui.bots.xray-tokens')}: {checkpoint.tokensUsed}
            </div>
            {checkpoint.selectedPorts && checkpoint.selectedPorts.length > 0 && (
              <div>
                {t('ui.bots.xray-ports')}: {checkpoint.selectedPorts.join(', ')}
              </div>
            )}
            {checkpoint.error && (
              <div>
                {t('ui.bots.xray-error')}: {checkpoint.error}
              </div>
            )}
            {checkpoint.input !== undefined && (
              <>
                <div className={styles.label}>{t('ui.bots.xray-input')}</div>
                <pre className={styles.xrayPre}>{prettyJson(checkpoint.input, '')}</pre>
              </>
            )}
            {checkpoint.output !== undefined && (
              <>
                <div className={styles.label}>{t('ui.bots.xray-output')}</div>
                <pre className={styles.xrayPre}>{prettyJson(checkpoint.output, '')}</pre>
              </>
            )}
          </div>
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
      </div>

      <div className={styles.footer}>
        <Button size="sm" variant="danger" block onClick={() => onDeleteNode(node.id)}>
          <Icon icon={IconTrash} size={14} />
          {t('ui.bots.delete-node')}
        </Button>
      </div>
    </aside>
  );
};
