import { t, useLocale } from '@nomi-ai/ui';
import React, { useEffect, useState } from 'react';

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
  const [provider, setProvider] = useState<'webhook' | 'github' | 'email'>('webhook');
  const [name, setName] = useState('');
  const [secret, setSecret] = useState('');
  const [routeId, setRouteId] = useState('');
  const [ghRepo, setGhRepo] = useState('');
  const [ghMode, setGhMode] = useState<'poll' | 'webhook'>('poll');
  const [emailPreset, setEmailPreset] = useState('gmail');
  const [emailUser, setEmailUser] = useState('');
  const [allowedDomains, setAllowedDomains] = useState('');
  const [imapHost, setImapHost] = useState('');
  const [imapPort, setImapPort] = useState('993');
  const [smtpHost, setSmtpHost] = useState('');
  const [smtpPort, setSmtpPort] = useState('465');

  const [tunnelUrl, setTunnelUrl] = useState(webhookStatus?.tunnelBaseUrl ?? '');
  const [feedback, setFeedback] = useState('');
  const [rotatedSecret, setRotatedSecret] = useState<{ name: string; secret: string } | null>(null);
  const [errMsg, setErrMsg] = useState('');
  const [busy, setBusy] = useState(false);

  const [editingId, setEditingId] = useState<string | null>(null);
  const [editName, setEditName] = useState('');
  const [editSecret, setEditSecret] = useState('');

  useEffect(() => {
    setTunnelUrl(webhookStatus?.tunnelBaseUrl ?? '');
  }, [webhookStatus?.tunnelBaseUrl]);

  const copyText = async (val: string) => {
    try {
      await navigator.clipboard?.writeText(val);
      setFeedback(String(t('ui.usage-tools.copied')));
    } catch {
      setFeedback(val);
    }
  };

  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!name.trim() || busy) return;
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
        ...(emailPreset === 'custom'
          ? {
              imapHost: imapHost.trim(),
              imapPort: Number(imapPort) || 993,
              smtpHost: smtpHost.trim(),
              smtpPort: Number(smtpPort) || 465,
            }
          : {}),
      };
    }
    setBusy(true);
    setErrMsg('');
    try {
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
      setGhRepo('');
      setEmailUser('');
      setAllowedDomains('');
      setImapHost('');
      setSmtpHost('');
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      {errMsg && (
        <div className={styles.errorBanner} role="alert">
          <span>{errMsg}</span>
          <button type="button" className={styles.btn} onClick={() => setErrMsg('')}>
            {t('ui.providers-schedule.close')}
          </button>
        </div>
      )}

      {rotatedSecret && (
        <div className={styles.warningBanner} role="status">
          <span>
            {t('ui.bots.rotated-secret-notice')} <strong>{rotatedSecret.name}</strong>{' '}
            <code>{rotatedSecret.secret}</code>
          </span>
          <div className={styles.row}>
            <button
              type="button"
              className={styles.btn}
              onClick={() => void copyText(rotatedSecret.secret)}
            >
              {t('ui.knowledge-local.copy')}
            </button>
            <button type="button" className={styles.btn} onClick={() => setRotatedSecret(null)}>
              {t('ui.providers-schedule.close')}
            </button>
          </div>
        </div>
      )}

      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.webhook-listener')}</strong>
          <span className={styles.badgeNeutral}>
            {webhookStatus?.listening ? webhookStatus.listenAddr : t('ui.bots.listener-stopped')}
          </span>
        </div>

        <div className={styles.row}>
          <input
            aria-label={t('ui.bots.tunnel-url-placeholder')}
            className={styles.input}
            placeholder={t('ui.bots.tunnel-url-placeholder')}
            value={tunnelUrl}
            onChange={(e) => setTunnelUrl(e.target.value)}
          />
          <button
            type="button"
            disabled={busy}
            className={styles.btn}
            onClick={async () => {
              setBusy(true);
              setErrMsg('');
              try {
                await onSetTunnelBaseUrl(tunnelUrl.trim());
              } catch (err) {
                setErrMsg(err instanceof Error ? err.message : String(err));
              } finally {
                setBusy(false);
              }
            }}
          >
            {t('ui.bots.apply-tunnel')}
          </button>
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
                  <td>{rt.localUrl}</td>
                  <td>
                    <div className={styles.row}>
                      <span>{rt.publicUrl}</span>
                      <button
                        type="button"
                        className={styles.btn}
                        onClick={() => void copyText(rt.publicUrl)}
                      >
                        {t('ui.knowledge-local.copy')}
                      </button>
                    </div>
                  </td>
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
            aria-label={t('ui.bots.connector-name')}
            className={styles.input}
            placeholder={t('ui.bots.connector-name')}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
          <input
            aria-label={t('ui.bots.connector-secret')}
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
              aria-label={t('ui.bots.webhook-route-id')}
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
              aria-label="owner/repo"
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
          <>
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
                aria-label={t('ui.bots.email-username')}
                className={styles.input}
                placeholder={t('ui.bots.email-username')}
                value={emailUser}
                onChange={(e) => setEmailUser(e.target.value)}
              />
              <input
                aria-label={t('ui.bots.email-allowlist')}
                className={styles.input}
                placeholder={t('ui.bots.email-allowlist')}
                value={allowedDomains}
                onChange={(e) => setAllowedDomains(e.target.value)}
              />
            </div>
            {emailPreset === 'custom' && (
              <div className={styles.row}>
                <input
                  aria-label={t('ui.bots.email-imap-host')}
                  className={styles.input}
                  placeholder={t('ui.bots.email-imap-host')}
                  value={imapHost}
                  onChange={(e) => setImapHost(e.target.value)}
                />
                <input
                  aria-label={t('ui.bots.email-imap-port')}
                  className={styles.input}
                  type="number"
                  placeholder={t('ui.bots.email-imap-port')}
                  value={imapPort}
                  onChange={(e) => setImapPort(e.target.value)}
                />
                <input
                  aria-label={t('ui.bots.email-smtp-host')}
                  className={styles.input}
                  placeholder={t('ui.bots.email-smtp-host')}
                  value={smtpHost}
                  onChange={(e) => setSmtpHost(e.target.value)}
                />
                <input
                  aria-label={t('ui.bots.email-smtp-port')}
                  className={styles.input}
                  type="number"
                  placeholder={t('ui.bots.email-smtp-port')}
                  value={smtpPort}
                  onChange={(e) => setSmtpPort(e.target.value)}
                />
              </div>
            )}
          </>
        )}

        <div>
          <button type="submit" disabled={busy} className={`${styles.btn} ${styles.btnPrimary}`}>
            {t('ui.bots.create-connector')}
          </button>
        </div>
      </form>

      {feedback && (
        <div className={styles.rowBetween}>
          <span className={styles.muted}>{feedback}</span>
          <button type="button" className={styles.btn} onClick={() => setFeedback('')}>
            {t('ui.providers-schedule.close')}
          </button>
        </div>
      )}

      <div className={styles.card}>
        <strong>{t('ui.bots.configured-connectors')}</strong>
        {connectors.length === 0 ? (
          <div className={styles.muted}>{t('ui.bots.empty-connectors')}</div>
        ) : (
          <table className={styles.table}>
            <thead>
              <tr>
                <th>{t('ui.foundation.name')}</th>
                <th>{t('ui.bots.col-provider')}</th>
                <th>{t('ui.foundation.enable-label')}</th>
                <th>{t('ui.bots.col-secret')}</th>
                <th>{t('ui.cli-monitor.status')}</th>
                <th>{t('ui.foundation.action')}</th>
              </tr>
            </thead>
            <tbody>
              {connectors.map((c) => (
                <tr key={c.id}>
                  <td>
                    {editingId === c.id ? (
                      <div className={styles.row}>
                        <input
                          aria-label={t('ui.bots.connector-name')}
                          className={styles.input}
                          value={editName}
                          onChange={(e) => setEditName(e.target.value)}
                        />
                        <input
                          aria-label={t('ui.bots.connector-secret')}
                          type="password"
                          className={styles.input}
                          placeholder={t('ui.bots.connector-secret')}
                          value={editSecret}
                          onChange={(e) => setEditSecret(e.target.value)}
                        />
                      </div>
                    ) : (
                      c.name
                    )}
                  </td>
                  <td>{c.provider}</td>
                  <td>
                    <input
                      aria-label={`${t('ui.foundation.enable-label')} ${c.name}`}
                      type="checkbox"
                      checked={c.enabled}
                      disabled={!onUpdate || busy}
                      onChange={async (e) => {
                        if (!onUpdate) return;
                        setBusy(true);
                        setErrMsg('');
                        try {
                          await onUpdate({ id: c.id, enabled: e.target.checked });
                        } catch (err) {
                          setErrMsg(err instanceof Error ? err.message : String(err));
                        } finally {
                          setBusy(false);
                        }
                      }}
                    />
                  </td>
                  <td>
                    <span className={styles.badgeNeutral}>
                      {c.hasSecret
                        ? t('ui.chat-settings.mobile-configured')
                        : t('ui.providers-schedule.not-configured-plain')}
                    </span>
                  </td>
                  <td>
                    <div>{c.status}</div>
                    {c.lastError && <div className={styles.muted}>{c.lastError}</div>}
                  </td>
                  <td>
                    <div className={styles.row}>
                      {onUpdate && editingId !== c.id && (
                        <button
                          type="button"
                          className={styles.btn}
                          onClick={() => {
                            setEditingId(c.id);
                            setEditName(c.name);
                            setEditSecret('');
                          }}
                        >
                          {t('ui.foundation.edit')}
                        </button>
                      )}
                      {onUpdate && editingId === c.id && (
                        <>
                          <button
                            type="button"
                            disabled={busy}
                            className={`${styles.btn} ${styles.btnPrimary}`}
                            onClick={async () => {
                              setBusy(true);
                              setErrMsg('');
                              try {
                                await onUpdate({
                                  id: c.id,
                                  name: editName.trim() || c.name,
                                  ...(editSecret.trim() ? { secret: editSecret.trim() } : {}),
                                });
                                setEditingId(null);
                                setEditSecret('');
                              } catch (err) {
                                setErrMsg(err instanceof Error ? err.message : String(err));
                              } finally {
                                setBusy(false);
                              }
                            }}
                          >
                            {t('ui.foundation.save')}
                          </button>
                          <button
                            type="button"
                            className={styles.btn}
                            onClick={() => setEditingId(null)}
                          >
                            {t('ui.foundation.cancel')}
                          </button>
                        </>
                      )}
                      <button
                        type="button"
                        disabled={busy}
                        className={styles.btn}
                        onClick={async () => {
                          setBusy(true);
                          setErrMsg('');
                          try {
                            const r = await onTest(c.id);
                            setFeedback(`${c.name}: ${r.ok ? 'OK' : 'ERR'} - ${r.message}`);
                          } catch (err) {
                            setErrMsg(err instanceof Error ? err.message : String(err));
                          } finally {
                            setBusy(false);
                          }
                        }}
                      >
                        {t('ui.bots.test-connector')}
                      </button>
                      {(c.provider === 'webhook' ||
                        (c.provider === 'github' && c.settings?.mode === 'webhook')) && (
                        <button
                          type="button"
                          disabled={busy}
                          className={styles.btn}
                          onClick={async () => {
                            setBusy(true);
                            setErrMsg('');
                            try {
                              const r = await onRotateWebhookSecret(c.id);
                              if (r?.secret) {
                                setRotatedSecret({ name: c.name, secret: r.secret });
                              }
                            } catch (err) {
                              setErrMsg(err instanceof Error ? err.message : String(err));
                            } finally {
                              setBusy(false);
                            }
                          }}
                        >
                          {t('ui.bots.rotate-secret')}
                        </button>
                      )}
                      <button
                        type="button"
                        disabled={busy}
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
                          setBusy(true);
                          setErrMsg('');
                          try {
                            await onDelete(c.id);
                          } catch (err) {
                            setErrMsg(err instanceof Error ? err.message : String(err));
                          } finally {
                            setBusy(false);
                          }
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
