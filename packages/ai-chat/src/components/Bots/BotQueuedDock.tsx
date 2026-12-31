import { Icon, t, Tooltip } from '@nomi-ai/ui';
import { IconBolt, IconListTree, IconPencil, IconX } from '@tabler/icons-react';
import React from 'react';

import { splitFileAttachments } from '../../services/fileAttachments';

import styles from './BotChatPanel.module.css';
import { extractTriggerMessage } from './botDefaults';
import type { BotRun, BotRunDetail, BotSpec } from './DagEditor/types';

export function resolveReplayNodeId(bot: BotSpec, detail?: BotRunDetail): string | undefined {
  const nodes = bot.playbook?.nodes ?? [];
  const nodeTypeById = new Map(nodes.map((n) => [n.id, n.type]));
  const cps = detail?.checkpoints ?? [];
  for (let i = cps.length - 1; i >= 0; i--) {
    const cp = cps[i]!;
    if (
      (cp.status === 'failed' || cp.status === 'cancelled') &&
      cp.nodeId !== 'n_trigger' &&
      nodeTypeById.get(cp.nodeId) !== 'trigger'
    ) {
      return cp.nodeId;
    }
  }
  for (let i = cps.length - 1; i >= 0; i--) {
    const cp = cps[i]!;
    if (cp.nodeId !== 'n_trigger' && nodeTypeById.get(cp.nodeId) !== 'trigger') {
      return cp.nodeId;
    }
  }
  return nodes.find((n) => n.type !== 'trigger')?.id;
}

interface BotQueuedDockProps {
  runs: BotRun[];
  canStopAndSend: boolean;
  onWithdraw: (run: BotRun, text: string) => void;
  onCancel: (runId: string) => void;
  onStopAndSend: () => void;
}

export const BotQueuedDock: React.FC<BotQueuedDockProps> = ({
  runs,
  canStopAndSend,
  onWithdraw,
  onCancel,
  onStopAndSend,
}) => {
  if (runs.length === 0) return null;
  return (
    <div className={styles.queuedDock} data-testid="bot-queued-dock" role="region">
      <div className={styles.queuedDockList}>
        {runs.map((run) => {
          const rawText = extractTriggerMessage(run.triggerPayload);
          const { text: bodyText, files } = splitFileAttachments(rawText);
          const summary =
            bodyText.trim() || files.map((f) => f.name).join(', ') || t('ui.usage-tools.queued');
          return (
            <div key={run.id} className={styles.queuedDockItem}>
              <span className={styles.queuedDockTag}>
                <Icon icon={IconListTree} size={12} />
                <span>{t('ui.usage-tools.queued')}</span>
              </span>
              <span className={styles.queuedDockText}>{summary}</span>
              <div className={styles.queuedDockActions}>
                <Tooltip content={t('ui.foundation.edit')} placement="top">
                  <button
                    type="button"
                    className={styles.queuedDockIconBtn}
                    aria-label={t('ui.foundation.edit')}
                    data-testid="bot-queued-edit"
                    onClick={() => onWithdraw(run, rawText)}
                  >
                    <Icon icon={IconPencil} size={13} />
                  </button>
                </Tooltip>
                <Tooltip content={t('ui.bots.cancel-run')} placement="top">
                  <button
                    type="button"
                    className={styles.queuedDockIconBtn}
                    aria-label={t('ui.bots.cancel-run')}
                    data-testid="bot-queued-cancel"
                    onClick={() => onCancel(run.id)}
                  >
                    <Icon icon={IconX} size={13} />
                  </button>
                </Tooltip>
              </div>
            </div>
          );
        })}
      </div>
      {canStopAndSend && (
        <div className={styles.queuedDockFooter}>
          <button
            type="button"
            className={styles.stopAndSendBtn}
            data-testid="bot-stop-and-send"
            onClick={onStopAndSend}
          >
            <Icon icon={IconBolt} size={13} />
            <span>{t('ui.session-workspace.stop-and-send-now')}</span>
          </button>
        </div>
      )}
    </div>
  );
};
