import { Badge, Button, Input, Select, Textarea, t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BlackboardEntry, BlackboardLease } from './DagEditor/types';

interface BlackboardEntriesCardProps {
  activeBoardId: string;
  entries: BlackboardEntry[];
  leases: BlackboardLease[];
  busy: boolean;
  setBusy: (v: boolean) => void;
  onPutEntry: (input: {
    boardId: string;
    key: string;
    kind?: string;
    value?: unknown;
    reason?: string;
  }) => Promise<void> | void;
  onDeleteEntry?: (boardId: string, key: string) => Promise<void> | void;
  onReleaseLease: (boardId: string, key: string) => Promise<void> | void;
  onError: (msg: string) => void;
}

export const BlackboardEntriesCard: React.FC<BlackboardEntriesCardProps> = ({
  activeBoardId,
  entries,
  leases,
  busy,
  setBusy,
  onPutEntry,
  onDeleteEntry,
  onReleaseLease,
  onError,
}) => {
  const [entryKey, setEntryKey] = useState('');
  const [entryKind, setEntryKind] = useState('finding');
  const [entryVal, setEntryVal] = useState('{"note":""}');
  const leaseByKey = new Map(leases.map((l) => [l.key, l]));

  return (
    <>
      <div className={styles.card}>
        <strong>{t('ui.bots.bb-manual-put')}</strong>
        <div className={styles.row}>
          <Input
            size="sm"
            aria-label={t('ui.bots.bb-entry-key')}
            placeholder={t('ui.bots.bb-entry-key')}
            value={entryKey}
            onChange={(e) => setEntryKey(e.target.value)}
          />
          <Select
            size="sm"
            aria-label={t('ui.bots.bb-entry-kind')}
            value={entryKind}
            onChange={(e) => setEntryKind(e.target.value)}
            options={[
              { value: 'state', label: t('ui.bots.bb-kind-state') },
              { value: 'finding', label: t('ui.bots.bb-kind-finding') },
              { value: 'artifact', label: t('ui.bots.bb-kind-artifact') },
              { value: 'proposal', label: t('ui.bots.bb-kind-proposal') },
            ]}
          />
        </div>
        <Textarea
          aria-label={t('ui.bots.bb-entry-value')}
          className={styles.monoArea}
          value={entryVal}
          onChange={(e) => setEntryVal(e.target.value)}
        />
        <div>
          <Button
            size="sm"
            variant="primary"
            disabled={busy}
            onClick={async () => {
              if (!entryKey.trim()) return;
              let parsed: unknown;
              try {
                parsed = JSON.parse(entryVal);
              } catch (err) {
                onError(err instanceof Error ? err.message : String(err));
                return;
              }
              setBusy(true);
              onError('');
              try {
                await onPutEntry({
                  boardId: activeBoardId,
                  key: entryKey.trim(),
                  kind: entryKind,
                  value: parsed,
                  reason: 'human_edit',
                });
                setEntryKey('');
              } catch (err) {
                onError(err instanceof Error ? err.message : String(err));
              } finally {
                setBusy(false);
              }
            }}
          >
            {t('ui.bots.bb-write-entry')}
          </Button>
        </div>
      </div>

      <div className={styles.card}>
        <strong>{t('ui.bots.bb-entries')}</strong>
        {entries.length === 0 ? (
          <div className={styles.muted}>{t('ui.bots.empty-bb-entries')}</div>
        ) : (
          <table className={styles.table}>
            <thead>
              <tr>
                <th>{t('ui.bots.col-key')}</th>
                <th>{t('ui.slash-commands.category')}</th>
                <th>{t('ui.models.value')}</th>
                <th>{t('ui.bots.col-ver-hop')}</th>
                <th>{t('ui.bots.col-lease')}</th>
                {onDeleteEntry && <th>{t('ui.foundation.action')}</th>}
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => {
                const lease = leaseByKey.get(e.key);
                return (
                  <tr key={e.key}>
                    <td>
                      {e.key}{' '}
                      {e.tainted && <Badge tone="warning">{t('ui.bots.tainted-source')}</Badge>}
                    </td>
                    <td>{e.kind}</td>
                    <td>
                      <pre className={styles.pre}>{JSON.stringify(e.value, null, 2)}</pre>
                    </td>
                    <td>{t('ui.bots.bb-ver-hop', e.version, e.hopCount)}</td>
                    <td>
                      {lease ? (
                        <div className={styles.row}>
                          <Badge tone="neutral">{lease.botId}</Badge>
                          <Button
                            size="sm"
                            variant="secondary"
                            disabled={busy}
                            onClick={async () => {
                              setBusy(true);
                              onError('');
                              try {
                                await onReleaseLease(activeBoardId, e.key);
                              } catch (err) {
                                onError(err instanceof Error ? err.message : String(err));
                              } finally {
                                setBusy(false);
                              }
                            }}
                          >
                            {t('ui.bots.bb-release-lease')}
                          </Button>
                        </div>
                      ) : (
                        '—'
                      )}
                    </td>
                    {onDeleteEntry && (
                      <td>
                        <Button
                          size="sm"
                          variant="danger"
                          disabled={busy}
                          onClick={async () => {
                            setBusy(true);
                            onError('');
                            try {
                              await onDeleteEntry(activeBoardId, e.key);
                            } catch (err) {
                              onError(err instanceof Error ? err.message : String(err));
                            } finally {
                              setBusy(false);
                            }
                          }}
                        >
                          {t('ui.bots.bb-delete-entry')}
                        </Button>
                      </td>
                    )}
                  </tr>
                );
              })}
            </tbody>
          </table>
        )}
      </div>
    </>
  );
};
