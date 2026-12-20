import { Badge, Button, Icon, t, useLocale } from '@nomi-ai/ui';
import {
  IconAlertCircle,
  IconArrowRight,
  IconCheck,
  IconClock,
  IconEyeOff,
  IconLoader2,
} from '@tabler/icons-react';
import React, { useMemo } from 'react';

import { nodeTypeTitle } from './nodeVisuals';
import type { BotRunDetail, PlaybookDAG } from './types';
import {
  computeRunDurationMs,
  extractTriggerSummary,
  formatDurationMs,
  formatRunStatus,
  formatTriggerKind,
  resolveRunTokens,
  runStatusTone,
} from './xrayFormat';
import styles from './XRayReplayBar.module.css';

interface XRayReplayBarProps {
  runDetail: BotRunDetail;
  dag: PlaybookDAG;
  selectedNodeId: string | null;
  onSelectNode: (nodeId: string) => void;
  onExitXRay?: () => void;
}

export const XRayReplayBar: React.FC<XRayReplayBarProps> = ({
  runDetail,
  dag,
  selectedNodeId,
  onSelectNode,
  onExitXRay,
}) => {
  useLocale();
  const { run, checkpoints } = runDetail;

  const orderedCheckpoints = useMemo(
    () => [...checkpoints].sort((a, b) => (a.startedAt ?? 0) - (b.startedAt ?? 0)),
    [checkpoints],
  );
  const nodeById = useMemo(() => new Map(dag.nodes.map((n) => [n.id, n])), [dag.nodes]);
  const totalMs = computeRunDurationMs(run, checkpoints);
  const triggerSummary = extractTriggerSummary(run.triggerPayload);
  const tokInfo = resolveRunTokens(run, checkpoints);
  const totalTokens = tokInfo.tokens;

  return (
    <div className={styles.bar} data-testid="xray-replay-bar">
      <div className={styles.topRow}>
        <div className={styles.summaryLeft}>
          <Badge tone={runStatusTone(run.status)}>
            {t('ui.bots.xray-running-bar', formatRunStatus(run.status))}
          </Badge>
          <code className={styles.runId}>#{run.id.slice(0, 8)}</code>
          {run.triggerKind && (
            <span className={styles.metaItem}>{formatTriggerKind(run.triggerKind)}</span>
          )}
          {totalMs !== null && (
            <span className={styles.metaItem}>
              {t('ui.bots.xray-total-duration', formatDurationMs(totalMs))}
            </span>
          )}
          {totalTokens > 0 && (
            <span className={styles.metaItem}>
              {tokInfo.estimated ? '~' : ''}
              {totalTokens.toLocaleString()} tok
            </span>
          )}
          {triggerSummary && (
            <span className={styles.triggerPreview} title={triggerSummary}>
              {triggerSummary}
            </span>
          )}
        </div>

        {onExitXRay && (
          <Button size="sm" variant="secondary" onClick={onExitXRay}>
            <Icon icon={IconEyeOff} size={14} />
            {t('ui.bots.exit-xray')}
          </Button>
        )}
      </div>

      {orderedCheckpoints.length > 0 && (
        <div className={styles.timelineRow} role="list">
          {orderedCheckpoints.map((cp, idx) => {
            const dagNode = nodeById.get(cp.nodeId);
            const label = dagNode?.label || nodeTypeTitle(dagNode?.type ?? '') || cp.nodeId;
            const StatusIcon =
              cp.status === 'completed'
                ? IconCheck
                : cp.status === 'failed'
                  ? IconAlertCircle
                  : cp.status === 'running'
                    ? IconLoader2
                    : IconClock;
            return (
              <React.Fragment key={`${cp.nodeId}-${cp.attempt}-${idx}`}>
                {idx > 0 && <Icon icon={IconArrowRight} size={12} className={styles.stepArrow} />}
                <button
                  type="button"
                  role="listitem"
                  className={styles.stepPill}
                  data-status={cp.status}
                  data-active={selectedNodeId === cp.nodeId || undefined}
                  data-testid={`xray-step-pill-${cp.nodeId}`}
                  aria-label={`${t('ui.usage-tools.step-n', idx + 1)} ${label}`}
                  onClick={() => onSelectNode(cp.nodeId)}
                >
                  <span className={styles.stepIndex}>{idx + 1}</span>
                  <Icon
                    icon={StatusIcon}
                    size={12}
                    className={
                      cp.status === 'running'
                        ? `${styles.stepStatusIcon} ${styles.spinIcon}`
                        : styles.stepStatusIcon
                    }
                  />
                  <span className={styles.stepLabel}>{label}</span>
                  <span className={styles.stepDuration}>{formatDurationMs(cp.durationMs)}</span>
                </button>
              </React.Fragment>
            );
          })}
        </div>
      )}
    </div>
  );
};
