import { cliFullName, isBuiltinCliId } from '@nomi-ai/cli-catalog';
import { Icon, t } from '@nomi-ai/ui';
import { IconInfoCircle as InfoCircle, IconX as X } from '@tabler/icons-react';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { ApprovalCard } from './ApprovalCard';
import styles from './index.module.css';
import { RecoveryBanner } from './RecoveryBanner';
import { backendLabelKey, type ManagedRuntimeView } from './types';

const NOTICE_TTL_MS = 8_000;
const REAL_EPOCH_MS_MIN = 1_000_000_000_000;

export type {
  ApprovalDetailView,
  ApprovalOptionView,
  CapabilityBridgesView,
  FailedRequestView,
  ManagedRuntimeView,
  ManagedSwitchInput,
  RuntimeChoiceView,
  RuntimeNoticeView,
  RuntimeStatusView,
  SlashCommandView,
  TraceEntryView,
} from './types';

export const backendName = (id: string): string => {
  const key = backendLabelKey(id);
  if (key) return t(key);
  if (isBuiltinCliId(id)) return cliFullName(id);
  return id || t('ui.chat-settings.managed-backend-claude');
};

function hasRecoveryBanner(view: ManagedRuntimeView): boolean {
  if (!view.managed) return false;
  return Boolean(view.pendingSwitch || (view.phase === 'uncertain' && view.recovery === 'unknown'));
}

export const ManagedRuntimePanel: React.FC<{
  view: ManagedRuntimeView;
  onResolve: (decision?: 'new-native' | 'rollback-switch') => void;
  onApprove?: (approvalId: string, allow: boolean, optionId?: string) => void;
  onDismissError?: () => void;
}> = ({ view, onResolve, onApprove, onDismissError }) => {
  const activeName = backendName(view.backend || '');
  const unknown = view.managed && view.phase === 'uncertain' && view.recovery === 'unknown';
  const hasApprovals = Boolean(
    onApprove && view.approvalDetails && view.approvalDetails.length > 0,
  );
  const showRecovery = hasRecoveryBanner(view);
  const showUnknownGuidance = unknown && !view.pendingSwitch;
  const rawNoticeText = view.managed ? view.notice?.text?.trim() || '' : '';
  const noticeAt = view.notice?.at ?? 0;
  const noticeTag = view.notice?.tag || '';
  const noticeKey = rawNoticeText ? `${noticeTag}:${noticeAt}:${rawNoticeText}` : '';

  const [hiddenNoticeKey, setHiddenNoticeKey] = useState('');
  const [hovered, setHovered] = useState(false);
  const timerStateRef = useRef<{ key: string; remainingMs: number; startedAt: number }>({
    key: '',
    remainingMs: NOTICE_TTL_MS,
    startedAt: 0,
  });

  // 仅在 noticeKey 变化时采样一次当前时间：避免切回旧会话时闪一帧过期胶囊，也避免 hover 重渲染误判过期。
  const isStaleNotice = useMemo(
    () =>
      Boolean(noticeKey) &&
      noticeAt > REAL_EPOCH_MS_MIN &&
      // eslint-disable-next-line react-hooks/purity
      Date.now() - noticeAt >= NOTICE_TTL_MS,
    [noticeKey, noticeAt],
  );
  const showNotice = Boolean(noticeKey) && !isStaleNotice && hiddenNoticeKey !== noticeKey;

  useEffect(() => {
    if (!noticeKey) {
      timerStateRef.current = { key: '', remainingMs: NOTICE_TTL_MS, startedAt: 0 };
      return;
    }
    if (isStaleNotice || hiddenNoticeKey === noticeKey) {
      return;
    }
    if (timerStateRef.current.key !== noticeKey) {
      const initial =
        noticeAt > REAL_EPOCH_MS_MIN
          ? Math.max(0, NOTICE_TTL_MS - (Date.now() - noticeAt))
          : NOTICE_TTL_MS;
      timerStateRef.current = { key: noticeKey, remainingMs: initial, startedAt: 0 };
    }
    if (hovered) {
      return;
    }
    const remaining = timerStateRef.current.remainingMs;
    timerStateRef.current.startedAt = Date.now();
    const tid = window.setTimeout(() => {
      setHiddenNoticeKey(noticeKey);
    }, remaining);
    return () => {
      window.clearTimeout(tid);
      if (timerStateRef.current.key === noticeKey && timerStateRef.current.startedAt > 0) {
        const elapsed = Math.max(0, Date.now() - timerStateRef.current.startedAt);
        timerStateRef.current.remainingMs = Math.max(
          0,
          timerStateRef.current.remainingMs - elapsed,
        );
        timerStateRef.current.startedAt = 0;
      }
    };
  }, [noticeKey, noticeAt, isStaleNotice, hiddenNoticeKey, hovered]);

  const hasCardContent = Boolean(hasApprovals || showRecovery || showUnknownGuidance || view.error);

  if (!hasCardContent && !showNotice) {
    return null;
  }

  const dismissNotice = () => {
    if (noticeKey) setHiddenNoticeKey(noticeKey);
  };

  if (!hasCardContent && showNotice) {
    return (
      <div
        className={styles.noticePill}
        role="status"
        data-testid="managed-runtime-dock"
        data-tag={noticeTag || undefined}
        onMouseEnter={() => setHovered(true)}
        onMouseLeave={() => setHovered(false)}
      >
        <Icon icon={InfoCircle} size={13} className={styles.noticePillIcon} />
        <span className={styles.noticePillText} data-testid="managed-runtime-notice">
          {rawNoticeText}
        </span>
        <button
          type="button"
          className={styles.dismissBtn}
          aria-label={t('ui.mascot-theme.dismiss')}
          data-testid="managed-runtime-notice-dismiss"
          onClick={dismissNotice}
        >
          <Icon icon={X} size={12} />
        </button>
      </div>
    );
  }

  return (
    <section
      className={styles.dock}
      data-testid="managed-runtime-dock"
      aria-label={t('ui.chat-settings.managed-runtime-title')}
    >
      {showUnknownGuidance && (
        <p className={styles.guidance} data-testid="managed-runtime-guidance">
          {t('ui.chat-settings.managed-recovery-unknown', activeName)}
        </p>
      )}
      {showNotice && (
        <div
          className={styles.noticeRow}
          role="status"
          data-tag={noticeTag || undefined}
          onMouseEnter={() => setHovered(true)}
          onMouseLeave={() => setHovered(false)}
        >
          <Icon icon={InfoCircle} size={13} className={styles.noticePillIcon} />
          <span className={styles.noticeRowText} data-testid="managed-runtime-notice">
            {rawNoticeText}
          </span>
          <button
            type="button"
            className={styles.dismissBtn}
            aria-label={t('ui.mascot-theme.dismiss')}
            data-testid="managed-runtime-notice-dismiss"
            onClick={dismissNotice}
          >
            <Icon icon={X} size={12} />
          </button>
        </div>
      )}
      {view.error && (
        <div className={styles.errorRow}>
          <p className={styles.error} data-testid="managed-runtime-error">
            {view.error}
          </p>
          {onDismissError && (
            <button
              type="button"
              className={styles.dismissBtn}
              aria-label={t('ui.mascot-theme.dismiss')}
              data-testid="managed-runtime-error-dismiss"
              onClick={onDismissError}
            >
              <Icon icon={X} size={12} />
            </button>
          )}
        </div>
      )}
      <RecoveryBanner view={view} activeName={activeName} onResolve={onResolve} />
      {hasApprovals && onApprove && view.approvalDetails && (
        <ApprovalCard
          approvals={view.approvalDetails}
          disabled={view.phase !== 'running'}
          onApprove={onApprove}
        />
      )}
    </section>
  );
};
