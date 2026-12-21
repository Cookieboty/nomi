import { Badge, Button, Icon, Input, t } from '@nomi-ai/ui';
import { IconCopy, IconWorld } from '@tabler/icons-react';
import React, { useEffect, useState } from 'react';

import styles from './Bots.module.css';
import type { WebhookRouteStatus } from './DagEditor/types';

interface WebhookListenerCardProps {
  webhookStatus: WebhookRouteStatus | null;
  busy: boolean;
  setBusy: (v: boolean) => void;
  onSetTunnelBaseUrl: (url: string) => Promise<void> | void;
  onCopyText: (val: string) => Promise<void>;
  onError: (msg: string) => void;
}

export const WebhookListenerCard: React.FC<WebhookListenerCardProps> = ({
  webhookStatus,
  busy,
  setBusy,
  onSetTunnelBaseUrl,
  onCopyText,
  onError,
}) => {
  const [tunnelUrl, setTunnelUrl] = useState(webhookStatus?.tunnelBaseUrl ?? '');

  useEffect(() => {
    // The card mirrors the latest server status in its editable field immediately.
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setTunnelUrl(webhookStatus?.tunnelBaseUrl ?? '');
  }, [webhookStatus?.tunnelBaseUrl]);

  return (
    <div className={styles.card}>
      <div className={styles.rowBetween}>
        <div className={styles.row}>
          <Icon icon={IconWorld} size={16} />
          <strong>{t('ui.bots.webhook-listener')}</strong>
          <Badge tone={webhookStatus?.listening ? 'success' : 'neutral'}>
            {webhookStatus?.listening ? webhookStatus.listenAddr : t('ui.bots.listener-stopped')}
          </Badge>
        </div>

        <div className={styles.row}>
          <Input
            size="sm"
            aria-label={t('ui.bots.tunnel-url-placeholder')}
            placeholder={t('ui.bots.tunnel-url-placeholder')}
            value={tunnelUrl}
            onChange={(e) => setTunnelUrl(e.target.value)}
          />
          <Button
            size="sm"
            variant="secondary"
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              onError('');
              try {
                await onSetTunnelBaseUrl(tunnelUrl.trim());
              } catch (err) {
                onError(err instanceof Error ? err.message : String(err));
              } finally {
                setBusy(false);
              }
            }}
          >
            {t('ui.bots.apply-tunnel')}
          </Button>
        </div>
      </div>

      {webhookStatus && webhookStatus.routes.length > 0 && (
        <table className={styles.table}>
          <thead>
            <tr>
              <th>{t('ui.foundation.name')}</th>
              <th>{t('ui.bots.col-local-url')}</th>
              <th>{t('ui.bots.col-public-url')}</th>
              <th>{t('ui.bots.col-auth')}</th>
            </tr>
          </thead>
          <tbody>
            {webhookStatus.routes.map((rt) => (
              <tr key={rt.connectorId}>
                <td>{rt.name}</td>
                <td>
                  <code>{rt.localUrl}</code>
                </td>
                <td>
                  <div className={styles.row}>
                    <code>{rt.publicUrl}</code>
                    <Button size="sm" variant="ghost" onClick={() => void onCopyText(rt.publicUrl)}>
                      <Icon icon={IconCopy} size={13} />
                      {t('ui.knowledge-local.copy')}
                    </Button>
                  </div>
                </td>
                <td>
                  <Badge tone="neutral">{rt.authMode}</Badge>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
};
