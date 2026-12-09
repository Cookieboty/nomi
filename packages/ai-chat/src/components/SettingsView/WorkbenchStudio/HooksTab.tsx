import {
  Badge,
  Button,
  Icon,
  IconButton,
  Input,
  Select,
  SettingRow,
  SettingsGroup,
  Switch,
  t,
} from '@nomi-ai/ui';
import { IconCheck, IconPlayerPlay, IconPlus, IconTrash } from '@tabler/icons-react';
import React, { useState, useSyncExternalStore } from 'react';

import {
  HOOK_EVENTS,
  deleteHookRule,
  dispatchHookDryRun,
  getHookRules,
  saveHookRule,
  subscribeHookRules,
  type HookAction,
  type HookDispatchTrace,
  type HookEventName,
  type HookRule,
  type HookRuntime,
} from '../../../services/hooks';
import { confirmDialog } from '../../ConfirmDialog';

import styles from './WorkbenchStudioSection.module.css';

export const HooksTab: React.FC = () => {
  const rules = useSyncExternalStore(subscribeHookRules, getHookRules);
  const [drafts, setDrafts] = useState<Record<string, HookRule>>({});
  const [errorMsg, setErrorMsg] = useState('');
  const [testEvent, setTestEvent] = useState<HookEventName>('prompt:beforeBuild');
  const [testText, setTestText] = useState('hello world');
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
      name: `Hook ${suffix}`,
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
          {rules.map((raw) => {
            const rule = currentRule(raw);
            const isPlugin = raw.source.startsWith('plugin:');
            return (
              <div key={rule.id} className={styles.card} data-testid={`hook-card-${rule.id}`}>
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
                      onChange={(enabled) => void handleSave({ ...rule, enabled })}
                      aria-label={rule.name}
                    />
                    {!isPlugin && (
                      <>
                        <Button size="sm" variant="secondary" onClick={() => void handleSave(rule)}>
                          <Icon icon={IconCheck} size={14} />
                          {t('ui.chat-settings.agent-save-action')}
                        </Button>
                        <IconButton
                          icon={<IconTrash size={14} />}
                          label={t('ui.chat-settings.hook-delete-confirm', rule.name)}
                          size="sm"
                          onClick={() => void handleDelete(raw)}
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
                      onChange={(e) => patchRule(rule.id, raw, { name: e.target.value })}
                    />
                  </div>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-priority')}</span>
                    <Input
                      type="number"
                      value={String(rule.priority)}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchRule(rule.id, raw, { priority: Number(e.target.value) || 0 })
                      }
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
                      onChange={(e) =>
                        patchRule(rule.id, raw, { event: e.target.value as HookEventName })
                      }
                      options={HOOK_EVENTS.map((ev) => ({ value: ev, label: ev }))}
                    />
                  </div>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-runtime')}</span>
                    <Select
                      size="sm"
                      value={rule.runtime}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchRule(rule.id, raw, { runtime: e.target.value as HookRuntime })
                      }
                      options={[
                        { value: 'declarative', label: 'Declarative' },
                        { value: 'process', label: 'Subprocess' },
                        { value: 'http', label: 'HTTP Webhook' },
                        { value: 'wasm', label: 'WebAssembly' },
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
                        onChange={(e) =>
                          patchRule(rule.id, raw, { action: e.target.value as HookAction })
                        }
                        options={[
                          { value: 'prepend', label: 'Prepend' },
                          { value: 'append', label: 'Append' },
                          { value: 'replace', label: 'Replace' },
                          { value: 'block', label: 'Block' },
                          { value: 'log', label: 'Log' },
                        ]}
                      />
                    </div>
                    <div className={styles.field}>
                      <span className={styles.fieldLabel}>
                        {t('ui.chat-settings.hook-pattern')}
                      </span>
                      <Input
                        value={rule.pattern ?? ''}
                        disabled={isPlugin}
                        onChange={(e) => patchRule(rule.id, raw, { pattern: e.target.value })}
                      />
                    </div>
                    <div className={styles.field}>
                      <span className={styles.fieldLabel}>{t('ui.chat-settings.hook-value')}</span>
                      <Input
                        value={rule.value ?? ''}
                        disabled={isPlugin}
                        onChange={(e) => patchRule(rule.id, raw, { value: e.target.value })}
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
                      onChange={(e) => patchRule(rule.id, raw, { command: e.target.value })}
                    />
                  </div>
                )}

                {rule.runtime === 'http' && (
                  <>
                    <div className={styles.field}>
                      <span className={styles.fieldLabel}>
                        {t('ui.chat-settings.hook-endpoint')}
                      </span>
                      <Input
                        value={rule.endpoint ?? ''}
                        disabled={isPlugin}
                        onChange={(e) => patchRule(rule.id, raw, { endpoint: e.target.value })}
                      />
                    </div>
                    <SettingRow title={t('ui.chat-settings.ext-agent-allow-loopback')}>
                      <Switch
                        checked={rule.allowLoopback}
                        disabled={isPlugin}
                        onChange={(allowLoopback) => patchRule(rule.id, raw, { allowLoopback })}
                        aria-label={t('ui.chat-settings.ext-agent-allow-loopback')}
                      />
                    </SettingRow>
                  </>
                )}

                {rule.runtime === 'wasm' && (
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>
                      {t('ui.chat-settings.hook-wasm-entry')}
                    </span>
                    <Input
                      value={rule.wasmEntry ?? ''}
                      disabled={isPlugin}
                      onChange={(e) => patchRule(rule.id, raw, { wasmEntry: e.target.value })}
                    />
                  </div>
                )}
              </div>
            );
          })}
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
