import { Button, Icon, t } from '@nomi-ai/ui';
import { IconBellRinging as InboxIcon } from '@tabler/icons-react';
import React, { useState } from 'react';

import { swarmClient, type SwarmNotification } from '../../services/swarmClient';

import styles from './SwarmInboxBanner.module.css';

export const SwarmInboxBanner: React.FC<{
  notifications: readonly SwarmNotification[];
  onHandle: (notification: SwarmNotification) => void | Promise<void>;
}> = ({ notifications, onHandle }) => {
  const [busyId, setBusyId] = useState<string | null>(null);
  const [expanded, setExpanded] = useState(false);

  if (!notifications.length) return null;

  const visible = expanded ? notifications : notifications.slice(0, 2);
  const hiddenCount = notifications.length - visible.length;

  const handleAction = async (n: SwarmNotification, status: 'acknowledged' | 'dismissed') => {
    if (busyId) return;
    setBusyId(n.id);
    try {
      await swarmClient.ackNotification({ notificationId: n.id, status });
      if (status === 'acknowledged') {
        await onHandle(n);
      }
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className={styles.stack} data-testid="swarm-inbox-banner">
      {visible.map((n) => (
        <section
          key={n.id}
          className={styles.card}
          aria-label={t('ui.session-workspace.swarm-inbox-heading', n.fromTitle)}
          data-testid={`swarm-inbox-item-${n.id}`}
        >
          <div className={styles.head}>
            <Icon icon={InboxIcon} size={14} />
            <span className={styles.heading}>
              {t('ui.session-workspace.swarm-inbox-heading', n.fromTitle)}
            </span>
            <span className={styles.actor}>@{n.fromActor}</span>
          </div>
          {n.title && <div className={styles.title}>{n.title}</div>}
          <p className={styles.body}>{n.content}</p>
          <div className={styles.actions}>
            <Button
              size="sm"
              variant="primary"
              disabled={busyId === n.id}
              onClick={() => void handleAction(n, 'acknowledged')}
              data-testid={`swarm-inbox-handle-${n.id}`}
            >
              {t('ui.session-workspace.swarm-inbox-handle')}
            </Button>
            <Button
              size="sm"
              variant="secondary"
              disabled={busyId === n.id}
              onClick={() => void handleAction(n, 'dismissed')}
              data-testid={`swarm-inbox-dismiss-${n.id}`}
            >
              {t('ui.session-workspace.swarm-inbox-dismiss')}
            </Button>
          </div>
        </section>
      ))}
      {hiddenCount > 0 && (
        <button
          type="button"
          className={styles.moreBtn}
          onClick={() => setExpanded(true)}
          data-testid="swarm-inbox-expand"
        >
          +{hiddenCount}
        </button>
      )}
    </div>
  );
};
