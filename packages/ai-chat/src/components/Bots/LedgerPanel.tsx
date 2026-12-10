import { t, useLocale } from '@nomi-ai/ui';
import React, { useMemo, useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { BotLedgerRecord } from './DagEditor/types';

function isPlainObject(v: unknown): v is Record<string, unknown> {
  return v !== null && typeof v === 'object' && !Array.isArray(v);
}

export const LedgerPanel: React.FC<{
  botId: string;
  records: BotLedgerRecord[];
  onUpsert: (rec: BotLedgerRecord) => Promise<void> | void;
  onDelete: (botId: string, entityKey: string) => Promise<void> | void;
}> = ({ botId, records, onUpsert, onDelete }) => {
  useLocale();
  const [filter, setFilter] = useState('');
  const [entityKey, setEntityKey] = useState('');
  const [status, setStatus] = useState('open');
  const [title, setTitle] = useState('');
  const [dataJson, setDataJson] = useState('');
  const [tagsText, setTagsText] = useState('');
  const [errMsg, setErrMsg] = useState('');
  const [busy, setBusy] = useState(false);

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
    const key = entityKey.trim();
    if (!key || !title.trim() || busy) return;
    const existing = records.find((r) => r.entityKey === key);
    let data = existing?.data ?? {};
    if (dataJson.trim()) {
      try {
        const parsed = JSON.parse(dataJson) as unknown;
        if (!isPlainObject(parsed)) {
          setErrMsg(String(t('ui.bots.err-invalid-json-object')));
          return;
        }
        data = parsed;
      } catch (err) {
        setErrMsg(err instanceof Error ? err.message : String(err));
        return;
      }
    }
    const tags = tagsText.trim()
      ? tagsText
          .split(',')
          .map((s) => s.trim())
          .filter(Boolean)
      : existing?.tags;

    setBusy(true);
    setErrMsg('');
    try {
      await onUpsert({
        botId,
        entityKey: key,
        status: status.trim() || 'open',
        title: title.trim(),
        data,
        ...(tags ? { tags } : {}),
      });
      setEntityKey('');
      setTitle('');
      setDataJson('');
      setTagsText('');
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

      <form className={`${styles.card}`} onSubmit={(e) => void submit(e)}>
        <div className={styles.row}>
          <input
            aria-label={t('ui.bots.ledger-key')}
            className={styles.input}
            placeholder={t('ui.bots.ledger-key')}
            value={entityKey}
            onChange={(e) => setEntityKey(e.target.value)}
          />
          <input
            aria-label={t('ui.bots.ledger-status')}
            className={styles.input}
            placeholder={t('ui.bots.ledger-status')}
            value={status}
            onChange={(e) => setStatus(e.target.value)}
          />
          <input
            aria-label={t('ui.bots.ledger-title')}
            className={styles.input}
            placeholder={t('ui.bots.ledger-title')}
            value={title}
            onChange={(e) => setTitle(e.target.value)}
          />
          <input
            aria-label={t('ui.bots.ledger-tags')}
            className={styles.input}
            placeholder={t('ui.bots.ledger-tags')}
            value={tagsText}
            onChange={(e) => setTagsText(e.target.value)}
          />
          <button type="submit" disabled={busy} className={`${styles.btn} ${styles.btnPrimary}`}>
            {t('ui.bots.ledger-upsert')}
          </button>
        </div>
        <textarea
          aria-label={t('ui.bots.ledger-data-json')}
          className={styles.textarea}
          placeholder={t('ui.bots.ledger-data-json')}
          value={dataJson}
          onChange={(e) => setDataJson(e.target.value)}
        />
      </form>

      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.tab-ledger')}</strong>
          <input
            aria-label={t('ui.bots.ledger-search')}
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
                <th>{t('ui.bots.col-key')}</th>
                <th>{t('ui.cli-monitor.status')}</th>
                <th>{t('ui.providers-schedule.task-title')}</th>
                <th>{t('ui.foundation.version')}</th>
                <th>{t('ui.foundation.action')}</th>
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
                      disabled={busy}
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
                        setBusy(true);
                        setErrMsg('');
                        try {
                          await onDelete(botId, rec.entityKey);
                        } catch (err) {
                          setErrMsg(err instanceof Error ? err.message : String(err));
                        } finally {
                          setBusy(false);
                        }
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
