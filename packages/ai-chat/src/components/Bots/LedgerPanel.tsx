import { t } from '@nomi-ai/ui';
import React, { useMemo, useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { BotLedgerRecord } from './DagEditor/types';

export const LedgerPanel: React.FC<{
  botId: string;
  records: BotLedgerRecord[];
  onUpsert: (rec: BotLedgerRecord) => Promise<void> | void;
  onDelete: (botId: string, entityKey: string) => Promise<void> | void;
}> = ({ botId, records, onUpsert, onDelete }) => {
  const [filter, setFilter] = useState('');
  const [entityKey, setEntityKey] = useState('');
  const [status, setStatus] = useState('open');
  const [title, setTitle] = useState('');

  const visible = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return records;
    return records.filter(
      (r) =>
        r.entityKey.toLowerCase().includes(q) ||
        r.title.toLowerCase().includes(q) ||
        r.status.toLowerCase().includes(q),
    );
  }, [filter, records]);

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!entityKey.trim() || !title.trim()) return;
    await onUpsert({
      botId,
      entityKey: entityKey.trim(),
      status: status.trim() || 'open',
      title: title.trim(),
      data: {},
    });
    setEntityKey('');
    setTitle('');
  };

  return (
    <>
      <form className={`${styles.card} ${styles.row}`} onSubmit={(e) => void submit(e)}>
        <input
          className={styles.input}
          placeholder={t('ui.bots.ledger-key')}
          value={entityKey}
          onChange={(e) => setEntityKey(e.target.value)}
        />
        <input
          className={styles.input}
          placeholder={t('ui.bots.ledger-status')}
          value={status}
          onChange={(e) => setStatus(e.target.value)}
        />
        <input
          className={styles.input}
          placeholder={t('ui.bots.ledger-title')}
          value={title}
          onChange={(e) => setTitle(e.target.value)}
        />
        <button type="submit" className={`${styles.btn} ${styles.btnPrimary}`}>
          {t('ui.bots.ledger-upsert')}
        </button>
      </form>

      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.tab-ledger')}</strong>
          <input
            type="search"
            className={styles.input}
            placeholder={t('ui.bots.ledger-search')}
            value={filter}
            onChange={(e) => setFilter(e.target.value)}
          />
        </div>

        {visible.length === 0 ? (
          <div className={styles.muted}>{t('ui.bots.empty-ledger')}</div>
        ) : (
          <table className={styles.table}>
            <thead>
              <tr>
                <th>Key</th>
                <th>Status</th>
                <th>Title</th>
                <th>Ver</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {visible.map((rec) => (
                <tr key={rec.entityKey}>
                  <td>{rec.entityKey}</td>
                  <td>{rec.status}</td>
                  <td>{rec.title}</td>
                  <td>v{rec.version ?? 1}</td>
                  <td>
                    <button
                      type="button"
                      className={`${styles.btn} ${styles.btnDanger}`}
                      onClick={async () => {
                        if (
                          !(await confirmDialog({
                            message: t('ui.bots.confirm-delete-ledger', rec.entityKey),
                            danger: true,
                          }))
                        ) {
                          return;
                        }
                        await onDelete(botId, rec.entityKey);
                      }}
                    >
                      {t('ui.bots.delete-action')}
                    </button>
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
