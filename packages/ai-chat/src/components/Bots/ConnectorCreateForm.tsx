import { Button, FormField, Input, Modal, Select, t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { ConnectorConfig } from './DagEditor/types';

interface ConnectorCreateFormProps {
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
  onError: (msg: string) => void;
}

export const ConnectorCreateForm: React.FC<ConnectorCreateFormProps> = ({
  open,
  busy,
  setBusy,
  onClose,
  onCreate,
  onError,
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
  const [imapHost, setImapHost] = useState('');
  const [imapPort, setImapPort] = useState('993');
  const [smtpHost, setSmtpHost] = useState('');
  const [smtpPort, setSmtpPort] = useState('465');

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
    onError('');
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
      onClose();
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t('ui.bots.add-connector')}>
      <form className={styles.modalStack} onSubmit={(e) => void handleCreate(e)}>
        <FormField label={t('ui.bots.connector-provider')}>
          <Select
            size="sm"
            aria-label={t('ui.bots.connector-provider')}
            value={provider}
            onChange={(e) => setProvider(e.target.value as 'webhook' | 'github' | 'email')}
            options={[
              { value: 'webhook', label: t('ui.bots.connector-provider-webhook') },
              { value: 'github', label: t('ui.bots.connector-provider-github') },
              { value: 'email', label: t('ui.bots.connector-provider-email') },
            ]}
          />
        </FormField>

        <FormField label={t('ui.bots.connector-name')}>
          <Input
            size="sm"
            placeholder={t('ui.bots.connector-name')}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </FormField>

        <FormField label={t('ui.bots.connector-secret')}>
          <Input
            size="sm"
            type="password"
            placeholder={t('ui.bots.connector-secret')}
            value={secret}
            onChange={(e) => setSecret(e.target.value)}
          />
        </FormField>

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
            <FormField label={t('ui.bots.github-repo-placeholder')}>
              <Input
                size="sm"
                placeholder={t('ui.bots.github-repo-placeholder')}
                value={ghRepo}
                onChange={(e) => setGhRepo(e.target.value)}
              />
            </FormField>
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

        <div className={styles.modalActions}>
          <Button size="sm" variant="secondary" onClick={onClose}>
            {t('ui.foundation.cancel')}
          </Button>
          <Button type="submit" size="sm" variant="primary" disabled={busy || !name.trim()}>
            {t('ui.bots.create-connector')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
