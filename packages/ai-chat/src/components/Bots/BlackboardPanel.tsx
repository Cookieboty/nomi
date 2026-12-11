import { Badge, Button, EmptyState, Icon, IconButton, Tabs, t, useLocale } from '@nomi-ai/ui';
import { IconChalkboard, IconPlus } from '@tabler/icons-react';
import React, { useMemo, useState } from 'react';

import { BlackboardEntriesCard, BlackboardWriteModal } from './BlackboardEntriesCard';
import { BlackboardCreateModal, BlackboardHeaderCard } from './BlackboardHeaderCard';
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
  const [createOpen, setCreateOpen] = useState(false);
  const [writeOpen, setWriteOpen] = useState(false);
  const [subTab, setSubTab] = useState<'entries' | 'revisions'>('entries');

  const activeBoard = useMemo(
    () => boards.find((b) => b.id === activeBoardId) ?? boards[0] ?? null,
    [boards, activeBoardId],
  );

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

      {boards.length === 0 ? (
        <EmptyState
          icon={IconChalkboard}
          title={t('ui.bots.bb-empty-title')}
          description={t('ui.bots.bb-empty-desc')}
          action={
            <Button size="sm" variant="primary" onClick={() => setCreateOpen(true)}>
              <Icon icon={IconPlus} size={14} />
              {t('ui.bots.bb-create')}
            </Button>
          }
        />
      ) : (
        <div className={styles.splitLayout}>
          <div className={styles.splitSidebar}>
            <div className={styles.rowBetween}>
              <strong>{t('ui.bots.bb-boards')}</strong>
              <IconButton
                size="sm"
                variant="secondary"
                label={t('ui.bots.bb-create')}
                icon={<Icon icon={IconPlus} size={14} />}
                onClick={() => setCreateOpen(true)}
              />
            </div>
            <div className={styles.splitList}>
              {boards.map((b) => {
                const isActive = b.id === (activeBoard?.id ?? activeBoardId);
                return (
                  <button
                    key={b.id || b.name}
                    type="button"
                    className={`${styles.splitItem} ${isActive ? styles.splitItemActive : ''}`}
                    onClick={() => b.id && onSelectBoard(b.id)}
                  >
                    <span>{b.name}</span>
                    <Badge tone="neutral">{b.scope}</Badge>
                  </button>
                );
              })}
            </div>
          </div>

          {activeBoard && (
            <div className={styles.splitMain}>
              <BlackboardHeaderCard
                board={activeBoard}
                busy={busy}
                setBusy={setBusy}
                onUpdateBoard={onUpdateBoard}
                onDeleteBoard={onDeleteBoard}
                onOpenWriteEntry={() => setWriteOpen(true)}
                onError={setPutErr}
              />

              <div className={styles.card}>
                <Tabs
                  variant="underline"
                  aria-label={t('ui.bots.bb-boards')}
                  value={subTab}
                  onChange={(v) => setSubTab(v as 'entries' | 'revisions')}
                  items={[
                    {
                      value: 'entries',
                      label: `${t('ui.bots.bb-tab-entries')} (${entries.length})`,
                    },
                    {
                      value: 'revisions',
                      label: `${t('ui.bots.bb-tab-revisions')} (${revisions.length})`,
                    },
                  ]}
                />

                {subTab === 'entries' ? (
                  <BlackboardEntriesCard
                    activeBoardId={activeBoard.id ?? activeBoardId}
                    entries={entries}
                    leases={leases}
                    busy={busy}
                    setBusy={setBusy}
                    onDeleteEntry={onDeleteEntry}
                    onReleaseLease={onReleaseLease}
                    onError={setPutErr}
                  />
                ) : revisions.length === 0 ? (
                  <EmptyState icon={IconChalkboard} title={t('ui.bots.empty-bb-revisions')} />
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
            </div>
          )}
        </div>
      )}

      <BlackboardCreateModal
        open={createOpen}
        busy={busy}
        onClose={() => setCreateOpen(false)}
        onCreateBoard={onCreateBoard}
        onSelectBoard={onSelectBoard}
        setBusy={setBusy}
        onError={setPutErr}
      />

      {activeBoard?.id && (
        <BlackboardWriteModal
          open={writeOpen}
          activeBoardId={activeBoard.id}
          busy={busy}
          setBusy={setBusy}
          onClose={() => setWriteOpen(false)}
          onPutEntry={onPutEntry}
          onError={setPutErr}
        />
      )}
    </>
  );
};
