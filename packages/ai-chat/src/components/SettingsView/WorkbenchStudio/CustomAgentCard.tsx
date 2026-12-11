import { Badge, Button, Icon, IconButton, Input, Select, Switch, t } from '@nomi-ai/ui';
import { IconCheck, IconPlayerPlay, IconTrash } from '@tabler/icons-react';
import React from 'react';

import type { CustomAgent, CustomAgentOutputStyle } from '../../../services/customAgents';

import styles from './WorkbenchStudioSection.module.css';

interface CustomAgentCardProps {
  rawAgent: CustomAgent;
  agent: CustomAgent;
  preview?: string;
  onPatch: (id: string, base: CustomAgent, patch: Partial<CustomAgent>) => void;
  onSave: (agent: CustomAgent) => void;
  onDelete: (raw: CustomAgent) => void;
  onPreview: (agent: CustomAgent) => void;
}

export const CustomAgentCard: React.FC<CustomAgentCardProps> = ({
  rawAgent,
  agent,
  preview,
  onPatch,
  onSave,
  onDelete,
  onPreview,
}) => {
  const isPlugin = rawAgent.source.startsWith('plugin:');
  return (
    <div className={styles.card} data-testid={`custom-agent-card-${agent.id}`}>
      <div className={styles.cardHeader}>
        <div className={styles.cardTitle}>
          <span>{agent.name}</span>
          <Badge tone="neutral">{agent.id}</Badge>
          {isPlugin && <Badge tone="accent">{rawAgent.source}</Badge>}
        </div>
        <div className={styles.rowGroup}>
          <Switch
            checked={agent.enabled}
            onChange={(enabled) => onSave({ ...agent, enabled })}
            aria-label={agent.name}
          />
          <Button size="sm" variant="ghost" onClick={() => onPreview(agent)}>
            <Icon icon={IconPlayerPlay} size={14} />
            {t('ui.chat-settings.custom-agent-preview-prompt')}
          </Button>
          {!isPlugin && (
            <>
              <Button size="sm" variant="secondary" onClick={() => onSave(agent)}>
                <Icon icon={IconCheck} size={14} />
                {t('ui.chat-settings.agent-save-action')}
              </Button>
              <IconButton
                icon={<IconTrash size={14} />}
                label={t('ui.chat-settings.custom-agent-delete-confirm', agent.name)}
                size="sm"
                onClick={() => onDelete(rawAgent)}
              />
            </>
          )}
        </div>
      </div>

      <div className={styles.grid2}>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.custom-agent-name')}</span>
          <Input
            value={agent.name}
            disabled={isPlugin}
            onChange={(e) => onPatch(agent.id, rawAgent, { name: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.custom-agent-prefix')}</span>
          <Input
            value={agent.triggerPrefix ?? ''}
            disabled={isPlugin}
            onChange={(e) => onPatch(agent.id, rawAgent, { triggerPrefix: e.target.value })}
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
              onPatch(agent.id, rawAgent, {
                outputStyle: e.target.value as CustomAgentOutputStyle,
              })
            }
            options={[
              { value: 'concise', label: t('ui.chat-settings.custom-agent-style-concise') },
              { value: 'balanced', label: t('ui.chat-settings.custom-agent-style-balanced') },
              { value: 'detailed', label: t('ui.chat-settings.custom-agent-style-detailed') },
            ]}
          />
        </div>
      </div>

      <div className={styles.field}>
        <span className={styles.fieldLabel}>{t('ui.chat-settings.custom-agent-prompt')}</span>
        <textarea
          className={styles.codeArea}
          value={agent.systemPrompt}
          disabled={isPlugin}
          onChange={(e) => onPatch(agent.id, rawAgent, { systemPrompt: e.target.value })}
        />
      </div>

      {preview && <pre className={styles.codeArea}>{preview}</pre>}
    </div>
  );
};
