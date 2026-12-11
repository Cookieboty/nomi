import { Input, Select, t } from '@nomi-ai/ui';
import React from 'react';

import { strCfg, type NodeFormSectionProps } from './nodeConfigHelpers';
import styles from './NodeInspector.module.css';
import { NodeJsonField } from './NodeJsonAndNumFields';

export const NodeStateForms: React.FC<NodeFormSectionProps> = ({
  node,
  cfg,
  setCfg,
  jsonDrafts,
  setJsonDrafts,
  setJsonErr,
  boards = [],
  bots = [],
}) => {
  if (node.type === 'ledger_op') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-lop-${node.id}`}>
            {t('ui.bots.node-op')}
          </label>
          <Select
            size="sm"
            id={`node-lop-${node.id}`}
            value={strCfg(cfg, 'op', 'upsert')}
            onChange={(e) => setCfg({ op: e.target.value })}
            options={[
              { value: 'get', label: t('ui.bots.op-get') },
              { value: 'query', label: t('ui.bots.op-query') },
              { value: 'upsert', label: t('ui.bots.op-upsert') },
              { value: 'delete', label: t('ui.bots.op-delete') },
            ]}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-lkey-${node.id}`}>
            {t('ui.bots.node-entity-key')}
          </label>
          <Input
            size="sm"
            id={`node-lkey-${node.id}`}
            value={strCfg(cfg, 'entityKey')}
            onChange={(e) => setCfg({ entityKey: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-lst-${node.id}`}>
            {t('ui.bots.ledger-status')}
          </label>
          <Input
            size="sm"
            id={`node-lst-${node.id}`}
            value={strCfg(cfg, 'status')}
            onChange={(e) => setCfg({ status: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-ltitle-${node.id}`}>
            {t('ui.bots.ledger-title')}
          </label>
          <Input
            size="sm"
            id={`node-ltitle-${node.id}`}
            value={strCfg(cfg, 'title')}
            onChange={(e) => setCfg({ title: e.target.value })}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="ledger_data"
          label={t('ui.bots.ledger-data-json')}
          rawVal={cfg.data ?? {}}
          fallbackJson="{}"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          onApply={(parsed) => setCfg({ data: parsed })}
        />
      </>
    );
  }

  if (node.type === 'blackboard_op') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-bid-${node.id}`}>
            {t('ui.bots.node-board-id')}
          </label>
          {boards.length > 0 && (
            <Select
              size="sm"
              aria-label={t('ui.bots.node-select-board')}
              value={
                boards.some((b) => b.id === strCfg(cfg, 'boardId')) ? strCfg(cfg, 'boardId') : ''
              }
              onChange={(e) => {
                if (e.target.value) setCfg({ boardId: e.target.value });
              }}
              options={[
                { value: '', label: String(t('ui.bots.node-select-board')) },
                ...boards
                  .filter((b): b is typeof b & { id: string } => Boolean(b.id))
                  .map((b) => ({
                    value: b.id,
                    label: `${b.name} (${b.scope})`,
                  })),
              ]}
            />
          )}
          <Input
            size="sm"
            id={`node-bid-${node.id}`}
            value={strCfg(cfg, 'boardId')}
            onChange={(e) => setCfg({ boardId: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-bop-${node.id}`}>
            {t('ui.bots.node-op')}
          </label>
          <Select
            size="sm"
            id={`node-bop-${node.id}`}
            value={strCfg(cfg, 'op', 'write')}
            onChange={(e) => setCfg({ op: e.target.value })}
            options={[
              { value: 'read', label: t('ui.bots.bb-op-read') },
              { value: 'write', label: t('ui.bots.bb-op-write') },
              { value: 'claim', label: t('ui.bots.bb-op-claim') },
              { value: 'renew', label: t('ui.bots.bb-op-renew') },
              { value: 'release', label: t('ui.bots.bb-op-release') },
              { value: 'query', label: t('ui.bots.bb-op-query') },
            ]}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-bkey-${node.id}`}>
            {t('ui.bots.node-entry-key')}
          </label>
          <Input
            size="sm"
            id={`node-bkey-${node.id}`}
            value={strCfg(cfg, 'key')}
            onChange={(e) => setCfg({ key: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-bkind-${node.id}`}>
            {t('ui.bots.node-entry-kind')}
          </label>
          <Input
            size="sm"
            id={`node-bkind-${node.id}`}
            value={strCfg(cfg, 'kind', 'finding')}
            onChange={(e) => setCfg({ kind: e.target.value })}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="bb_val"
          label={t('ui.bots.node-value-json')}
          rawVal={cfg.value ?? {}}
          fallbackJson="{}"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          requireObject={false}
          onApply={(parsed) => setCfg({ value: parsed })}
        />
      </>
    );
  }

  if (node.type === 'emit_event') {
    return (
      <>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-ev-${node.id}`}>
            {t('ui.bots.node-event-name')}
          </label>
          <Input
            size="sm"
            id={`node-ev-${node.id}`}
            value={strCfg(cfg, 'eventName')}
            onChange={(e) => setCfg({ eventName: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <label className={styles.label} htmlFor={`node-target-${node.id}`}>
            {t('ui.bots.node-target-bot')}
          </label>
          {bots.length > 0 && (
            <Select
              size="sm"
              aria-label={t('ui.bots.node-select-bot')}
              value={
                bots.some((b) => b.id === strCfg(cfg, 'targetBotId'))
                  ? strCfg(cfg, 'targetBotId')
                  : ''
              }
              onChange={(e) => setCfg({ targetBotId: e.target.value })}
              options={[
                { value: '', label: String(t('ui.bots.node-select-bot')) },
                ...bots
                  .filter((b): b is typeof b & { id: string } => Boolean(b.id))
                  .map((b) => ({
                    value: b.id,
                    label: b.name,
                  })),
              ]}
            />
          )}
          <Input
            size="sm"
            id={`node-target-${node.id}`}
            value={strCfg(cfg, 'targetBotId')}
            onChange={(e) => setCfg({ targetBotId: e.target.value })}
          />
        </div>
        <NodeJsonField
          nodeId={node.id}
          fieldKey="emit_payload"
          label={t('ui.bots.node-payload-json')}
          rawVal={cfg.payload ?? {}}
          fallbackJson="{}"
          jsonDrafts={jsonDrafts}
          setJsonDrafts={setJsonDrafts}
          setJsonErr={setJsonErr}
          onApply={(parsed) => setCfg({ payload: parsed })}
        />
      </>
    );
  }

  return null;
};
