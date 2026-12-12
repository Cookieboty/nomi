import { Badge, Button, EmptyState, Icon, t } from '@nomi-ai/ui';
import { IconHistory, IconPlayerStop, IconRadar } from '@tabler/icons-react';
import React from 'react';

import { BotRecovery } from './BotRecovery';
import styles from './Bots.module.css';
import type { BotRun } from './DagEditor/types';

interface BotRunsPanelProps {
  runs: BotRun[];
  onOpenConnectors: () => void;
  onOpenSettings: () => void;
  onSwitchToDag: () => void;
  busy: boolean;
  onInspectXRay: (runId: string) => void;
  onCancelRun: (runId: string) => void;
}

function statusTone(status: string): 'success' | 'danger' | 'warning' | 'accent' | 'neutral' {
  if (status === 'completed') return 'success';
  if (status === 'failed' || status === 'dead_lettered' || status === 'cancelled') return 'danger';
  if (status === 'waiting_approval') return 'warning';
  if (status === 'running' || status === 'queued') return 'accent';
  return 'neutral';
}

export const BotRunsPanel: React.FC<BotRunsPanelProps> = ({
  runs,
  onOpenConnectors,
  onOpenSettings,
  onSwitchToDag,
  busy,
  onInspectXRay,
  onCancelRun,
}) => (
  <div className={styles.content}>
    <div className={styles.card}>
      <strong>{t('ui.bots.runs-history')}</strong>
      {runs.length === 0 ? (
        <EmptyState
          icon={IconHistory}
          title={t('ui.bots.empty-runs')}
          description={t('ui.bots.runs-empty-desc')}
        />
      ) : (
        <table className={styles.table}>
          <thead>
            <tr>
              <th>{t('ui.bots.col-id')}</th>
              <th>{t('ui.cli-monitor.status')}</th>
              <th>{t('ui.bots.node-trigger')}</th>
              <th>{t('ui.bots.xray-tokens')}</th>
              <th>{t('ui.foundation.action')}</th>
            </tr>
          </thead>
          <tbody>
            {runs.map((r) => (
              <tr key={r.id}>
                <td>
                  <code>{r.id.slice(0, 8)}</code>
                </td>
                <td>
                  <Badge tone={statusTone(r.status)}>{r.status}</Badge>
                </td>
                <td>{r.triggerKind}</td>
                <td>{r.usage?.totalTokens ?? 0}</td>
                <td>
                  <div className={styles.row}>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={busy}
                      onClick={() => onInspectXRay(r.id)}
                    >
                      <Icon icon={IconRadar} size={14} />
                      {t('ui.bots.inspect-xray')}
                    </Button>
                    {r.error && (r.status === 'failed' || r.status === 'dead_lettered') && (
                      <BotRecovery
                        message={r.error}
                        onOpenSettings={onOpenSettings}
                        onOpenConnectors={onOpenConnectors}
                        onSwitchToDag={onSwitchToDag}
                      />
                    )}
                    {(r.status === 'running' || r.status === 'queued') && (
                      <Button
                        size="sm"
                        variant="danger"
                        disabled={busy}
                        onClick={() => onCancelRun(r.id)}
                      >
                        <Icon icon={IconPlayerStop} size={14} />
                        {t('ui.bots.cancel-run')}
                      </Button>
                    )}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  </div>
);
