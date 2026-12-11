import {
  Badge,
  Button,
  EmptyState,
  FormField,
  Input,
  Modal,
  Select,
  Textarea,
  t,
} from '@nomi-ai/ui';
import { IconChalkboard } from '@tabler/icons-react';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BlackboardEntry, BlackboardLease } from './DagEditor/types';

interface BlackboardEntriesCardProps {
  activeBoardId: string;
  entries: BlackboardEntry[];
  leases: BlackboardLease[];
  busy: boolean;
  setBusy: (v: boolean) => void;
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
  onDeleteEntry,
  onReleaseLease,
  onError,
}) => {
  const leaseByKey = new Map(leases.map((l) => [l.key, l]));

  if (entries.length === 0) {
    return <EmptyState icon={IconChalkboard} title={t('ui.bots.empty-bb-entries')} />;
  }

  return (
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
                <div className={styles.row}>
                  <span>{e.key}</span>
                  {e.tainted && <Badge tone="warning">{t('ui.bots.tainted-source')}</Badge>}
                </div>
              </td>
              <td>
                <Badge tone="neutral">{e.kind}</Badge>
              </td>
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
  );
};

export const BlackboardWriteModal: React.FC<{
  open: boolean;
  activeBoardId: string;
  busy: boolean;
  setBusy: (v: boolean) => void;
  onClose: () => void;
  onPutEntry: (input: {
    boardId: string;
    key: string;
    kind?: string;
    value?: unknown;
    reason?: string;
  }) => Promise<void> | void;
  onError: (msg: string) => void;
}> = ({ open, activeBoardId, busy, setBusy, onClose, onPutEntry, onError }) => {
  const [entryKey, setEntryKey] = useState('');
  const [entryKind, setEntryKind] = useState('finding');
  const [entryVal, setEntryVal] = useState('{"note":""}');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!entryKey.trim() || busy) return;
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
      onClose();
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t('ui.bots.bb-write-modal-title')}>
      <form className={styles.modalStack} onSubmit={(e) => void submit(e)}>
        <FormField label={t('ui.bots.bb-entry-key')}>
          <Input
            size="sm"
            placeholder={t('ui.bots.bb-entry-key')}
            value={entryKey}
            onChange={(e) => setEntryKey(e.target.value)}
          />
        </FormField>
        <FormField label={t('ui.bots.bb-entry-kind')}>
          <Select
            size="sm"
            value={entryKind}
            onChange={(e) => setEntryKind(e.target.value)}
            options={[
              { value: 'state', label: t('ui.bots.bb-kind-state') },
              { value: 'finding', label: t('ui.bots.bb-kind-finding') },
              { value: 'artifact', label: t('ui.bots.bb-kind-artifact') },
              { value: 'proposal', label: t('ui.bots.bb-kind-proposal') },
            ]}
          />
        </FormField>
        <FormField label={t('ui.bots.bb-entry-value')}>
          <Textarea
            className={styles.monoArea}
            value={entryVal}
            onChange={(e) => setEntryVal(e.target.value)}
          />
        </FormField>
        <div className={styles.modalActions}>
          <Button size="sm" variant="secondary" onClick={onClose}>
            {t('ui.foundation.cancel')}
          </Button>
          <Button type="submit" size="sm" variant="primary" disabled={busy || !entryKey.trim()}>
            {t('ui.bots.bb-write-entry')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
