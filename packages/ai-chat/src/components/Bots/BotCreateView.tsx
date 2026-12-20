import { Badge, Button, Icon, Notice, Select, t, useLocale } from '@nomi-ai/ui';
import {
  IconChevronDown,
  IconFolder,
  IconInfoCircle,
  IconPlugConnected,
  IconPlus,
  IconSparkles,
  IconX,
} from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { useProjects } from '../../services/projects';

import { BotAvatarPicker } from './BotAvatarPicker';
import { BRAND_AVATAR_PRESETS } from './botAvatarPresets';
import styles from './BotCreateView.module.css';
import {
  BOT_STARTER_EXAMPLES,
  buildNewBotSpec,
  EXTERNAL_TRIGGER_KINDS,
  type BotStarterPreset,
} from './botDefaults';
import { BotIntervalSelect } from './BotIntervalSelect';
import { BotRuntimeModelPicker, type BotRuntimeModelValue } from './BotRuntimeModelPicker';
import type { StarterScenario } from './botScenarios';
import { BotWorkflowDialog } from './BotWorkflowDialog';
import type { BotSpec, ConnectorConfig } from './DagEditor/types';
import type { BotsDataController } from './useBotsData';
import { useBotStarter } from './useBotStarter';

interface BotCreateViewProps {
  focusKey?: number;
  existingCount: number;
  initial?: StarterScenario;
  onGenerate: BotsDataController['generateFromPrompt'];
  onOpenConnectors: () => void;
  onCreateConnector?: BotsDataController['createConnector'];
  onCreateWorkflow: (bot: BotSpec) => Promise<void>;
  connectors: ConnectorConfig[];
  busy: boolean;
  onCancel: () => void;
  onCreate: (spec: BotSpec) => Promise<void>;
}

export const BotCreateView: React.FC<BotCreateViewProps> = ({
  focusKey,
  existingCount,
  initial,
  onGenerate,
  onOpenConnectors,
  onCreateConnector,
  onCreateWorkflow,
  connectors,
  busy,
  onCancel,
  onCreate,
}) => {
  useLocale();
  const projects = useProjects();
  const roleRef = useRef<HTMLTextAreaElement>(null);
  useEffect(() => {
    roleRef.current?.focus();
  }, [focusKey]);

  const defaultBrandIcon =
    BRAND_AVATAR_PRESETS[existingCount % BRAND_AVATAR_PRESETS.length]?.id ?? 'nomi:0';

  const { name, setName, botName, placeholder, exampleId, setExampleId, roleText, setRoleText } =
    useBotStarter(existingCount, initial);
  const [workflow, setWorkflow] = useState(false);
  const [icon, setIcon] = useState<string | undefined>(defaultBrandIcon);
  const [advanced, setAdvanced] = useState(false);
  const [triggerConnectorId, setTriggerConnectorId] = useState('');
  const [everyMinutes, setEveryMinutes] = useState(60);
  const [triggerKind, setTriggerKind] = useState('manual');
  const [runtime, setRuntime] = useState<BotRuntimeModelValue>({ kind: 'nomi', modelRef: null });
  const [projectId, setProjectId] = useState('');
  const [connectorIds, setConnectorIds] = useState<string[]>([]);
  const [projectPickerOpen, setProjectPickerOpen] = useState(false);
  const [connectorPickerOpen, setConnectorPickerOpen] = useState(false);

  const selectedProject = useMemo(
    () => projects.find((p) => p.id === projectId) ?? null,
    [projects, projectId],
  );
  const availableConnectors = useMemo(
    () => connectors.filter((c) => !connectorIds.includes(c.id)),
    [connectors, connectorIds],
  );
  const selectedConnectors = useMemo(
    () => connectors.filter((c) => connectorIds.includes(c.id)),
    [connectors, connectorIds],
  );

  const external = EXTERNAL_TRIGGER_KINDS.has(triggerKind);
  const matches = connectors.filter((c) => c.enabled && c.provider === triggerKind);
  const missingConnector = external && !matches.some((c) => c.id === triggerConnectorId);
  const manual = triggerKind === 'manual';
  const canCreate = Boolean(botName) && !busy;
  const effectivePreset: BotStarterPreset =
    exampleId === 'assistant' || exampleId === 'dev' || exampleId === 'digest'
      ? exampleId
      : initial && initial.scene !== 'dev'
        ? 'assistant'
        : 'custom';
  const projectAccessOffByPreset =
    (effectivePreset === 'assistant' || effectivePreset === 'digest') &&
    !selectedProject &&
    runtime.kind !== 'cli';

  const handleSubmit = () => {
    if (!canCreate) return;
    const spec = buildNewBotSpec({
      name: botName,
      icon,
      roleText,
      runtime,
      triggerKind,
      triggerConnectorId: missingConnector ? undefined : triggerConnectorId,
      everyMinutes,
      projectId: projectId || undefined,
      connectorIds,
      preset: effectivePreset,
    });
    void onCreate(spec);
  };

  const handleFieldKeyDown = (e: React.KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    if (busy || e.nativeEvent.isComposing || e.defaultPrevented) return;
    if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
      e.preventDefault();
      handleSubmit();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      onCancel();
    }
  };

  return (
    <div className={styles.scrollHost} data-testid="bot-create-view">
      <div className={styles.container}>
        <div className={styles.createHeading}>
          <div className={styles.eyebrow}>{t('ui.bots.new-bot')}</div>
          <Button
            size="sm"
            variant="secondary"
            disabled={busy}
            onClick={() => setWorkflow(true)}
            data-testid="bot-create-workflow"
          >
            <Icon icon={IconSparkles} size={14} />
            {t('ui.bots.workflow-generate')}
          </Button>
        </div>
        {workflow && (
          <BotWorkflowDialog
            onCreateConnector={onCreateConnector}
            initialRuntime={runtime}
            initialPrompt={roleText}
            initialName={name}
            icon={icon}
            connectors={connectors}
            busy={busy}
            onClose={() => setWorkflow(false)}
            onOpenConnectors={onOpenConnectors}
            onGenerate={onGenerate}
            onCreate={onCreateWorkflow}
          />
        )}

        <div className={styles.examples} role="group" aria-label={t('ui.bots.create-from-example')}>
          {BOT_STARTER_EXAMPLES.map((item) => (
            <button
              type="button"
              key={item.id}
              aria-pressed={exampleId === item.id}
              onClick={() => setExampleId(item.id)}
              data-testid={'bot-create-example-' + item.id}
            >
              {t(item.nameKey)}
            </button>
          ))}
          <button
            type="button"
            aria-pressed={exampleId === 'custom'}
            onClick={() => setExampleId('custom')}
          >
            {t('ui.providers-schedule.custom')}
          </button>
        </div>

        <div className={styles.identityRow}>
          <BotAvatarPicker
            size="xl"
            seed={botName || `new-bot-${existingCount}`}
            value={icon}
            onChange={setIcon}
          />
          <div className={styles.identityBody}>
            <input
              type="text"
              className={styles.nameInput}
              aria-label={t('ui.bots.bot-name')}
              placeholder={placeholder}
              value={name}
              onChange={(e) => setName(e.target.value)}
              onKeyDown={handleFieldKeyDown}
              data-testid="bot-create-name"
            />
          </div>
        </div>

        <section className={styles.section}>
          <div className={styles.sectionTitleRow}>{t('ui.bots.create-role-title')}</div>
          <div className={styles.roleCard}>
            <textarea
              ref={roleRef}
              className={styles.roleTextarea}
              aria-label={t('ui.bots.create-role-title')}
              placeholder={t('ui.bots.create-role-placeholder')}
              value={roleText}
              onChange={(e) => setRoleText(e.target.value)}
              onKeyDown={handleFieldKeyDown}
              data-testid="bot-create-role"
            />
          </div>
        </section>

        <section className={styles.section}>
          <button
            type="button"
            className={styles.advancedToggle}
            aria-expanded={advanced}
            data-testid="bot-create-advanced"
            onClick={() => setAdvanced(!advanced)}
          >
            <Icon icon={IconChevronDown} size={15} />
            {t('ui.bots.create-advanced')}
          </button>
          {advanced && (
            <>
              <div className={styles.metaRow}>
                <BotRuntimeModelPicker value={runtime} onChange={setRuntime} />
                <Select
                  size="sm"
                  variant="ghost"
                  className={styles.compactSelect}
                  aria-label={t('ui.bots.node-trigger-kind')}
                  value={triggerKind}
                  onChange={(e) => {
                    setTriggerKind(e.target.value);
                    setTriggerConnectorId('');
                  }}
                  options={[
                    { value: 'manual', label: t('ui.bots.trigger-kind-manual') },
                    { value: 'schedule', label: t('ui.bots.trigger-kind-schedule') },
                    { value: 'webhook', label: t('ui.bots.trigger-kind-webhook') },
                    { value: 'github', label: t('ui.bots.trigger-kind-github') },
                    { value: 'email', label: t('ui.bots.trigger-kind-email') },
                  ]}
                />
                {triggerKind === 'schedule' && (
                  <BotIntervalSelect minutes={everyMinutes} onChange={setEveryMinutes} />
                )}
                {external && matches.length > 0 && (
                  <Select
                    size="sm"
                    className={styles.compactSelect}
                    aria-label={t('ui.bots.trigger-bind-connector')}
                    value={triggerConnectorId}
                    onChange={(e) => setTriggerConnectorId(e.target.value)}
                    options={[
                      { value: '', label: t('ui.bots.node-select-connector') },
                      ...matches.map((c) => ({ value: c.id, label: c.name })),
                    ]}
                  />
                )}
              </div>
              <div className={styles.sectionTitleRow}>{t('ui.bots.create-resources-title')}</div>
              {runtime.kind === 'cli' && !selectedProject && (
                <Notice tone="info" icon={IconInfoCircle}>
                  {t('ui.bots.runtime-cli-project-hint')}
                </Notice>
              )}

              <div className={styles.subGroup}>
                <div className={styles.subLabel}>
                  {t('ui.session-workspace.new-tab-section-workspace')}
                </div>
                <div className={styles.resourceCard}>
                  <div className={styles.resourceLeft}>
                    <Icon icon={IconFolder} size={18} />
                    <div className={styles.resourceText}>
                      <span className={styles.resourceTitle}>
                        {selectedProject
                          ? selectedProject.name
                          : t('ui.bots.create-workspace-auto-title')}
                      </span>
                      <span className={styles.resourceSub}>
                        {selectedProject
                          ? selectedProject.primary
                          : projectAccessOffByPreset
                            ? t('ui.bots.project-disabled-hint')
                            : t('ui.bots.create-workspace-auto-desc')}
                      </span>
                    </div>
                  </div>
                  {selectedProject ? (
                    <Button size="sm" variant="ghost" onClick={() => setProjectId('')}>
                      <Icon icon={IconX} size={13} />
                      {t('ui.bots.create-unlink')}
                    </Button>
                  ) : (
                    <Badge tone="neutral">{t('ui.foundation.auto')}</Badge>
                  )}
                </div>
              </div>

              <div className={styles.subGroup}>
                <div className={styles.subLabel}>{t('ui.bots.create-projects-title')}</div>
                <button
                  type="button"
                  className={styles.actionRowBtn}
                  onClick={() => setProjectPickerOpen((v) => !v)}
                >
                  <Icon icon={IconPlus} size={15} />
                  <span>{t('ui.bots.create-add-project')}</span>
                </button>
                {projectPickerOpen && (
                  <div className={styles.pickerPanel}>
                    {projects.length === 0 ? (
                      <span className={styles.sectionDesc}>{t('ui.bots.create-no-projects')}</span>
                    ) : (
                      projects.map((p) => (
                        <button
                          key={p.id}
                          type="button"
                          className={styles.pickerOption}
                          onClick={() => {
                            setProjectId(p.id);
                            setProjectPickerOpen(false);
                          }}
                        >
                          <span>{p.name}</span>
                          <span className={styles.sectionDesc}>{p.primary}</span>
                        </button>
                      ))
                    )}
                  </div>
                )}
              </div>

              <div className={styles.subGroup}>
                <div className={styles.subLabel}>{t('ui.bots.create-connectors-title')}</div>
                {selectedConnectors.map((conn) => (
                  <div key={conn.id} className={styles.resourceCard}>
                    <div className={styles.resourceLeft}>
                      <Icon icon={IconPlugConnected} size={17} />
                      <div className={styles.resourceText}>
                        <span className={styles.resourceTitle}>{conn.name}</span>
                        <span className={styles.resourceSub}>{conn.provider}</span>
                      </div>
                    </div>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => setConnectorIds((prev) => prev.filter((id) => id !== conn.id))}
                    >
                      <Icon icon={IconX} size={13} />
                      {t('ui.bots.create-unlink')}
                    </Button>
                  </div>
                ))}
                <button
                  type="button"
                  className={styles.actionRowBtn}
                  onClick={() => setConnectorPickerOpen((v) => !v)}
                >
                  <Icon icon={IconPlus} size={15} />
                  <span>{t('ui.bots.create-add-connector')}</span>
                </button>
                {connectorPickerOpen && (
                  <div className={styles.pickerPanel}>
                    {availableConnectors.length === 0 ? (
                      <span className={styles.sectionDesc}>
                        {t('ui.bots.create-no-connectors')}
                      </span>
                    ) : (
                      availableConnectors.map((conn) => (
                        <button
                          key={conn.id}
                          type="button"
                          className={styles.pickerOption}
                          onClick={() => {
                            setConnectorIds((prev) => [...prev, conn.id]);
                            setConnectorPickerOpen(false);
                          }}
                        >
                          <span>{conn.name}</span>
                          <Badge tone="neutral">{conn.provider}</Badge>
                        </button>
                      ))
                    )}
                  </div>
                )}
              </div>
            </>
          )}
        </section>

        <footer className={styles.footerBar}>
          <span className={styles.footerHint} role="status">
            {missingConnector
              ? t('ui.bots.create-need-connector')
              : !manual
                ? t('ui.bots.create-paused')
                : null}
          </span>
          <div className={styles.footerActions}>
            <Button size="sm" variant="secondary" disabled={busy} onClick={onCancel}>
              {t('ui.foundation.cancel')}
            </Button>
            <Button
              size="sm"
              variant="primary"
              disabled={!canCreate}
              onClick={handleSubmit}
              data-testid="bot-create-submit"
            >
              {manual
                ? t('ui.bots.create-chat')
                : missingConnector
                  ? t('ui.bots.create-draft')
                  : t('ui.bots.create-review')}
            </Button>
          </div>
        </footer>
      </div>
    </div>
  );
};
