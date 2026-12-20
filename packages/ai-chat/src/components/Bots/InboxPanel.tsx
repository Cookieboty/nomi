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

const MULTI_PROJECT_STATUS_KEYS: Record<string, string> = {
  isolated: 'ui.bots.multi-project-status-isolated',
  applied: 'ui.bots.multi-project-status-applied',
  conflict_preserved: 'ui.bots.multi-project-status-conflict',
  aborted: 'ui.bots.multi-project-status-aborted',
};

function multiProjectTone(status: string): 'accent' | 'success' | 'warning' | 'danger' | 'neutral' {
  if (status === 'applied' || status === 'all_applied') return 'success';
  if (status === 'conflict_preserved' || status === 'partially_applied') return 'warning';
  if (status === 'aborted') return 'danger';
  if (status === 'isolated') return 'accent';
  return 'neutral';
}

interface MultiProjectDiffItem {
  projectId: string;
  projectName?: string;
  baseBranch?: string;
  branchName?: string;
  status: string;
  changedFiles: string[];
  changedFileCount: number;
  testSummary?: string;
  conflictMsg?: string;
}

function parseMultiProjectDiff(diff: Record<string, unknown>): {
  summary: string;
  aggregateStatus: string;
  retryAttempts: number;
  projects: MultiProjectDiffItem[];
} {
  const summary = typeof diff.summary === 'string' ? diff.summary : '';
  const aggregateStatus = typeof diff.aggregateStatus === 'string' ? diff.aggregateStatus : '';
  const retryAttempts = typeof diff.retryAttempts === 'number' ? diff.retryAttempts : 0;
  const rawList = Array.isArray(diff.projects) ? diff.projects : [];
  const projects: MultiProjectDiffItem[] = rawList
    .filter((p): p is Record<string, unknown> => isPlainObject(p))
    .map((p) => {
      const files = Array.isArray(p.changedFiles)
        ? p.changedFiles.filter((f): f is string => typeof f === 'string')
        : [];
      const count = typeof p.changedFileCount === 'number' ? p.changedFileCount : files.length;
      return {
        projectId: typeof p.projectId === 'string' ? p.projectId : '',
        projectName: typeof p.projectName === 'string' ? p.projectName : undefined,
        baseBranch: typeof p.baseBranch === 'string' ? p.baseBranch : undefined,
        branchName: typeof p.branchName === 'string' ? p.branchName : undefined,
        status: typeof p.status === 'string' ? p.status : 'isolated',
        changedFiles: files,
        changedFileCount: count,
        testSummary: typeof p.testSummary === 'string' ? p.testSummary : undefined,
        conflictMsg: typeof p.conflictMsg === 'string' ? p.conflictMsg : undefined,
      };
    });
  return { summary, aggregateStatus, retryAttempts, projects };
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
        const isMultiProjectReview = item.targetAction === 'bot.multi_project_review';
        const multiDiff = isMultiProjectReview ? parseMultiProjectDiff(diff) : null;
        const work =
          [
            'bot.decision',
            'bot.identity',
            'bot.uncertain',
            'bot.public_page',
            'bot.desktop_handoff',
          ].includes(item.targetAction ?? '') && !item.provenance.tainted;
        const isDesktopHandoff = item.targetAction === 'bot.desktop_handoff';
        const desktopApp = isDesktopHandoff && typeof diff.app === 'string' ? diff.app : '';
        const desktopReason =
          isDesktopHandoff && typeof diff.reason === 'string' ? diff.reason : '';
        const desktopOp =
          isDesktopHandoff && typeof diff.operation === 'string' ? diff.operation : '';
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

            {isMultiProjectReview && multiDiff ? (
              <div className={styles.multiProjectList} data-testid="multi-project-review-card">
                {multiDiff.summary && multiDiff.summary !== summary && (
                  <div className={styles.approvalSummary}>{multiDiff.summary}</div>
                )}
                {multiDiff.aggregateStatus === 'partially_applied' &&
                  multiDiff.retryAttempts >= 2 && (
                    <Notice
                      tone="warning"
                      icon={IconAlertTriangle}
                      data-testid="multi-project-retry-feedback"
                    >
                      {t(
                        'ui.bots.multi-project-retry-still-conflicted',
                        multiDiff.retryAttempts - 1,
                      )}
                    </Notice>
                  )}
                {(multiDiff.aggregateStatus === 'all_applied' ||
                  multiDiff.aggregateStatus === 'partially_applied') && (
                  <div>
                    <Badge tone={multiProjectTone(multiDiff.aggregateStatus)}>
                      {t(
                        multiDiff.aggregateStatus === 'all_applied'
                          ? 'ui.bots.multi-project-all-applied'
                          : 'ui.bots.multi-project-partial',
                      )}
                    </Badge>
                  </div>
                )}
                {multiDiff.projects.map((proj) => {
                  const statusKey = MULTI_PROJECT_STATUS_KEYS[proj.status];
                  return (
                    <div
                      key={proj.projectId || proj.projectName}
                      className={styles.multiProjectRepo}
                    >
                      <div className={styles.rowBetween}>
                        <div className={styles.row}>
                          <strong>{proj.projectName || proj.projectId}</strong>
                          {proj.baseBranch && (
                            <span className={styles.muted}>{proj.baseBranch}</span>
                          )}
                        </div>
                        <Badge tone={multiProjectTone(proj.status)}>
                          {statusKey ? t(statusKey) : proj.status}
                        </Badge>
                      </div>
                      <div className={styles.muted}>
                        {t('ui.bots.multi-project-files-count', proj.changedFileCount)}
                      </div>
                      {proj.changedFiles.length > 0 && (
                        <ul className={styles.multiProjectFiles}>
                          {proj.changedFiles.slice(0, 12).map((f) => (
                            <li key={f}>
                              <code>{f}</code>
                            </li>
                          ))}
                        </ul>
                      )}
                      {proj.testSummary && <div className={styles.muted}>{proj.testSummary}</div>}
                      {proj.branchName && (
                        <div className={styles.muted}>
                          {t('ui.bots.multi-project-branch', proj.branchName)}
                        </div>
                      )}
                      {proj.conflictMsg && (
                        <Notice tone="warning" icon={IconAlertTriangle}>
                          {proj.conflictMsg}
                        </Notice>
                      )}
                    </div>
                  );
                })}
              </div>
            ) : isDesktopHandoff ? (
              <div className={styles.multiProjectList} data-testid="desktop-handoff-card">
                <div className={styles.rowBetween}>
                  {desktopApp && (
                    <Badge tone="warning">{t('ui.bots.desktop-handoff-app', desktopApp)}</Badge>
                  )}
                  {desktopOp && <span className={styles.muted}>{desktopOp}</span>}
                </div>
                {desktopReason && <div className={styles.approvalSummary}>{desktopReason}</div>}
                {plan.length > 0 && (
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
                )}
              </div>
            ) : work ? (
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
              {allowed.has('approve') &&
                !dirty &&
                !(work && fb.trim()) &&
                (isMultiProjectReview && multiDiff?.aggregateStatus === 'partially_applied' ? (
                  <>
                    <Button
                      size="sm"
                      variant="primary"
                      disabled={isBusy}
                      data-testid="multi-project-keep-branch"
                      onClick={() =>
                        void runResolve(item.id, {
                          action: 'approve',
                          payload: { mode: 'keep_branch' },
                        })
                      }
                    >
                      {t('ui.bots.multi-project-keep-branch-complete')}
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={isBusy}
                      data-testid="multi-project-retry-apply"
                      onClick={() => void runResolve(item.id, { action: 'approve' })}
                    >
                      {t('ui.bots.multi-project-retry-apply')}
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={isBusy}
                      data-testid="multi-project-skip-apply"
                      onClick={() =>
                        void runResolve(item.id, {
                          action: 'approve',
                          payload: { mode: 'discard' },
                        })
                      }
                    >
                      {t('ui.bots.multi-project-skip-apply')}
                    </Button>
                  </>
                ) : isMultiProjectReview ? (
                  <>
                    <Button
                      size="sm"
                      variant="primary"
                      disabled={isBusy}
                      onClick={() => void runResolve(item.id, { action: 'approve' })}
                    >
                      {t('ui.bots.action-approve')}
                    </Button>
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={isBusy}
                      data-testid="multi-project-skip-apply"
                      onClick={() =>
                        void runResolve(item.id, {
                          action: 'approve',
                          payload: { mode: 'discard' },
                        })
                      }
                    >
                      {t('ui.bots.multi-project-skip-apply')}
                    </Button>
                  </>
                ) : (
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
                ))}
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
