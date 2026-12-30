import { Button, FormField, Icon, IconButton, Input, Modal, Select, t } from '@nomi-ai/ui';
import { IconRefresh } from '@tabler/icons-react';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { ConnectorConfig } from './DagEditor/types';
import { GithubRepositoryField } from './GithubRepositoryField';
import { useConnectorAuth } from './useConnectorAuth';

export type ConnectorProvider = 'webhook' | 'github' | 'email';
interface ConnectorCreateFormProps {
  fixedProvider?: ConnectorProvider;
  open: boolean;
  busy: boolean;
  setBusy: (v: boolean) => void;
  onClose: () => void;
  onCreate: (input: {
    provider: string;
    name: string;
    enabled: boolean;
    settings: Record<string, unknown>;
    secret?: string;
  }) => Promise<ConnectorConfig | null> | void;
}

export const ConnectorCreateForm: React.FC<ConnectorCreateFormProps> = ({
  open,
  busy,
  setBusy,
  onClose,
  onCreate,
  fixedProvider,
}) => {
  const [provider, setProvider] = useState<ConnectorProvider>(fixedProvider ?? 'webhook');
  const auth = useConnectorAuth(open && provider === 'github');
  const [error, setError] = useState('');
  const [name, setName] = useState('');
  const [secret, setSecret] = useState('');
  const [routeId, setRouteId] = useState('');
  const accountKey = auth.source?.value ?? 'manual';
  const [repository, setRepository] = useState({ key: '', value: '' });
  const ghRepo = repository.key === accountKey ? repository.value : '';
  const setGhRepo = (value: string) => setRepository({ key: accountKey, value });
  const [watch, setWatch] = useState('issues');
  const [ghMode, setGhMode] = useState<'poll' | 'webhook'>('poll');
  const [emailPreset, setEmailPreset] = useState('gmail');
  const [emailUser, setEmailUser] = useState('');
  const [allowedDomains, setAllowedDomains] = useState('');
  const [imapHost, setImapHost] = useState('');
  const [imapPort, setImapPort] = useState('993');
  const [smtpHost, setSmtpHost] = useState('');
  const [smtpPort, setSmtpPort] = useState('465');

  const host = auth.source?.host ?? 'github.com';
  const repo = ghRepo
    .trim()
    .replace(/^https:\/\/([^/]+)\//i, (prefix, domain: string) =>
      domain.toLowerCase() === host.toLowerCase() ? '' : prefix,
    )
    .replace(/\/$/, '')
    .replace(/\.git$/i, '');
  const validRepo =
    /^[a-zA-Z0-9._-]{1,100}\/[a-zA-Z0-9._-]{1,100}$/.test(repo) &&
    !repo.split('/').some((part) => part === '.' || part === '..');
  const autoName =
    provider === 'github' && validRepo
      ? 'GitHub · ' + repo
      : provider === 'email'
        ? emailUser.trim()
        : '';
  const displayName = name.trim() || autoName;
  const canSave =
    !!displayName &&
    !busy &&
    (provider !== 'github' || (validRepo && !auth.loading && !!auth.value)) &&
    (provider !== 'email' || (!!emailUser.trim() && !!secret.trim()));
  const handleCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!canSave) return;
    let settings: Record<string, unknown>;
    if (provider === 'webhook') {
      settings = { routeId: routeId.trim() || undefined, authMode: 'hmac_sha256' };
    } else if (provider === 'github') {
      settings = { repo, mode: ghMode, watch };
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
    setError('');
    try {
      if (provider === 'github') Object.assign(settings, await auth.resolve());
      const saved = await onCreate({
        provider,
        name: displayName,
        enabled: true,
        settings,
        ...(provider === 'github' && !auth.manual ? {} : { secret: secret.trim() || undefined }),
      });
      if (saved === null) throw new Error(t('ui.bots.auth-save-failed'));
      setName('');
      setSecret('');
      setRouteId('');
      setGhRepo('');
      setEmailUser('');
      setAllowedDomains('');
      setImapHost('');
      setSmtpHost('');
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      closeDisabled={busy}
      onClose={onClose}
      title={
        fixedProvider
          ? t(`ui.bots.connector-provider-${fixedProvider}`)
          : t('ui.bots.add-connector')
      }
    >
      <form className={styles.modalStack} onSubmit={(e) => void handleCreate(e)}>
        {!fixedProvider && (
          <FormField label={t('ui.bots.connector-provider')}>
            <Select
              size="sm"
              aria-label={t('ui.bots.connector-provider')}
              value={provider}
              disabled={busy}
              onChange={(e) => {
                setProvider(e.target.value as ConnectorProvider);
                auth.reset();
                setSecret('');
                setError('');
              }}
              options={[
                { value: 'webhook', label: t('ui.bots.connector-provider-webhook') },
                { value: 'github', label: t('ui.bots.connector-provider-github') },
                { value: 'email', label: t('ui.bots.connector-provider-email') },
              ]}
            />
          </FormField>
        )}
        {provider === 'github' && (
          <FormField
            label={t('ui.bots.auth-source')}
            hint={
              <>
                {!auth.loading && !auth.source && auth.hint && (
                  <span role="status">{auth.hint}</span>
                )}
                {auth.source && !auth.source.id && <span>{t('ui.bots.auth-link')} </span>}
                {!!auth.source?.wideScopes?.length && (
                  <span>
                    {t(
                      'ui.providers-schedule.connection-wide-scopes',
                      auth.source.wideScopes.join(', '),
                    )}
                  </span>
                )}
              </>
            }
          >
            <div className={styles.authRow}>
              {auth.loading ? (
                <span role="status" className={styles.muted}>
                  {t('ui.bots.auth-detecting')}
                </span>
              ) : (
                <Select
                  size="sm"
                  disabled={busy}
                  aria-label={t('ui.bots.auth-source')}
                  value={auth.value}
                  options={auth.options}
                  onChange={(e) => {
                    auth.setPicked(e.target.value);
                    setSecret('');
                    setError('');
                  }}
                />
              )}
              <IconButton
                type="button"
                size="sm"
                icon={<Icon icon={IconRefresh} size={16} />}
                label={t('ui.models.detect-again')}
                disabled={busy || auth.loading}
                onClick={auth.refresh}
              />
            </div>
          </FormField>
        )}
        {(provider !== 'github' || (!auth.loading && auth.manual)) && (
          <FormField
            label={t(
              provider === 'github'
                ? 'ui.bots.auth-token'
                : provider === 'email'
                  ? 'ui.bots.auth-password'
                  : 'ui.bots.auth-webhook',
            )}
          >
            <Input
              size="sm"
              type="password"
              autoComplete="new-password"
              placeholder={t('ui.bots.connector-secret')}
              value={secret}
              onChange={(e) => setSecret(e.target.value)}
            />
          </FormField>
        )}

        {provider === 'webhook' && (
          <FormField label={t('ui.bots.webhook-route-id')}>
            <Input
              size="sm"
              placeholder={t('ui.bots.webhook-route-id')}
              value={routeId}
              onChange={(e) => setRouteId(e.target.value)}
            />
          </FormField>
        )}

        {provider === 'github' && (
          <>
            <GithubRepositoryField
              key={accountKey}
              source={auth.source}
              value={ghRepo}
              valid={validRepo}
              disabled={busy || auth.loading}
              onChange={setGhRepo}
            />
            {ghMode === 'poll' && (
              <FormField label={t('ui.bots.repo-watch')}>
                <Select
                  size="sm"
                  aria-label={t('ui.bots.repo-watch')}
                  value={watch}
                  disabled={busy}
                  onChange={(e) => setWatch(e.target.value)}
                  options={[
                    { value: 'issues', label: 'Issues' },
                    { value: 'pulls', label: 'Pull Requests' },
                    { value: 'commits', label: t('ui.bots.repo-commits') },
                    { value: 'releases', label: t('ui.bots.repo-releases') },
                    { value: 'workflow_runs', label: 'GitHub Actions' },
                  ]}
                />
              </FormField>
            )}
            <FormField label={t('ui.bots.github-mode')}>
              <Select
                size="sm"
                aria-label={t('ui.bots.github-mode')}
                value={ghMode}
                onChange={(e) => setGhMode(e.target.value as 'poll' | 'webhook')}
                options={[
                  { value: 'poll', label: t('ui.bots.github-mode-poll') },
                  { value: 'webhook', label: t('ui.bots.github-mode-webhook') },
                ]}
              />
            </FormField>
          </>
        )}

        {provider === 'email' && (
          <>
            <FormField label={t('ui.bots.email-preset')}>
              <Select
                size="sm"
                aria-label={t('ui.bots.email-preset')}
                value={emailPreset}
                onChange={(e) => setEmailPreset(e.target.value)}
                options={[
                  { value: 'gmail', label: t('ui.bots.email-preset-gmail') },
                  { value: 'outlook', label: t('ui.bots.email-preset-outlook') },
                  { value: 'qq', label: t('ui.bots.email-preset-qq') },
                  { value: '163', label: t('ui.bots.email-preset-163') },
                  { value: 'fastmail', label: t('ui.bots.email-preset-fastmail') },
                  { value: 'custom', label: t('ui.bots.email-preset-custom') },
                ]}
              />
            </FormField>
            <FormField label={t('ui.bots.email-username')}>
              <Input
                size="sm"
                placeholder={t('ui.bots.email-username')}
                value={emailUser}
                onChange={(e) => setEmailUser(e.target.value)}
              />
            </FormField>
            <FormField label={t('ui.bots.email-allowlist')}>
              <Input
                size="sm"
                placeholder={t('ui.bots.email-allowlist')}
                value={allowedDomains}
                onChange={(e) => setAllowedDomains(e.target.value)}
              />
            </FormField>
            {emailPreset === 'custom' && (
              <div className={styles.row}>
                <Input
                  size="sm"
                  aria-label={t('ui.bots.email-imap-host')}
                  placeholder={t('ui.bots.email-imap-host')}
                  value={imapHost}
                  onChange={(e) => setImapHost(e.target.value)}
                />
                <Input
                  size="sm"
                  aria-label={t('ui.bots.email-imap-port')}
                  type="number"
                  placeholder={t('ui.bots.email-imap-port')}
                  value={imapPort}
                  onChange={(e) => setImapPort(e.target.value)}
                />
                <Input
                  size="sm"
                  aria-label={t('ui.bots.email-smtp-host')}
                  placeholder={t('ui.bots.email-smtp-host')}
                  value={smtpHost}
                  onChange={(e) => setSmtpHost(e.target.value)}
                />
                <Input
                  size="sm"
                  aria-label={t('ui.bots.email-smtp-port')}
                  type="number"
                  placeholder={t('ui.bots.email-smtp-port')}
                  value={smtpPort}
                  onChange={(e) => setSmtpPort(e.target.value)}
                />
              </div>
            )}
          </>
        )}

        <FormField label={t('ui.bots.connector-name')}>
          <Input
            size="sm"
            placeholder={autoName || t('ui.bots.connector-name')}
            aria-label={t('ui.bots.connector-name')}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </FormField>
        {error && (
          <div role="alert" className={styles.errorBanner}>
            {error}
          </div>
        )}
        <div className={styles.modalActions}>
          <Button size="sm" variant="secondary" type="button" disabled={busy} onClick={onClose}>
            {t('ui.foundation.cancel')}
          </Button>
          <Button type="submit" size="sm" variant="primary" disabled={!canSave}>
            {t('ui.bots.create-connector')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
