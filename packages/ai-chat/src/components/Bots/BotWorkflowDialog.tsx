import { Button, FormField, Icon, Input, Modal, Select, Textarea, t } from '@nomi-ai/ui';
import { IconArrowLeft, IconSparkles } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import { providerOverrideActive } from '../../services/providerClient';

import { EXTERNAL_TRIGGER_KINDS } from './botDefaults';
import { BotFailure } from './BotRecovery';
import { BotRuntimeModelPicker, type BotRuntimeModelValue } from './BotRuntimeModelPicker';
import styles from './Bots.module.css';
import { dailyTime, withDailyTime } from './botSchedule';
import { NODE_CATALOG, type BotSpec, type ConnectorConfig } from './DagEditor/types';
import type { BotsDataController } from './useBotsData';

interface Props {
  attachTo?: string;
  initialRuntime: BotRuntimeModelValue;
  initialPrompt: string;
  initialName: string;
  icon?: string;
  connectors: ConnectorConfig[];
  busy: boolean;
  onClose: () => void;
  onGenerate: BotsDataController['generateFromPrompt'];
  onCreate: (bot: BotSpec) => Promise<void>;
  onOpenConnectors: () => void;
}

// A generated draft must never reuse an existing ID, account binding or permission grant.
function reviewDraft(bot: BotSpec, name: string, icon?: string): BotSpec {
  const triggers = bot.triggers.map((tr) => {
    if (EXTERNAL_TRIGGER_KINDS.has(tr.kind)) {
      const config = { ...tr.config };
      delete config.connectorId;
      return { ...tr, config };
    }
    const time = dailyTime(tr);
    return time ? withDailyTime(tr, time) : tr;
  });
  const nodes = bot.playbook.nodes.map((node) => {
    const config = { ...node.config };
    delete config.connectionId;
    delete config.accountId;
    if (node.type === 'parallel_map' && config.subConfig && typeof config.subConfig === 'object') {
      const sub: Record<string, unknown> = { ...config.subConfig };
      delete sub.connectionId;
      config.subConfig = sub;
    }
    return { ...node, config };
  });
  return {
    name: name.trim() || bot.name,
    icon,
    description: bot.description,
    enabled: false,
    capabilities: {},
    triggers,
    schedulePolicy: bot.schedulePolicy,
    playbook: { ...bot.playbook, nodes },
    budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
  };
}

function WorkflowConnector({
  label,
  choices,
  value,
  onChange,
  onOpenConnectors,
}: {
  label: string;
  choices: ConnectorConfig[];
  value: string;
  onChange: (id: string) => void;
  onOpenConnectors: () => void;
}) {
  return (
    <FormField label={label}>
      {choices.length > 0 ? (
        <Select
          size="sm"
          aria-label={label}
          value={value}
          onChange={(e) => onChange(e.target.value)}
          options={[
            { value: '', label: t('ui.bots.node-select-connector') },
            ...choices.map((c) => ({ value: c.id, label: c.name })),
          ]}
        />
      ) : (
        <Button size="sm" variant="secondary" onClick={onOpenConnectors}>
          {t('ui.bots.trigger-go-connectors')}
        </Button>
      )}
    </FormField>
  );
}

function WorkflowProgress() {
  const [seconds, setSeconds] = useState(0);
  useEffect(() => {
    const start = Date.now();
    const timer = window.setInterval(
      () => setSeconds(Math.floor((Date.now() - start) / 1000)),
      1000,
    );
    return () => window.clearInterval(timer);
  }, []);
  return (
    <div className={styles.workflowProgress}>
      <div
        className={styles.workflowTrack}
        role="progressbar"
        aria-label={t('ui.bots.workflow-pending')}
      />
      <span role="timer">{t('ui.bots.workflow-elapsed', seconds)}</span>
    </div>
  );
}

export function BotWorkflowDialog({
  attachTo,
  initialRuntime,
  initialPrompt,
  initialName,
  icon,
  connectors,
  busy,
  onClose,
  onGenerate,
  onCreate,
  onOpenConnectors,
}: Props) {
  const [runtime, setRuntime] = useState(initialRuntime);
  const [prompt, setPrompt] = useState(initialPrompt);
  const [draft, setDraft] = useState<BotSpec | null>(null);
  const [pending, setPending] = useState(false);
  const blocked = pending || busy;
  const [error, setError] = useState('');
  const [fallback, setFallback] = useState(false);
  const [github, setGithub] = useState('');
  const githubRead = draft?.playbook.nodes.some(
    (n) => n.type === 'connector_action' && n.config?.action === 'github.read',
  );
  const matchingConnectors = (provider: string) =>
    connectors.filter((c) => c.enabled && c.provider === provider);
  const choices = matchingConnectors('github');
  const selected = choices.find((c) => c.id === github);
  const bindings = draft?.triggers.map((tr) => {
    if (!tr.enabled || !EXTERNAL_TRIGGER_KINDS.has(tr.kind)) return null;
    const matches = matchingConnectors(tr.kind);
    return { matches, selected: matches.find((c) => c.id === tr.config?.connectorId) };
  });
  const unsupported =
    attachTo &&
    draft?.triggers.some((tr) => tr.enabled && !['manual', 'schedule'].includes(tr.kind));
  const nameLabel = t(attachTo ? 'ui.bots.route-name' : 'ui.bots.bot-name');
  const canCreate =
    !unsupported &&
    !blocked &&
    !!draft?.name.trim() &&
    (!githubRead || !!selected) &&
    !bindings?.some((binding) => binding && !binding.selected);
  const generate = async () => {
    if (!prompt.trim() || blocked) return;
    setPending(true);
    setError('');
    try {
      const result =
        runtime.kind === 'cli'
          ? await onGenerate(prompt.trim(), undefined, runtime)
          : runtime.modelRef && !providerOverrideActive()
            ? await onGenerate(prompt.trim(), runtime.modelRef)
            : await onGenerate(prompt.trim());
      if (!result?.validation.valid || !result.bot.playbook.nodes.length) {
        setError(result?.validation.issues[0]?.message || String(t('ui.bots.workflow-error')));
        return;
      }
      setFallback(result.validation.issues.some((i) => i.code === 'nl_compile_fallback'));
      setDraft(
        reviewDraft(
          { ...result.bot, description: result.bot.description?.trim() || prompt.trim() },
          initialName,
          icon,
        ),
      );
      setGithub('');
    } catch (err) {
      setError(
        runtime.kind === 'cli'
          ? String(t('ui.bots.workflow-cli-failed'))
          : err instanceof Error
            ? err.message
            : String(err),
      );
    } finally {
      setPending(false);
    }
  };
  const save = async () => {
    if (!draft || !canCreate) return;
    const spec = { ...draft, name: draft.name.trim(), enabled: true };
    if (githubRead && selected) {
      spec.capabilities = {
        connections: [{ connectionId: selected.id, capabilities: ['github.read'], resources: [] }],
      };
      spec.playbook = {
        ...draft.playbook,
        nodes: draft.playbook.nodes.map((n) =>
          n.type === 'connector_action' && n.config?.action === 'github.read'
            ? { ...n, config: { ...n.config, connectionId: selected.id } }
            : n,
        ),
      };
    }
    try {
      setError('');
      await onCreate(spec);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };
  return (
    <Modal
      open
      data-testid="workflow-dialog"
      onClose={onClose}
      closeDisabled={blocked}
      title={draft ? t('ui.bots.workflow-preview') : t('ui.bots.workflow-generate')}
    >
      <div className={styles.modalStack}>
        {error && (
          <div className={styles.errorBanner} role="alert">
            <BotFailure message={error} onOpenConnectors={onOpenConnectors} />
          </div>
        )}
        {!draft ? (
          <>
            <Textarea
              className={styles.workflowPrompt}
              rows={4}
              autoFocus
              aria-label={t('ui.bots.create-role-title')}
              value={prompt}
              readOnly={blocked}
              placeholder={t('ui.bots.nl-prompt-placeholder')}
              onChange={(e) => setPrompt(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && (e.ctrlKey || e.metaKey) && !e.nativeEvent.isComposing) {
                  e.preventDefault();
                  void generate();
                }
              }}
            />
            {!prompt && (
              <div className={styles.row}>
                {['ui.bots.example-issues', 'ui.bots.example-brief'].map((key) => (
                  <Button
                    key={key}
                    size="sm"
                    variant="secondary"
                    onClick={() => setPrompt(String(t(key)))}
                  >
                    {t(key)}
                  </Button>
                ))}
              </div>
            )}
            <div className={styles.workflowModel}>
              <span>{t('ui.bots.workflow-model')}</span>
              <BotRuntimeModelPicker
                workflow
                value={runtime}
                disabled={blocked}
                onChange={(next) => {
                  setRuntime(next);
                  setError('');
                }}
              />
            </div>
            <div className={styles.modalActions}>
              {pending && <WorkflowProgress />}
              <Button
                size="sm"
                variant="primary"
                disabled={blocked || !prompt.trim()}
                aria-busy={pending}
                onClick={() => void generate()}
                data-testid="workflow-generate"
              >
                <Icon icon={IconSparkles} size={14} />
                {pending ? t('ui.bots.workflow-pending') : t('ui.bots.nl-generate')}
              </Button>
            </div>
          </>
        ) : (
          <>
            <FormField label={nameLabel}>
              <Input
                autoFocus
                size="sm"
                aria-label={nameLabel}
                value={draft.name}
                onChange={(e) => setDraft({ ...draft, name: e.target.value })}
              />
            </FormField>
            {attachTo && (
              <FormField label={t('ui.bots.route-usage')}>
                <Textarea
                  rows={2}
                  aria-label={t('ui.bots.route-usage')}
                  value={draft.description ?? ''}
                  onChange={(e) => setDraft({ ...draft, description: e.target.value })}
                />
              </FormField>
            )}
            {unsupported && (
              <div role="alert" className={styles.errorBanner}>
                {t('ui.bots.route-unsupported')}
              </div>
            )}
            {fallback && (
              <div className={styles.muted} role="status">
                {t('ui.bots.workflow-fallback')}
              </div>
            )}
            {draft.triggers.map((tr, i) => {
              const binding = bindings?.[i];
              if (binding) {
                return (
                  <WorkflowConnector
                    key={i}
                    label={t(`ui.bots.trigger-kind-${tr.kind}`)}
                    choices={binding.matches}
                    value={binding.selected?.id ?? ''}
                    onChange={(connectorId) =>
                      setDraft({
                        ...draft,
                        triggers: draft.triggers.map((item, index) =>
                          index === i ? { ...item, config: { ...item.config, connectorId } } : item,
                        ),
                      })
                    }
                    onOpenConnectors={onOpenConnectors}
                  />
                );
              }
              const time = dailyTime(tr);
              return (
                <div key={i} className={styles.row}>
                  {time ? (
                    <>
                      <span>{t('ui.foundation.every-day')}</span>
                      <Input
                        type="time"
                        size="sm"
                        aria-label={t('ui.bots.workflow-time')}
                        value={time}
                        onChange={(e) => {
                          if (e.target.value)
                            setDraft({
                              ...draft,
                              triggers: draft.triggers.map((item, index) =>
                                index === i ? withDailyTime(item, e.target.value) : item,
                              ),
                            });
                        }}
                      />
                    </>
                  ) : (
                    <span>
                      {tr.kind === 'manual'
                        ? t('ui.bots.trigger-kind-manual')
                        : tr.kind === 'schedule'
                          ? String(tr.config?.cron || t('ui.bots.trigger-kind-schedule'))
                          : tr.kind}
                    </span>
                  )}
                  {!tr.enabled && (
                    <span className={styles.muted}>{t('ui.bots.filter-disabled')}</span>
                  )}
                </div>
              );
            })}
            {githubRead && (
              <WorkflowConnector
                label={t('ui.bots.workflow-github')}
                choices={choices}
                value={selected?.id ?? ''}
                onChange={setGithub}
                onOpenConnectors={onOpenConnectors}
              />
            )}
            <ol className={styles.workflowSteps}>
              {draft.playbook.nodes.map((node) => {
                const entry = NODE_CATALOG.find((c) => c.type === node.type);
                const label = entry ? t(entry.titleKey) : node.type;
                const promptText = node.config?.prompt;
                return (
                  <li key={node.id}>
                    <strong>{label}</strong>{' '}
                    {node.type === 'connector_action'
                      ? String(node.config?.action ?? '')
                      : node.label !== label
                        ? node.label
                        : null}
                    {node.type === 'llm' && typeof promptText === 'string' && (
                      <details>
                        <summary>{t('ui.bots.node-prompt')}</summary>
                        <Textarea
                          rows={4}
                          aria-label={t('ui.bots.node-prompt')}
                          value={promptText}
                          onChange={(e) =>
                            setDraft({
                              ...draft,
                              playbook: {
                                ...draft.playbook,
                                nodes: draft.playbook.nodes.map((n) =>
                                  n.id === node.id
                                    ? { ...n, config: { ...n.config, prompt: e.target.value } }
                                    : n,
                                ),
                              },
                            })
                          }
                        />
                      </details>
                    )}
                  </li>
                );
              })}
            </ol>
            <div className={styles.modalActions}>
              <Button
                size="sm"
                variant="ghost"
                disabled={busy}
                onClick={() => {
                  setDraft(null);
                  setError('');
                }}
              >
                <Icon icon={IconArrowLeft} size={14} />
                {t('ui.bots.workflow-back')}
              </Button>
              <Button
                size="sm"
                variant="primary"
                disabled={!canCreate}
                onClick={() => void save()}
                data-testid="workflow-confirm"
              >
                {attachTo
                  ? t('ui.bots.route-attach', attachTo)
                  : t('ui.bots.workflow-create-enable')}
              </Button>
            </div>
          </>
        )}
      </div>
    </Modal>
  );
}
