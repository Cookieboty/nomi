import { t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BotHITLInboxItem } from './DagEditor/types';

export const InboxPanel: React.FC<{
  items: BotHITLInboxItem[];
  onResolve: (
    id: string,
    resolution: { action: string; feedback?: string; payload?: Record<string, unknown> },
  ) => Promise<void> | void;
}> = ({ items, onResolve }) => {
  const [feedbackById, setFeedbackById] = useState<Record<string, string>>({});
  const [payloadById, setPayloadById] = useState<Record<string, string>>({});
  const [parseErr, setParseErr] = useState<string>('');

  if (items.length === 0) {
    return (
      <div className={styles.card}>
        <span className={styles.muted}>{t('ui.bots.empty-inbox')}</span>
      </div>
    );
  }

  return (
    <>
      {parseErr && <div className={styles.card}>{parseErr}</div>}
      {items.map((item) => {
        const draftPayload = payloadById[item.id] ?? JSON.stringify(item.impactDiff ?? {}, null, 2);
        const fb = feedbackById[item.id] ?? '';

        return (
          <div key={item.id} className={styles.card}>
            <div className={styles.rowBetween}>
              <strong>{item.title || item.targetAction || item.nodeId}</strong>
              <div className={styles.row}>
                <span className={styles.badgeNeutral}>{item.provenance.triggerKind}</span>
                {item.provenance.tainted && (
                  <span className={styles.taintedTag}>{t('ui.bots.tainted-source')}</span>
                )}
              </div>
            </div>

            <div className={styles.muted}>
              Bot: {item.botId} · Run: {item.runId} · {item.provenance.summary}
            </div>

            <div>
              <div className={styles.muted}>{t('ui.bots.impact-diff')}</div>
              <textarea
                aria-label={t('ui.bots.impact-diff')}
                className={styles.textarea}
                value={draftPayload}
                onChange={(e) => setPayloadById((prev) => ({ ...prev, [item.id]: e.target.value }))}
              />
            </div>

            <div className={styles.row}>
              <input
                className={styles.input}
                placeholder={t('ui.bots.reject-feedback-placeholder')}
                value={fb}
                onChange={(e) =>
                  setFeedbackById((prev) => ({ ...prev, [item.id]: e.target.value }))
                }
              />
              <button
                type="button"
                className={`${styles.btn} ${styles.btnPrimary}`}
                onClick={() => void onResolve(item.id, { action: 'approve' })}
              >
                {t('ui.bots.action-approve')}
              </button>
              <button
                type="button"
                className={styles.btn}
                onClick={() => {
                  try {
                    const parsed = JSON.parse(draftPayload) as Record<string, unknown>;
                    setParseErr('');
                    void onResolve(item.id, { action: 'edit_payload', payload: parsed });
                  } catch (err) {
                    setParseErr(err instanceof Error ? err.message : String(err));
                  }
                }}
              >
                {t('ui.bots.action-edit-approve')}
              </button>
              <button
                type="button"
                className={styles.btn}
                onClick={() => {
                  if (!fb.trim()) return;
                  void onResolve(item.id, {
                    action: 'reject_with_feedback',
                    feedback: fb.trim(),
                  });
                }}
              >
                {t('ui.bots.action-reject')}
              </button>
              <button
                type="button"
                className={`${styles.btn} ${styles.btnDanger}`}
                onClick={() => void onResolve(item.id, { action: 'abort' })}
              >
                {t('ui.bots.action-abort')}
              </button>
            </div>
          </div>
        );
      })}
    </>
  );
};
