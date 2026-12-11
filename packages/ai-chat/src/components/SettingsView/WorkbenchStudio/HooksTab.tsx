import { Button, Icon, Input, Select, SettingsGroup, t } from '@nomi-ai/ui';
import { IconPlayerPlay, IconPlus } from '@tabler/icons-react';
import React, { useState, useSyncExternalStore } from 'react';

import {
  HOOK_EVENTS,
  deleteHookRule,
  dispatchHookDryRun,
  getHookRules,
  saveHookRule,
  subscribeHookRules,
  type HookDispatchTrace,
  type HookEventName,
  type HookRule,
} from '../../../services/hooks';
import { confirmDialog } from '../../ConfirmDialog';

import { HookRuleCard } from './HookRuleCard';
import styles from './WorkbenchStudioSection.module.css';

export const HooksTab: React.FC = () => {
  const rules = useSyncExternalStore(subscribeHookRules, getHookRules);
  const [drafts, setDrafts] = useState<Record<string, HookRule>>({});
  const [errorMsg, setErrorMsg] = useState('');
  const [testEvent, setTestEvent] = useState<HookEventName>('prompt:beforeBuild');
  const [testText, setTestText] = useState(() => t('ui.chat-settings.hook-dryrun-default-input'));
  const [trace, setTrace] = useState<HookDispatchTrace | null>(null);

  const currentRule = (r: HookRule): HookRule => drafts[r.id] ?? r;

  const patchRule = (id: string, base: HookRule, patch: Partial<HookRule>) => {
    setDrafts((prev) => ({
      ...prev,
      [id]: { ...(prev[id] ?? base), ...patch },
    }));
  };

  const handleSave = async (rule: HookRule) => {
    setErrorMsg('');
    try {
      await saveHookRule(rule);
      setDrafts((prev) => {
        const next = { ...prev };
        delete next[rule.id];
        return next;
      });
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleCreate = async () => {
    const suffix = Date.now().toString(36).slice(-4);
    await handleSave({
      id: `hook-${suffix}`,
      name: t('ui.chat-settings.hook-default-name', suffix),
      source: 'user',
      enabled: true,
      event: 'prompt:beforeBuild',
      runtime: 'declarative',
      priority: 50,
      timeoutMs: 3000,
      allowLoopback: false,
      action: 'prepend',
      value: '[HOOK] ',
      updatedAt: 0,
    });
  };

  const handleDelete = async (rule: HookRule) => {
    const ok = await confirmDialog({
      message: t('ui.chat-settings.hook-delete-confirm', rule.name),
      danger: true,
    });
    if (!ok) return;
    setErrorMsg('');
    try {
      await deleteHookRule(rule.id);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleDryRun = async () => {
    setErrorMsg('');
    try {
      const res = await dispatchHookDryRun(testEvent, { text: testText });
      setTrace(res);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  return (
    <div className={styles.root}>
      {errorMsg && <div className={styles.errorText}>{errorMsg}</div>}

      <SettingsGroup
        title={t('ui.chat-settings.hooks-rules-title')}
        description={t('ui.chat-settings.hooks-rules-desc')}
        actions={
          <Button
            size="sm"
            variant="secondary"
            onClick={() => void handleCreate()}
            data-testid="hook-add-btn"
          >
            <Icon icon={IconPlus} size={14} />
            {t('ui.chat-settings.hook-add')}
          </Button>
        }
      >
        <div className={styles.cardList}>
          {rules.length === 0 && (
            <div className={styles.cardSub}>{t('ui.chat-settings.hook-empty')}</div>
          )}
          {rules.map((raw) => (
            <HookRuleCard
              key={raw.id}
              raw={raw}
              rule={currentRule(raw)}
              onPatch={patchRule}
              onSave={(rule) => void handleSave(rule)}
              onDelete={(rule) => void handleDelete(rule)}
            />
          ))}
        </div>
      </SettingsGroup>

      <SettingsGroup
        title={t('ui.chat-settings.hook-dryrun-title')}
        description={t('ui.chat-settings.hook-dryrun-desc')}
        actions={
          <Button
            size="sm"
            variant="secondary"
            onClick={() => void handleDryRun()}
            data-testid="hook-dryrun-btn"
          >
            <Icon icon={IconPlayerPlay} size={14} />
            {t('ui.chat-settings.hook-dryrun-run')}
          </Button>
        }
      >
        <div className={styles.grid2}>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-event')}</span>
            <Select
              size="sm"
              value={testEvent}
              onChange={(e) => setTestEvent(e.target.value as HookEventName)}
              options={HOOK_EVENTS.map((ev) => ({ value: ev, label: ev }))}
            />
          </div>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-dryrun-input')}</span>
            <Input value={testText} onChange={(e) => setTestText(e.target.value)} />
          </div>
        </div>
        {trace && (
          <div className={styles.card} data-testid="hook-dryrun-trace">
            {trace.blocked && (
              <div className={styles.errorText}>
                {t('ui.chat-settings.hook-dryrun-blocked', trace.blockReason ?? '')}
              </div>
            )}
            <pre className={styles.codeArea}>{JSON.stringify(trace, null, 2)}</pre>
          </div>
        )}
      </SettingsGroup>
    </div>
  );
};
