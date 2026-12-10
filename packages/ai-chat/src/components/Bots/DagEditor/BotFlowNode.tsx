import { t, useLocale } from '@nomi-ai/ui';
import { Handle, Position, type NodeProps } from '@xyflow/react';
import React from 'react';

import styles from './BotFlowNode.module.css';
import { nodeCategoryOf, type StepCheckpoint } from './types';

export interface BotFlowNodeData extends Record<string, unknown> {
  label: string;
  nodeType: string;
  config?: Record<string, unknown>;
  checkpoint?: StepCheckpoint;
  hasIssue?: boolean;
  onReplayFromStep?: (nodeId: string) => void;
  onOpenHITL?: () => void;
}

function sourcePortsForNode(nodeType: string, config?: Record<string, unknown>): string[] {
  if (nodeType === 'hitl_gate') return ['approved', 'rejected'];
  if (nodeType === 'evaluator_loop') return ['passed', 'exhausted'];
  if (nodeType === 'parallel_map') return ['joined'];
  if (nodeType === 'router') {
    const ports: string[] = [];
    const routes = Array.isArray(config?.routes) ? config.routes : [];
    for (const r of routes) {
      if (r && typeof r === 'object' && typeof (r as { port?: unknown }).port === 'string') {
        const p = String((r as { port: string }).port).trim();
        if (p && !ports.includes(p)) ports.push(p);
      }
    }
    const defPort = typeof config?.defaultPort === 'string' ? config.defaultPort.trim() : '';
    if (defPort && !ports.includes(defPort)) ports.push(defPort);
    return ports.length > 0 ? ports : ['default'];
  }
  return [''];
}

export const BotFlowNode: React.FC<NodeProps> = ({ id, data, selected }) => {
  useLocale();
  const nd = data as BotFlowNodeData;
  const cat = nodeCategoryOf(nd.nodeType);
  const headerClass =
    cat === 'trigger'
      ? styles.catTrigger
      : cat === 'flow'
        ? styles.catFlow
        : cat === 'state'
          ? styles.catState
          : styles.catIntelligence;

  const ports = sourcePortsForNode(nd.nodeType, nd.config);
  const cp = nd.checkpoint;
  const statusClass =
    cp?.status === 'completed'
      ? styles.statusCompleted
      : cp?.status === 'running'
        ? styles.statusRunning
        : cp?.status === 'waiting_approval'
          ? styles.statusWaiting
          : cp?.status === 'failed'
            ? styles.statusFailed
            : styles.statusSkipped;

  return (
    <div className={`${styles.node} ${selected ? styles.nodeSelected : ''}`}>
      {nd.nodeType !== 'trigger' && <Handle type="target" position={Position.Left} id="in" />}

      <div className={`${styles.header} ${headerClass}`}>
        <span>{nd.nodeType}</span>
        {nd.hasIssue && <span>!</span>}
      </div>

      <div className={styles.body}>
        <div className={styles.label}>{nd.label || id}</div>
        <div className={styles.meta}>{id}</div>
        {ports.length > 1 && (
          <div className={styles.ports}>
            {ports.map((p) => (
              <span key={p} className={styles.portChip}>
                {p}
              </span>
            ))}
          </div>
        )}
      </div>

      {cp && (
        <div className={styles.xrayBar}>
          <span className={statusClass}>{cp.status}</span>
          <span>{cp.durationMs}ms</span>
          {cp.status === 'waiting_approval' && nd.onOpenHITL && (
            <button
              type="button"
              className={styles.replayBtn}
              onClick={(e) => {
                e.stopPropagation();
                nd.onOpenHITL?.();
              }}
            >
              {t('ui.bots.hitl-review')}
            </button>
          )}
          {(cp.status === 'completed' ||
            cp.status === 'failed' ||
            cp.status === 'waiting_approval') &&
            nd.onReplayFromStep && (
              <button
                type="button"
                className={styles.replayBtn}
                onClick={(e) => {
                  e.stopPropagation();
                  nd.onReplayFromStep?.(id);
                }}
              >
                {t('ui.bots.replay-step')}
              </button>
            )}
        </div>
      )}

      {ports.map((port, idx) => {
        const topPct = ports.length === 1 ? 50 : ((idx + 1) / (ports.length + 1)) * 100;
        return (
          <Handle
            key={port || 'default'}
            type="source"
            position={Position.Right}
            id={port || undefined}
            style={{ top: `${topPct}%` }}
          />
        );
      })}
    </div>
  );
};
