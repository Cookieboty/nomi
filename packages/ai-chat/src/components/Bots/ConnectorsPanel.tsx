import { Button, t, useLocale } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import { ConnectorCreateForm } from './ConnectorCreateForm';
import { ConnectorListCard } from './ConnectorListCard';
import type { ConnectorConfig, WebhookRouteStatus } from './DagEditor/types';
import { WebhookListenerCard } from './WebhookListenerCard';

export const ConnectorsPanel: React.FC<{
  connectors: ConnectorConfig[];
  webhookStatus: WebhookRouteStatus | null;
  onCreate: (input: {
    provider: string;
    name: string;
    enabled: boolean;
    settings: Record<string, unknown>;
    secret?: string;
  }) => Promise<ConnectorConfig | null> | void;
  onUpdate?: (input: {
    id: string;
    name?: string;
    enabled?: boolean;
    settings?: Record<string, unknown>;
    secret?: string;
    webhookSecret?: string;
    clearSecret?: boolean;
  }) => Promise<ConnectorConfig | null> | void;
  onDelete: (id: string) => Promise<void> | void;
  onTest: (id: string) => Promise<{ ok: boolean; message: string }>;
  onSetTunnelBaseUrl: (url: string) => Promise<void> | void;
  onRotateWebhookSecret: (id: string) => Promise<{ secret: string } | null>;
}> = ({
  connectors,
  webhookStatus,
  onCreate,
  onUpdate,
  onDelete,
  onTest,
  onSetTunnelBaseUrl,
  onRotateWebhookSecret,
}) => {
  useLocale();
  const [feedback, setFeedback] = useState('');
  const [rotatedSecret, setRotatedSecret] = useState<{ name: string; secret: string } | null>(null);
  const [errMsg, setErrMsg] = useState('');
  const [busy, setBusy] = useState(false);
  const [createOpen, setCreateOpen] = useState(false);

  const copyText = async (val: string) => {
    try {
      await navigator.clipboard?.writeText(val);
      setFeedback(String(t('ui.usage-tools.copied')));
    } catch {
      setFeedback(val);
    }
  };

  return (
    <>
      {errMsg && (
        <div className={styles.errorBanner} role="alert">
          <span>{errMsg}</span>
          <Button size="sm" variant="secondary" onClick={() => setErrMsg('')}>
            {t('ui.providers-schedule.close')}
          </Button>
        </div>
      )}

      {rotatedSecret && (
        <div className={styles.warningBanner} role="status">
          <span>
            {t('ui.bots.rotated-secret-notice')} <strong>{rotatedSecret.name}</strong>{' '}
            <code>{rotatedSecret.secret}</code>
          </span>
          <div className={styles.row}>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => void copyText(rotatedSecret.secret)}
            >
              {t('ui.knowledge-local.copy')}
            </Button>
            <Button size="sm" variant="secondary" onClick={() => setRotatedSecret(null)}>
              {t('ui.providers-schedule.close')}
            </Button>
          </div>
        </div>
      )}

      <WebhookListenerCard
        webhookStatus={webhookStatus}
        busy={busy}
        setBusy={setBusy}
        onSetTunnelBaseUrl={onSetTunnelBaseUrl}
        onCopyText={copyText}
        onError={setErrMsg}
      />

      {feedback && (
        <div className={styles.rowBetween}>
          <span className={styles.muted}>{feedback}</span>
          <Button size="sm" variant="secondary" onClick={() => setFeedback('')}>
            {t('ui.providers-schedule.close')}
          </Button>
        </div>
      )}

      <ConnectorListCard
        connectors={connectors}
        busy={busy}
        setBusy={setBusy}
        onOpenCreate={() => setCreateOpen(true)}
        onUpdate={onUpdate}
        onDelete={onDelete}
        onTest={onTest}
        onRotateWebhookSecret={onRotateWebhookSecret}
        onFeedback={setFeedback}
        onRotatedSecret={setRotatedSecret}
        onError={setErrMsg}
      />

      <ConnectorCreateForm
        open={createOpen}
        busy={busy}
        setBusy={setBusy}
        onClose={() => setCreateOpen(false)}
        onCreate={onCreate}
        onError={setErrMsg}
      />
    </>
  );
};
