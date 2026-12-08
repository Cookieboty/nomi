import { brand } from '@nomi-ai/types';
import { Button, t } from '@nomi-ai/ui';
import React from 'react';

import type { GatewayState } from '../../services/gatewayClient';

import styles from './index.module.css';

interface Props {
  status: GatewayState['status'];
  todayRequests?: number;
  onRetry: () => void;
  children?: React.ReactNode;
}

export const GatewayRelayCard: React.FC<Props> = ({ status, todayRequests, onRetry, children }) => {
  const statusLabel =
    status.state === 'running'
      ? t('ui.knowledge-local.running')
      : status.state === 'starting'
        ? t('ui.chat-settings.starting')
        : status.state === 'failed'
          ? t('ui.models.relay-failed')
          : t('ui.models.relay-stopped');

  return (
    <section className={styles.sectionBlock} aria-labelledby="gateway-relay-heading">
      <div className={styles.sectionHeader}>
        <h3 id="gateway-relay-heading" className={styles.sectionTitle}>
          {t('ui.models.relay-section-title')}
        </h3>
      </div>
      <div className={styles.providerGroupCard} data-testid="gateway-relay-card">
        <div className={styles.relayRow}>
          <div className={styles.providerTextCol}>
            <div className={styles.providerTitleRow}>
              <span className={styles.providerLabel}>{t('ui.models.relay-local-title')}</span>
            </div>
            <div className={styles.providerSubRow}>
              {t('ui.models.relay-local-desc', brand.appName)}
            </div>
          </div>
          <div className={styles.relayStatusCol}>
            <span className={styles.relayStatusBadge} data-state={status.state}>
              <span className={styles.relayDot} data-state={status.state} aria-hidden />
              <span>{statusLabel}</span>
            </span>
            {status.state === 'running' && typeof todayRequests === 'number' && (
              <span className={styles.relayRequests} data-testid="gateway-today-requests">
                {t('ui.models.relay-today-requests', todayRequests.toLocaleString())}
              </span>
            )}
            {status.state === 'failed' && (
              <Button
                size="sm"
                variant="secondary"
                onClick={onRetry}
                data-testid="gateway-relay-retry"
              >
                {t('ui.mascot-theme.retry')}
              </Button>
            )}
          </div>
        </div>
      </div>
      {children}
    </section>
  );
};
