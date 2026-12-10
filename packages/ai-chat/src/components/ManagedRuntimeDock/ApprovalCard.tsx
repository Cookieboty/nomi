import { Icon, t } from '@nomi-ai/ui';
import { IconShieldExclamation as ShieldAlert } from '@tabler/icons-react';
import React, { useLayoutEffect, useMemo, useRef, useState } from 'react';

import {
  formatApprovalContent,
  isPrimaryAllowOption,
  isRejectOptionKind,
  localizeApprovalDanger,
  localizeApprovalOptionLabel,
  localizeApprovalRisk,
  sortApprovalOptions,
} from '../../utils/approvalLabels';

import styles from './index.module.css';
import type { ApprovalDetailView } from './types';

function needsPreviewExpand(text: string): boolean {
  if (!text) return false;
  return text.length > 140 || text.split('\n').length > 3;
}

const ApprovalItemRow: React.FC<{
  item: ApprovalDetailView;
  disabled?: boolean;
  onApprove: (approvalId: string, allow: boolean, optionId?: string) => void;
}> = ({ item, disabled, onApprove }) => {
  const [expanded, setExpanded] = useState(false);
  const [overflows, setOverflows] = useState(false);
  const bodyRef = useRef<HTMLDivElement>(null);

  const { title, previewSummary, previewArgs } = useMemo(() => formatApprovalContent(item), [item]);
  const riskView = useMemo(() => localizeApprovalRisk(item.risk), [item.risk]);
  const dangerLabel = useMemo(() => localizeApprovalDanger(item.danger), [item.danger]);
  const sortedOptions = useMemo(
    () => (item.options && item.options.length > 0 ? sortApprovalOptions(item.options) : []),
    [item.options],
  );
  const hasExplicitPrimary = sortedOptions.some(
    (opt) => !isRejectOptionKind(opt.kind) && isPrimaryAllowOption(opt),
  );
  const firstAllowIdx = sortedOptions.findIndex((opt) => !isRejectOptionKind(opt.kind));

  const combinedText = [previewSummary, previewArgs].filter(Boolean).join('\n');
  const heuristicLong = needsPreviewExpand(combinedText);

  useLayoutEffect(() => {
    const el = bodyRef.current;
    if (!el || expanded) return;
    setOverflows(el.scrollHeight > el.clientHeight + 2);
  }, [combinedText, expanded]);

  const canToggleExpand = expanded || overflows || heuristicLong;
  const riskClass =
    riskView?.tone === 'high'
      ? styles.riskHigh
      : riskView?.tone === 'medium'
        ? styles.riskMedium
        : riskView?.tone === 'low'
          ? styles.riskLow
          : '';

  return (
    <div className={styles.approvalItem} data-testid={`managed-approval-item-${item.id}`}>
      <div className={styles.approvalHead}>
        <span className={styles.approvalTool} title={title}>
          {title}
        </span>
        <div className={styles.approvalBadges}>
          {riskView && (
            <span
              className={`${styles.badge} ${riskClass}`}
              data-testid={`managed-approval-risk-${item.id}`}
            >
              {riskView.label}
            </span>
          )}
          {dangerLabel && <span className={styles.badge}>{dangerLabel}</span>}
          {canToggleExpand && (
            <button
              type="button"
              className={styles.expandToggle}
              data-testid={`managed-approval-expand-${item.id}`}
              aria-expanded={expanded}
              onClick={() => setExpanded((v) => !v)}
            >
              {expanded ? t('ui.chat-settings.collapse-full') : t('ui.chat-settings.expand-full')}
            </button>
          )}
        </div>
      </div>
      {item.rationale && <p className={styles.note}>{item.rationale}</p>}
      {(previewSummary || previewArgs) && (
        <div
          ref={bodyRef}
          data-testid={`managed-approval-preview-${item.id}`}
          data-expanded={expanded}
          className={`${styles.approvalPreview} ${
            expanded ? styles.approvalPreviewExpanded : styles.approvalPreviewCollapsed
          }`}
        >
          {previewSummary && <pre className={styles.approvalText}>{previewSummary}</pre>}
          {previewArgs && (
            <div className={styles.approvalArgsBlock}>
              {previewSummary && (
                <span className={styles.approvalArgsLabel}>
                  {t('ui.chat-settings.managed-approval-args')}
                </span>
              )}
              <pre className={styles.approvalText}>{previewArgs}</pre>
            </div>
          )}
          {!expanded && canToggleExpand && <div className={styles.approvalFade} aria-hidden />}
        </div>
      )}
      <div className={`${styles.actions} ${styles.approvalActions}`}>
        {sortedOptions.length > 0 ? (
          sortedOptions.map((opt, idx) => {
            const reject = isRejectOptionKind(opt.kind);
            const primary =
              !reject && (hasExplicitPrimary ? isPrimaryAllowOption(opt) : idx === firstAllowIdx);
            const btnClass = primary
              ? styles.btnPrimary
              : reject
                ? styles.btn
                : styles.btnSecondary;
            return (
              <button
                key={opt.id}
                type="button"
                className={btnClass}
                data-testid={`managed-approval-option-${item.id}-${opt.id}`}
                disabled={disabled}
                onClick={() => onApprove(item.id, !reject, opt.id)}
              >
                {localizeApprovalOptionLabel(opt)}
              </button>
            );
          })
        ) : (
          <>
            <button
              type="button"
              className={styles.btnPrimary}
              data-testid={`managed-approval-allow-${item.id}`}
              disabled={disabled}
              onClick={() => onApprove(item.id, true)}
            >
              {t('ui.chat-settings.allow')}
            </button>
            <button
              type="button"
              className={styles.btn}
              data-testid={`managed-approval-deny-${item.id}`}
              disabled={disabled}
              onClick={() => onApprove(item.id, false)}
            >
              {t('ui.chat-settings.deny')}
            </button>
          </>
        )}
      </div>
    </div>
  );
};

export const ApprovalCard: React.FC<{
  approvals: ApprovalDetailView[];
  disabled?: boolean;
  onApprove: (approvalId: string, allow: boolean, optionId?: string) => void;
}> = ({ approvals, disabled, onApprove }) => {
  if (!approvals.length) return null;
  return (
    <div className={styles.approvalCard} data-testid="managed-approval-card">
      <div className={styles.approvalCardHeader}>
        <Icon icon={ShieldAlert} size={15} />
        <p className={styles.sectionLabel}>
          {t('ui.chat-settings.managed-approval-title', approvals.length)}
        </p>
      </div>
      {approvals.map((item) => (
        <ApprovalItemRow key={item.id} item={item} disabled={disabled} onApprove={onApprove} />
      ))}
    </div>
  );
};
