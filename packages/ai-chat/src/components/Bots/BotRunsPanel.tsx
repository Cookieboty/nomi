import { Button, t } from '@nomi-ai/ui';
import React from 'react';

import styles from './Bots.module.css';
import type { BotRun } from './DagEditor/types';

interface BotRunsPanelProps {
  runs: BotRun[];
  busy: boolean;
  onInspectXRay: (runId: string) => void;
  onCancelRun: (runId: string) => void;
}

export const BotRunsPanel: React.FC<BotRunsPanelProps> = ({
  runs,
  busy,
  onInspectXRay,
  onCancelRun,
}) => (
  <div className={styles.content}>
    <div className={styles.card}>
      <strong>{t('ui.bots.runs-history')}</strong>
      {runs.length === 0 ? (
        <div className={styles.muted}>{t('ui.bots.empty-runs')}</div>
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
                <td>{r.id.slice(0, 8)}</td>
                <td>{r.status}</td>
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
                      {t('ui.bots.inspect-xray')}
                    </Button>
                    {(r.status === 'running' || r.status === 'queued') && (
                      <Button
                        size="sm"
                        variant="danger"
                        disabled={busy}
                        onClick={() => onCancelRun(r.id)}
                      >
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
