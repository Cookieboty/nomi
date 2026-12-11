import { Badge, Button, EmptyState, Input, Notice, Textarea, t, useLocale } from '@nomi-ai/ui';
import { IconAlertTriangle, IconShieldCheck } from '@tabler/icons-react';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BotHITLInboxItem } from './DagEditor/types';

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

export const InboxPanel: React.FC<{
  items: BotHITLInboxItem[];
  onResolve: (
    id: string,
    resolution: { action: string; feedback?: string; payload?: Record<string, unknown> },
  ) => Promise<void> | void;
}> = ({ items, onResolve }) => {
  useLocale();
  const [feedbackById, setFeedbackById] = useState<Record<string, string>>({});
  const [payloadById, setPayloadById] = useState<Record<string, string>>({});
  const [parseErr, setParseErr] = useState<string>('');
  const [busyId, setBusyId] = useState<string>('');

  if (items.length === 0) {
    return (
      <EmptyState
        icon={IconShieldCheck}
        title={t('ui.bots.empty-inbox')}
        description={t('ui.bots.inbox-empty-desc')}
      />
    );
  }

  const runResolve = async (
    id: string,
    resolution: { action: string; feedback?: string; payload?: Record<string, unknown> },
  ) => {
    setBusyId(id);
    setParseErr('');
    try {
      await onResolve(id, resolution);
    } catch (err) {
      setParseErr(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId('');
    }
  };

  return (
    <>
      {parseErr && (
        <div className={styles.errorBanner} role="alert">
          <span>{parseErr}</span>
          <Button size="sm" variant="secondary" onClick={() => setParseErr('')}>
            {t('ui.providers-schedule.close')}
          </Button>
        </div>
      )}
      {items.map((item) => {
        const draftPayload = payloadById[item.id] ?? JSON.stringify(item.impactDiff ?? {}, null, 2);
        const fb = feedbackById[item.id] ?? '';
        const allowed = new Set(
          item.allowedActions && item.allowedActions.length > 0
            ? item.allowedActions
            : ['approve', 'edit_payload', 'reject_with_feedback', 'abort'],
        );
        const isBusy = busyId === item.id;

        return (
          <div key={item.id} className={styles.card}>
            <div className={styles.rowBetween}>
              <strong>{item.title || item.targetAction || item.nodeId}</strong>
              <Badge tone="neutral">{item.provenance.triggerKind}</Badge>
            </div>

            {item.provenance.tainted && (
              <Notice tone="warning" icon={IconAlertTriangle}>
                {t('ui.bots.tainted-source')} · {item.provenance.summary}
              </Notice>
            )}

            <div className={styles.muted}>
              Bot: {item.botId} · Run: {item.runId}
              {item.provenance.causationId
                ? ` · Causation: ${item.provenance.causationId}`
                : ''}{' '}
              {!item.provenance.tainted && item.provenance.summary
                ? ` · ${item.provenance.summary}`
                : ''}
            </div>

            {allowed.has('edit_payload') ? (
              <div>
                <div className={styles.muted}>{t('ui.bots.impact-diff')}</div>
                <Textarea
                  aria-label={t('ui.bots.impact-diff')}
                  className={styles.monoArea}
                  value={draftPayload}
                  onChange={(e) =>
                    setPayloadById((prev) => ({ ...prev, [item.id]: e.target.value }))
                  }
                />
              </div>
            ) : (
              item.impactDiff &&
              Object.keys(item.impactDiff).length > 0 && (
                <div>
                  <div className={styles.muted}>{t('ui.bots.impact-diff')}</div>
                  <pre className={styles.pre}>{JSON.stringify(item.impactDiff, null, 2)}</pre>
                </div>
              )
            )}

            <div className={styles.row}>
              {allowed.has('reject_with_feedback') && (
                <Input
                  size="sm"
                  aria-label={t('ui.bots.reject-feedback-placeholder')}
                  placeholder={t('ui.bots.reject-feedback-placeholder')}
                  value={fb}
                  onChange={(e) =>
                    setFeedbackById((prev) => ({ ...prev, [item.id]: e.target.value }))
                  }
                />
              )}
              {allowed.has('approve') && (
                <Button
                  size="sm"
                  variant="primary"
                  disabled={isBusy}
                  onClick={() => void runResolve(item.id, { action: 'approve' })}
                >
                  {t('ui.bots.action-approve')}
                </Button>
              )}
              {allowed.has('edit_payload') && (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={isBusy}
                  onClick={() => {
                    try {
                      const parsed = JSON.parse(draftPayload) as unknown;
                      if (!isPlainObject(parsed)) {
                        setParseErr(String(t('ui.bots.err-invalid-json-object')));
                        return;
                      }
                      void runResolve(item.id, { action: 'edit_payload', payload: parsed });
                    } catch (err) {
                      setParseErr(err instanceof Error ? err.message : String(err));
                    }
                  }}
                >
                  {t('ui.bots.action-edit-approve')}
                </Button>
              )}
              {allowed.has('reject_with_feedback') && (
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={isBusy || !fb.trim()}
                  onClick={() => {
                    if (!fb.trim()) return;
                    void runResolve(item.id, {
                      action: 'reject_with_feedback',
                      feedback: fb.trim(),
                    });
                  }}
                >
                  {t('ui.bots.action-reject')}
                </Button>
              )}
              {allowed.has('abort') && (
                <Button
                  size="sm"
                  variant="danger"
                  disabled={isBusy}
                  onClick={() => void runResolve(item.id, { action: 'abort' })}
                >
                  {t('ui.bots.action-abort')}
                </Button>
              )}
            </div>
          </div>
        );
      })}
    </>
  );
};
