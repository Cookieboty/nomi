import { Badge, Button, Icon, IconButton, Input, Select, SettingRow, Switch, t } from '@nomi-ai/ui';
import { IconCheck, IconPlayerPlay, IconTrash } from '@tabler/icons-react';
import React from 'react';

import type {
  ExternalAgentDriver,
  ExternalAgentProbeResult,
  ExternalAgentProtocol,
} from '../../../services/extAgents';

import styles from './WorkbenchStudioSection.module.css';

interface ExternalAgentCardProps {
  rawDriver: ExternalAgentDriver;
  driver: ExternalAgentDriver;
  probe?: ExternalAgentProbeResult;
  onPatch: (id: string, base: ExternalAgentDriver, patch: Partial<ExternalAgentDriver>) => void;
  onSave: (driver: ExternalAgentDriver) => void;
  onDelete: (raw: ExternalAgentDriver) => void;
  onProbe: (driver: ExternalAgentDriver) => void;
}

export const ExternalAgentCard: React.FC<ExternalAgentCardProps> = ({
  rawDriver,
  driver,
  probe,
  onPatch,
  onSave,
  onDelete,
  onProbe,
}) => {
  const isPlugin = rawDriver.source.startsWith('plugin:');
  const isHttp = driver.protocol === 'http-openai' || driver.protocol === 'http-sse';

  return (
    <div className={styles.card} data-testid={`ext-driver-card-${driver.id}`}>
      <div className={styles.cardHeader}>
        <div className={styles.cardTitle}>
          <span>{driver.name}</span>
          <Badge tone="neutral">{driver.protocol}</Badge>
          {isPlugin && <Badge tone="accent">{rawDriver.source}</Badge>}
        </div>
        <div className={styles.rowGroup}>
          <Switch
            checked={driver.enabled}
            onChange={(enabled) => onSave({ ...driver, enabled })}
            aria-label={driver.name}
          />
          <Button size="sm" variant="ghost" onClick={() => onProbe(driver)}>
            <Icon icon={IconPlayerPlay} size={14} />
            {t('ui.chat-settings.ext-agent-probe')}
          </Button>
          {!isPlugin && (
            <>
              <Button size="sm" variant="secondary" onClick={() => onSave(driver)}>
                <Icon icon={IconCheck} size={14} />
                {t('ui.chat-settings.agent-save-action')}
              </Button>
              <IconButton
                icon={<Icon icon={IconTrash} size={14} />}
                label={t('ui.chat-settings.ext-agent-delete-confirm', driver.name)}
                size="sm"
                onClick={() => onDelete(rawDriver)}
              />
            </>
          )}
        </div>
      </div>

      <div className={styles.grid2}>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.ext-agent-name')}</span>
          <Input
            value={driver.name}
            disabled={isPlugin}
            onChange={(e) => onPatch(driver.id, rawDriver, { name: e.target.value })}
          />
        </div>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.ext-agent-protocol')}</span>
          <Select
            size="sm"
            value={driver.protocol}
            disabled={isPlugin}
            onChange={(e) =>
              onPatch(driver.id, rawDriver, {
                protocol: e.target.value as ExternalAgentProtocol,
              })
            }
            options={[
              { value: 'acp', label: t('ui.chat-settings.ext-agent-protocol-acp') },
              {
                value: 'stream-json',
                label: t('ui.chat-settings.ext-agent-protocol-stream-json'),
              },
              { value: 'exec', label: t('ui.chat-settings.ext-agent-protocol-exec') },
              {
                value: 'http-openai',
                label: t('ui.chat-settings.ext-agent-protocol-http-openai'),
              },
              { value: 'http-sse', label: t('ui.chat-settings.ext-agent-protocol-http-sse') },
            ]}
          />
        </div>
      </div>

      {isHttp ? (
        <>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.ext-agent-endpoint')}</span>
            <Input
              value={driver.endpoint ?? ''}
              disabled={isPlugin}
              onChange={(e) => onPatch(driver.id, rawDriver, { endpoint: e.target.value })}
            />
          </div>
          <SettingRow title={t('ui.chat-settings.ext-agent-allow-loopback')}>
            <Switch
              checked={driver.allowLoopback}
              disabled={isPlugin}
              onChange={(allowLoopback) => onPatch(driver.id, rawDriver, { allowLoopback })}
              aria-label={t('ui.chat-settings.ext-agent-allow-loopback')}
            />
          </SettingRow>
        </>
      ) : (
        <div className={styles.grid2}>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.ext-agent-command')}</span>
            <Input
              value={driver.command ?? ''}
              disabled={isPlugin}
              onChange={(e) => onPatch(driver.id, rawDriver, { command: e.target.value })}
            />
          </div>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.ext-agent-args')}</span>
            <Input
              value={(driver.args ?? []).join(', ')}
              disabled={isPlugin}
              onChange={(e) =>
                onPatch(driver.id, rawDriver, {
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
            : t(
                'ui.chat-settings.ext-agent-probe-fail',
                probe.error ?? t('ui.voice-mascot.unknown-error'),
              )}
        </div>
      )}
    </div>
  );
};
