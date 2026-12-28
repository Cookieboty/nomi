import {
  Badge,
  Button,
  EmptyState,
  FormField,
  Icon,
  Input,
  Modal,
  Textarea,
  t,
  useLocale,
} from '@nomi-ai/ui';
import { IconPlus, IconSearch, IconTable } from '@tabler/icons-react';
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
  const [modalOpen, setModalOpen] = useState(false);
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
      setModalOpen(false);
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
          <Button size="sm" variant="secondary" onClick={() => setErrMsg('')}>
            {t('ui.providers-schedule.close')}
          </Button>
        </div>
      )}

      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.tab-ledger')}</strong>
          <div className={styles.row}>
            <div className={styles.search}>
              <Icon icon={IconSearch} size={14} />
              <input
                type="search"
                className={styles.searchInput}
                aria-label={t('ui.bots.ledger-search')}
                placeholder={t('ui.bots.ledger-search')}
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
            </div>
            <Button size="sm" variant="primary" onClick={() => setModalOpen(true)}>
              <Icon icon={IconPlus} size={14} />
              {t('ui.bots.ledger-add-btn')}
            </Button>
          </div>
        </div>

        {records.length > 0 && <div className={styles.muted}>{t('ui.bots.ledger-desc')}</div>}

        {visible.length === 0 ? (
          <EmptyState
            icon={IconTable}
            title={t('ui.bots.empty-ledger')}
            description={records.length === 0 ? t('ui.bots.ledger-desc') : undefined}
            action={
              <Button size="sm" variant="primary" onClick={() => setModalOpen(true)}>
                <Icon icon={IconPlus} size={14} />
                {t('ui.bots.ledger-add-btn')}
              </Button>
            }
          />
        ) : (
          <table className={styles.table}>
            <thead>
              <tr>
                <th>{t('ui.bots.ledger-col-id')}</th>
                <th>{t('ui.cli-monitor.status')}</th>
                <th>{t('ui.providers-schedule.task-title')}</th>
                <th>{t('ui.foundation.version')}</th>
                <th>{t('ui.foundation.action')}</th>
              </tr>
            </thead>
            <tbody>
              {visible.map((rec) => (
                <tr key={rec.entityKey}>
                  <td>
                    <code>{rec.entityKey}</code>
                  </td>
                  <td>
                    <Badge tone="neutral">{rec.status}</Badge>
                  </td>
                  <td>{rec.title}</td>
                  <td>v{rec.version ?? 1}</td>
                  <td>
                    <Button
                      size="sm"
                      variant="danger"
                      disabled={busy}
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
                    </Button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>

      <Modal
        open={modalOpen}
        onClose={() => setModalOpen(false)}
        title={t('ui.bots.ledger-modal-title')}
      >
        <form className={styles.modalStack} onSubmit={(e) => void submit(e)}>
          <FormField label={t('ui.bots.ledger-key')}>
            <Input
              size="sm"
              placeholder={t('ui.bots.ledger-key')}
              value={entityKey}
              onChange={(e) => setEntityKey(e.target.value)}
            />
          </FormField>
          <FormField label={t('ui.bots.ledger-status')}>
            <Input
              size="sm"
              placeholder={t('ui.bots.ledger-status')}
              value={status}
              onChange={(e) => setStatus(e.target.value)}
            />
          </FormField>
          <FormField label={t('ui.bots.ledger-title')}>
            <Input
              size="sm"
              placeholder={t('ui.bots.ledger-title')}
              value={title}
              onChange={(e) => setTitle(e.target.value)}
            />
          </FormField>
          <FormField label={t('ui.bots.ledger-tags')}>
            <Input
              size="sm"
              placeholder={t('ui.bots.ledger-tags')}
              value={tagsText}
              onChange={(e) => setTagsText(e.target.value)}
            />
          </FormField>
          <FormField label={t('ui.bots.ledger-data-json')}>
            <Textarea
              className={styles.monoArea}
              placeholder={t('ui.bots.ledger-data-json')}
              value={dataJson}
              onChange={(e) => setDataJson(e.target.value)}
            />
          </FormField>
          <div className={styles.modalActions}>
            <Button size="sm" variant="secondary" onClick={() => setModalOpen(false)}>
              {t('ui.foundation.cancel')}
            </Button>
            <Button
              type="submit"
              size="sm"
              variant="primary"
              disabled={busy || !entityKey.trim() || !title.trim()}
            >
              {t('ui.bots.ledger-upsert')}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
};
