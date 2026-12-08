import { Button, t } from '@nomi-ai/ui';
import { useCallback, useEffect, useState } from 'react';

import { api, hasTransport } from '../../services/api';
import { CONVERSATIONS_CHANGED_EVENT } from '../../services/conversationStore';

import styles from './ConversationCleanupNotice.module.css';

export function ConversationCleanupNotice() {
  const [tasks, setTasks] = useState<
    Array<{ id: string; removed: number; retainedShared: number }>
  >([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const refresh = useCallback(() => {
    if (hasTransport())
      void api.conversations
        .deletionTasks()
        .then(setTasks)
        .catch(() => {});
  }, []);
  useEffect(() => {
    refresh();
    const off = hasTransport() ? api.on('conversations.changed', refresh) : () => {};
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, refresh);
    return () => {
      off();
      window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, refresh);
    };
  }, [refresh]);
  if (!tasks.length) return null;
  return (
    <div className={styles.notice} role="status" data-testid="conversation-cleanup-pending">
      <span>{t('ui.attachments.cleanup-pending', tasks.length)}</span>
      {error && <span>{error}</span>}
      <Button
        size="sm"
        disabled={busy}
        onClick={async () => {
          setBusy(true);
          setError('');
          try {
            for (const task of tasks) await api.conversations.delete({ id: task.id });
          } catch (reason) {
            setError(reason instanceof Error ? reason.message : String(reason));
          } finally {
            setBusy(false);
            refresh();
          }
        }}
      >
        {t('ui.attachments.retry-cleanup')}
      </Button>
    </div>
  );
}
