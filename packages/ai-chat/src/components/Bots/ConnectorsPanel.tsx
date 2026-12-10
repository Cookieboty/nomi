import { t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { ConnectorConfig, WebhookRouteStatus } from './DagEditor/types';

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
  onDelete: (id: string) => Promise<void> | void;
  onTest: (id: string) => Promise<{ ok: boolean; message: string }>;
  onSetTunnelBaseUrl: (url: string) => Promise<void> | void;
  onRotateWebhookSecret: (id: string) => Promise<{ secret: string } | null>;
}> = ({
  connectors,
  webhookStatus,
  onCreate,
  onDelete,
  onTest,
  onSetTunnelBaseUrl,
  onRotateWebhookSecret,
}) => {
  const [provider, setProvider] = useState<'webhook' | 'github' | 'email'>('webhook');
  const [name, setName] = useState('');
  const [secret, setSecret] = useState('');
  const [routeId, setRouteId] = useState('');
  const [ghRepo, setGhRepo] = useState('');
  const [ghMode, setGhMode] = useState<'poll' | 'webhook'>('poll');
  const [emailPreset, setEmailPreset] = useState('gmail');
  const [emailUser, setEmailUser] = useState('');
  const [allowedDomains, setAllowedDomains] = useState('');
  const [tunnelUrl, setTunnelUrl] = useState(webhookStatus?.tunnelBaseUrl ?? '');
  const [feedback, setFeedback] = useState('');

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim()) return;
    let settings: Record<string, unknown>;
    if (provider === 'webhook') {
      settings = { routeId: routeId.trim() || undefined, authMode: 'hmac_sha256' };
    } else if (provider === 'github') {
      settings = { repo: ghRepo.trim(), mode: ghMode, watch: 'issues' };
    } else {
      settings = {
        preset: emailPreset,
        username: emailUser.trim(),
        allowedRecipientDomains: allowedDomains
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean),
      };
    }
    await onCreate({
      provider,
      name: name.trim(),
      enabled: true,
      settings,
      secret: secret.trim() || undefined,
    });
    setName('');
    setSecret('');
    setRouteId('');
  };

  return (
    <>
      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.webhook-listener')}</strong>
          <span className={styles.badgeNeutral}>
            {webhookStatus?.listening ? webhookStatus.listenAddr : t('ui.bots.listener-stopped')}
          </span>
        </div>

        <div className={styles.row}>
          <input
            className={styles.input}
            placeholder={t('ui.bots.tunnel-url-placeholder')}
            value={tunnelUrl}
            onChange={(e) => setTunnelUrl(e.target.value)}
          />
          <button
            type="button"
            className={styles.btn}
            onClick={() => void onSetTunnelBaseUrl(tunnelUrl.trim())}
          >
            {t('ui.bots.apply-tunnel')}
          </button>
        </div>

        {webhookStatus && webhookStatus.routes.length > 0 && (
          <table className={styles.table}>
            <thead>
              <tr>
                <th>Name</th>
                <th>Local URL</th>
                <th>Public URL</th>
                <th>Auth</th>
              </tr>
            </thead>
            <tbody>
              {webhookStatus.routes.map((rt) => (
                <tr key={rt.connectorId}>
                  <td>{rt.name}</td>
                  <td>{rt.localUrl}</td>
                  <td>{rt.publicUrl}</td>
                  <td>{rt.authMode}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <form className={styles.card} onSubmit={(e) => void handleCreate(e)}>
        <strong>{t('ui.bots.add-connector')}</strong>
        <div className={styles.row}>
          <select
            aria-label={t('ui.bots.connector-provider')}
            className={styles.select}
            value={provider}
            onChange={(e) => setProvider(e.target.value as 'webhook' | 'github' | 'email')}
          >
            <option value="webhook">Webhook</option>
            <option value="github">GitHub</option>
            <option value="email">Email (IMAP/SMTP TLS)</option>
          </select>
          <input
            className={styles.input}
            placeholder={t('ui.bots.connector-name')}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <input
            type="password"
            className={styles.input}
            placeholder={t('ui.bots.connector-secret')}
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
          />
        </div>

        {provider === 'webhook' && (
          <div className={styles.row}>
            <input
              className={styles.input}
              placeholder={t('ui.bots.webhook-route-id')}
              value={routeId}
              onChange={(e) => setRouteId(e.target.value)}
            />
          </div>
        )}

        {provider === 'github' && (
          <div className={styles.row}>
            <input
              className={styles.input}
              placeholder="owner/repo"
              value={ghRepo}
              onChange={(e) => setGhRepo(e.target.value)}
            />
            <select
              aria-label={t('ui.bots.github-mode')}
              className={styles.select}
              value={ghMode}
              onChange={(e) => setGhMode(e.target.value as 'poll' | 'webhook')}
            >
              <option value="poll">poll</option>
              <option value="webhook">webhook</option>
            </select>
          </div>
        )}

        {provider === 'email' && (
          <div className={styles.row}>
            <select
              aria-label={t('ui.bots.email-preset')}
              className={styles.select}
              value={emailPreset}
              onChange={(e) => setEmailPreset(e.target.value)}
            >
              <option value="gmail">Gmail</option>
              <option value="outlook">Outlook</option>
              <option value="qq">QQ Mail</option>
              <option value="163">163 Mail</option>
              <option value="fastmail">Fastmail</option>
              <option value="custom">Custom</option>
            </select>
            <input
              className={styles.input}
              placeholder={t('ui.bots.email-username')}
              value={emailUser}
              onChange={(e) => setEmailUser(e.target.value)}
            />
            <input
              className={styles.input}
              placeholder={t('ui.bots.email-allowlist')}
              value={allowedDomains}
              onChange={(e) => setAllowedDomains(e.target.value)}
            />
          </div>
        )}

        <div>
          <button type="submit" className={`${styles.btn} ${styles.btnPrimary}`}>
            {t('ui.bots.create-connector')}
          </button>
        </div>
      </form>

      {feedback && <div className={styles.card}>{feedback}</div>}

      <div className={styles.card}>
        <strong>{t('ui.bots.configured-connectors')}</strong>
        {connectors.length === 0 ? (
          <div className={styles.muted}>{t('ui.bots.empty-connectors')}</div>
        ) : (
          <table className={styles.table}>
            <thead>
              <tr>
                <th>Name</th>
                <th>Provider</th>
                <th>Status</th>
                <th>Actions</th>
              </tr>
            </thead>
            <tbody>
              {connectors.map((c) => (
                <tr key={c.id}>
                  <td>{c.name}</td>
                  <td>{c.provider}</td>
                  <td>{c.status}</td>
                  <td>
                    <div className={styles.row}>
                      <button
                        type="button"
                        className={styles.btn}
                        onClick={async () => {
                          const r = await onTest(c.id);
                          setFeedback(`${c.name}: ${r.ok ? 'OK' : 'ERR'} - ${r.message}`);
                        }}
                      >
                        {t('ui.bots.test-connector')}
                      </button>
                      {c.provider === 'webhook' && (
                        <button
                          type="button"
                          className={styles.btn}
                          onClick={async () => {
                            const r = await onRotateWebhookSecret(c.id);
                            if (r?.secret) setFeedback(`${c.name} secret: ${r.secret}`);
                          }}
                        >
                          {t('ui.bots.rotate-secret')}
                        </button>
                      )}
                      <button
                        type="button"
                        className={`${styles.btn} ${styles.btnDanger}`}
                        onClick={async () => {
                          if (
                            !(await confirmDialog({
                              message: t('ui.bots.confirm-delete-connector', c.name),
                              danger: true,
                            }))
                          ) {
                            return;
                          }
                          await onDelete(c.id);
                        }}
                      >
                        {t('ui.bots.delete-action')}
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </>
  );
};
