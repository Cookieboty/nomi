import { Input, Select, Textarea, t } from '@nomi-ai/ui';
import React from 'react';

import { isPlainObject, strCfg, type NodeFormSectionProps } from './nodeConfigHelpers';
import styles from './NodeInspector.module.css';
import { NodeBoundedNumField, NodeJsonField } from './NodeJsonAndNumFields';

export const NodeFlowForms: React.FC<NodeFormSectionProps> = ({
  node,
  cfg,
  setCfg,
  jsonDrafts,
  setJsonDrafts,
  numDrafts,
  setNumDrafts,
  setJsonErr,
}) => {
  const genObj = isPlainObject(cfg.generator) ? cfg.generator : {};
  const evalObj = isPlainObject(cfg.evaluator) ? cfg.evaluator : {};

  if (node.type === 'trigger') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-tr-kind-${node.id}`}>
            {t('ui.bots.node-trigger-kind')}
          </label>
          <Select
            size="sm"
            id={`node-tr-kind-${node.id}`}
            value={strCfg(cfg, 'kind', 'manual')}
            onChange={(e) => setCfg({ kind: e.target.value })}
            options={[
              { value: 'manual', label: t('ui.bots.trigger-kind-manual') },
              { value: 'schedule', label: t('ui.bots.trigger-kind-schedule') },
              { value: 'filewatch', label: t('ui.bots.trigger-kind-filewatch') },
              { value: 'webhook', label: t('ui.bots.trigger-kind-webhook') },
              { value: 'github', label: t('ui.bots.trigger-kind-github') },
              { value: 'email', label: t('ui.bots.trigger-kind-email') },
              { value: 'blackboard_watch', label: t('ui.bots.trigger-kind-blackboard') },
              { value: 'bot_event', label: t('ui.bots.trigger-kind-bot-event') },
            ]}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="trigger_cfg"
          label={t('ui.bots.config-json')}
          rawVal={cfg.triggerConfig}
          fallbackJson="{}"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          onApply={(parsed) => setCfg({ triggerConfig: parsed })}
        />
      </>
    );
  }

  if (node.type === 'router') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-rmode-${node.id}`}>
            {t('ui.bots.node-router-mode')}
          </label>
          <Select
            size="sm"
            id={`node-rmode-${node.id}`}
            value={strCfg(cfg, 'mode', 'expr')}
            onChange={(e) => setCfg({ mode: e.target.value })}
            options={[
              { value: 'expr', label: t('ui.bots.router-mode-expr') },
              { value: 'llm', label: t('ui.bots.router-mode-llm') },
              { value: 'llm_or_expr', label: t('ui.bots.router-mode-hybrid') },
            ]}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-rdef-${node.id}`}>
            {t('ui.bots.node-router-default')}
          </label>
          <Input
            size="sm"
            id={`node-rdef-${node.id}`}
            value={strCfg(cfg, 'defaultPort', 'default')}
            onChange={(e) => setCfg({ defaultPort: e.target.value })}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="router_routes"
          label={t('ui.bots.node-router-routes')}
          rawVal={cfg.routes ?? []}
          fallbackJson="[]"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          requireObject={false}
          onApply={(parsed) => {
            if (!Array.isArray(parsed)) {
              setJsonErr(String(t('ui.bots.routes-array-required')));
              return;
            }
            setCfg({ routes: parsed });
          }}
        />
        {strCfg(cfg, 'mode', 'expr') !== 'expr' && (
          <div className={styles.field}>
            <label className={styles.label} htmlFor={`node-rprompt-${node.id}`}>
              {t('ui.bots.node-prompt')}
            </label>
            <Textarea
              id={`node-rprompt-${node.id}`}
              className={styles.monoArea}
              value={strCfg(cfg, 'prompt')}
              onChange={(e) => setCfg({ prompt: e.target.value })}
            />
          </div>
        )}
      </>
    );
  }

  if (node.type === 'parallel_map') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-items-${node.id}`}>
            {t('ui.bots.node-items-expr')}
          </label>
          <Input
            size="sm"
            id={`node-items-${node.id}`}
            value={strCfg(cfg, 'itemsExpr', 'trigger.payload.items')}
            onChange={(e) => setCfg({ itemsExpr: e.target.value })}
          />
        </div>
        <NodeBoundedNumField
          nodeId={node.id}
          cfg={cfg}
          setCfg={setCfg}
          fieldKey="maxConcurrency"
          label={t('ui.bots.node-max-concurrency')}
          fallback={3}
          min={1}
          max={16}
          numDrafts={numDrafts}
          setNumDrafts={setNumDrafts}
        />
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-subtype-${node.id}`}>
            {t('ui.bots.node-sub-type')}
          </label>
          <Select
            size="sm"
            id={`node-subtype-${node.id}`}
            value={strCfg(cfg, 'subNodeType', 'transform')}
            onChange={(e) => setCfg({ subNodeType: e.target.value })}
            options={[
              { value: 'transform', label: t('ui.bots.node-transform') },
              { value: 'llm', label: t('ui.bots.node-llm') },
              { value: 'agent', label: t('ui.bots.node-agent') },
              { value: 'connector_action', label: t('ui.bots.node-connector-action') },
            ]}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="pm_subcfg"
          label={t('ui.bots.node-sub-config')}
          rawVal={cfg.subConfig ?? {}}
          fallbackJson="{}"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          onApply={(parsed) => setCfg({ subConfig: parsed })}
        />
      </>
    );
  }

  if (node.type === 'evaluator_loop') {
    return (
      <>
        <NodeBoundedNumField
          nodeId={node.id}
          cfg={cfg}
          setCfg={setCfg}
          fieldKey="maxIterations"
          label={t('ui.bots.node-max-iterations')}
          fallback={3}
          min={1}
          max={10}
          numDrafts={numDrafts}
          setNumDrafts={setNumDrafts}
        />
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-gen-${node.id}`}>
            {t('ui.bots.node-prompt')}
          </label>
          <Textarea
            id={`node-gen-${node.id}`}
            className={styles.monoArea}
            value={typeof genObj.prompt === 'string' ? genObj.prompt : ''}
            onChange={(e) => setCfg({ generator: { ...genObj, prompt: e.target.value } })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-eval-${node.id}`}>
            {t('ui.bots.node-eval-prompt')}
          </label>
          <Textarea
            id={`node-eval-${node.id}`}
            className={styles.monoArea}
            value={typeof evalObj.prompt === 'string' ? evalObj.prompt : ''}
            onChange={(e) => setCfg({ evaluator: { ...evalObj, prompt: e.target.value } })}
          />
        </div>
      </>
    );
  }

  if (node.type === 'hitl_gate') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-hitl-${node.id}`}>
            {t('ui.bots.approval-title')}
          </label>
          <Input
            size="sm"
            id={`node-hitl-${node.id}`}
            value={strCfg(cfg, 'title')}
            onChange={(e) => setCfg({ title: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-hitl-sum-${node.id}`}>
            {t('ui.bots.node-approval-summary')}
          </label>
          <Textarea
            id={`node-hitl-sum-${node.id}`}
            className={styles.monoArea}
            value={strCfg(cfg, 'summary')}
            onChange={(e) => setCfg({ summary: e.target.value })}
          />
        </div>
      </>
    );
  }

  return null;
};
