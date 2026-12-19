import {
  Badge,
  Button,
  FormField,
  Icon,
  IconButton,
  Input,
  Notice,
  NumberField,
  Select,
  SettingsGroup,
  Switch,
  Textarea,
  t,
  useLocale,
  usePresence,
} from '@nomi-ai/ui';
import {
  IconChevronRight,
  IconDeviceFloppy,
  IconGitFork,
  IconHistory,
  IconInbox,
  IconLayoutGrid,
  IconPlayerPlay,
  IconPlugConnected,
  IconTable,
  IconTrash,
  IconX,
} from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import { api, hasTransport } from '../../services/api';
import { useProjects } from '../../services/projects';
import { confirmDialog } from '../ConfirmDialog';

import { BotAvatarPicker } from './BotAvatarPicker';
import { EXTERNAL_TRIGGER_KINDS, type BotTab } from './botDefaults';
import { BotIntervalSelect } from './BotIntervalSelect';
import styles from './Bots.module.css';
import { dailyTime, withDailyTime } from './botSchedule';
import type { BotSpec, ConnectorConfig } from './DagEditor/types';

const personalTools = [
  ['ui.bots.grant-office', ['office_create']],
  ['ui.bots.grant-kb', ['kb_search']],
  ['ui.bots.grant-memory', ['memory_search']],
  [
    'ui.bots.grant-reminders',
    ['reminder_list', 'reminder_create', 'reminder_snooze', 'reminder_cancel'],
  ],
  [
    'ui.bots.grant-browser',
    ['browser_open', 'browser_read', 'browser_click', 'browser_type', 'browser_close'],
  ],
] as const;

const TRIGGER_LABEL_KEYS: Record<string, string> = {
  manual: 'ui.bots.trigger-kind-manual',
  schedule: 'ui.bots.trigger-kind-schedule',
  filewatch: 'ui.bots.trigger-kind-filewatch',
  webhook: 'ui.bots.trigger-kind-webhook',
  github: 'ui.bots.trigger-kind-github',
  email: 'ui.bots.trigger-kind-email',
  blackboard: 'ui.bots.trigger-kind-blackboard',
  bot_event: 'ui.bots.trigger-kind-bot-event',
};

interface BotSettingsDrawerProps {
  open: boolean;
  draftBot: BotSpec;
  connectors: ConnectorConfig[];
  displayedEnabled: boolean;
  dirty: boolean;
  botTab: BotTab;
  busy: boolean;
  runsCount: number;
  ledgerCount: number;
  dlqCount: number;
  enableError?: string;
  onClearEnableError?: () => void;
  onClose: () => void;
  onUpdateDraft: (updater: (prev: BotSpec) => BotSpec) => void;
  onToggleEnabled: (enabled: boolean) => void;
  onSave: () => void;
  onTestRun: () => void;
  onSelectTab: (tab: BotTab) => void;
  onBackToHub: () => void;
  onOpenConnectors: () => void;
  onDeleteBot: (botId: string) => Promise<void>;
}

export const BotSettingsDrawer: React.FC<BotSettingsDrawerProps> = ({
  open,
  draftBot,
  connectors,
  displayedEnabled,
  dirty,
  botTab,
  busy,
  runsCount,
  ledgerCount,
  dlqCount,
  enableError,
  onClearEnableError,
  onClose,
  onUpdateDraft,
  onToggleEnabled,
  onSave,
  onTestRun,
  onSelectTab,
  onBackToHub,
  onOpenConnectors,
  onDeleteBot,
}) => {
  useLocale();
  const projects = useProjects();
  const selectedProject = projects.find((p) => p.id === (draftBot.capabilities.projectId ?? ''));
  const { value: visible, closing } = usePresence(open);
  const [sandboxSupported, setSandboxSupported] = useState(false);

  useEffect(() => {
    if (!open || !hasTransport() || !api.computer?.state) return;
    let alive = true;
    void api.computer
      .state({})
      .then((st) => {
        if (!alive) return;
        setSandboxSupported(Boolean(st.isolation?.supported || st.sandboxSupported));
      })
      .catch(() => {
        if (alive) setSandboxSupported(false);
      });
    return () => {
      alive = false;
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [open, onClose]);

  if (!visible) return null;

  const navigateTab = (tab: BotTab) => {
    onClose();
    onSelectTab(tab);
  };

  const handleToggleTrigger = (idx: number, enabled: boolean) => {
    onClearEnableError?.();
    onUpdateDraft((prev) => ({
      ...prev,
      triggers: prev.triggers.map((tr, i) => (i === idx ? { ...tr, enabled } : tr)),
    }));
  };

  const handleBindConnector = (idx: number, connectorId: string) => {
    onClearEnableError?.();
    onUpdateDraft((prev) => {
      const nextTriggers = prev.triggers.map((tr, i) => {
        if (i !== idx) return tr;
        const nextCfg = { ...(tr.config ?? {}) };
        if (connectorId) nextCfg.connectorId = connectorId;
        else delete nextCfg.connectorId;
        return { ...tr, config: nextCfg };
      });
      const existingConns = prev.capabilities.connections ?? [];
      const hasConn = connectorId && existingConns.some((c) => c.connectionId === connectorId);
      const nextConns =
        connectorId && !hasConn
          ? [
              ...existingConns,
              { connectionId: connectorId, capabilities: ['read'], resources: ['*'] },
            ]
          : existingConns;
      return {
        ...prev,
        triggers: nextTriggers,
        capabilities: {
          ...prev.capabilities,
          connections: nextConns,
        },
      };
    });
  };

  return (
    <div
      className={styles.drawerBackdrop}
      role="presentation"
      onClick={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        className={`${styles.drawerPanel} cd-motion-slide-right`}
        data-closing={closing || undefined}
        role="dialog"
        aria-modal="true"
        aria-label={t('ui.bots.bot-settings')}
        data-testid="bot-details-drawer"
      >
        <div className={styles.drawerHeader}>
          <div className={styles.row}>
            <strong>{t('ui.bots.bot-settings')}</strong>
            {dirty && <Badge tone="warning">{t('ui.session-workspace.unsaved')}</Badge>}
          </div>
          <IconButton
            size="sm"
            variant="ghost"
            label={t('ui.providers-schedule.close')}
            icon={<Icon icon={IconX} size={16} />}
            onClick={onClose}
          />
        </div>

        <div className={styles.drawerBody}>
          <div className={styles.detailHeroCard}>
            <BotAvatarPicker
              size="md"
              seed={draftBot.id || draftBot.name}
              value={draftBot.icon}
              onChange={(icon) => onUpdateDraft((prev) => ({ ...prev, icon }))}
            />
            <div className={styles.detailHeroMeta}>
              <div className={styles.detailHeroName}>{draftBot.name}</div>
              <div className={styles.muted}>
                {t('ui.bots.nodes-count', draftBot.playbook.nodes.length)}
              </div>
            </div>
            <Switch
              checked={displayedEnabled}
              aria-label={t('ui.bots.bot-enabled')}
              onChange={onToggleEnabled}
            />
          </div>

          {enableError && (
            <Notice tone="warning" data-testid="bot-details-enable-error">
              {enableError}
            </Notice>
          )}

          <SettingsGroup title={t('ui.bots.details-quick-entries')}>
            <div className={styles.detailNavList}>
              <button
                type="button"
                className={styles.detailNavRow}
                data-active={botTab === 'dag' || undefined}
                data-testid="bot-detail-open-dag"
                onClick={() => navigateTab('dag')}
              >
                <Icon icon={IconGitFork} size={16} className={styles.detailNavIcon} />
                <span className={styles.detailNavLabel}>{t('ui.bots.tab-dag')}</span>
                <span className={styles.muted}>
                  {t('ui.bots.nodes-count', draftBot.playbook.nodes.length)}
                </span>
                <Icon icon={IconChevronRight} size={14} className={styles.detailNavChevron} />
              </button>

              <button
                type="button"
                className={styles.detailNavRow}
                data-active={botTab === 'runs' || undefined}
                data-testid="bot-detail-open-runs"
                onClick={() => navigateTab('runs')}
              >
                <Icon icon={IconHistory} size={16} className={styles.detailNavIcon} />
                <span className={styles.detailNavLabel}>{t('ui.bots.tab-runs')}</span>
                <span className={styles.muted}>{runsCount}</span>
                <Icon icon={IconChevronRight} size={14} className={styles.detailNavChevron} />
              </button>

              <button
                type="button"
                className={styles.detailNavRow}
                data-active={botTab === 'ledger' || undefined}
                data-testid="bot-detail-open-ledger"
                onClick={() => navigateTab('ledger')}
              >
                <Icon icon={IconTable} size={16} className={styles.detailNavIcon} />
                <span className={styles.detailNavLabel}>{t('ui.bots.tab-ledger')}</span>
                <span className={styles.muted}>{ledgerCount}</span>
                <Icon icon={IconChevronRight} size={14} className={styles.detailNavChevron} />
              </button>

              <button
                type="button"
                className={styles.detailNavRow}
                data-active={botTab === 'dlq' || undefined}
                data-testid="bot-detail-open-dlq"
                onClick={() => navigateTab('dlq')}
              >
                <Icon icon={IconInbox} size={16} className={styles.detailNavIcon} />
                <span className={styles.detailNavLabel}>{t('ui.bots.tab-dlq')}</span>
                {dlqCount > 0 ? (
                  <Badge tone="warning">{dlqCount}</Badge>
                ) : (
                  <span className={styles.muted}>{dlqCount}</span>
                )}
                <Icon icon={IconChevronRight} size={14} className={styles.detailNavChevron} />
              </button>

              <button
                type="button"
                className={styles.detailNavRow}
                data-testid="bot-detail-back-hub"
                onClick={() => {
                  onClose();
                  onBackToHub();
                }}
              >
                <Icon icon={IconLayoutGrid} size={16} className={styles.detailNavIcon} />
                <span className={styles.detailNavLabel}>{t('ui.bots.back-to-hub')}</span>
                <Icon icon={IconChevronRight} size={14} className={styles.detailNavChevron} />
              </button>
            </div>
          </SettingsGroup>

          <SettingsGroup title={t('ui.bots.settings-group-basic')}>
            <div className={styles.modalStack}>
              <FormField label={t('ui.bots.bot-name')}>
                <Input
                  size="sm"
                  data-testid="bot-details-name-input"
                  value={draftBot.name}
                  onChange={(e) => onUpdateDraft((prev) => ({ ...prev, name: e.target.value }))}
                />
              </FormField>
              <FormField label={t('ui.bots.bot-description')}>
                <Textarea
                  className={styles.monoArea}
                  value={draftBot.description ?? ''}
                  onChange={(e) =>
                    onUpdateDraft((prev) => ({ ...prev, description: e.target.value }))
                  }
                />
              </FormField>
            </div>
          </SettingsGroup>

          <SettingsGroup title={t('ui.bots.settings-group-project')}>
            <div className={styles.modalStack}>
              <FormField label={t('ui.bots.project-scope-label')}>
                <Select
                  size="sm"
                  aria-label={t('ui.bots.project-scope-label')}
                  data-testid="bot-details-project-select"
                  value={draftBot.capabilities.projectId ?? ''}
                  onChange={(e) => {
                    const nextProjectId = e.target.value;
                    onUpdateDraft((prev) => {
                      const nextCaps = { ...prev.capabilities };
                      if (nextProjectId) nextCaps.projectId = nextProjectId;
                      else delete nextCaps.projectId;
                      return { ...prev, capabilities: nextCaps };
                    });
                  }}
                  options={[
                    { value: '', label: String(t('ui.bots.project-auto-discover')) },
                    ...projects.map((p) => ({
                      value: p.id,
                      label: `${p.name} (${p.primary})`,
                    })),
                  ]}
                />
              </FormField>
              <span className={styles.muted} data-testid="bot-details-project-hint">
                {selectedProject
                  ? selectedProject.primary
                  : projects.length > 0
                    ? t('ui.bots.project-auto-hint', projects.length)
                    : t('ui.bots.create-no-projects')}
              </span>
            </div>
          </SettingsGroup>

          <SettingsGroup title={t('ui.bots.grant-title')}>
            <div className={styles.modalStack}>
              <div className={styles.triggerRowHead}>
                <span>{t('ui.bots.grant-project-ops')}</span>
                <Switch
                  aria-label={t('ui.bots.grant-project-ops')}
                  data-testid="bot-grant-project-ops"
                  checked={draftBot.capabilities.projectOps !== false}
                  onChange={(checked) =>
                    onUpdateDraft((prev) => ({
                      ...prev,
                      capabilities: { ...prev.capabilities, projectOps: checked },
                    }))
                  }
                />
              </div>
              <div className={styles.triggerRowHead}>
                <span>{t('ui.bots.grant-delegation')}</span>
                <Switch
                  aria-label={t('ui.bots.grant-delegation')}
                  data-testid="bot-grant-delegation"
                  checked={draftBot.capabilities.delegation !== false}
                  onChange={(checked) =>
                    onUpdateDraft((prev) => ({
                      ...prev,
                      capabilities: { ...prev.capabilities, delegation: checked },
                    }))
                  }
                />
              </div>
              <div className={styles.triggerRowHead}>
                <span>{t('ui.bots.grant-computer-ax')}</span>
                <Switch
                  aria-label={t('ui.bots.grant-computer-ax')}
                  data-testid="bot-grant-computer-ax"
                  checked={Boolean(draftBot.capabilities.computer?.allowAx)}
                  onChange={(checked) =>
                    onUpdateDraft((prev) => ({
                      ...prev,
                      capabilities: {
                        ...prev.capabilities,
                        computer: { ...(prev.capabilities.computer ?? {}), allowAx: checked },
                      },
                    }))
                  }
                />
              </div>
              <div className={styles.triggerRowHead}>
                <span>{t('ui.bots.grant-computer-pointer')}</span>
                <Switch
                  aria-label={t('ui.bots.grant-computer-pointer')}
                  data-testid="bot-grant-computer-pointer"
                  checked={Boolean(draftBot.capabilities.computer?.allowPointer)}
                  onChange={(checked) =>
                    onUpdateDraft((prev) => ({
                      ...prev,
                      capabilities: {
                        ...prev.capabilities,
                        computer: { ...(prev.capabilities.computer ?? {}), allowPointer: checked },
                      },
                    }))
                  }
                />
              </div>
              {(draftBot.capabilities.computer?.allowAx ||
                draftBot.capabilities.computer?.allowPointer) &&
                (() => {
                  const hasUnattendedTrigger = draftBot.triggers.some(
                    (tr) => tr.enabled && tr.kind !== 'manual',
                  );
                  const requireIso = Boolean(draftBot.capabilities.computer?.requireIsolation);
                  if (sandboxSupported || requireIso) {
                    return (
                      <>
                        <div className={styles.triggerRowHead}>
                          <span>{t('ui.bots.grant-computer-isolation')}</span>
                          <Switch
                            aria-label={t('ui.bots.grant-computer-isolation')}
                            data-testid="bot-grant-computer-isolation"
                            checked={requireIso}
                            onChange={(checked) =>
                              onUpdateDraft((prev) => ({
                                ...prev,
                                capabilities: {
                                  ...prev.capabilities,
                                  computer: {
                                    ...(prev.capabilities.computer ?? {}),
                                    requireIsolation: checked,
                                  },
                                },
                              }))
                            }
                          />
                        </div>
                        {hasUnattendedTrigger && !requireIso && (
                          <Notice tone="warning" data-testid="bot-computer-isolation-hint">
                            {t('ui.bots.computer-schedule-needs-sandbox')}
                          </Notice>
                        )}
                      </>
                    );
                  }
                  if (hasUnattendedTrigger) {
                    return (
                      <span className={styles.muted} data-testid="bot-computer-isolation-hint">
                        {t('ui.bots.computer-isolation-unsupported')}
                      </span>
                    );
                  }
                  return null;
                })()}
              {personalTools.map(([label, names]) => (
                <div className={styles.triggerRowHead} key={label}>
                  <span>{t(label)}</span>
                  <Switch
                    aria-label={t(label)}
                    checked={names.every((name) =>
                      draftBot.capabilities.allowedTools?.includes(name),
                    )}
                    onChange={(checked) =>
                      onUpdateDraft((prev) => {
                        const tools = new Set(prev.capabilities.allowedTools);
                        for (const name of names) {
                          if (checked) tools.add(name);
                          else tools.delete(name);
                        }
                        return {
                          ...prev,
                          capabilities: { ...prev.capabilities, allowedTools: [...tools] },
                        };
                      })
                    }
                  />
                </div>
              ))}
              <span className={styles.muted}>{t('ui.bots.grant-hint')}</span>
            </div>
          </SettingsGroup>

          <SettingsGroup title={t('ui.bots.triggers-config')}>
            <FormField label={t('ui.bots.schedule-page')}>
              <Input
                size="sm"
                value={draftBot.capabilities.scheduledPage ?? ''}
                maxLength={2000}
                placeholder="https://example.com/news"
                onChange={(e) => {
                  const scheduledPage = e.target.value;
                  onUpdateDraft((prev) => ({
                    ...prev,
                    capabilities: { ...prev.capabilities, scheduledPage },
                  }));
                }}
                onBlur={(e) => {
                  const trimmed = e.target.value.trim();
                  if (trimmed === (draftBot.capabilities.scheduledPage ?? '')) return;
                  onUpdateDraft((prev) => ({
                    ...prev,
                    capabilities: { ...prev.capabilities, scheduledPage: trimmed },
                  }));
                }}
              />
            </FormField>
            <span className={styles.muted}>{t('ui.bots.schedule-page-help')}</span>
            {draftBot.triggers.length === 0 ? (
              <div className={styles.row}>
                <Badge tone="neutral">{t('ui.bots.trigger-kind-manual')}</Badge>
              </div>
            ) : (
              <div className={styles.triggerCardList}>
                {draftBot.triggers.map((tr, idx) => {
                  const needsConn = EXTERNAL_TRIGGER_KINDS.has(tr.kind);
                  const currentConnId =
                    typeof tr.config?.connectorId === 'string' ? tr.config.connectorId : '';
                  const matchingConnectors = needsConn
                    ? connectors.filter((c) => c.provider === tr.kind)
                    : [];
                  const missingBinding = tr.enabled && needsConn && !currentConnId.trim();
                  const time = dailyTime(tr);
                  const kindLabelKey = TRIGGER_LABEL_KEYS[tr.kind];
                  const kindLabel = kindLabelKey ? t(kindLabelKey) : tr.kind;
                  const trigKey = tr.id || `${tr.kind}-${idx}`;

                  return (
                    <div
                      key={trigKey}
                      className={styles.triggerRowCard}
                      data-warning={missingBinding || undefined}
                    >
                      <div className={styles.triggerRowHead}>
                        <div className={styles.row}>
                          <strong className={styles.triggerKindTitle}>{kindLabel}</strong>
                          {tr.id && <span className={styles.muted}>{tr.id}</span>}
                        </div>
                        <Switch
                          checked={tr.enabled}
                          aria-label={`${t('ui.bots.trigger-toggle')} ${kindLabel}`}
                          data-testid={`trigger-toggle-${tr.id || tr.kind}`}
                          onChange={(checked) => handleToggleTrigger(idx, checked)}
                        />
                      </div>

                      {time && Boolean(tr.config?.cron) && (
                        <FormField label={t('ui.bots.workflow-time')}>
                          <Input
                            type="time"
                            size="sm"
                            value={time}
                            aria-label={t('ui.bots.workflow-time')}
                            onChange={(event) => {
                              const value = event.target.value;
                              if (value)
                                onUpdateDraft((prev) => ({
                                  ...prev,
                                  triggers: prev.triggers.map((trigger, i) =>
                                    i === idx ? withDailyTime(trigger, value) : trigger,
                                  ),
                                }));
                            }}
                          />
                        </FormField>
                      )}
                      {tr.kind === 'schedule' &&
                        !tr.config?.cron &&
                        !tr.config?.intervalMs &&
                        typeof tr.config?.everyMinutes === 'number' &&
                        [15, 60, 360, 1440].includes(tr.config.everyMinutes) && (
                          <FormField label={t('ui.bots.create-interval')}>
                            <BotIntervalSelect
                              minutes={tr.config.everyMinutes}
                              onChange={(everyMinutes) =>
                                onUpdateDraft((prev) => ({
                                  ...prev,
                                  triggers: prev.triggers.map((trigger, i) =>
                                    i === idx
                                      ? { ...trigger, config: { ...trigger.config, everyMinutes } }
                                      : trigger,
                                  ),
                                }))
                              }
                            />
                          </FormField>
                        )}
                      {tr.enabled && needsConn && (
                        <div className={styles.modalStack}>
                          {matchingConnectors.length > 0 && (
                            <FormField label={t('ui.bots.trigger-bind-connector')}>
                              <Select
                                size="sm"
                                aria-label={t('ui.bots.trigger-bind-connector')}
                                data-testid={`trigger-connector-select-${tr.id || tr.kind}`}
                                value={currentConnId}
                                onChange={(e) => handleBindConnector(idx, e.target.value)}
                                options={[
                                  { value: '', label: String(t('ui.bots.node-select-connector')) },
                                  ...matchingConnectors.map((c) => ({
                                    value: c.id,
                                    label: c.name,
                                  })),
                                ]}
                              />
                            </FormField>
                          )}

                          {missingBinding && (
                            <div className={styles.triggerWarn}>
                              <span>{t('ui.bots.trigger-missing-connector')}</span>
                              <Button
                                size="sm"
                                variant="secondary"
                                data-testid="trigger-go-connectors-btn"
                                onClick={() => {
                                  onClose();
                                  onOpenConnectors();
                                }}
                              >
                                <Icon icon={IconPlugConnected} size={14} />
                                {t('ui.bots.trigger-go-connectors')}
                              </Button>
                            </div>
                          )}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            )}
          </SettingsGroup>

          <SettingsGroup title={t('ui.bots.settings-group-schedule')}>
            <div className={styles.modalStack}>
              <FormField label={t('ui.bots.schedule-mode')}>
                <Select
                  size="sm"
                  value={draftBot.schedulePolicy.mode}
                  onChange={(e) =>
                    onUpdateDraft((prev) => ({
                      ...prev,
                      schedulePolicy: { ...prev.schedulePolicy, mode: e.target.value },
                    }))
                  }
                  options={[
                    { value: 'serial', label: t('ui.bots.schedule-mode-serial') },
                    { value: 'concurrent', label: t('ui.bots.schedule-mode-concurrent') },
                    { value: 'batch', label: t('ui.bots.schedule-mode-batch') },
                    { value: 'reactive', label: t('ui.bots.schedule-mode-reactive') },
                  ]}
                />
              </FormField>

              {draftBot.schedulePolicy.mode === 'concurrent' && (
                <FormField label={t('ui.bots.schedule-concurrency')}>
                  <NumberField
                    size="sm"
                    min={1}
                    max={16}
                    value={draftBot.schedulePolicy.maxConcurrency ?? 3}
                    onChange={(e) =>
                      onUpdateDraft((prev) => ({
                        ...prev,
                        schedulePolicy: {
                          ...prev.schedulePolicy,
                          maxConcurrency: Math.max(1, Math.min(16, Number(e.target.value) || 1)),
                        },
                      }))
                    }
                  />
                </FormField>
              )}

              {draftBot.schedulePolicy.mode === 'batch' && (
                <>
                  <FormField label={t('ui.bots.schedule-batch-max')}>
                    <NumberField
                      size="sm"
                      min={1}
                      value={draftBot.schedulePolicy.batchMaxItems ?? 20}
                      onChange={(e) =>
                        onUpdateDraft((prev) => ({
                          ...prev,
                          schedulePolicy: {
                            ...prev.schedulePolicy,
                            batchMaxItems: Math.max(1, Number(e.target.value) || 1),
                          },
                        }))
                      }
                    />
                  </FormField>
                  <FormField label={t('ui.bots.schedule-batch-window')}>
                    <NumberField
                      size="sm"
                      min={100}
                      value={draftBot.schedulePolicy.batchWindowMs ?? 5000}
                      onChange={(e) =>
                        onUpdateDraft((prev) => ({
                          ...prev,
                          schedulePolicy: {
                            ...prev.schedulePolicy,
                            batchWindowMs: Math.max(100, Number(e.target.value) || 1000),
                          },
                        }))
                      }
                    />
                  </FormField>
                </>
              )}

              {draftBot.schedulePolicy.mode === 'reactive' && (
                <FormField label={t('ui.bots.schedule-debounce')}>
                  <NumberField
                    size="sm"
                    min={0}
                    value={draftBot.schedulePolicy.debounceMs ?? 200}
                    onChange={(e) =>
                      onUpdateDraft((prev) => ({
                        ...prev,
                        schedulePolicy: {
                          ...prev.schedulePolicy,
                          debounceMs: Math.max(0, Number(e.target.value) || 0),
                        },
                      }))
                    }
                  />
                </FormField>
              )}
            </div>
          </SettingsGroup>

          <SettingsGroup title={t('ui.bots.settings-group-budget')}>
            <div className={styles.modalStack}>
              <FormField label={t('ui.bots.budget-max-steps')}>
                <NumberField
                  size="sm"
                  min={1}
                  value={draftBot.budget.maxStepsPerRun ?? 30}
                  onChange={(e) =>
                    onUpdateDraft((prev) => ({
                      ...prev,
                      budget: {
                        ...prev.budget,
                        maxStepsPerRun: Math.max(1, Number(e.target.value) || 1),
                      },
                    }))
                  }
                />
              </FormField>
              <FormField label={t('ui.bots.budget-max-hops')}>
                <NumberField
                  size="sm"
                  min={1}
                  value={draftBot.budget.maxHops ?? 5}
                  onChange={(e) =>
                    onUpdateDraft((prev) => ({
                      ...prev,
                      budget: {
                        ...prev.budget,
                        maxHops: Math.max(1, Number(e.target.value) || 1),
                      },
                    }))
                  }
                />
              </FormField>
            </div>
          </SettingsGroup>

          {draftBot.id && (
            <SettingsGroup title={t('ui.bots.settings-danger-zone')}>
              <div className={styles.dangerCard}>
                <span className={styles.muted}>
                  {t('ui.bots.confirm-delete-bot', draftBot.name)}
                </span>
                <Button
                  size="sm"
                  variant="danger"
                  disabled={busy}
                  onClick={() => {
                    const targetId = draftBot.id;
                    const targetName = draftBot.name;
                    if (!targetId) return;
                    void (async () => {
                      if (
                        !(await confirmDialog({
                          message: t('ui.bots.confirm-delete-bot', targetName),
                          danger: true,
                        }))
                      ) {
                        return;
                      }
                      onClose();
                      await onDeleteBot(targetId);
                    })();
                  }}
                >
                  <Icon icon={IconTrash} size={14} />
                  {t('ui.bots.delete-action')}
                </Button>
              </div>
            </SettingsGroup>
          )}
        </div>

        <div className={styles.drawerFooter}>
          {draftBot.id ? (
            <Button
              size="sm"
              variant="secondary"
              disabled={busy || !displayedEnabled}
              onClick={() => {
                onClose();
                onTestRun();
              }}
            >
              <Icon icon={IconPlayerPlay} size={14} />
              {t('ui.bots.test-run')}
            </Button>
          ) : (
            <span />
          )}
          <Button
            size="sm"
            variant={dirty ? 'primary' : 'secondary'}
            disabled={busy || !dirty}
            data-testid="bot-details-save"
            onClick={onSave}
          >
            <Icon icon={IconDeviceFloppy} size={14} />
            {t('ui.bots.save-bot')}
          </Button>
        </div>
      </div>
    </div>
  );
};
