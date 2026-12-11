import { Button, Icon, SettingsGroup, t } from '@nomi-ai/ui';
import { IconPlus } from '@tabler/icons-react';
import React, { useEffect, useState, useSyncExternalStore } from 'react';

import {
  deleteCustomAgent,
  getCustomAgents,
  listCustomAgentTemplates,
  renderCustomAgentPrompt,
  saveCustomAgent,
  subscribeCustomAgents,
  type CustomAgent,
} from '../../../services/customAgents';
import {
  deleteExternalAgentDriver,
  getExternalAgentDrivers,
  probeExternalAgentDriver,
  saveExternalAgentDriver,
  subscribeExternalAgentDrivers,
  type ExternalAgentDriver,
  type ExternalAgentProbeResult,
} from '../../../services/extAgents';
import { confirmDialog } from '../../ConfirmDialog';

import { CustomAgentCard } from './CustomAgentCard';
import { ExternalAgentCard } from './ExternalAgentCard';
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
    setDraftAgents((prev) => ({ ...prev, [id]: { ...(prev[id] ?? base), ...patch } }));
  };

  const patchDriverDraft = (
    id: string,
    base: ExternalAgentDriver,
    patch: Partial<ExternalAgentDriver>,
  ) => {
    setDraftDrivers((prev) => ({ ...prev, [id]: { ...(prev[id] ?? base), ...patch } }));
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
          name: t('ui.chat-settings.custom-agent-default-name', suffix),
          source: 'user',
          enabled: true,
          systemPrompt: t('ui.chat-settings.custom-agent-default-prompt'),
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
      name: t('ui.chat-settings.ext-agent-default-name', suffix),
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
          {agents.map((rawAgent) => (
            <CustomAgentCard
              key={rawAgent.id}
              rawAgent={rawAgent}
              agent={currentAgent(rawAgent)}
              preview={promptPreview[rawAgent.id]}
              onPatch={patchAgentDraft}
              onSave={(agent) => void handleSaveAgent(agent)}
              onDelete={(raw) => void handleDeleteAgent(raw)}
              onPreview={(agent) => void handlePreviewPrompt(agent)}
            />
          ))}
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
          {drivers.map((rawDriver) => (
            <ExternalAgentCard
              key={rawDriver.id}
              rawDriver={rawDriver}
              driver={currentDriver(rawDriver)}
              probe={probeMap[rawDriver.id]}
              onPatch={patchDriverDraft}
              onSave={(driver) => void handleSaveDriver(driver)}
              onDelete={(raw) => void handleDeleteDriver(raw)}
              onProbe={(driver) => void handleProbeDriver(driver)}
            />
          ))}
        </div>
      </SettingsGroup>
    </div>
  );
};
