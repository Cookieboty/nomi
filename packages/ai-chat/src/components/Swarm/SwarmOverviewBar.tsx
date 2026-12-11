import { Icon, t } from '@nomi-ai/ui';
import {
  IconAlertTriangle as AlertIcon,
  IconGitMerge as GitMerge,
  IconMessage2 as BoardIcon,
  IconPlayerPause as PauseIcon,
  IconPlayerPlay as PlayIcon,
  IconPlayerStop as StopIcon,
  IconBinaryTree2 as SwarmIcon,
} from '@tabler/icons-react';
import React, { useState } from 'react';

import { useSubagentPane } from '../../contexts/SubagentPaneContext';
import {
  swarmClient,
  swarmEndpointKey,
  type SwarmSnapshot,
  type SwarmUsage,
} from '../../services/swarmClient';
import { confirmDialog } from '../ConfirmDialog';
import { EndpointIcon } from '../EndpointIcon';

import { SwarmHoverTip } from './SwarmHoverTip';
import styles from './SwarmOverviewBar.module.css';

const STATUS_LABEL: Record<SwarmSnapshot['status'], string> = {
  proposing: 'ui.session-workspace.swarm-status-active',
  active: 'ui.session-workspace.swarm-status-active',
  paused: 'ui.providers-schedule.task-paused',
  merging: 'ui.session-workspace.swarm-status-merging',
  done: 'ui.foundation.done',
  stopped: 'ui.chat-settings.stopped',
  error: 'ui.session-workspace.swarm-status-error',
};

function formatUsage(u?: SwarmUsage): string {
  if (!u) return '';
  const totalTok = (u.inputTokens ?? 0) + (u.outputTokens ?? 0);
  const parts: string[] = [];
  if (totalTok > 0) {
    parts.push(totalTok >= 1000 ? `${(totalTok / 1000).toFixed(1)}k tok` : `${totalTok} tok`);
  }
  if (u.costUsd && u.costUsd > 0) {
    parts.push(`$${u.costUsd.toFixed(3)}`);
  }
  return parts.join(' · ');
}

export const SwarmOverviewBar: React.FC<{
  swarm: SwarmSnapshot | null;
  boardOpen: boolean;
  onToggleBoard: () => void;
  onToast?: (msg: string) => void;
}> = ({ swarm, boardOpen, onToggleBoard, onToast }) => {
  const pane = useSubagentPane();
  const [busy, setBusy] = useState(false);

  if (!swarm) return null;

  const isRunning = swarm.status === 'active' || swarm.status === 'paused';
  const hasWorktree = swarm.workers.some((w) => w.workspaceMode === 'worktree');
  const canMerge = hasWorktree && (swarm.status === 'active' || swarm.status === 'paused');
  const usageText = formatUsage(swarm.usage);

  const handlePauseToggle = async () => {
    if (busy) return;
    setBusy(true);
    try {
      if (swarm.status === 'paused') {
        await swarmClient.resumeAll(swarm.id);
      } else {
        await swarmClient.pauseAll(swarm.id);
      }
    } finally {
      setBusy(false);
    }
  };

  const handleMerge = async () => {
    if (busy) return;
    setBusy(true);
    try {
      const res = await swarmClient.merge(swarm.id);
      if (res.ok) {
        onToast?.(t('ui.session-workspace.swarm-merge-done', res.mergedFiles.length));
      } else {
        onToast?.(
          t(
            'ui.session-workspace.swarm-merge-conflict',
            res.conflictedFiles.length,
            res.conflictedFiles.join(', '),
          ),
        );
      }
    } finally {
      setBusy(false);
    }
  };

  const handleStop = async () => {
    if (busy) return;
    const ok = await confirmDialog({
      message: t('ui.session-workspace.swarm-stop-confirm'),
    });
    if (!ok) return;
    setBusy(true);
    try {
      await swarmClient.stop(swarm.id);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div
      className={styles.bar}
      role="region"
      aria-label={swarm.title}
      data-testid="swarm-overview-bar"
    >
      <span className={styles.statusBadge}>
        <Icon icon={SwarmIcon} size={13} />
        <span className={styles.dot} data-status={swarm.status} aria-hidden />
        <span>{t(STATUS_LABEL[swarm.status])}</span>
      </span>

      {swarm.overlappingSwarms && swarm.overlappingSwarms.length > 0 && (
        <SwarmHoverTip
          placement="bottom"
          content={t(
            'ui.session-workspace.swarm-overlap-warning-tip',
            swarm.overlappingSwarms
              .map((o) => `${o.title || o.conversationId} (${o.files.slice(0, 3).join(', ')})`)
              .join('；'),
          )}
        >
          <span
            className={styles.overlapBadge}
            data-testid="swarm-overlap-warning"
            aria-label={t('ui.session-workspace.swarm-overlap-warning-label')}
          >
            <Icon icon={AlertIcon} size={13} />
            <span>
              {t('ui.session-workspace.swarm-overlap-warning', swarm.overlappingSwarms.length)}
            </span>
          </span>
        </SwarmHoverTip>
      )}

      <div className={styles.workers}>
        {swarm.workers.map((w) => {
          const shortModel = w.model?.includes('/')
            ? w.model.slice(w.model.lastIndexOf('/') + 1)
            : w.model;
          return (
            <button
              key={w.name}
              type="button"
              className={styles.workerBtn}
              disabled={!w.tabId || !pane}
              onClick={() => w.tabId && pane?.openSubagent(w.tabId)}
              aria-label={t('ui.session-workspace.swarm-view-worker', w.name)}
              data-testid={`swarm-worker-pill-${w.name}`}
            >
              <EndpointIcon backend={swarmEndpointKey(w.cli)} size={13} decorative />
              <span className={styles.workerName}>@{w.name}</span>
              {shortModel && (
                <span className={styles.workerModel} title={w.model}>
                  · {shortModel}
                </span>
              )}
              <span className={styles.workerDot} data-status={w.status} aria-hidden />
            </button>
          );
        })}
      </div>

      <span className={styles.stats} data-testid="swarm-usage-stats">
        <span>{t('ui.session-workspace.swarm-turns', swarm.totalTurns)}</span>
        {usageText && <span>· {usageText}</span>}
      </span>

      <div className={styles.actions}>
        <button
          type="button"
          className={styles.actionBtn}
          data-active={boardOpen || undefined}
          onClick={onToggleBoard}
          data-testid="swarm-board-toggle"
        >
          <Icon icon={BoardIcon} size={13} />
          <span>{t('ui.session-workspace.swarm-board-btn', swarm.board.length)}</span>
        </button>

        {canMerge && (
          <button
            type="button"
            className={styles.actionBtn}
            disabled={busy}
            onClick={() => void handleMerge()}
            data-testid="swarm-merge-btn"
          >
            <Icon icon={GitMerge} size={13} />
            <span>{t('ui.session-workspace.swarm-merge-btn')}</span>
          </button>
        )}

        {isRunning && (
          <SwarmHoverTip
            placement="bottom"
            content={
              swarm.status === 'paused'
                ? t('ui.session-workspace.swarm-resume-all')
                : t('ui.session-workspace.swarm-pause-all')
            }
          >
            <button
              type="button"
              className={`${styles.actionBtn} ${styles.iconBtn}`}
              disabled={busy}
              onClick={() => void handlePauseToggle()}
              aria-label={
                swarm.status === 'paused'
                  ? t('ui.session-workspace.swarm-resume-all')
                  : t('ui.session-workspace.swarm-pause-all')
              }
              data-testid="swarm-pause-toggle"
            >
              <Icon icon={swarm.status === 'paused' ? PlayIcon : PauseIcon} size={13} />
            </button>
          </SwarmHoverTip>
        )}

        {isRunning && (
          <SwarmHoverTip placement="bottom" content={t('ui.session-workspace.swarm-stop-all')}>
            <button
              type="button"
              className={`${styles.actionBtn} ${styles.iconBtn}`}
              disabled={busy}
              onClick={() => void handleStop()}
              aria-label={t('ui.session-workspace.swarm-stop-all')}
              data-testid="swarm-stop-btn"
            >
              <Icon icon={StopIcon} size={13} />
            </button>
          </SwarmHoverTip>
        )}
      </div>
    </div>
  );
};
