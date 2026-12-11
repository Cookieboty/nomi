import { Badge, Button, FormField, Icon, Input, Modal, Select, t } from '@nomi-ai/ui';
import { IconCheck, IconEdit, IconTrash, IconX } from '@tabler/icons-react';
import React, { useState } from 'react';

import { confirmDialog } from '../ConfirmDialog';

import styles from './Bots.module.css';
import type { Blackboard } from './DagEditor/types';

interface BlackboardHeaderCardProps {
  board: Blackboard;
  busy: boolean;
  setBusy: (v: boolean) => void;
  onUpdateBoard?: (b: Blackboard) => Promise<Blackboard | null> | void;
  onDeleteBoard: (id: string) => Promise<void> | void;
  onOpenWriteEntry: () => void;
  onError: (msg: string) => void;
}

export const BlackboardHeaderCard: React.FC<BlackboardHeaderCardProps> = ({
  board,
  busy,
  setBusy,
  onUpdateBoard,
  onDeleteBoard,
  onOpenWriteEntry,
  onError,
}) => {
  const [editing, setEditing] = useState(false);
  const [editName, setEditName] = useState(board.name);

  return (
    <div className={styles.card}>
      <div className={styles.rowBetween}>
        {editing && onUpdateBoard ? (
          <div className={styles.row}>
            <Input
              size="sm"
              aria-label={t('ui.bots.bb-new-name')}
              value={editName}
              onChange={(e) => setEditName(e.target.value)}
            />
            <Button
              size="sm"
              variant="primary"
              disabled={busy}
              onClick={async () => {
                if (!editName.trim()) return;
                setBusy(true);
                onError('');
                try {
                  await onUpdateBoard({ ...board, name: editName.trim() });
                  setEditing(false);
                } catch (err) {
                  onError(err instanceof Error ? err.message : String(err));
                } finally {
                  setBusy(false);
                }
              }}
            >
              <Icon icon={IconCheck} size={14} />
              {t('ui.bots.bb-update-board')}
            </Button>
            <Button size="sm" variant="ghost" onClick={() => setEditing(false)}>
              <Icon icon={IconX} size={14} />
              {t('ui.foundation.cancel')}
            </Button>
          </div>
        ) : (
          <div className={styles.row}>
            <strong>{board.name}</strong>
            <Badge tone="neutral">{board.scope}</Badge>
          </div>
        )}

        <div className={styles.row}>
          {!editing && onUpdateBoard && board.id && (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                setEditName(board.name);
                setEditing(true);
              }}
            >
              <Icon icon={IconEdit} size={14} />
              {t('ui.foundation.edit')}
            </Button>
          )}
          {board.id && (
            <Button
              size="sm"
              variant="ghost"
              disabled={busy}
              onClick={async () => {
                if (!board.id) return;
                if (
                  !(await confirmDialog({
                    message: t('ui.bots.confirm-delete-board', board.name),
                    danger: true,
                  }))
                ) {
                  return;
                }
                setBusy(true);
                onError('');
                try {
                  await onDeleteBoard(board.id);
                } catch (err) {
                  onError(err instanceof Error ? err.message : String(err));
                } finally {
                  setBusy(false);
                }
              }}
            >
              <Icon icon={IconTrash} size={14} />
              {t('ui.bots.delete-action')}
            </Button>
          )}
          <Button size="sm" variant="primary" onClick={onOpenWriteEntry}>
            {t('ui.bots.bb-write-entry')}
          </Button>
        </div>
      </div>
    </div>
  );
};

export const BlackboardCreateModal: React.FC<{
  open: boolean;
  busy: boolean;
  onClose: () => void;
  onCreateBoard: (b: Blackboard) => Promise<Blackboard | null> | void;
  onSelectBoard: (boardId: string) => void;
  setBusy: (v: boolean) => void;
  onError: (msg: string) => void;
}> = ({ open, busy, onClose, onCreateBoard, onSelectBoard, setBusy, onError }) => {
  const [boardName, setBoardName] = useState('');
  const [boardScope, setBoardScope] = useState('global');

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!boardName.trim() || busy) return;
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
      onClose();
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal open={open} onClose={onClose} title={t('ui.bots.bb-create-modal-title')}>
      <form className={styles.modalStack} onSubmit={(e) => void submit(e)}>
        <FormField label={t('ui.bots.bb-new-name')}>
          <Input
            size="sm"
            placeholder={t('ui.bots.bb-new-name')}
            value={boardName}
            onChange={(e) => setBoardName(e.target.value)}
          />
        </FormField>
        <FormField label={t('ui.bots.bb-scope')}>
          <Select
            size="sm"
            value={boardScope}
            onChange={(e) => setBoardScope(e.target.value)}
            options={[
              { value: 'global', label: t('ui.bots.bb-scope-global') },
              { value: 'team:default', label: t('ui.bots.bb-scope-team-default') },
            ]}
          />
        </FormField>
        <div className={styles.modalActions}>
          <Button size="sm" variant="secondary" onClick={onClose}>
            {t('ui.foundation.cancel')}
          </Button>
          <Button type="submit" size="sm" variant="primary" disabled={busy || !boardName.trim()}>
            {t('ui.bots.bb-create')}
          </Button>
        </div>
      </form>
    </Modal>
  );
};
