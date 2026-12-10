/** 权限请求卡片：agent 标签的审批队列和 Nomi 派出的子任务卡片共用（注明来源子代理与自动拒绝倒计时） */
import { Icon, t } from '@nomi-ai/ui';
import { IconShieldExclamation as ShieldAlert } from '@tabler/icons-react';
import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';

import type { AcpPermissionOption } from '../../services/harnessClient';
import {
  isPrimaryAllowOption,
  isRejectOptionKind,
  localizeApprovalOptionLabel,
  sortApprovalOptions,
} from '../../utils/approvalLabels';

import styles from './index.module.css';

function needsSummaryExpand(text: string): boolean {
  return text.length > 140 || text.split('\n').length > 3;
}

/** 剩余秒数（每秒刷新）；没有截止时间返回 null */
function useSecondsLeft(expiresAt: number | undefined): number | null {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (expiresAt === undefined) return;
    const id = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(id);
  }, [expiresAt]);
  return expiresAt === undefined ? null : Math.max(0, Math.ceil((expiresAt - now) / 1000));
}

/** 权限请求：醒目卡片（注明来源子代理与自动拒绝倒计时） */
export const PermissionCard: React.FC<{
  summary: string;
  agent?: string;
  expiresAt?: number;
  options?: AcpPermissionOption[];
  onReply: (allow: boolean, optionId?: string) => void;
}> = ({ summary, agent, expiresAt, options, onReply }) => {
  const left = useSecondsLeft(expiresAt);
  const [expanded, setExpanded] = useState(false);
  const [overflows, setOverflows] = useState(false);
  const summaryRef = useRef<HTMLDivElement>(null);

  const sortedOptions = useMemo(
    () => (options && options.length > 0 ? sortApprovalOptions(options) : []),
    [options],
  );
  const hasExplicitPrimary = sortedOptions.some(
    (opt) => !isRejectOptionKind(opt.kind) && isPrimaryAllowOption(opt),
  );
  const firstAllowIdx = sortedOptions.findIndex((opt) => !isRejectOptionKind(opt.kind));

  useLayoutEffect(() => {
    const el = summaryRef.current;
    if (!el || expanded) return;
    setOverflows(el.scrollHeight > el.clientHeight + 2);
  }, [summary, expanded]);

  const canExpand = expanded || overflows || needsSummaryExpand(summary);

  return (
    <div
      className={styles.perm}
      data-testid="conv-permission-card"
      role="alertdialog"
      aria-label={
        agent
          ? t('ui.chat-settings.subagent-needs-permission-for-a-tool', agent)
          : t('ui.cli-monitor.tool-permission-required')
      }
    >
      <div className={styles.permHead}>
        <Icon icon={ShieldAlert} size={16} />
        <span className={styles.permTitle}>{t('ui.cli-monitor.tool-permission-required')}</span>
        {agent && (
          <span className={styles.permSource} data-testid="conv-permission-agent">
            {t('ui.chat-settings.subagent', agent)}
          </span>
        )}
        <div className={styles.permHeadRight}>
          {left !== null && (
            <span className={styles.permTimer} data-testid="conv-permission-timer">
              {t('ui.chat-settings.auto-deny-in-s', String(left))}
            </span>
          )}
          {canExpand && (
            <button
              type="button"
              className={styles.permExpandToggle}
              data-testid="conv-permission-expand"
              aria-expanded={expanded}
              onClick={() => setExpanded((v) => !v)}
            >
              {expanded ? t('ui.chat-settings.collapse-full') : t('ui.chat-settings.expand-full')}
            </button>
          )}
        </div>
      </div>
      <div
        ref={summaryRef}
        data-testid="conv-permission-summary-box"
        data-expanded={expanded}
        className={`${styles.permSummaryWrap} ${
          expanded ? styles.permSummaryExpanded : styles.permSummaryCollapsed
        }`}
      >
        <code className={styles.permSummary}>{summary}</code>
        {!expanded && canExpand && <div className={styles.permSummaryFade} aria-hidden />}
      </div>
      <div className={styles.permActions}>
        {sortedOptions.length > 0 ? (
          sortedOptions.map((opt, idx) => {
            const reject = isRejectOptionKind(opt.kind);
            const primary =
              !reject && (hasExplicitPrimary ? isPrimaryAllowOption(opt) : idx === firstAllowIdx);
            const btnClass = primary
              ? styles.permAllow
              : reject
                ? styles.permDeny
                : styles.permAllowSecondary;
            return (
              <button
                key={opt.id}
                type="button"
                className={btnClass}
                data-testid={`conv-permission-option-${opt.id}`}
                onClick={() => onReply(!reject, opt.id)}
              >
                {localizeApprovalOptionLabel(opt)}
              </button>
            );
          })
        ) : (
          <>
            <button
              type="button"
              className={styles.permAllow}
              data-testid="conv-permission-allow"
              onClick={() => onReply(true)}
            >
              {t('ui.chat-settings.allow')}
            </button>
            <button
              type="button"
              className={styles.permDeny}
              data-testid="conv-permission-deny"
              onClick={() => onReply(false)}
            >
              {t('ui.chat-settings.deny')}
            </button>
          </>
        )}
      </div>
    </div>
  );
};
