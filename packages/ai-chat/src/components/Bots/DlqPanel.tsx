import { Badge, Button, EmptyState, Icon, Textarea, t, useLocale } from '@nomi-ai/ui';
import { IconArchive, IconInbox, IconRefresh } from '@tabler/icons-react';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BotDLQEntry } from './DagEditor/types';

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

export const DlqPanel: React.FC<{
  items: BotDLQEntry[];
  onReplay: (id: string, payloadOverride?: Record<string, unknown>) => Promise<void> | void;
  onDismiss: (id: string) => Promise<void> | void;
}> = ({ items, onReplay, onDismiss }) => {
  useLocale();
  const [overrideById, setOverrideById] = useState<Record<string, string>>({});
  const [errMsg, setErrMsg] = useState('');
  const [busyId, setBusyId] = useState('');

  if (items.length === 0) {
    return (
      <EmptyState
        icon={IconInbox}
        title={t('ui.bots.empty-dlq')}
        description={t('ui.bots.dlq-empty-desc')}
      />
    );
  }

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
      {items.map((item) => {
        const rawPayload =
          overrideById[item.id] ?? JSON.stringify(item.triggerPayload ?? {}, null, 2);
        const isBusy = busyId === item.id;
        return (
          <div key={item.id} className={styles.card}>
            <div className={styles.rowBetween}>
              <strong>
                {item.failedNodeId || item.runId} — {item.errorMessage}
              </strong>
              <Badge tone="danger">{t('ui.bots.dlq-retries', item.retryCount)}</Badge>
            </div>

            <div className={styles.muted}>
              {t(
                'ui.bots.dlq-meta',
                item.checkpoints?.length ?? 0,
                item.ledgerSnapshot?.length ?? 0,
              )}
            </div>

            <Textarea
              aria-label={t('ui.bots.dlq-payload-override')}
              className={styles.monoArea}
              value={rawPayload}
              onChange={(e) => setOverrideById((prev) => ({ ...prev, [item.id]: e.target.value }))}
            />

            <div className={styles.row}>
              <Button
                size="sm"
                variant="primary"
                disabled={isBusy}
                onClick={async () => {
                  let parsed: Record<string, unknown> | undefined;
                  if (rawPayload.trim()) {
                    try {
                      const candidate = JSON.parse(rawPayload) as unknown;
                      if (!isPlainObject(candidate)) {
                        setErrMsg(String(t('ui.bots.err-invalid-json-object')));
                        return;
                      }
                      parsed = candidate;
                    } catch (err) {
                      setErrMsg(err instanceof Error ? err.message : String(err));
                      return;
                    }
                  }
                  setBusyId(item.id);
                  setErrMsg('');
                  try {
                    await onReplay(item.id, parsed);
                  } catch (err) {
                    setErrMsg(err instanceof Error ? err.message : String(err));
                  } finally {
                    setBusyId('');
                  }
                }}
              >
                <Icon icon={IconRefresh} size={14} />
                {t('ui.bots.dlq-replay')}
              </Button>
              <Button
                size="sm"
                variant="secondary"
                disabled={isBusy}
                onClick={async () => {
                  setBusyId(item.id);
                  setErrMsg('');
                  try {
                    await onDismiss(item.id);
                  } catch (err) {
                    setErrMsg(err instanceof Error ? err.message : String(err));
                  } finally {
                    setBusyId('');
                  }
                }}
              >
                <Icon icon={IconArchive} size={14} />
                {t('ui.bots.dlq-dismiss')}
              </Button>
            </div>
          </div>
        );
      })}
    </>
  );
};
