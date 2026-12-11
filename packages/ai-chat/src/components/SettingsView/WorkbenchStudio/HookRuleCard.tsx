import { Badge, Button, Icon, IconButton, Input, Select, SettingRow, Switch, t } from '@nomi-ai/ui';
import { IconCheck, IconTrash } from '@tabler/icons-react';
import React from 'react';

import {
  HOOK_EVENTS,
  type HookAction,
  type HookEventName,
  type HookRule,
  type HookRuntime,
} from '../../../services/hooks';

import styles from './WorkbenchStudioSection.module.css';

interface HookRuleCardProps {
  raw: HookRule;
  rule: HookRule;
  onPatch: (id: string, base: HookRule, patch: Partial<HookRule>) => void;
  onSave: (rule: HookRule) => void;
  onDelete: (raw: HookRule) => void;
}

export const HookRuleCard: React.FC<HookRuleCardProps> = ({
  raw,
  rule,
  onPatch,
  onSave,
  onDelete,
}) => {
  const isPlugin = raw.source.startsWith('plugin:');
  return (
    <div className={styles.card} data-testid={`hook-card-${rule.id}`}>
      <div className={styles.cardHeader}>
        <div className={styles.cardTitle}>
          <span>{rule.name}</span>
          <Badge tone="neutral">{rule.event}</Badge>
          <Badge tone="neutral">{rule.runtime}</Badge>
          {isPlugin && <Badge tone="accent">{raw.source}</Badge>}
        </div>
        <div className={styles.rowGroup}>
          <Switch
            checked={rule.enabled}
            onChange={(enabled) => onSave({ ...rule, enabled })}
            aria-label={rule.name}
          />
          {!isPlugin && (
            <>
              <Button size="sm" variant="secondary" onClick={() => onSave(rule)}>
                <Icon icon={IconCheck} size={14} />
                {t('ui.foundation.save')}
              </Button>
              <IconButton
                icon={<IconTrash size={14} />}
                label={t('ui.chat-settings.hook-delete-confirm', rule.name)}
                size="sm"
                onClick={() => onDelete(raw)}
              />
            </>
          )}
        </div>
      </div>

      <div className={styles.grid2}>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-name')}</span>
          <Input
            value={rule.name}
            disabled={isPlugin}
            onChange={(e) => onPatch(rule.id, raw, { name: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-priority')}</span>
          <Input
            type="number"
            value={String(rule.priority)}
            disabled={isPlugin}
            onChange={(e) => onPatch(rule.id, raw, { priority: Number(e.target.value) || 0 })}
          />
        </div>
      </div>

      <div className={styles.grid2}>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-event')}</span>
          <Select
            size="sm"
            value={rule.event}
            disabled={isPlugin}
            onChange={(e) => onPatch(rule.id, raw, { event: e.target.value as HookEventName })}
            options={HOOK_EVENTS.map((ev) => ({ value: ev, label: ev }))}
          />
        </div>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-runtime')}</span>
          <Select
            size="sm"
            value={rule.runtime}
            disabled={isPlugin}
            onChange={(e) => onPatch(rule.id, raw, { runtime: e.target.value as HookRuntime })}
            options={[
              { value: 'declarative', label: t('ui.chat-settings.hook-runtime-declarative') },
              { value: 'process', label: t('ui.chat-settings.hook-runtime-process') },
              { value: 'http', label: t('ui.chat-settings.hook-runtime-http') },
              { value: 'wasm', label: t('ui.chat-settings.hook-runtime-wasm') },
            ]}
          />
        </div>
      </div>

      {rule.runtime === 'declarative' && (
        <div className={styles.grid2}>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-action')}</span>
            <Select
              size="sm"
              value={rule.action ?? 'log'}
              disabled={isPlugin}
              onChange={(e) => onPatch(rule.id, raw, { action: e.target.value as HookAction })}
              options={[
                { value: 'prepend', label: t('ui.chat-settings.hook-action-prepend') },
                { value: 'append', label: t('ui.chat-settings.hook-action-append') },
                { value: 'replace', label: t('ui.chat-settings.hook-action-replace') },
                { value: 'block', label: t('ui.chat-settings.hook-action-block') },
                { value: 'log', label: t('ui.chat-settings.hook-action-log') },
              ]}
            />
          </div>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-pattern')}</span>
            <Input
              value={rule.pattern ?? ''}
              disabled={isPlugin}
              onChange={(e) => onPatch(rule.id, raw, { pattern: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-value')}</span>
            <Input
              value={rule.value ?? ''}
              disabled={isPlugin}
              onChange={(e) => onPatch(rule.id, raw, { value: e.target.value })}
            />
          </div>
        </div>
      )}

      {rule.runtime === 'process' && (
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-command')}</span>
          <Input
            value={rule.command ?? ''}
            disabled={isPlugin}
            onChange={(e) => onPatch(rule.id, raw, { command: e.target.value })}
          />
        </div>
      )}

      {rule.runtime === 'http' && (
        <>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-endpoint')}</span>
            <Input
              value={rule.endpoint ?? ''}
              disabled={isPlugin}
              onChange={(e) => onPatch(rule.id, raw, { endpoint: e.target.value })}
            />
          </div>
          <SettingRow title={t('ui.chat-settings.hook-allow-loopback')}>
            <Switch
              checked={rule.allowLoopback}
              disabled={isPlugin}
              onChange={(allowLoopback) => onPatch(rule.id, raw, { allowLoopback })}
              aria-label={t('ui.chat-settings.hook-allow-loopback')}
            />
          </SettingRow>
        </>
      )}

      {rule.runtime === 'wasm' && (
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-wasm-entry')}</span>
          <Input
            value={rule.wasmEntry ?? ''}
            disabled={isPlugin}
            onChange={(e) => onPatch(rule.id, raw, { wasmEntry: e.target.value })}
          />
        </div>
      )}
    </div>
  );
};
