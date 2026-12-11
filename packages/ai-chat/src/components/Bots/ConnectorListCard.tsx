import { Badge, Button, EmptyState, Icon, Input, Switch, t } from '@nomi-ai/ui';
import {
  IconBrandGithub,
  IconKey,
  IconMail,
  IconPlugConnected,
  IconPlus,
  IconWebhook,
} from '@tabler/icons-react';
import React, { useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { ConnectorConfig } from './DagEditor/types';

interface ConnectorListCardProps {
  connectors: ConnectorConfig[];
  busy: boolean;
  setBusy: (v: boolean) => void;
  onOpenCreate: () => void;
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
  onRotateWebhookSecret: (id: string) => Promise<{ secret: string } | null>;
  onFeedback: (msg: string) => void;
  onRotatedSecret: (val: { name: string; secret: string }) => void;
  onError: (msg: string) => void;
}

function providerIcon(provider: string) {
  if (provider === 'github') return IconBrandGithub;
  if (provider === 'email') return IconMail;
  return IconWebhook;
}

export const ConnectorListCard: React.FC<ConnectorListCardProps> = ({
  connectors,
  busy,
  setBusy,
  onOpenCreate,
  onUpdate,
  onDelete,
  onTest,
  onRotateWebhookSecret,
  onFeedback,
  onRotatedSecret,
  onError,
}) => {
  const [editingId, setEditingId] = useState<string | null>(null);
  const [editName, setEditName] = useState('');
  const [editSecret, setEditSecret] = useState('');

  return (
    <div className={styles.card}>
      <div className={styles.rowBetween}>
        <strong>{t('ui.bots.configured-connectors')}</strong>
        <Button size="sm" variant="primary" onClick={onOpenCreate} data-testid="connectors-add-btn">
          <Icon icon={IconPlus} size={14} />
          {t('ui.bots.conn-add-btn')}
        </Button>
      </div>

      {connectors.length === 0 ? (
        <EmptyState
          icon={IconPlugConnected}
          title={t('ui.bots.empty-connectors')}
          action={
            <Button size="sm" variant="primary" onClick={onOpenCreate}>
              <Icon icon={IconPlus} size={14} />
              {t('ui.bots.conn-add-btn')}
            </Button>
          }
        />
      ) : (
        <div className={styles.connectorGrid}>
          {connectors.map((c) => {
            const PIcon = providerIcon(c.provider);
            return (
              <div key={c.id} className={styles.card}>
                <div className={styles.rowBetween}>
                  <div className={styles.row}>
                    <span className={styles.connectorIconBox} aria-hidden="true">
                      <Icon icon={PIcon} size={18} />
                    </span>
                    <div>
                      <div>
                        <strong>{c.name}</strong>
                      </div>
                      <div className={styles.muted}>{c.provider}</div>
                    </div>
                  </div>
                  <Switch
                    aria-label={`${t('ui.foundation.enable-label')} ${c.name}`}
                    checked={c.enabled}
                    disabled={!onUpdate || busy}
                    onChange={async (checked) => {
                      if (!onUpdate) return;
                      setBusy(true);
                      onError('');
                      try {
                        await onUpdate({ id: c.id, enabled: checked });
                      } catch (err) {
                        onError(err instanceof Error ? err.message : String(err));
                      } finally {
                        setBusy(false);
                      }
                    }}
                  />
                </div>

                {editingId === c.id ? (
                  <div className={styles.modalStack}>
                    <Input
                      size="sm"
                      aria-label={t('ui.bots.connector-name')}
                      value={editName}
                      onChange={(e) => setEditName(e.target.value)}
                    />
                    <Input
                      size="sm"
                      aria-label={t('ui.bots.connector-secret')}
                      type="password"
                      placeholder={t('ui.bots.connector-secret')}
                      value={editSecret}
                      onChange={(e) => setEditSecret(e.target.value)}
                    />
                  </div>
                ) : (
                  <div className={styles.row}>
                    <Badge tone={c.status === 'ok' ? 'success' : 'neutral'}>{c.status}</Badge>
                    <Badge tone="neutral">
                      {c.hasSecret
                        ? t('ui.chat-settings.mobile-configured')
                        : t('ui.providers-schedule.not-configured-plain')}
                    </Badge>
                  </div>
                )}

                {c.lastError && <div className={styles.muted}>{c.lastError}</div>}

                <div className={styles.row}>
                  {onUpdate && editingId !== c.id && (
                    <Button
                      size="sm"
                      variant="secondary"
                      onClick={() => {
                        setEditingId(c.id);
                        setEditName(c.name);
                        setEditSecret('');
                      }}
                    >
                      {t('ui.foundation.edit')}
                    </Button>
                  )}
                  {onUpdate && editingId === c.id && (
                    <>
                      <Button
                        size="sm"
                        variant="primary"
                        disabled={busy}
                        onClick={async () => {
                          setBusy(true);
                          onError('');
                          try {
                            await onUpdate({
                              id: c.id,
                              name: editName.trim() || c.name,
                              ...(editSecret.trim() ? { secret: editSecret.trim() } : {}),
                            });
                            setEditingId(null);
                            setEditSecret('');
                          } catch (err) {
                            onError(err instanceof Error ? err.message : String(err));
                          } finally {
                            setBusy(false);
                          }
                        }}
                      >
                        {t('ui.foundation.save')}
                      </Button>
                      <Button size="sm" variant="secondary" onClick={() => setEditingId(null)}>
                        {t('ui.foundation.cancel')}
                      </Button>
                    </>
                  )}
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={busy}
                    onClick={async () => {
                      setBusy(true);
                      onError('');
                      try {
                        const r = await onTest(c.id);
                        onFeedback(
                          t(
                            r.ok ? 'ui.bots.test-result-ok' : 'ui.bots.test-result-err',
                            c.name,
                            r.message,
                          ),
                        );
                      } catch (err) {
                        onError(err instanceof Error ? err.message : String(err));
                      } finally {
                        setBusy(false);
                      }
                    }}
                  >
                    {t('ui.bots.test-connector')}
                  </Button>
                  {(c.provider === 'webhook' ||
                    (c.provider === 'github' && c.settings?.mode === 'webhook')) && (
                    <Button
                      size="sm"
                      variant="secondary"
                      disabled={busy}
                      onClick={async () => {
                        setBusy(true);
                        onError('');
                        try {
                          const r = await onRotateWebhookSecret(c.id);
                          if (r?.secret) {
                            onRotatedSecret({ name: c.name, secret: r.secret });
                          }
                        } catch (err) {
                          onError(err instanceof Error ? err.message : String(err));
                        } finally {
                          setBusy(false);
                        }
                      }}
                    >
                      <Icon icon={IconKey} size={13} />
                      {t('ui.bots.rotate-secret')}
                    </Button>
                  )}
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={busy}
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
                      onError('');
                      try {
                        await onDelete(c.id);
                      } catch (err) {
                        onError(err instanceof Error ? err.message : String(err));
                      } finally {
                        setBusy(false);
                      }
                    }}
                  >
                    {t('ui.bots.delete-action')}
                  </Button>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
};
