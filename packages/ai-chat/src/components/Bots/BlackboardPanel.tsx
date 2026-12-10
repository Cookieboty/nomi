import { t, useLocale } from '@nomi-ai/ui';
import React, { useMemo, useState } from 'react';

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
  onUpdateBoard?: (b: Blackboard) => Promise<Blackboard | null> | void;
  onDeleteBoard: (id: string) => Promise<void> | void;
  onPutEntry: (input: {
    boardId: string;
    key: string;
    kind?: string;
    value?: unknown;
    reason?: string;
  }) => Promise<void> | void;
  onDeleteEntry?: (boardId: string, key: string) => Promise<void> | void;
  onReleaseLease: (boardId: string, key: string) => Promise<void> | void;
}> = ({
  boards,
  activeBoardId,
  entries,
  leases,
  revisions,
  onSelectBoard,
  onCreateBoard,
  onUpdateBoard,
  onDeleteBoard,
  onPutEntry,
  onDeleteEntry,
  onReleaseLease,
}) => {
  useLocale();
  const [boardName, setBoardName] = useState('');
  const [boardScope, setBoardScope] = useState('global');
  const [entryKey, setEntryKey] = useState('');
  const [entryKind, setEntryKind] = useState('finding');
  const [entryVal, setEntryVal] = useState('{"note":""}');
  const [putErr, setPutErr] = useState('');
  const [busy, setBusy] = useState(false);

  const [editBoardName, setEditBoardName] = useState('');
  const [editingBoardId, setEditingBoardId] = useState<string | null>(null);

  const leaseByKey = new Map(leases.map((l) => [l.key, l]));

  // Map previous revision values so each revision row shows prev -> new change diff.
  const prevByRevId = useMemo(() => {
    const out = new Map<string, unknown>();
    const byKey = new Map<string, BlackboardRevision[]>();
    for (const r of revisions) {
      const list = byKey.get(r.key) ?? [];
      list.push(r);
      byKey.set(r.key, list);
    }
    for (const list of byKey.values()) {
      const asc = [...list].sort((a, b) => a.newVersion - b.newVersion);
      for (let i = 1; i < asc.length; i++) {
        out.set(asc[i].id, asc[i - 1].value);
      }
    }
    return out;
  }, [revisions]);

  return (
    <>
      {putErr && (
        <div className={styles.errorBanner} role="alert">
          <span>{putErr}</span>
          <button type="button" className={styles.btn} onClick={() => setPutErr('')}>
            {t('ui.providers-schedule.close')}
          </button>
        </div>
      )}

      <div className={styles.card}>
        <div className={styles.rowBetween}>
          <strong>{t('ui.bots.bb-boards')}</strong>
          <div className={styles.row}>
            <input
              aria-label={t('ui.bots.bb-new-name')}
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
              disabled={busy}
              className={`${styles.btn} ${styles.btnPrimary}`}
              onClick={async () => {
                if (!boardName.trim()) return;
                setBusy(true);
                setPutErr('');
                try {
                  const created = await onCreateBoard({
                    name: boardName.trim(),
                    scope: boardScope,
                    acl: { readers: ['*'], writers: ['*'] },
                  });
                  setBoardName('');
                  if (created && typeof created === 'object' && created.id) {
                    onSelectBoard(created.id);
                  }
                } catch (err) {
                  setPutErr(err instanceof Error ? err.message : String(err));
                } finally {
                  setBusy(false);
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
              {b.id && b.id === activeBoardId && onUpdateBoard && editingBoardId !== b.id && (
                <button
                  type="button"
                  className={styles.btn}
                  onClick={() => {
                    setEditingBoardId(b.id ?? null);
                    setEditBoardName(b.name);
                  }}
                >
                  {t('ui.foundation.edit')}
                </button>
              )}
              {b.id && b.id === activeBoardId && onUpdateBoard && editingBoardId === b.id && (
                <div className={styles.row}>
                  <input
                    aria-label={t('ui.bots.bb-new-name')}
                    className={styles.input}
                    value={editBoardName}
                    onChange={(e) => setEditBoardName(e.target.value)}
                  />
                  <button
                    type="button"
                    disabled={busy}
                    className={styles.btn}
                    onClick={async () => {
                      if (!editBoardName.trim()) return;
                      setBusy(true);
                      setPutErr('');
                      try {
                        await onUpdateBoard({ ...b, name: editBoardName.trim() });
                        setEditingBoardId(null);
                      } catch (err) {
                        setPutErr(err instanceof Error ? err.message : String(err));
                      } finally {
                        setBusy(false);
                      }
                    }}
                  >
                    {t('ui.bots.bb-update-board')}
                  </button>
                  <button
                    type="button"
                    className={styles.btn}
                    onClick={() => setEditingBoardId(null)}
                  >
                    {t('ui.foundation.cancel')}
                  </button>
                </div>
              )}
              {b.id && b.id === activeBoardId && (
                <button
                  type="button"
                  disabled={busy}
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
                    setBusy(true);
                    setPutErr('');
                    try {
                      await onDeleteBoard(b.id);
                    } catch (err) {
                      setPutErr(err instanceof Error ? err.message : String(err));
                    } finally {
                      setBusy(false);
                    }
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
            <div className={styles.row}>
              <input
                aria-label={t('ui.bots.bb-entry-key')}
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
                disabled={busy}
                className={`${styles.btn} ${styles.btnPrimary}`}
                onClick={async () => {
                  if (!entryKey.trim()) return;
                  let parsed: unknown;
                  try {
                    parsed = JSON.parse(entryVal);
                  } catch (err) {
                    setPutErr(err instanceof Error ? err.message : String(err));
                    return;
                  }
                  setBusy(true);
                  setPutErr('');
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
                    setPutErr(err instanceof Error ? err.message : String(err));
                  } finally {
                    setBusy(false);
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
                                disabled={busy}
                                className={styles.btn}
                                onClick={async () => {
                                  setBusy(true);
                                  setPutErr('');
                                  try {
                                    await onReleaseLease(activeBoardId, e.key);
                                  } catch (err) {
                                    setPutErr(err instanceof Error ? err.message : String(err));
                                  } finally {
                                    setBusy(false);
                                  }
                                }}
                              >
                                {t('ui.bots.bb-release-lease')}
                              </button>
                            </div>
                          ) : (
                            '—'
                          )}
                        </td>
                        {onDeleteEntry && (
                          <td>
                            <button
                              type="button"
                              disabled={busy}
                              className={`${styles.btn} ${styles.btnDanger}`}
                              onClick={async () => {
                                setBusy(true);
                                setPutErr('');
                                try {
                                  await onDeleteEntry(activeBoardId, e.key);
                                } catch (err) {
                                  setPutErr(err instanceof Error ? err.message : String(err));
                                } finally {
                                  setBusy(false);
                                }
                              }}
                            >
                              {t('ui.bots.bb-delete-entry')}
                            </button>
                          </td>
                        )}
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
                    <th>{t('ui.bots.col-key')}</th>
                    <th>{t('ui.session-workspace.changed')}</th>
                    <th>{t('ui.models.value')}</th>
                    <th>{t('ui.bots.col-author')}</th>
                    <th>{t('ui.bots.col-reason')}</th>
                  </tr>
                </thead>
                <tbody>
                  {revisions.map((r) => {
                    const prevVal = prevByRevId.get(r.id);
                    return (
                      <tr key={r.id}>
                        <td>{r.key}</td>
                        <td>
                          v{r.prevVersion} → v{r.newVersion}
                        </td>
                        <td>
                          <pre className={styles.pre}>
                            {prevVal !== undefined
                              ? `- ${JSON.stringify(prevVal)}\n+ ${JSON.stringify(r.value, null, 2)}`
                              : JSON.stringify(r.value ?? null, null, 2)}
                          </pre>
                        </td>
                        <td>
                          {r.authorType}:{r.authorId}
                        </td>
                        <td>{r.reason || '—'}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </div>
        </>
      )}
    </>
  );
};
