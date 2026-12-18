import {
  Badge,
  Button,
  EmptyState,
  Icon,
  Input,
  Notice,
  Textarea,
  t,
  useLocale,
} from '@nomi-ai/ui';
import { IconAlertTriangle, IconRestore, IconShieldCheck } from '@tabler/icons-react';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BotHITLInboxItem } from './DagEditor/types';

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

export const InboxPanel: React.FC<{
  items: BotHITLInboxItem[];
  inlineReply?: string;
  onResolve: (
    id: string,
    resolution: { action: string; feedback?: string; payload?: Record<string, unknown> },
  ) => Promise<void> | void;
}> = ({ items, inlineReply, onResolve }) => {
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
        const diff = item.impactDiff ?? {};
        const work =
          ['bot.decision', 'bot.identity', 'bot.uncertain', 'bot.public_page'].includes(
            item.targetAction ?? '',
          ) && !item.provenance.tainted;
        const plan =
          work && Array.isArray(diff.plan)
            ? diff.plan.filter((step): step is string => typeof step === 'string').slice(0, 16)
            : [];
        const completed =
          typeof diff.completed === 'number'
            ? Math.min(plan.length, Math.max(0, Math.floor(diff.completed)))
            : 0;
        const connector =
          item.targetAction !== 'hitl_gate' &&
          typeof diff.action === 'string' &&
          isPlainObject(diff.params);
        const original = connector ? (diff.params as Record<string, unknown>) : diff;
        const originalText = JSON.stringify(original, null, 2);
        const draftPayload = payloadById[item.id] ?? originalText;
        const dirty = draftPayload !== originalText;
        const summary =
          item.provenance.summary?.trim() || (item.targetAction === 'hitl_gate' ? inlineReply : '');
        const fb = feedbackById[item.id] ?? '';
        const allowed = new Set(
          item.allowedActions && item.allowedActions.length > 0
            ? item.allowedActions
            : ['approve', 'edit_payload', 'reject_with_feedback', 'abort'],
        );
        const isBusy = Boolean(busyId);

        return (
          <div
            key={item.id}
            className={styles.card + ' ' + styles.approval}
            aria-busy={busyId === item.id}
          >
            <div className={styles.rowBetween}>
              <strong>{item.title || item.targetAction || item.nodeId}</strong>
              {(!inlineReply || item.provenance.triggerKind !== 'manual') && (
                <Badge tone="neutral">{item.provenance.triggerKind}</Badge>
              )}
            </div>

            {item.provenance.tainted && (
              <Notice tone="warning" icon={IconAlertTriangle}>
                {t('ui.bots.tainted-source')}
              </Notice>
            )}

            {summary && <div className={styles.approvalSummary}>{summary}</div>}
            {connector && (
              <div className={styles.row}>
                <code>{String(diff.action)}</code>
                {typeof diff.connectionId === 'string' && diff.connectionId && (
                  <span className={styles.muted}>
                    {t('ui.bots.connector-id')}: {diff.connectionId}
                  </span>
                )}
              </div>
            )}
            {inlineReply === undefined && (
              <div className={styles.muted}>
                {item.botId} · {item.runId}
                {item.provenance.causationId && ' · ' + item.provenance.causationId}
              </div>
            )}

            {work ? (
              plan.length > 0 && (
                <div>
                  <strong>{t('ui.bots.work-progress', completed, plan.length)}</strong>
                  <ol>
                    {plan.map((step, index) => (
                      <li key={index} aria-current={index === completed ? 'step' : undefined}>
                        {index < completed ? <s>{step}</s> : step}
                      </li>
                    ))}
                  </ol>
                </div>
              )
            ) : allowed.has('edit_payload') &&
              (connector || Object.keys(original).length > 0 || !allowed.has('approve')) ? (
              <div>
                <div className={styles.rowBetween}>
                  <span className={styles.muted}>
                    {t(connector ? 'ui.bots.node-params-json' : 'ui.bots.impact-diff')}
                  </span>
                  {dirty && (
                    <Button
                      size="sm"
                      variant="ghost"
                      disabled={isBusy}
                      onClick={() => {
                        setPayloadById((prev) => ({ ...prev, [item.id]: originalText }));
                        setParseErr('');
                      }}
                    >
                      <Icon icon={IconRestore} size={14} />
                      {t('ui.bots.restore-params')}
                    </Button>
                  )}
                </div>
                <Textarea
                  aria-label={t(connector ? 'ui.bots.node-params-json' : 'ui.bots.impact-diff')}
                  disabled={isBusy}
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
                  aria-label={t(
                    work ? 'ui.bots.work-feedback' : 'ui.bots.reject-feedback-placeholder',
                  )}
                  placeholder={t(
                    work ? 'ui.bots.work-feedback' : 'ui.bots.reject-feedback-placeholder',
                  )}
                  value={fb}
                  onChange={(e) =>
                    setFeedbackById((prev) => ({ ...prev, [item.id]: e.target.value }))
                  }
                />
              )}
              {allowed.has('approve') && !dirty && !(work && fb.trim()) && (
                <Button
                  size="sm"
                  variant="primary"
                  disabled={isBusy}
                  onClick={() => void runResolve(item.id, { action: 'approve' })}
                >
                  {t(
                    work
                      ? item.targetAction === 'bot.public_page'
                        ? 'ui.bots.work-retry'
                        : 'ui.bots.work-continue'
                      : 'ui.bots.action-approve',
                  )}
                </Button>
              )}
              {allowed.has('edit_payload') && (dirty || !allowed.has('approve')) && (
                <Button
                  size="sm"
                  variant="primary"
                  disabled={isBusy}
                  onClick={() => {
                    try {
                      const parsed = JSON.parse(draftPayload) as unknown;
                      if (!isPlainObject(parsed)) {
                        setParseErr(String(t('ui.bots.err-invalid-json-object')));
                        return;
                      }
                      // The kernel merges edits; omitted fields would silently retain their original values.
                      if (
                        Object.keys(original).some(
                          (key) => !Object.prototype.hasOwnProperty.call(parsed, key),
                        )
                      ) {
                        setParseErr(t('ui.bots.missing-params'));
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
                  {t(work ? 'ui.bots.work-reply' : 'ui.bots.action-reject')}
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
