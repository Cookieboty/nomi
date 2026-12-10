import { t } from '@nomi-ai/ui';
import React from 'react';

import styles from './NodeInspector.module.css';
import type { DAGNode } from './types';

function strCfg(cfg: Record<string, unknown> | undefined, key: string, fallback = ''): string {
  const v = cfg?.[key];
  return typeof v === 'string' ? v : fallback;
}

function numCfg(cfg: Record<string, unknown> | undefined, key: string, fallback: number): number {
  const v = cfg?.[key];
  return typeof v === 'number' && !Number.isNaN(v) ? v : fallback;
}

export const NodeInspector: React.FC<{
  node: DAGNode | null;
  allNodes: DAGNode[];
  onChangeNode: (updated: DAGNode) => void;
  onDeleteNode: (nodeId: string) => void;
}> = ({ node, allNodes, onChangeNode, onDeleteNode }) => {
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

  const appendVarToPrompt = (token: string) => {
    const key =
      node.type === 'agent'
        ? 'brief'
        : node.type === 'transform'
          ? 'template'
          : node.type === 'connector_action'
            ? 'paramsJson'
            : 'prompt';
    if (key === 'paramsJson') {
      const cur = typeof cfg.params === 'object' ? JSON.stringify(cfg.params) : '{}';
      setCfg({ params: { ...(cfg.params as Record<string, unknown>), note: cur ? token : token } });
      return;
    }
    const prev = strCfg(cfg, key);
    setCfg({ [key]: prev ? `${prev} ${token}` : token });
  };

  return (
    <aside className={styles.inspector} aria-label={t('ui.bots.node-inspector')}>
      <div className={styles.heading}>
        <span>{node.type}</span>
        <span className={styles.label}>{node.id}</span>
      </div>

      <div className={styles.field}>
        <label className={styles.label} htmlFor={`node-label-${node.id}`}>
          {t('ui.bots.node-label')}
        </label>
        <input
          id={`node-label-${node.id}`}
          className={styles.input}
          value={node.label}
          onChange={(e) => onChangeNode({ ...node, label: e.target.value })}
        />
      </div>

      {(node.type === 'llm' || node.type === 'router') && (
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-prompt-${node.id}`}>
            {t('ui.bots.node-prompt')}
          </label>
          <textarea
            id={`node-prompt-${node.id}`}
            className={styles.textarea}
            value={strCfg(cfg, 'prompt')}
            onChange={(e) => setCfg({ prompt: e.target.value })}
          />
        </div>
      )}

      {node.type === 'agent' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-brief-${node.id}`}>
              {t('ui.bots.node-brief')}
            </label>
            <textarea
              id={`node-brief-${node.id}`}
              className={styles.textarea}
              value={strCfg(cfg, 'brief')}
              onChange={(e) => setCfg({ brief: e.target.value })}
            />
          </div>
          <label className={styles.label}>
            <input
              type="checkbox"
              checked={Boolean(cfg.worktree)}
              onChange={(e) => setCfg({ worktree: e.target.checked })}
            />{' '}
            {t('ui.bots.node-worktree')}
          </label>
        </>
      )}

      {node.type === 'connector_action' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-conn-${node.id}`}>
              {t('ui.bots.connector-id')}
            </label>
            <input
              id={`node-conn-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'connectionId')}
              onChange={(e) => setCfg({ connectionId: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-action-${node.id}`}>
              {t('ui.bots.action-name')}
            </label>
            <input
              id={`node-action-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'action', 'github.read')}
              onChange={(e) => setCfg({ action: e.target.value })}
            />
          </div>
        </>
      )}

      {node.type === 'parallel_map' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-items-${node.id}`}>
              itemsExpr
            </label>
            <input
              id={`node-items-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'itemsExpr', 'trigger.payload.items')}
              onChange={(e) => setCfg({ itemsExpr: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-conc-${node.id}`}>
              maxConcurrency
            </label>
            <input
              id={`node-conc-${node.id}`}
              type="number"
              min={1}
              max={16}
              className={styles.input}
              value={numCfg(cfg, 'maxConcurrency', 3)}
              onChange={(e) => setCfg({ maxConcurrency: Number(e.target.value) || 3 })}
            />
          </div>
        </>
      )}

      {node.type === 'evaluator_loop' && (
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-maxiter-${node.id}`}>
            maxIterations
          </label>
          <input
            id={`node-maxiter-${node.id}`}
            type="number"
            min={1}
            max={10}
            className={styles.input}
            value={numCfg(cfg, 'maxIterations', 3)}
            onChange={(e) => setCfg({ maxIterations: Number(e.target.value) || 3 })}
          />
        </div>
      )}

      {node.type === 'hitl_gate' && (
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-hitl-${node.id}`}>
            {t('ui.bots.approval-title')}
          </label>
          <input
            id={`node-hitl-${node.id}`}
            className={styles.input}
            value={strCfg(cfg, 'title')}
            onChange={(e) => setCfg({ title: e.target.value })}
          />
        </div>
      )}

      {node.type === 'transform' && (
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-tpl-${node.id}`}>
            {t('ui.bots.template-expr')}
          </label>
          <textarea
            id={`node-tpl-${node.id}`}
            className={styles.textarea}
            value={
              typeof cfg.template === 'string'
                ? cfg.template
                : JSON.stringify(cfg.template ?? '', null, 2)
            }
            onChange={(e) => setCfg({ template: e.target.value })}
          />
        </div>
      )}

      {node.type === 'ledger_op' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-lop-${node.id}`}>
              op
            </label>
            <select
              id={`node-lop-${node.id}`}
              className={styles.select}
              value={strCfg(cfg, 'op', 'upsert')}
              onChange={(e) => setCfg({ op: e.target.value })}
            >
              <option value="get">get</option>
              <option value="query">query</option>
              <option value="upsert">upsert</option>
              <option value="delete">delete</option>
            </select>
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-lkey-${node.id}`}>
              entityKey
            </label>
            <input
              id={`node-lkey-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'entityKey')}
              onChange={(e) => setCfg({ entityKey: e.target.value })}
            />
          </div>
        </>
      )}

      {node.type === 'blackboard_op' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-bid-${node.id}`}>
              boardId
            </label>
            <input
              id={`node-bid-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'boardId')}
              onChange={(e) => setCfg({ boardId: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-bop-${node.id}`}>
              op
            </label>
            <select
              id={`node-bop-${node.id}`}
              className={styles.select}
              value={strCfg(cfg, 'op', 'write')}
              onChange={(e) => setCfg({ op: e.target.value })}
            >
              <option value="read">read</option>
              <option value="write">write</option>
              <option value="claim">claim</option>
              <option value="release">release</option>
              <option value="query">query</option>
            </select>
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-bkey-${node.id}`}>
              key
            </label>
            <input
              id={`node-bkey-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'key')}
              onChange={(e) => setCfg({ key: e.target.value })}
            />
          </div>
        </>
      )}

      {node.type === 'emit_event' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-ev-${node.id}`}>
              eventName
            </label>
            <input
              id={`node-ev-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'eventName')}
              onChange={(e) => setCfg({ eventName: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-target-${node.id}`}>
              targetBotId
            </label>
            <input
              id={`node-target-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'targetBotId')}
              onChange={(e) => setCfg({ targetBotId: e.target.value })}
            />
          </div>
        </>
      )}

      <div className={styles.field}>
        <div className={styles.label}>{t('ui.bots.upstream-vars')}</div>
        <div className={styles.varChips}>
          {upstreamTokens.map((tok) => (
            <button
              key={tok}
              type="button"
              className={styles.varChip}
              onClick={() => appendVarToPrompt(tok)}
            >
              {tok}
            </button>
          ))}
        </div>
      </div>

      <button type="button" className={styles.deleteBtn} onClick={() => onDeleteNode(node.id)}>
        {t('ui.bots.delete-node')}
      </button>
    </aside>
  );
};
