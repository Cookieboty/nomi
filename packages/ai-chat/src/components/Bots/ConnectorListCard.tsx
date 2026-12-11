import { Badge, Button, Checkbox, Input, t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { ConnectorConfig } from './DagEditor/types';

interface ConnectorListCardProps {
  connectors: ConnectorConfig[];
  busy: boolean;
  setBusy: (v: boolean) => void;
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

export const ConnectorListCard: React.FC<ConnectorListCardProps> = ({
  connectors,
  busy,
  setBusy,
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
                    c.name
                  )}
                </td>
                <td>{c.provider}</td>
                <td>
                  <Checkbox
                    aria-label={`${t('ui.foundation.enable-label')} ${c.name}`}
                    checked={c.enabled}
                    disabled={!onUpdate || busy}
                    onChange={async (e) => {
                      if (!onUpdate) return;
                      setBusy(true);
                      onError('');
                      try {
                        await onUpdate({ id: c.id, enabled: e.target.checked });
                      } catch (err) {
                        onError(err instanceof Error ? err.message : String(err));
                      } finally {
                        setBusy(false);
                      }
                    }}
                  />
                </td>
                <td>
                  <Badge tone="neutral">
                    {c.hasSecret
                      ? t('ui.chat-settings.mobile-configured')
                      : t('ui.providers-schedule.not-configured-plain')}
                  </Badge>
                </td>
                <td>
                  <div>{c.status}</div>
                  {c.lastError && <div className={styles.muted}>{c.lastError}</div>}
                </td>
                <td>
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
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
};
