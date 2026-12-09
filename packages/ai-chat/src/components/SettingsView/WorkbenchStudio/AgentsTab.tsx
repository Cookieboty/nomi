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
import React, { useEffect, useState, useSyncExternalStore } from 'react';

import {
  deleteCustomAgent,
  getCustomAgents,
  listCustomAgentTemplates,
  renderCustomAgentPrompt,
  saveCustomAgent,
  subscribeCustomAgents,
  type CustomAgent,
  type CustomAgentMemoryPolicy,
  type CustomAgentOutputStyle,
} from '../../../services/customAgents';
import {
  deleteExternalAgentDriver,
  getExternalAgentDrivers,
  probeExternalAgentDriver,
  saveExternalAgentDriver,
  subscribeExternalAgentDrivers,
  type ExternalAgentDriver,
  type ExternalAgentProbeResult,
  type ExternalAgentProtocol,
} from '../../../services/extAgents';
import { confirmDialog } from '../../ConfirmDialog';

import styles from './WorkbenchStudioSection.module.css';

export const AgentsTab: React.FC = () => {
  const agents = useSyncExternalStore(subscribeCustomAgents, getCustomAgents);
  const drivers = useSyncExternalStore(subscribeExternalAgentDrivers, getExternalAgentDrivers);
  const [templates, setTemplates] = useState<CustomAgent[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [promptPreview, setPromptPreview] = useState<Record<string, string>>({});
  const [probeMap, setProbeMap] = useState<Record<string, ExternalAgentProbeResult>>({});
  const [draftAgents, setDraftAgents] = useState<Record<string, CustomAgent>>({});
  const [draftDrivers, setDraftDrivers] = useState<Record<string, ExternalAgentDriver>>({});

  useEffect(() => {
    void listCustomAgentTemplates()
      .then(setTemplates)
      .catch(() => {});
  }, []);

  const currentAgent = (a: CustomAgent): CustomAgent => draftAgents[a.id] ?? a;
  const currentDriver = (d: ExternalAgentDriver): ExternalAgentDriver => draftDrivers[d.id] ?? d;

  const patchAgentDraft = (id: string, base: CustomAgent, patch: Partial<CustomAgent>) => {
    setDraftAgents((prev) => ({
      ...prev,
      [id]: { ...(prev[id] ?? base), ...patch },
    }));
  };

  const patchDriverDraft = (
    id: string,
    base: ExternalAgentDriver,
    patch: Partial<ExternalAgentDriver>,
  ) => {
    setDraftDrivers((prev) => ({
      ...prev,
      [id]: { ...(prev[id] ?? base), ...patch },
    }));
  };

  const handleSaveAgent = async (agent: CustomAgent) => {
    setErrorMsg('');
    try {
      await saveCustomAgent(agent);
      setDraftAgents((prev) => {
        const next = { ...prev };
        delete next[agent.id];
        return next;
      });
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleCreateAgent = async (template?: CustomAgent) => {
    const suffix = Date.now().toString(36).slice(-4);
    const base: CustomAgent = template
      ? { ...template, id: `${template.id}-${suffix}`, source: 'user', updatedAt: 0 }
      : {
          id: `agent-${suffix}`,
          name: `Custom Agent ${suffix}`,
          source: 'user',
          enabled: true,
          systemPrompt: 'You are a helpful specialist assistant.',
          outputStyle: 'balanced',
          model: { providerId: '', modelId: '', temperature: 0.7 },
          tools: { memoryPolicy: 'shared' },
          appearance: {},
          updatedAt: 0,
        };
    await handleSaveAgent(base);
  };

  const handleDeleteAgent = async (agent: CustomAgent) => {
    const ok = await confirmDialog({
      message: t('ui.chat-settings.custom-agent-delete-confirm', agent.name),
      danger: true,
    });
    if (!ok) return;
    setErrorMsg('');
    try {
      await deleteCustomAgent(agent.id);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handlePreviewPrompt = async (agent: CustomAgent) => {
    setErrorMsg('');
    try {
      const rendered = await renderCustomAgentPrompt(agent.id, {
        workspace: 'nomi-workbench',
        topic: agent.name,
        audience: 'developers',
      });
      setPromptPreview((prev) => ({ ...prev, [agent.id]: rendered }));
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleSaveDriver = async (driver: ExternalAgentDriver) => {
    setErrorMsg('');
    try {
      await saveExternalAgentDriver(driver);
      setDraftDrivers((prev) => {
        const next = { ...prev };
        delete next[driver.id];
        return next;
      });
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleCreateDriver = async () => {
    const suffix = Date.now().toString(36).slice(-4);
    await handleSaveDriver({
      id: `driver-${suffix}`,
      name: `External Driver ${suffix}`,
      source: 'user',
      enabled: true,
      protocol: 'exec',
      command: 'echo',
      args: ['{{prompt}}'],
      allowLoopback: false,
      timeoutMs: 30000,
      updatedAt: 0,
    });
  };

  const handleDeleteDriver = async (driver: ExternalAgentDriver) => {
    const ok = await confirmDialog({
      message: t('ui.chat-settings.ext-agent-delete-confirm', driver.name),
      danger: true,
    });
    if (!ok) return;
    setErrorMsg('');
    try {
      await deleteExternalAgentDriver(driver.id);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleProbeDriver = async (driver: ExternalAgentDriver) => {
    setErrorMsg('');
    try {
      const res = await probeExternalAgentDriver(driver.id);
      setProbeMap((prev) => ({ ...prev, [driver.id]: res }));
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  return (
    <div className={styles.root}>
      {errorMsg && <div className={styles.errorText}>{errorMsg}</div>}

      <SettingsGroup
        title={t('ui.chat-settings.custom-agents-title')}
        description={t('ui.chat-settings.custom-agents-desc')}
        actions={
          <div className={styles.rowGroup}>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => void handleCreateAgent()}
              data-testid="custom-agent-add"
            >
              <Icon icon={IconPlus} size={14} />
              {t('ui.chat-settings.custom-agent-new')}
            </Button>
          </div>
        }
      >
        {templates.length > 0 && (
          <div className={styles.chipRow}>
            {templates.map((tpl) => (
              <button
                key={tpl.id}
                type="button"
                className={styles.chip}
                onClick={() => void handleCreateAgent(tpl)}
              >
                {t('ui.chat-settings.custom-agent-from-template')}: {tpl.name}
              </button>
            ))}
          </div>
        )}

        <div className={styles.cardList}>
          {agents.length === 0 && (
            <div className={styles.cardSub}>{t('ui.chat-settings.agent-empty')}</div>
          )}
          {agents.map((rawAgent) => {
            const agent = currentAgent(rawAgent);
            const isPlugin = rawAgent.source.startsWith('plugin:');
            const preview = promptPreview[agent.id];
            return (
              <div
                key={agent.id}
                className={styles.card}
                data-testid={`custom-agent-card-${agent.id}`}
              >
                <div className={styles.cardHeader}>
                  <div className={styles.cardTitle}>
                    <span>{agent.name}</span>
                    <Badge tone="neutral">{agent.id}</Badge>
                    {isPlugin && <Badge tone="accent">{rawAgent.source}</Badge>}
                  </div>
                  <div className={styles.rowGroup}>
                    <Switch
                      checked={agent.enabled}
                      onChange={(enabled) => {
                        const updated = { ...agent, enabled };
                        void handleSaveAgent(updated);
                      }}
                      aria-label={agent.name}
                    />
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => void handlePreviewPrompt(agent)}
                    >
                      <Icon icon={IconPlayerPlay} size={14} />
                      {t('ui.chat-settings.custom-agent-preview-prompt')}
                    </Button>
                    {!isPlugin && (
                      <>
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => void handleSaveAgent(agent)}
                        >
                          <Icon icon={IconCheck} size={14} />
                          {t('ui.chat-settings.agent-save-action')}
                        </Button>
                        <IconButton
                          icon={<IconTrash size={14} />}
                          label={t('ui.chat-settings.custom-agent-delete-confirm', agent.name)}
                          size="sm"
                          onClick={() => void handleDeleteAgent(rawAgent)}
                        />
                      </>
                    )}
                  </div>
                </div>

                <div className={styles.grid2}>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>
                      {t('ui.chat-settings.custom-agent-name')}
                    </span>
                    <Input
                      value={agent.name}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchAgentDraft(agent.id, rawAgent, { name: e.target.value })
                      }
                    />
                  </div>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>
                      {t('ui.chat-settings.custom-agent-prefix')}
                    </span>
                    <Input
                      value={agent.triggerPrefix ?? ''}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchAgentDraft(agent.id, rawAgent, { triggerPrefix: e.target.value })
                      }
                    />
                  </div>
                </div>

                <div className={styles.grid2}>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>
                      {t('ui.chat-settings.custom-agent-output-style')}
                    </span>
                    <Select
                      size="sm"
                      value={agent.outputStyle}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchAgentDraft(agent.id, rawAgent, {
                          outputStyle: e.target.value as CustomAgentOutputStyle,
                        })
                      }
                      options={[
                        { value: 'concise', label: 'Concise' },
                        { value: 'balanced', label: 'Balanced' },
                        { value: 'detailed', label: 'Detailed' },
                      ]}
                    />
                  </div>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>
                      {t('ui.chat-settings.custom-agent-memory-policy')}
                    </span>
                    <Select
                      size="sm"
                      value={agent.tools.memoryPolicy}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchAgentDraft(agent.id, rawAgent, {
                          tools: {
                            ...agent.tools,
                            memoryPolicy: e.target.value as CustomAgentMemoryPolicy,
                          },
                        })
                      }
                      options={[
                        {
                          value: 'shared',
                          label: t('ui.chat-settings.custom-agent-memory-shared'),
                        },
                        {
                          value: 'isolated',
                          label: t('ui.chat-settings.custom-agent-memory-isolated'),
                        },
                        {
                          value: 'readonly',
                          label: t('ui.chat-settings.custom-agent-memory-readonly'),
                        },
                        { value: 'none', label: t('ui.chat-settings.custom-agent-memory-none') },
                      ]}
                    />
                  </div>
                </div>

                <div className={styles.field}>
                  <span className={styles.fieldLabel}>
                    {t('ui.chat-settings.custom-agent-prompt')}
                  </span>
                  <textarea
                    className={styles.codeArea}
                    value={agent.systemPrompt}
                    disabled={isPlugin}
                    onChange={(e) =>
                      patchAgentDraft(agent.id, rawAgent, { systemPrompt: e.target.value })
                    }
                  />
                </div>

                {preview && <pre className={styles.codeArea}>{preview}</pre>}
              </div>
            );
          })}
        </div>
      </SettingsGroup>

      <SettingsGroup
        title={t('ui.chat-settings.ext-agents-title')}
        description={t('ui.chat-settings.ext-agents-desc')}
        actions={
          <Button
            size="sm"
            variant="secondary"
            onClick={() => void handleCreateDriver()}
            data-testid="ext-agent-add"
          >
            <Icon icon={IconPlus} size={14} />
            {t('ui.chat-settings.ext-agent-new')}
          </Button>
        }
      >
        <div className={styles.cardList}>
          {drivers.length === 0 && (
            <div className={styles.cardSub}>{t('ui.chat-settings.ext-agent-empty')}</div>
          )}
          {drivers.map((rawDriver) => {
            const driver = currentDriver(rawDriver);
            const isPlugin = rawDriver.source.startsWith('plugin:');
            const isHttp = driver.protocol === 'http-openai' || driver.protocol === 'http-sse';
            const probe = probeMap[driver.id];
            return (
              <div
                key={driver.id}
                className={styles.card}
                data-testid={`ext-driver-card-${driver.id}`}
              >
                <div className={styles.cardHeader}>
                  <div className={styles.cardTitle}>
                    <span>{driver.name}</span>
                    <Badge tone="neutral">{driver.protocol}</Badge>
                    {isPlugin && <Badge tone="accent">{rawDriver.source}</Badge>}
                  </div>
                  <div className={styles.rowGroup}>
                    <Switch
                      checked={driver.enabled}
                      onChange={(enabled) => void handleSaveDriver({ ...driver, enabled })}
                      aria-label={driver.name}
                    />
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => void handleProbeDriver(driver)}
                    >
                      <Icon icon={IconPlayerPlay} size={14} />
                      {t('ui.chat-settings.ext-agent-probe')}
                    </Button>
                    {!isPlugin && (
                      <>
                        <Button
                          size="sm"
                          variant="secondary"
                          onClick={() => void handleSaveDriver(driver)}
                        >
                          <Icon icon={IconCheck} size={14} />
                          {t('ui.chat-settings.agent-save-action')}
                        </Button>
                        <IconButton
                          icon={<IconTrash size={14} />}
                          label={t('ui.chat-settings.ext-agent-delete-confirm', driver.name)}
                          size="sm"
                          onClick={() => void handleDeleteDriver(rawDriver)}
                        />
                      </>
                    )}
                  </div>
                </div>

                <div className={styles.grid2}>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>
                      {t('ui.chat-settings.ext-agent-name')}
                    </span>
                    <Input
                      value={driver.name}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchDriverDraft(driver.id, rawDriver, { name: e.target.value })
                      }
                    />
                  </div>
                  <div className={styles.field}>
                    <span className={styles.fieldLabel}>
                      {t('ui.chat-settings.ext-agent-protocol')}
                    </span>
                    <Select
                      size="sm"
                      value={driver.protocol}
                      disabled={isPlugin}
                      onChange={(e) =>
                        patchDriverDraft(driver.id, rawDriver, {
                          protocol: e.target.value as ExternalAgentProtocol,
                        })
                      }
                      options={[
                        { value: 'acp', label: 'ACP (Agent Client Protocol)' },
                        { value: 'stream-json', label: 'Stream-JSON CLI' },
                        { value: 'exec', label: 'Exec CLI' },
                        { value: 'http-openai', label: 'HTTP OpenAI Compatible' },
                        { value: 'http-sse', label: 'HTTP SSE Stream' },
                      ]}
                    />
                  </div>
                </div>

                {isHttp ? (
                  <>
                    <div className={styles.field}>
                      <span className={styles.fieldLabel}>
                        {t('ui.chat-settings.ext-agent-endpoint')}
                      </span>
                      <Input
                        value={driver.endpoint ?? ''}
                        disabled={isPlugin}
                        onChange={(e) =>
                          patchDriverDraft(driver.id, rawDriver, { endpoint: e.target.value })
                        }
                      />
                    </div>
                    <SettingRow title={t('ui.chat-settings.ext-agent-allow-loopback')}>
                      <Switch
                        checked={driver.allowLoopback}
                        disabled={isPlugin}
                        onChange={(allowLoopback) =>
                          patchDriverDraft(driver.id, rawDriver, { allowLoopback })
                        }
                        aria-label={t('ui.chat-settings.ext-agent-allow-loopback')}
                      />
                    </SettingRow>
                  </>
                ) : (
                  <div className={styles.grid2}>
                    <div className={styles.field}>
                      <span className={styles.fieldLabel}>
                        {t('ui.chat-settings.ext-agent-command')}
                      </span>
                      <Input
                        value={driver.command ?? ''}
                        disabled={isPlugin}
                        onChange={(e) =>
                          patchDriverDraft(driver.id, rawDriver, { command: e.target.value })
                        }
                      />
                    </div>
                    <div className={styles.field}>
                      <span className={styles.fieldLabel}>
                        {t('ui.chat-settings.ext-agent-args')}
                      </span>
                      <Input
                        value={(driver.args ?? []).join(', ')}
                        disabled={isPlugin}
                        onChange={(e) =>
                          patchDriverDraft(driver.id, rawDriver, {
                            args: e.target.value
                              .split(',')
                              .map((s) => s.trim())
                              .filter(Boolean),
                          })
                        }
                      />
                    </div>
                  </div>
                )}

                {probe && (
                  <div className={probe.available ? styles.cardSub : styles.errorText}>
                    {probe.available
                      ? t('ui.chat-settings.ext-agent-probe-ok', String(probe.latencyMs))
                      : t('ui.chat-settings.ext-agent-probe-fail', probe.error ?? 'unknown')}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      </SettingsGroup>
    </div>
  );
};
