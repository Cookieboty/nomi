import { Button, t, useLocale } from '@nomi-ai/ui';
import React, { useMemo, useState } from 'react';

import { BlackboardEntriesCard } from './BlackboardEntriesCard';
import { BlackboardHeaderCard } from './BlackboardHeaderCard';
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
  const [putErr, setPutErr] = useState('');
  const [busy, setBusy] = useState(false);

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
          <Button size="sm" variant="secondary" onClick={() => setPutErr('')}>
            {t('ui.providers-schedule.close')}
          </Button>
        </div>
      )}

      <BlackboardHeaderCard
        boards={boards}
        activeBoardId={activeBoardId}
        busy={busy}
        setBusy={setBusy}
        onSelectBoard={onSelectBoard}
        onCreateBoard={onCreateBoard}
        onUpdateBoard={onUpdateBoard}
        onDeleteBoard={onDeleteBoard}
        onError={setPutErr}
      />

      {activeBoardId && (
        <>
          <BlackboardEntriesCard
            activeBoardId={activeBoardId}
            entries={entries}
            leases={leases}
            busy={busy}
            setBusy={setBusy}
            onPutEntry={onPutEntry}
            onDeleteEntry={onDeleteEntry}
            onReleaseLease={onReleaseLease}
            onError={setPutErr}
          />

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
