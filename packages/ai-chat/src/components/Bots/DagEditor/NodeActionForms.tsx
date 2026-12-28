import { Input, Select, Switch, Textarea, t } from '@nomi-ai/ui';
import React from 'react';

import { useProjects } from '../../../services/projects';

import { isPlainObject, prettyJson, strCfg, type NodeFormSectionProps } from './nodeConfigHelpers';
import styles from './NodeInspector.module.css';
import { NodeJsonField } from './NodeJsonAndNumFields';

export const NodeActionForms: React.FC<NodeFormSectionProps> = ({
  node,
  cfg,
  setCfg,
  jsonDrafts,
  setJsonDrafts,
  setJsonErr,
  connectors = [],
  projects: projectsProp,
}) => {
  const storeProjects = useProjects();
  const projects = projectsProp ?? storeProjects;
  if (node.type === 'llm') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-model-${node.id}`}>
            {t('ui.bots.node-model')}
          </label>
          <Input
            size="sm"
            id={`node-model-${node.id}`}
            value={strCfg(cfg, 'model')}
            onChange={(e) => setCfg({ model: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-sys-${node.id}`}>
            {t('ui.bots.node-system')}
          </label>
          <Textarea
            id={`node-sys-${node.id}`}
            className={styles.monoArea}
            value={strCfg(cfg, 'system')}
            onChange={(e) => setCfg({ system: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-prompt-${node.id}`}>
            {t('ui.bots.node-prompt')}
          </label>
          <Textarea
            id={`node-prompt-${node.id}`}
            className={styles.monoArea}
            value={strCfg(cfg, 'prompt')}
            onChange={(e) => setCfg({ prompt: e.target.value })}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="llm_schema"
          label={t('ui.bots.node-schema-json')}
          rawVal={cfg.schema}
          fallbackJson="{}"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          onApply={(parsed) => setCfg({ schema: parsed })}
        />
      </>
    );
  }

  if (node.type === 'agent') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-driver-${node.id}`}>
            {t('ui.bots.node-driver')}
          </label>
          <Select
            size="sm"
            id={`node-driver-${node.id}`}
            aria-label={t('ui.bots.node-driver')}
            data-testid={`node-agent-driver-${node.id}`}
            value={strCfg(cfg, 'driver') || 'builtin'}
            onChange={(e) => {
              const v = e.target.value;
              setCfg({ driver: v === 'builtin' ? '' : v });
            }}
            options={(() => {
              const base = [
                { value: 'builtin', label: String(t('ui.bots.driver-builtin')) },
                { value: 'nomi', label: String(t('ui.bots.driver-nomi')) },
                { value: 'claude', label: 'Claude Code' },
                { value: 'codex', label: 'Codex' },
                { value: 'gemini', label: 'Gemini CLI' },
              ];
              const cur = strCfg(cfg, 'driver') || 'builtin';
              return base.some((o) => o.value === cur)
                ? base
                : [...base, { value: cur, label: cur }];
            })()}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-project-${node.id}`}>
            {t('ui.bots.node-project')}
          </label>
          <Select
            size="sm"
            id={`node-project-${node.id}`}
            aria-label={t('ui.bots.node-project')}
            data-testid={`node-agent-project-${node.id}`}
            value={strCfg(cfg, 'projectId')}
            onChange={(e) => setCfg({ projectId: e.target.value })}
            options={[
              { value: '', label: String(t('ui.bots.node-project-inherit')) },
              ...projects.map((p) => ({
                value: p.id,
                label: p.primary ? `${p.name} (${p.primary})` : p.name,
              })),
            ]}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-agentid-${node.id}`}>
            {t('ui.bots.node-agent-id')}
          </label>
          <Input
            size="sm"
            id={`node-agentid-${node.id}`}
            value={strCfg(cfg, 'agentId')}
            onChange={(e) => setCfg({ agentId: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-brief-${node.id}`}>
            {t('ui.bots.node-brief')}
          </label>
          <Textarea
            id={`node-brief-${node.id}`}
            className={styles.monoArea}
            value={strCfg(cfg, 'brief')}
            onChange={(e) => setCfg({ brief: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-cwd-${node.id}`}>
            {t('ui.bots.node-cwd')}
          </label>
          <Input
            size="sm"
            id={`node-cwd-${node.id}`}
            value={strCfg(cfg, 'cwd')}
            onChange={(e) => setCfg({ cwd: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-tools-${node.id}`}>
            {t('ui.bots.node-tools')}
          </label>
          <Input
            size="sm"
            id={`node-tools-${node.id}`}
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
        <div className={styles.field}>
          <Switch
            checked={cfg.worktree === true}
            onChange={(checked) => setCfg({ worktree: checked })}
            aria-label={t('ui.bots.node-worktree')}
            data-testid={`node-agent-worktree-${node.id}`}
          />
          <span className={styles.label}>{t('ui.bots.node-worktree')}</span>
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-allowed-paths-${node.id}`}>
            {t('ui.bots.node-allowed-paths')}
          </label>
          <Input
            size="sm"
            id={`node-allowed-paths-${node.id}`}
            value={Array.isArray(cfg.allowedPaths) ? cfg.allowedPaths.join(', ') : ''}
            placeholder="packages/ui, apps/desktop-go"
            onChange={(e) =>
              setCfg({
                allowedPaths: e.target.value
                  .split(',')
                  .map((s) => s.trim())
                  .filter(Boolean),
              })
            }
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-review-of-${node.id}`}>
            {t('ui.bots.node-review-of')}
          </label>
          <Input
            size="sm"
            id={`node-review-of-${node.id}`}
            value={Array.isArray(cfg.reviewOf) ? cfg.reviewOf.join(', ') : ''}
            placeholder="n_fe, n_be"
            onChange={(e) =>
              setCfg({
                reviewOf: e.target.value
                  .split(',')
                  .map((s) => s.trim())
                  .filter(Boolean),
              })
            }
          />
        </div>
      </>
    );
  }

  if (node.type === 'connector_action') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-conn-${node.id}`}>
            {t('ui.bots.connector-id')}
          </label>
          {connectors.length > 0 && (
            <Select
              size="sm"
              aria-label={t('ui.bots.node-select-connector')}
              value={
                connectors.some((c) => c.id === strCfg(cfg, 'connectionId'))
                  ? strCfg(cfg, 'connectionId')
                  : ''
              }
              onChange={(e) => {
                if (e.target.value) setCfg({ connectionId: e.target.value });
              }}
              options={[
                { value: '', label: String(t('ui.bots.node-select-connector')) },
                ...connectors.map((c) => ({
                  value: c.id,
                  label: `${c.name} (${c.provider})`,
                })),
              ]}
            />
          )}
          <Input
            size="sm"
            id={`node-conn-${node.id}`}
            value={strCfg(cfg, 'connectionId')}
            onChange={(e) => setCfg({ connectionId: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-action-${node.id}`}>
            {t('ui.bots.action-name')}
          </label>
          <Input
            size="sm"
            id={`node-action-${node.id}`}
            value={strCfg(cfg, 'action')}
            onChange={(e) => setCfg({ action: e.target.value })}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="conn_params"
          label={t('ui.bots.node-params-json')}
          rawVal={cfg.params ?? {}}
          fallbackJson="{}"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          onApply={(parsed) => setCfg({ params: parsed })}
        />
      </>
    );
  }

  if (node.type === 'transform') {
    const transformDraftKey = 'transform_template';
    const transformText =
      jsonDrafts[transformDraftKey] ??
      (typeof cfg.template === 'string' ? cfg.template : prettyJson(cfg.template ?? '', '""'));
    return (
      <div className={styles.field}>
        <label className={styles.label} htmlFor={`node-tpl-${node.id}`}>
          {t('ui.bots.template-expr')}
        </label>
        <Textarea
          id={`node-tpl-${node.id}`}
          className={styles.monoArea}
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
    );
  }

  return null;
};
