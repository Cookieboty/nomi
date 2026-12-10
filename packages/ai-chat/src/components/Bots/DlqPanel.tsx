import { t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BotDLQEntry } from './DagEditor/types';

export const DlqPanel: React.FC<{
  items: BotDLQEntry[];
  onReplay: (id: string, payloadOverride?: Record<string, unknown>) => Promise<void> | void;
  onDismiss: (id: string) => Promise<void> | void;
}> = ({ items, onReplay, onDismiss }) => {
  const [overrideById, setOverrideById] = useState<Record<string, string>>({});
  const [errMsg, setErrMsg] = useState('');

  if (items.length === 0) {
    return (
      <div className={styles.card}>
        <span className={styles.muted}>{t('ui.bots.empty-dlq')}</span>
      </div>
    );
  }

  return (
    <>
      {errMsg && <div className={styles.card}>{errMsg}</div>}
      {items.map((item) => {
        const rawPayload =
          overrideById[item.id] ?? JSON.stringify(item.triggerPayload ?? {}, null, 2);
        return (
          <div key={item.id} className={styles.card}>
            <div className={styles.rowBetween}>
              <strong>
                {item.failedNodeId || item.runId} — {item.errorMessage}
              </strong>
              <span className={styles.badgeNeutral}>
                {t('ui.bots.dlq-retries', item.retryCount)}
              </span>
            </div>

            <div className={styles.muted}>
              Checkpoints: {item.checkpoints?.length ?? 0} · Ledger Snapshot:{' '}
              {item.ledgerSnapshot?.length ?? 0}
            </div>

            <textarea
              aria-label={t('ui.bots.dlq-payload-override')}
              className={styles.textarea}
              value={rawPayload}
              onChange={(e) => setOverrideById((prev) => ({ ...prev, [item.id]: e.target.value }))}
            />

            <div className={styles.row}>
              <button
                type="button"
                className={`${styles.btn} ${styles.btnPrimary}`}
                onClick={() => {
                  try {
                    const parsed = rawPayload.trim()
                      ? (JSON.parse(rawPayload) as Record<string, unknown>)
                      : undefined;
                    setErrMsg('');
                    void onReplay(item.id, parsed);
                  } catch (err) {
                    setErrMsg(err instanceof Error ? err.message : String(err));
                  }
                }}
              >
                {t('ui.bots.dlq-replay')}
              </button>
              <button type="button" className={styles.btn} onClick={() => void onDismiss(item.id)}>
                {t('ui.bots.dlq-dismiss')}
              </button>
            </div>
          </div>
        );
      })}
    </>
  );
};
