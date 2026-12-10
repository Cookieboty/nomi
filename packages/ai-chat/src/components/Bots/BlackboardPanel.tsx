import { t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type {
  Blackboard,
  BlackboardEntry,
  BlackboardLease,
  BlackboardRevision,
} from './DagEditor/types';

export const BlackboardPanel: React.FC<{
  boards: Blackboard[];
  activeBoardId: string;
  entries: BlackboardEntry[];
  leases: BlackboardLease[];
  revisions: BlackboardRevision[];
  onSelectBoard: (boardId: string) => void;
  onCreateBoard: (b: Blackboard) => Promise<Blackboard | null> | void;
  onDeleteBoard: (id: string) => Promise<void> | void;
  onPutEntry: (input: {
    boardId: string;
    key: string;
    kind?: string;
    value?: unknown;
    reason?: string;
  }) => Promise<void> | void;
  onReleaseLease: (boardId: string, key: string) => Promise<void> | void;
}> = ({
  boards,
  activeBoardId,
  entries,
  leases,
  revisions,
  onSelectBoard,
  onCreateBoard,
  onDeleteBoard,
  onPutEntry,
  onReleaseLease,
}) => {
  const [boardName, setBoardName] = useState('');
  const [boardScope, setBoardScope] = useState('global');
  const [entryKey, setEntryKey] = useState('');
  const [entryKind, setEntryKind] = useState('finding');
  const [entryVal, setEntryVal] = useState('{"note":""}');
  const [putErr, setPutErr] = useState('');

  const leaseByKey = new Map(leases.map((l) => [l.key, l]));

  return (
    <>
      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.bb-boards')}</strong>
          <div className={styles.row}>
            <input
              className={styles.input}
              placeholder={t('ui.bots.bb-new-name')}
              value={boardName}
              onChange={(e) => setBoardName(e.target.value)}
            />
            <select
              aria-label={t('ui.bots.bb-scope')}
              className={styles.select}
              value={boardScope}
              onChange={(e) => setBoardScope(e.target.value)}
            >
              <option value="global">global</option>
              <option value="team:default">team:default</option>
            </select>
            <button
              type="button"
              className={`${styles.btn} ${styles.btnPrimary}`}
              onClick={async () => {
                if (!boardName.trim()) return;
                const created = await onCreateBoard({
                  name: boardName.trim(),
                  scope: boardScope,
                  acl: { readers: ['*'], writers: ['*'] },
                });
                setBoardName('');
                if (created && typeof created === 'object' && created.id) {
                  onSelectBoard(created.id);
                }
              }}
            >
              {t('ui.bots.bb-create')}
            </button>
          </div>
        </div>

        <div className={styles.row}>
          {boards.map((b) => (
            <div key={b.id || b.name} className={styles.row}>
              <button
                type="button"
                className={`${styles.btn} ${b.id === activeBoardId ? styles.btnPrimary : ''}`}
                onClick={() => b.id && onSelectBoard(b.id)}
              >
                {b.name} ({b.scope})
              </button>
              {b.id && b.id === activeBoardId && (
                <button
                  type="button"
                  className={`${styles.btn} ${styles.btnDanger}`}
                  onClick={async () => {
                    if (!b.id) return;
                    if (
                      !(await confirmDialog({
                        message: t('ui.bots.confirm-delete-board', b.name),
                        danger: true,
                      }))
                    ) {
                      return;
                    }
                    await onDeleteBoard(b.id);
                  }}
                >
                  {t('ui.bots.delete-action')}
                </button>
              )}
            </div>
          ))}
        </div>
      </div>

      {activeBoardId && (
        <>
          <div className={styles.card}>
            <strong>{t('ui.bots.bb-manual-put')}</strong>
            {putErr && <div className={styles.muted}>{putErr}</div>}
            <div className={styles.row}>
              <input
                className={styles.input}
                placeholder={t('ui.bots.bb-entry-key')}
                value={entryKey}
                onChange={(e) => setEntryKey(e.target.value)}
              />
              <select
                aria-label={t('ui.bots.bb-entry-kind')}
                className={styles.select}
                value={entryKind}
                onChange={(e) => setEntryKind(e.target.value)}
              >
                <option value="state">state</option>
                <option value="finding">finding</option>
                <option value="artifact">artifact</option>
                <option value="proposal">proposal</option>
              </select>
            </div>
            <textarea
              aria-label={t('ui.bots.bb-entry-value')}
              className={styles.textarea}
              value={entryVal}
              onChange={(e) => setEntryVal(e.target.value)}
            />
            <div>
              <button
                type="button"
                className={`${styles.btn} ${styles.btnPrimary}`}
                onClick={() => {
                  if (!entryKey.trim()) return;
                  try {
                    const parsed = JSON.parse(entryVal);
                    setPutErr('');
                    void onPutEntry({
                      boardId: activeBoardId,
                      key: entryKey.trim(),
                      kind: entryKind,
                      value: parsed,
                      reason: 'human_edit',
                    });
                    setEntryKey('');
                  } catch (err) {
                    setPutErr(err instanceof Error ? err.message : String(err));
                  }
                }}
              >
                {t('ui.bots.bb-write-entry')}
              </button>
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
                    <th>Key</th>
                    <th>Kind</th>
                    <th>Value</th>
                    <th>Ver / Hop</th>
                    <th>Lease</th>
                  </tr>
                </thead>
                <tbody>
                  {entries.map((e) => {
                    const lease = leaseByKey.get(e.key);
                    return (
                      <tr key={e.key}>
                        <td>
                          {e.key}{' '}
                          {e.tainted && (
                            <span className={styles.taintedTag}>{t('ui.bots.tainted-source')}</span>
                          )}
                        </td>
                        <td>{e.kind}</td>
                        <td>
                          <pre className={styles.pre}>{JSON.stringify(e.value, null, 2)}</pre>
                        </td>
                        <td>
                          v{e.version} · hop {e.hopCount}
                        </td>
                        <td>
                          {lease ? (
                            <div className={styles.row}>
                              <span className={styles.badgeNeutral}>{lease.botId}</span>
                              <button
                                type="button"
                                className={styles.btn}
                                onClick={() => void onReleaseLease(activeBoardId, e.key)}
                              >
                                {t('ui.bots.bb-release-lease')}
                              </button>
                            </div>
                          ) : (
                            '—'
                          )}
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </div>

          <div className={styles.card}>
            <strong>{t('ui.bots.bb-revisions')}</strong>
            {revisions.length === 0 ? (
              <div className={styles.muted}>{t('ui.bots.empty-bb-revisions')}</div>
            ) : (
              <table className={styles.table}>
                <thead>
                  <tr>
                    <th>Key</th>
                    <th>Change</th>
                    <th>Author</th>
                    <th>Reason</th>
                  </tr>
                </thead>
                <tbody>
                  {revisions.map((r) => (
                    <tr key={r.id}>
                      <td>{r.key}</td>
                      <td>
                        v{r.prevVersion} → v{r.newVersion}
                      </td>
                      <td>
                        {r.authorType}:{r.authorId}
                      </td>
                      <td>{r.reason || '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        </>
      )}
    </>
  );
};
