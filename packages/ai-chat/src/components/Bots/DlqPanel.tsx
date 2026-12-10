import { t, useLocale } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BotDLQEntry } from './DagEditor/types';

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

export const DlqPanel: React.FC<{
  items: BotDLQEntry[];
  onReplay: (id: string, payloadOverride?: Record<string, unknown>) => Promise<void> | void;
  onDismiss: (id: string) => Promise<void> | void;
}> = ({ items, onReplay, onDismiss }) => {
  useLocale();
  const [overrideById, setOverrideById] = useState<Record<string, string>>({});
  const [errMsg, setErrMsg] = useState('');
  const [busyId, setBusyId] = useState('');

  if (items.length === 0) {
    return (
      <div className={styles.card}>
        <span className={styles.muted}>{t('ui.bots.empty-dlq')}</span>
      </div>
    );
  }

  return (
    <>
      {errMsg && (
        <div className={styles.errorBanner} role="alert">
          <span>{errMsg}</span>
          <button type="button" className={styles.btn} onClick={() => setErrMsg('')}>
            {t('ui.providers-schedule.close')}
          </button>
        </div>
      )}
      {items.map((item) => {
        const rawPayload =
          overrideById[item.id] ?? JSON.stringify(item.triggerPayload ?? {}, null, 2);
        const isBusy = busyId === item.id;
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
              {t(
                'ui.bots.dlq-meta',
                item.checkpoints?.length ?? 0,
                item.ledgerSnapshot?.length ?? 0,
              )}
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
                disabled={isBusy}
                className={`${styles.btn} ${styles.btnPrimary}`}
                onClick={async () => {
                  let parsed: Record<string, unknown> | undefined;
                  if (rawPayload.trim()) {
                    try {
                      const candidate = JSON.parse(rawPayload) as unknown;
                      if (!isPlainObject(candidate)) {
                        setErrMsg(String(t('ui.bots.err-invalid-json-object')));
                        return;
                      }
                      parsed = candidate;
                    } catch (err) {
                      setErrMsg(err instanceof Error ? err.message : String(err));
                      return;
                    }
                  }
                  setBusyId(item.id);
                  setErrMsg('');
                  try {
                    await onReplay(item.id, parsed);
                  } catch (err) {
                    setErrMsg(err instanceof Error ? err.message : String(err));
                  } finally {
                    setBusyId('');
                  }
                }}
              >
                {t('ui.bots.dlq-replay')}
              </button>
              <button
                type="button"
                disabled={isBusy}
                className={styles.btn}
                onClick={async () => {
                  setBusyId(item.id);
                  setErrMsg('');
                  try {
                    await onDismiss(item.id);
                  } catch (err) {
                    setErrMsg(err instanceof Error ? err.message : String(err));
                  } finally {
                    setBusyId('');
                  }
                }}
              >
                {t('ui.bots.dlq-dismiss')}
              </button>
            </div>
          </div>
        );
      })}
    </>
  );
};
