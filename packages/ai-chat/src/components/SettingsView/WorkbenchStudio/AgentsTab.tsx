import { Button, Icon, Notice, SettingsGroup, t } from '@nomi-ai/ui';
import { IconCheck, IconPlus, IconRotate2 } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import {
  deleteCustomAgent,
  listCustomAgentTemplates,
  renderCustomAgentPrompt,
  saveCustomAgent,
  type CustomAgent,
} from '../../../services/customAgents';
import {
  deleteExternalAgentDriver,
  probeExternalAgentDriver,
  saveExternalAgentDriver,
  type ExternalAgentDriver,
  type ExternalAgentProbeResult,
} from '../../../services/extAgents';
import { confirmDialog } from '../../ConfirmDialog';

import { CustomAgentCard } from './CustomAgentCard';
import { ExternalAgentCard } from './ExternalAgentCard';
import { useStudioDrafts, type StudioDraftsController } from './useStudioDrafts';
import styles from './WorkbenchStudioSection.module.css';

interface Props {
  drafts?: StudioDraftsController;
}

const AgentsTabInner: React.FC<{ drafts: StudioDraftsController }> = ({ drafts }) => {
  const { agents, drivers } = drafts;
  const [templates, setTemplates] = useState<CustomAgent[]>([]);
  const [errorMsg, setErrorMsg] = useState('');
  const [promptPreview, setPromptPreview] = useState<Record<string, string>>({});
  const [probeMap, setProbeMap] = useState<Record<string, ExternalAgentProbeResult>>({});

  useEffect(() => {
    void listCustomAgentTemplates()
      .then(setTemplates)
      .catch(() => {});
  }, []);

  const handleSaveAgent = async (agent: CustomAgent) => {
    setErrorMsg('');
    try {
      await drafts.saveAgent(agent);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleToggleAgentEnabled = async (raw: CustomAgent, enabled: boolean) => {
    setErrorMsg('');
    const dirty = drafts.isAgentDirty(raw.id);
    const cur = drafts.getAgent(raw);
    try {
      await saveCustomAgent({ ...raw, enabled });
      if (dirty) {
        drafts.patchAgent(raw.id, { ...raw, enabled }, { ...cur, enabled });
      }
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
      drafts.discardAgent(agent.id);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handlePreviewPrompt = async (agent: CustomAgent) => {
    setErrorMsg('');
    try {
      if (!agent.source.startsWith('plugin:') && drafts.isAgentDirty(agent.id)) {
        await drafts.saveAgent(agent);
      }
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
      await drafts.saveDriver(driver);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleToggleDriverEnabled = async (raw: ExternalAgentDriver, enabled: boolean) => {
    setErrorMsg('');
    const dirty = drafts.isDriverDirty(raw.id);
    const cur = drafts.getDriver(raw);
    try {
      await saveExternalAgentDriver({ ...raw, enabled });
      if (dirty) {
        drafts.patchDriver(raw.id, { ...raw, enabled }, { ...cur, enabled });
      }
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
      args: ['--', '{{prompt}}'],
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
      drafts.discardDriver(driver.id);
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  const handleProbeDriver = async (driver: ExternalAgentDriver) => {
    setErrorMsg('');
    try {
      if (!driver.source.startsWith('plugin:') && drafts.isDriverDirty(driver.id)) {
        await drafts.saveDriver(driver);
      }
      const res = await probeExternalAgentDriver(driver.id);
      setProbeMap((prev) => ({ ...prev, [driver.id]: res }));
    } catch (err) {
      setErrorMsg(String(err));
    }
  };

  return (
    <div className={styles.root} data-testid="custom-agents-tab">
      {drafts.dirtyAgentCount > 0 && (
        <Notice tone="warning" className={styles.unsavedBar} data-testid="workbench-unsaved-bar">
          <span>{t('ui.workbench.unsaved-changes', String(drafts.dirtyAgentCount))}</span>
          <div className={styles.rowGroup}>
            <Button
              size="sm"
              variant="ghost"
              onClick={drafts.discardAgentAndDriverDrafts}
              disabled={drafts.savingAll}
              data-testid="workbench-discard-all-btn"
            >
              <Icon icon={IconRotate2} size={14} />
              {t('ui.workbench.discard-all')}
            </Button>
            <Button
              size="sm"
              variant="primary"
              onClick={() => void drafts.saveAgentAndDriverDrafts()}
              disabled={drafts.savingAll}
              data-testid="workbench-save-all-btn"
            >
              <Icon icon={IconCheck} size={14} />
              {t('ui.workbench.save-all')}
            </Button>
          </div>
        </Notice>
      )}

      {(errorMsg || drafts.saveAllError) && (
        <div className={styles.errorText}>{errorMsg || drafts.saveAllError}</div>
      )}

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
              agent={drafts.getAgent(rawAgent)}
              isDirty={drafts.isAgentDirty(rawAgent.id)}
              preview={promptPreview[rawAgent.id]}
              onPatch={drafts.patchAgent}
              onSave={(agent) => void handleSaveAgent(agent)}
              onDiscard={drafts.discardAgent}
              onToggleEnabled={(raw, en) => void handleToggleAgentEnabled(raw, en)}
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
              driver={drafts.getDriver(rawDriver)}
              isDirty={drafts.isDriverDirty(rawDriver.id)}
              probe={probeMap[rawDriver.id]}
              onPatch={drafts.patchDriver}
              onSave={(driver) => void handleSaveDriver(driver)}
              onDiscard={drafts.discardDriver}
              onToggleEnabled={(raw, en) => void handleToggleDriverEnabled(raw, en)}
              onDelete={(raw) => void handleDeleteDriver(raw)}
              onProbe={(driver) => void handleProbeDriver(driver)}
            />
          ))}
        </div>
      </SettingsGroup>
    </div>
  );
};

const StandaloneAgentsTab: React.FC = () => {
  const drafts = useStudioDrafts();
  return <AgentsTabInner drafts={drafts} />;
};

export const AgentsTab: React.FC<Props> = ({ drafts }) =>
  drafts ? <AgentsTabInner drafts={drafts} /> : <StandaloneAgentsTab />;
