import { t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useState } from 'react';

import styles from './NodeInspector.module.css';
import type { DAGNode, StepCheckpoint } from './types';

function strCfg(cfg: Record<string, unknown> | undefined, key: string, fallback = ''): string {
  const v = cfg?.[key];
  return typeof v === 'string' ? v : fallback;
}

function numCfg(cfg: Record<string, unknown> | undefined, key: string, fallback: number): number {
  const v = cfg?.[key];
  return typeof v === 'number' && !Number.isNaN(v) ? v : fallback;
}

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

function prettyJson(v: unknown, fallback = '{}'): string {
  if (v === undefined) return fallback;
  try {
    return JSON.stringify(v, null, 2);
  } catch {
    return fallback;
  }
}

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

  const appendVarToTarget = (token: string) => {
    switch (node.type) {
      case 'llm': {
        const prev = strCfg(cfg, 'prompt');
        setCfg({ prompt: prev ? `${prev} ${token}` : token });
        break;
      }
      case 'agent': {
        const prev = strCfg(cfg, 'brief');
        setCfg({ brief: prev ? `${prev} ${token}` : token });
        break;
      }
      case 'hitl_gate': {
        const prev = strCfg(cfg, 'summary');
        setCfg({ summary: prev ? `${prev} ${token}` : token });
        break;
      }
      case 'connector_action': {
        const curParams = isPlainObject(cfg.params) ? cfg.params : {};
        const prevNote = typeof curParams.note === 'string' ? curParams.note : '';
        clearJsonDraft('conn_params');
        setCfg({
          params: { ...curParams, note: prevNote ? `${prevNote} ${token}` : token },
        });
        break;
      }
      case 'transform': {
        if (typeof cfg.template === 'string' || cfg.template === undefined) {
          const prev = typeof cfg.template === 'string' ? cfg.template : '';
          clearJsonDraft('transform_template');
          setCfg({ template: prev ? `${prev} ${token}` : token });
        }
        break;
      }
      case 'evaluator_loop': {
        const gen = isPlainObject(cfg.generator) ? cfg.generator : {};
        const prev = typeof gen.prompt === 'string' ? gen.prompt : '';
        setCfg({ generator: { ...gen, prompt: prev ? `${prev} ${token}` : token } });
        break;
      }
      case 'ledger_op': {
        const prev = strCfg(cfg, 'title');
        setCfg({ title: prev ? `${prev} ${token}` : token });
        break;
      }
      case 'blackboard_op': {
        const prev = strCfg(cfg, 'key');
        setCfg({ key: prev ? `${prev}${token}` : token });
        break;
      }
      case 'emit_event': {
        const curPayload = isPlainObject(cfg.payload) ? cfg.payload : {};
        const prevData = typeof curPayload.data === 'string' ? curPayload.data : '';
        clearJsonDraft('emit_payload');
        setCfg({ payload: { ...curPayload, data: prevData ? `${prevData} ${token}` : token } });
        break;
      }
      case 'router': {
        if (strCfg(cfg, 'mode', 'expr') !== 'expr') {
          const prev = strCfg(cfg, 'prompt');
          setCfg({ prompt: prev ? `${prev} ${token}` : token });
        }
        break;
      }
      default:
        break;
    }
  };

  const renderJsonField = (
    fieldKey: string,
    label: string,
    rawVal: unknown,
    fallbackJson: string,
    onApply: (parsed: unknown) => void,
    requireObject = true,
  ) => {
    const draft = jsonDrafts[fieldKey] ?? prettyJson(rawVal, fallbackJson);
    return (
      <div className={styles.field}>
        <label className={styles.label} htmlFor={`node-${fieldKey}-${node.id}`}>
          {label}
        </label>
        <textarea
          id={`node-${fieldKey}-${node.id}`}
          className={styles.textarea}
          value={draft}
          onChange={(e) => {
            const nextText = e.target.value;
            setJsonDrafts((prev) => ({ ...prev, [fieldKey]: nextText }));
            try {
              const parsed = JSON.parse(nextText) as unknown;
              if (requireObject && !isPlainObject(parsed)) {
                setJsonErr(String(t('ui.bots.err-invalid-json-object')));
                return;
              }
              setJsonErr('');
              onApply(parsed);
            } catch (err) {
              setJsonErr(err instanceof Error ? err.message : String(err));
            }
          }}
        />
      </div>
    );
  };

  const renderBoundedNumField = (
    fieldKey: string,
    label: string,
    fallback: number,
    min: number,
    max: number,
  ) => {
    const val = numDrafts[fieldKey] ?? String(numCfg(cfg, fieldKey, fallback));
    return (
      <div className={styles.field}>
        <label className={styles.label} htmlFor={`node-${fieldKey}-${node.id}`}>
          {label}
        </label>
        <input
          id={`node-${fieldKey}-${node.id}`}
          type="number"
          min={min}
          max={max}
          className={styles.input}
          value={val}
          onChange={(e) => {
            const raw = e.target.value;
            setNumDrafts((prev) => ({ ...prev, [fieldKey]: raw }));
            const parsed = Number(raw);
            if (raw.trim() !== '' && Number.isFinite(parsed)) {
              const clamped = Math.max(min, Math.min(max, Math.round(parsed)));
              setCfg({ [fieldKey]: clamped });
            }
          }}
          onBlur={() => {
            const parsed = Number(val);
            const finalVal =
              val.trim() !== '' && Number.isFinite(parsed)
                ? Math.max(min, Math.min(max, Math.round(parsed)))
                : fallback;
            setNumDrafts((prev) => ({ ...prev, [fieldKey]: String(finalVal) }));
            setCfg({ [fieldKey]: finalVal });
          }}
        />
      </div>
    );
  };

  const genObj = isPlainObject(cfg.generator) ? cfg.generator : {};
  const evalObj = isPlainObject(cfg.evaluator) ? cfg.evaluator : {};
  const transformDraftKey = 'transform_template';
  const transformText =
    jsonDrafts[transformDraftKey] ??
    (typeof cfg.template === 'string' ? cfg.template : prettyJson(cfg.template ?? '', '""'));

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
        <input
          id={`node-label-${node.id}`}
          className={styles.input}
          value={node.label}
          onChange={(e) => onChangeNode({ ...node, label: e.target.value })}
        />
      </div>

      {node.type === 'trigger' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-tr-kind-${node.id}`}>
              {t('ui.bots.node-trigger-kind')}
            </label>
            <select
              id={`node-tr-kind-${node.id}`}
              className={styles.select}
              value={strCfg(cfg, 'kind', 'manual')}
              onChange={(e) => setCfg({ kind: e.target.value })}
            >
              <option value="manual">manual</option>
              <option value="schedule">schedule</option>
              <option value="filewatch">filewatch</option>
              <option value="webhook">webhook</option>
              <option value="github">github</option>
              <option value="email">email</option>
              <option value="blackboard_watch">blackboard_watch</option>
              <option value="bot_event">bot_event</option>
            </select>
          </div>
          {renderJsonField(
            'trigger_cfg',
            String(t('ui.bots.config-json')),
            cfg.triggerConfig,
            '{}',
            (parsed) => setCfg({ triggerConfig: parsed }),
          )}
        </>
      )}

      {node.type === 'router' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-rmode-${node.id}`}>
              {t('ui.bots.node-router-mode')}
            </label>
            <select
              id={`node-rmode-${node.id}`}
              className={styles.select}
              value={strCfg(cfg, 'mode', 'expr')}
              onChange={(e) => setCfg({ mode: e.target.value })}
            >
              <option value="expr">expr</option>
              <option value="llm">llm</option>
              <option value="llm_or_expr">llm_or_expr</option>
            </select>
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-rdef-${node.id}`}>
              {t('ui.bots.node-router-default')}
            </label>
            <input
              id={`node-rdef-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'defaultPort', 'default')}
              onChange={(e) => setCfg({ defaultPort: e.target.value })}
            />
          </div>
          {renderJsonField(
            'router_routes',
            String(t('ui.bots.node-router-routes')),
            cfg.routes ?? [],
            '[]',
            (parsed) => {
              if (!Array.isArray(parsed)) {
                setJsonErr(String(t('ui.bots.routes-array-required')));
                return;
              }
              setCfg({ routes: parsed });
            },
            false,
          )}
          {strCfg(cfg, 'mode', 'expr') !== 'expr' && (
            <div className={styles.field}>
              <label className={styles.label} htmlFor={`node-rprompt-${node.id}`}>
                {t('ui.bots.node-prompt')}
              </label>
              <textarea
                id={`node-rprompt-${node.id}`}
                className={styles.textarea}
                value={strCfg(cfg, 'prompt')}
                onChange={(e) => setCfg({ prompt: e.target.value })}
              />
            </div>
          )}
        </>
      )}

      {node.type === 'llm' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-model-${node.id}`}>
              {t('ui.bots.node-model')}
            </label>
            <input
              id={`node-model-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'model')}
              onChange={(e) => setCfg({ model: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-sys-${node.id}`}>
              {t('ui.bots.node-system')}
            </label>
            <textarea
              id={`node-sys-${node.id}`}
              className={styles.textarea}
              value={strCfg(cfg, 'system')}
              onChange={(e) => setCfg({ system: e.target.value })}
            />
          </div>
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
          {renderJsonField(
            'llm_schema',
            String(t('ui.bots.node-schema-json')),
            cfg.schema,
            '{}',
            (parsed) => setCfg({ schema: parsed }),
          )}
        </>
      )}

      {node.type === 'agent' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-agentid-${node.id}`}>
              {t('ui.bots.node-agent-id')}
            </label>
            <input
              id={`node-agentid-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'agentId')}
              onChange={(e) => setCfg({ agentId: e.target.value })}
            />
          </div>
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
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-cwd-${node.id}`}>
              {t('ui.bots.node-cwd')}
            </label>
            <input
              id={`node-cwd-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'cwd')}
              onChange={(e) => setCfg({ cwd: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-tools-${node.id}`}>
              {t('ui.bots.node-tools')}
            </label>
            <input
              id={`node-tools-${node.id}`}
              className={styles.input}
              value={Array.isArray(cfg.tools) ? cfg.tools.join(', ') : ''}
              onChange={(e) =>
                setCfg({
                  tools: e.target.value
                    .split(',')
                    .map((s) => s.trim())
                    .filter(Boolean),
                })
              }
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
          {renderJsonField(
            'conn_params',
            String(t('ui.bots.node-params-json')),
            cfg.params ?? {},
            '{}',
            (parsed) => setCfg({ params: parsed }),
          )}
        </>
      )}

      {node.type === 'parallel_map' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-items-${node.id}`}>
              {t('ui.bots.node-items-expr')}
            </label>
            <input
              id={`node-items-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'itemsExpr', 'trigger.payload.items')}
              onChange={(e) => setCfg({ itemsExpr: e.target.value })}
            />
          </div>
          {renderBoundedNumField(
            'maxConcurrency',
            String(t('ui.bots.node-max-concurrency')),
            3,
            1,
            16,
          )}
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-subtype-${node.id}`}>
              {t('ui.bots.node-sub-type')}
            </label>
            <select
              id={`node-subtype-${node.id}`}
              className={styles.select}
              value={strCfg(cfg, 'subNodeType', 'transform')}
              onChange={(e) => setCfg({ subNodeType: e.target.value })}
            >
              <option value="transform">transform</option>
              <option value="llm">llm</option>
              <option value="agent">agent</option>
              <option value="connector_action">connector_action</option>
            </select>
          </div>
          {renderJsonField(
            'pm_subcfg',
            String(t('ui.bots.node-sub-config')),
            cfg.subConfig ?? {},
            '{}',
            (parsed) => setCfg({ subConfig: parsed }),
          )}
        </>
      )}

      {node.type === 'evaluator_loop' && (
        <>
          {renderBoundedNumField(
            'maxIterations',
            String(t('ui.bots.node-max-iterations')),
            3,
            1,
            10,
          )}
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-gen-${node.id}`}>
              {t('ui.bots.node-prompt')}
            </label>
            <textarea
              id={`node-gen-${node.id}`}
              className={styles.textarea}
              value={typeof genObj.prompt === 'string' ? genObj.prompt : ''}
              onChange={(e) => setCfg({ generator: { ...genObj, prompt: e.target.value } })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-eval-${node.id}`}>
              {t('ui.bots.node-eval-prompt')}
            </label>
            <textarea
              id={`node-eval-${node.id}`}
              className={styles.textarea}
              value={typeof evalObj.prompt === 'string' ? evalObj.prompt : ''}
              onChange={(e) => setCfg({ evaluator: { ...evalObj, prompt: e.target.value } })}
            />
          </div>
        </>
      )}

      {node.type === 'hitl_gate' && (
        <>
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
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-hitl-sum-${node.id}`}>
              {t('ui.bots.node-approval-summary')}
            </label>
            <textarea
              id={`node-hitl-sum-${node.id}`}
              className={styles.textarea}
              value={strCfg(cfg, 'summary')}
              onChange={(e) => setCfg({ summary: e.target.value })}
            />
          </div>
        </>
      )}

      {node.type === 'transform' && (
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-tpl-${node.id}`}>
            {t('ui.bots.template-expr')}
          </label>
          <textarea
            id={`node-tpl-${node.id}`}
            className={styles.textarea}
            value={transformText}
            onChange={(e) => {
              const raw = e.target.value;
              setJsonDrafts((prev) => ({ ...prev, [transformDraftKey]: raw }));
              const wasStructured = isPlainObject(cfg.template) || Array.isArray(cfg.template);
              const trimmed = raw.trim();
              if (wasStructured || trimmed.startsWith('{') || trimmed.startsWith('[')) {
                try {
                  const parsed = JSON.parse(raw) as unknown;
                  setJsonErr('');
                  setCfg({ template: parsed });
                } catch (err) {
                  if (wasStructured) {
                    setJsonErr(err instanceof Error ? err.message : String(err));
                  } else {
                    setCfg({ template: raw });
                  }
                }
                return;
              }
              setJsonErr('');
              setCfg({ template: raw });
            }}
          />
        </div>
      )}

      {node.type === 'ledger_op' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-lop-${node.id}`}>
              {t('ui.bots.node-op')}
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
              {t('ui.bots.node-entity-key')}
            </label>
            <input
              id={`node-lkey-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'entityKey')}
              onChange={(e) => setCfg({ entityKey: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-lst-${node.id}`}>
              {t('ui.bots.ledger-status')}
            </label>
            <input
              id={`node-lst-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'status')}
              onChange={(e) => setCfg({ status: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-ltitle-${node.id}`}>
              {t('ui.bots.ledger-title')}
            </label>
            <input
              id={`node-ltitle-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'title')}
              onChange={(e) => setCfg({ title: e.target.value })}
            />
          </div>
          {renderJsonField(
            'ledger_data',
            String(t('ui.bots.ledger-data-json')),
            cfg.data ?? {},
            '{}',
            (parsed) => setCfg({ data: parsed }),
          )}
        </>
      )}

      {node.type === 'blackboard_op' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-bid-${node.id}`}>
              {t('ui.bots.node-board-id')}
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
              {t('ui.bots.node-op')}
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
              <option value="renew">renew</option>
              <option value="release">release</option>
              <option value="query">query</option>
            </select>
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-bkey-${node.id}`}>
              {t('ui.bots.node-entry-key')}
            </label>
            <input
              id={`node-bkey-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'key')}
              onChange={(e) => setCfg({ key: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-bkind-${node.id}`}>
              {t('ui.bots.node-entry-kind')}
            </label>
            <input
              id={`node-bkind-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'kind', 'finding')}
              onChange={(e) => setCfg({ kind: e.target.value })}
            />
          </div>
          {renderJsonField(
            'bb_val',
            String(t('ui.bots.node-value-json')),
            cfg.value ?? {},
            '{}',
            (parsed) => setCfg({ value: parsed }),
            false,
          )}
        </>
      )}

      {node.type === 'emit_event' && (
        <>
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-ev-${node.id}`}>
              {t('ui.bots.node-event-name')}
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
              {t('ui.bots.node-target-bot')}
            </label>
            <input
              id={`node-target-${node.id}`}
              className={styles.input}
              value={strCfg(cfg, 'targetBotId')}
              onChange={(e) => setCfg({ targetBotId: e.target.value })}
            />
          </div>
          {renderJsonField(
            'emit_payload',
            String(t('ui.bots.node-payload-json')),
            cfg.payload ?? {},
            '{}',
            (parsed) => setCfg({ payload: parsed }),
          )}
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
              onClick={() => appendVarToTarget(tok)}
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
