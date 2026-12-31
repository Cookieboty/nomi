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
  Tooltip,
  t,
  useLocale,
  usePresence,
} from '@nomi-ai/ui';
import {
  IconArrowsMaximize,
  IconArrowsMinimize,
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
import {
  applyBotRuntime,
  EXTERNAL_TRIGGER_KINDS,
  readBotRuntime,
  type BotTab,
} from './botDefaults';
import { BotIntervalSelect } from './BotIntervalSelect';
import { BotRuntimeModelPicker } from './BotRuntimeModelPicker';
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
    [
      'browser_open',
      'browser_read',
      'browser_scroll',
      'browser_click',
      'browser_type',
      'browser_close',
    ],
  ],
] as const;

const DRAWER_EXPANDED_KEY = 'nomi.bots.drawer.expanded.v1';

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

type ManualGrant = { workflowId: string; path: string };

function ManualFolderGrants({
  botId,
  workflows,
}: {
  botId: string;
  workflows: BotSpec['workflows'];
}) {
  const [grants, setGrants] = useState<ManualGrant[]>([]);
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [reload, setReload] = useState(0);
  useEffect(() => {
    if (!hasTransport()) return;
    let alive = true;
    void api.bots
      .listManualScopes({ botId })
      .then((rows) => {
        if (alive) {
          setGrants(rows);
          setFailed(false);
        }
      })
      .catch(() => {
        if (alive) setFailed(true);
      });
    return () => {
      alive = false;
    };
  }, [botId, reload]);

  const revoke = async (grant: ManualGrant) => {
    setBusy(true);
    try {
      await api.bots.revokeManualScope({ botId, ...grant });
      setGrants((prev) => prev.filter((item) => item !== grant));
      setFailed(false);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };

  if (!grants.length && !failed) return null;
  return (
    <div className={styles.modalStack}>
      <strong>{t('ui.bots.manual-scopes')}</strong>
      <span className={styles.muted}>{t('ui.bots.manual-scopes-hint')}</span>
      {failed && (
        <div role="alert" className={styles.row}>
          {t('ui.bots.manual-scopes-failed')}
          <Button
            size="sm"
            variant="secondary"
            disabled={busy}
            onClick={() => setReload((n) => n + 1)}
          >
            {t('ui.mascot-theme.retry')}
          </Button>
        </div>
      )}
      {grants.map((grant) => {
        const name =
          grant.workflowId === 'primary'
            ? t('ui.bots.route-primary')
            : (workflows?.find((w) => w.id === grant.workflowId)?.name ?? grant.workflowId);
        return (
          <div className={styles.rowBetween} key={JSON.stringify([grant.workflowId, grant.path])}>
            <div className={styles.grantFolder}>
              <span className={styles.muted}>{name}</span>
              <div>{grant.path}</div>
            </div>
            <Button
              size="sm"
              variant="secondary"
              disabled={busy}
              aria-label={t('ui.bots.revoke-scope-label', name, grant.path)}
              onClick={() => void revoke(grant)}
            >
              {t('ui.foundation.revoke')}
            </Button>
          </div>
        );
      })}
    </div>
  );
}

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
  onChangeIcon?: (icon: string | undefined) => void;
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
  onChangeIcon,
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
  const [expanded, setExpanded] = useState<boolean>(() => {
    try {
      return window.localStorage.getItem(DRAWER_EXPANDED_KEY) === '1';
    } catch {
      return false;
    }
  });

  const toggleExpanded = () => {
    setExpanded((prev) => {
      const next = !prev;
      try {
        window.localStorage.setItem(DRAWER_EXPANDED_KEY, next ? '1' : '0');
      } catch {
        // ignore storage errors
      }
      return next;
    });
  };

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

  const runtime = readBotRuntime(draftBot);
  const hasNonManualTrigger = draftBot.triggers.some((tr) => tr.enabled && tr.kind !== 'manual');
  const expandLabel = t(expanded ? 'ui.bots.drawer-collapse' : 'ui.bots.drawer-expand');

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
        data-expanded={expanded || undefined}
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
          <div className={styles.drawerHeaderActions}>
            <Tooltip content={expandLabel}>
              <IconButton
                size="sm"
                variant="ghost"
                label={expandLabel}
                icon={<Icon icon={expanded ? IconArrowsMinimize : IconArrowsMaximize} size={16} />}
                data-testid="bot-details-expand-toggle"
                onClick={toggleExpanded}
              />
            </Tooltip>
            <IconButton
              size="sm"
              variant="ghost"
              label={t('ui.providers-schedule.close')}
              icon={<Icon icon={IconX} size={16} />}
              onClick={onClose}
            />
          </div>
        </div>

        <div className={styles.drawerBody}>
          <div className={styles.detailOverviewCard}>
            <div className={styles.detailHeroRow}>
              <BotAvatarPicker
                size="md"
                seed={draftBot.id || draftBot.name}
                value={draftBot.icon}
                onChange={(icon) =>
                  onChangeIcon ? onChangeIcon(icon) : onUpdateDraft((prev) => ({ ...prev, icon }))
                }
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

            <div className={styles.detailQuickHead}>
              <span className={styles.detailQuickTitle}>{t('ui.bots.details-quick-entries')}</span>
              <button
                type="button"
                className={styles.detailBackBtn}
                data-testid="bot-detail-back-hub"
                onClick={() => {
                  onClose();
                  onBackToHub();
                }}
              >
                <Icon icon={IconLayoutGrid} size={14} />
                <span>{t('ui.bots.back-to-hub')}</span>
              </button>
            </div>

            <div className={styles.detailQuickGrid}>
              <button
                type="button"
                className={styles.detailQuickTile}
                data-active={botTab === 'dag' || undefined}
                data-testid="bot-detail-open-dag"
                onClick={() => navigateTab('dag')}
              >
                <span className={styles.detailQuickTileHead}>
                  <Icon icon={IconGitFork} size={15} className={styles.detailNavIcon} />
                  <span className={styles.detailQuickTileLabel}>{t('ui.bots.tab-dag')}</span>
                </span>
                <span className={styles.detailQuickTileValue}>
                  {t('ui.bots.nodes-count', draftBot.playbook.nodes.length)}
                </span>
              </button>

              <button
                type="button"
                className={styles.detailQuickTile}
                data-active={botTab === 'runs' || undefined}
                data-testid="bot-detail-open-runs"
                onClick={() => navigateTab('runs')}
              >
                <span className={styles.detailQuickTileHead}>
                  <Icon icon={IconHistory} size={15} className={styles.detailNavIcon} />
                  <span className={styles.detailQuickTileLabel}>{t('ui.bots.tab-runs')}</span>
                </span>
                <span className={styles.detailQuickTileValue}>{runsCount}</span>
              </button>

              <button
                type="button"
                className={styles.detailQuickTile}
                data-active={botTab === 'ledger' || undefined}
                data-testid="bot-detail-open-ledger"
                onClick={() => navigateTab('ledger')}
              >
                <span className={styles.detailQuickTileHead}>
                  <Icon icon={IconTable} size={15} className={styles.detailNavIcon} />
                  <span className={styles.detailQuickTileLabel}>{t('ui.bots.tab-ledger')}</span>
                </span>
                <span className={styles.detailQuickTileValue}>{ledgerCount}</span>
              </button>

              <button
                type="button"
                className={styles.detailQuickTile}
                data-active={botTab === 'dlq' || undefined}
                data-testid="bot-detail-open-dlq"
                onClick={() => navigateTab('dlq')}
              >
                <span className={styles.detailQuickTileHead}>
                  <Icon icon={IconInbox} size={15} className={styles.detailNavIcon} />
                  <span className={styles.detailQuickTileLabel}>{t('ui.bots.tab-dlq')}</span>
                </span>
                <span className={styles.detailQuickTileValue}>
                  {dlqCount > 0 ? <Badge tone="warning">{dlqCount}</Badge> : dlqCount}
                </span>
              </button>
            </div>
          </div>

          {enableError && (
            <Notice tone="warning" data-testid="bot-details-enable-error">
              {enableError}
            </Notice>
          )}

          <div className={styles.drawerColumns}>
            <div className={styles.drawerCol}>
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
                      className={styles.descArea}
                      value={draftBot.description ?? ''}
                      onChange={(e) =>
                        onUpdateDraft((prev) => ({ ...prev, description: e.target.value }))
                      }
                    />
                  </FormField>
                </div>
              </SettingsGroup>

              <SettingsGroup title={t('ui.bots.settings-group-runtime')}>
                <div className={styles.modalStack}>
                  <FormField label={t('ui.bots.runtime-picker-title')}>
                    <BotRuntimeModelPicker
                      field
                      testId="bot-details-runtime-picker"
                      value={runtime}
                      onChange={(next) => onUpdateDraft((prev) => applyBotRuntime(prev, next))}
                      disabled={busy}
                    />
                  </FormField>
                  {runtime.kind === 'cli' && !selectedProject && projects.length === 0 && (
                    <Notice tone="warning">{t('ui.bots.runtime-cli-project-hint')}</Notice>
                  )}
                  {runtime.kind === 'cli' && hasNonManualTrigger && (
                    <span className={styles.muted} data-testid="bot-details-runtime-cli-hint">
                      {t('ui.bots.runtime-cli-manual-hint')}
                    </span>
                  )}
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
                      : draftBot.capabilities.projectOps === false
                        ? t('ui.bots.project-disabled-hint')
                        : projects.length > 0
                          ? t('ui.bots.project-auto-hint', projects.length)
                          : t('ui.bots.create-no-projects')}
                  </span>
                  {open && draftBot.id && (
                    <ManualFolderGrants
                      key={draftBot.id}
                      botId={draftBot.id}
                      workflows={draftBot.workflows}
                    />
                  )}
                </div>
              </SettingsGroup>
            </div>

            <div className={styles.drawerCol}>
              <SettingsGroup title={t('ui.bots.grant-title')}>
                <div className={styles.switchList}>
                  <div className={styles.switchRow}>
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
                  <div className={styles.switchRow}>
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
                  <div className={styles.switchRow}>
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
                  <div className={styles.switchRow}>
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
                            computer: {
                              ...(prev.capabilities.computer ?? {}),
                              allowPointer: checked,
                            },
                          },
                        }))
                      }
                    />
                  </div>
                  {(draftBot.capabilities.computer?.allowAx ||
                    draftBot.capabilities.computer?.allowPointer) &&
                    (() => {
                      const requireIso = Boolean(draftBot.capabilities.computer?.requireIsolation);
                      if (sandboxSupported || requireIso) {
                        return (
                          <>
                            <div className={styles.switchRow}>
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
                            {hasNonManualTrigger && !requireIso && (
                              <Notice tone="warning" data-testid="bot-computer-isolation-hint">
                                {t('ui.bots.computer-schedule-needs-sandbox')}
                              </Notice>
                            )}
                          </>
                        );
                      }
                      if (hasNonManualTrigger) {
                        return (
                          <span className={styles.muted} data-testid="bot-computer-isolation-hint">
                            {t('ui.bots.computer-isolation-unsupported')}
                          </span>
                        );
                      }
                      return null;
                    })()}
                  {personalTools.map(([label, names]) => {
                    const isBrowserGroup = label === 'ui.bots.grant-browser';
                    const checked = isBrowserGroup
                      ? (draftBot.capabilities.browser ??
                        (names.every((name) =>
                          draftBot.capabilities.allowedTools?.includes(name),
                        ) ||
                          draftBot.capabilities.projectOps !== false))
                      : names.every((name) => draftBot.capabilities.allowedTools?.includes(name));
                    return (
                      <div className={styles.switchRow} key={label}>
                        <span>{t(label)}</span>
                        <Switch
                          aria-label={t(label)}
                          checked={checked}
                          onChange={(nextChecked) =>
                            onUpdateDraft((prev) => {
                              const tools = new Set(prev.capabilities.allowedTools);
                              for (const name of names) {
                                if (nextChecked) tools.add(name);
                                else tools.delete(name);
                              }
                              return {
                                ...prev,
                                capabilities: {
                                  ...prev.capabilities,
                                  allowedTools: [...tools],
                                  ...(isBrowserGroup ? { browser: nextChecked } : {}),
                                },
                              };
                            })
                          }
                        />
                      </div>
                    );
                  })}
                  <span className={styles.muted}>{t('ui.bots.grant-hint')}</span>
                </div>
              </SettingsGroup>

              <SettingsGroup title={t('ui.bots.triggers-config')}>
                <div className={styles.modalStack}>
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
                                            ? {
                                                ...trigger,
                                                config: { ...trigger.config, everyMinutes },
                                              }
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
                                        {
                                          value: '',
                                          label: String(t('ui.bots.node-select-connector')),
                                        },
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
                </div>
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
                              maxConcurrency: Math.max(
                                1,
                                Math.min(16, Number(e.target.value) || 1),
                              ),
                            },
                          }))
                        }
                      />
                    </FormField>
                  )}

                  {draftBot.schedulePolicy.mode === 'batch' && (
                    <div className={styles.fieldGrid2}>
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
                    </div>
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
                <div className={styles.fieldGrid2}>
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
            </div>
          </div>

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
