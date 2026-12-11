import { Button, Input, t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useState } from 'react';

import { NodeActionForms } from './NodeActionForms';
import { appendUpstreamVar, prettyJson } from './nodeConfigHelpers';
import { NodeFlowForms } from './NodeFlowForms';
import styles from './NodeInspector.module.css';
import { NodeStateForms } from './NodeStateForms';
import type { DAGNode, StepCheckpoint } from './types';

export const NodeInspector: React.FC<{
  node: DAGNode | null;
  allNodes: DAGNode[];
  checkpoint?: StepCheckpoint;
  onChangeNode: (updated: DAGNode) => void;
  onDeleteNode: (nodeId: string) => void;
}> = ({ node, allNodes, checkpoint, onChangeNode, onDeleteNode }) => {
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
  };

  return (
    <aside className={styles.inspector} aria-label={t('ui.bots.node-inspector')}>
      <div className={styles.heading}>
        <span>{node.type}</span>
        <span className={styles.label}>{node.id}</span>
      </div>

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

      <Button size="sm" variant="danger" block onClick={() => onDeleteNode(node.id)}>
        {t('ui.bots.delete-node')}
      </Button>
    </aside>
  );
};
