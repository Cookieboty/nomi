import { Button, Icon, t } from '@nomi-ai/ui';
import { IconBinaryTree2 as SwarmIcon } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import { swarmClient, swarmEndpointKey, type SwarmProposal } from '../../services/swarmClient';
import { EndpointIcon } from '../EndpointIcon';

import styles from './SwarmProposalDock.module.css';

export const SwarmProposalDock: React.FC<{
  proposal: SwarmProposal | null;
  onSettled?: () => void;
}> = ({ proposal, onSettled }) => {
  const [busy, setBusy] = useState(false);

  const respond = async (accept: boolean) => {
    if (!proposal || busy) return;
    setBusy(true);
    try {
      await swarmClient.respondProposal({ proposalId: proposal.proposalId, accept });
      onSettled?.();
    } catch {
      // 保持卡片可见供重试
    } finally {
      setBusy(false);
    }
  };

  useEffect(() => {
    if (!proposal) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) {
        e.preventDefault();
        void respond(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  if (!proposal || proposal.status !== 'pending') return null;

  const count = proposal.suggestedWorkers.length || 2;

  return (
    <div className={styles.dock} data-testid="swarm-proposal-dock">
      <section
        className={styles.card}
        aria-label={t('ui.session-workspace.swarm-proposal-heading')}
        data-testid="swarm-proposal-card"
      >
        <div className={styles.head}>
          <Icon icon={SwarmIcon} size={14} />
          <span>{t('ui.session-workspace.swarm-proposal-heading')}</span>
        </div>
        <h3 className={styles.title}>{proposal.title}</h3>
        {proposal.summary && <p className={styles.summary}>{proposal.summary}</p>}
        {proposal.suggestedWorkers.length > 0 && (
          <div className={styles.workers}>
            {proposal.suggestedWorkers.map((w) => {
              const shortModel = w.model?.includes('/')
                ? w.model.slice(w.model.lastIndexOf('/') + 1)
                : w.model;
              return (
                <span key={w.name} className={styles.workerChip}>
                  {w.cli && <EndpointIcon backend={swarmEndpointKey(w.cli)} size={12} decorative />}
                  <span className={styles.workerName}>@{w.name}</span>
                  <span className={styles.workerRole}>{w.role}</span>
                  {shortModel && (
                    <span className={styles.workerModel} title={w.model}>
                      · {shortModel}
                    </span>
                  )}
                </span>
              );
            })}
          </div>
        )}
        <div className={styles.actions}>
          <Button
            size="sm"
            variant="primary"
            disabled={busy}
            onClick={() => void respond(true)}
            data-testid="swarm-proposal-accept"
          >
            {t('ui.session-workspace.swarm-proposal-accept', count)}
          </Button>
          <Button
            size="sm"
            variant="secondary"
            disabled={busy}
            onClick={() => void respond(false)}
            data-testid="swarm-proposal-decline"
          >
            {t('ui.session-workspace.swarm-proposal-decline')}
          </Button>
        </div>
      </section>
    </div>
  );
};
