import { Button, Input, Select, t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { Blackboard } from './DagEditor/types';

interface BlackboardHeaderCardProps {
  boards: Blackboard[];
  activeBoardId: string;
  busy: boolean;
  setBusy: (v: boolean) => void;
  onSelectBoard: (boardId: string) => void;
  onCreateBoard: (b: Blackboard) => Promise<Blackboard | null> | void;
  onUpdateBoard?: (b: Blackboard) => Promise<Blackboard | null> | void;
  onDeleteBoard: (id: string) => Promise<void> | void;
  onError: (msg: string) => void;
}

export const BlackboardHeaderCard: React.FC<BlackboardHeaderCardProps> = ({
  boards,
  activeBoardId,
  busy,
  setBusy,
  onSelectBoard,
  onCreateBoard,
  onUpdateBoard,
  onDeleteBoard,
  onError,
}) => {
  const [boardName, setBoardName] = useState('');
  const [boardScope, setBoardScope] = useState('global');
  const [editBoardName, setEditBoardName] = useState('');
  const [editingBoardId, setEditingBoardId] = useState<string | null>(null);

  return (
    <div className={styles.card}>
      <div className={styles.rowBetween}>
        <strong>{t('ui.bots.bb-boards')}</strong>
        <div className={styles.row}>
          <Input
            size="sm"
            aria-label={t('ui.bots.bb-new-name')}
            placeholder={t('ui.bots.bb-new-name')}
            value={boardName}
            onChange={(e) => setBoardName(e.target.value)}
          />
          <Select
            size="sm"
            aria-label={t('ui.bots.bb-scope')}
            value={boardScope}
            onChange={(e) => setBoardScope(e.target.value)}
            options={[
              { value: 'global', label: t('ui.bots.bb-scope-global') },
              { value: 'team:default', label: t('ui.bots.bb-scope-team-default') },
            ]}
          />
          <Button
            size="sm"
            variant="primary"
            disabled={busy}
            onClick={async () => {
              if (!boardName.trim()) return;
              setBusy(true);
              onError('');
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
                onError(err instanceof Error ? err.message : String(err));
              } finally {
                setBusy(false);
              }
            }}
          >
            {t('ui.bots.bb-create')}
          </Button>
        </div>
      </div>

      <div className={styles.row}>
        {boards.map((b) => (
          <div key={b.id || b.name} className={styles.row}>
            <Button
              size="sm"
              variant={b.id === activeBoardId ? 'primary' : 'secondary'}
              onClick={() => b.id && onSelectBoard(b.id)}
            >
              {b.name} ({b.scope})
            </Button>
            {b.id && b.id === activeBoardId && onUpdateBoard && editingBoardId !== b.id && (
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  setEditingBoardId(b.id ?? null);
                  setEditBoardName(b.name);
                }}
              >
                {t('ui.foundation.edit')}
              </Button>
            )}
            {b.id && b.id === activeBoardId && onUpdateBoard && editingBoardId === b.id && (
              <div className={styles.row}>
                <Input
                  size="sm"
                  aria-label={t('ui.bots.bb-new-name')}
                  value={editBoardName}
                  onChange={(e) => setEditBoardName(e.target.value)}
                />
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={busy}
                  onClick={async () => {
                    if (!editBoardName.trim()) return;
                    setBusy(true);
                    onError('');
                    try {
                      await onUpdateBoard({ ...b, name: editBoardName.trim() });
                      setEditingBoardId(null);
                    } catch (err) {
                      onError(err instanceof Error ? err.message : String(err));
                    } finally {
                      setBusy(false);
                    }
                  }}
                >
                  {t('ui.bots.bb-update-board')}
                </Button>
                <Button size="sm" variant="secondary" onClick={() => setEditingBoardId(null)}>
                  {t('ui.foundation.cancel')}
                </Button>
              </div>
            )}
            {b.id && b.id === activeBoardId && (
              <Button
                size="sm"
                variant="danger"
                disabled={busy}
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
                  onError('');
                  try {
                    await onDeleteBoard(b.id);
                  } catch (err) {
                    onError(err instanceof Error ? err.message : String(err));
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                {t('ui.bots.delete-action')}
              </Button>
            )}
          </div>
        ))}
      </div>
    </div>
  );
};
