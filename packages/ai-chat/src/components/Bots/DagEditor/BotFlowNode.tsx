import { Icon, t, useLocale } from '@nomi-ai/ui';
import { Handle, Position, type NodeProps } from '@xyflow/react';
import React from 'react';

import styles from './BotFlowNode.module.css';
import { nodeIconOf, nodeTypeTitle, summarizeNodeConfig } from './nodeVisuals';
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
  const accentClass =
    cat === 'trigger'
      ? styles.catTrigger
      : cat === 'flow'
        ? styles.catFlow
        : cat === 'state'
          ? styles.catState
          : styles.catIntelligence;

  const NodeIcon = nodeIconOf(nd.nodeType);
  const typeTitle = nodeTypeTitle(nd.nodeType);
  const summary = summarizeNodeConfig(nd.nodeType, nd.config);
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
    <div
      className={`${styles.node} ${selected ? styles.nodeSelected : ''} ${
        nd.hasIssue ? styles.nodeIssue : ''
      }`}
    >
      <div className={`${styles.topStripe} ${accentClass}`} />
      {nd.nodeType !== 'trigger' && (
        <Handle type="target" position={Position.Left} id="in" className={styles.handle} />
      )}

      <div className={styles.header}>
        <span className={`${styles.iconBadge} ${accentClass}`} aria-hidden="true">
          <Icon icon={NodeIcon} size={13} />
        </span>
        <span className={styles.typeTitle}>{typeTitle}</span>
        {nd.hasIssue && (
          <span className={styles.issueDot} aria-hidden="true">
            !
          </span>
        )}
      </div>

      <div className={styles.body}>
        <div className={styles.label}>{nd.label || typeTitle || id}</div>
        {summary && <div className={styles.summary}>{summary}</div>}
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
            className={styles.handle}
            style={{ top: `${topPct}%` }}
          />
        );
      })}
    </div>
  );
};
