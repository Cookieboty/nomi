import { Button, Icon, Input, t } from '@nomi-ai/ui';
import { IconArrowUp as ArrowUp, IconFolder as Folder, IconX as X } from '@tabler/icons-react';
import React, { useCallback, useEffect, useRef, useState } from 'react';

import { remotePeersClient, type RemoteDirEntry } from '../../services/remotePeersClient';

import styles from './index.module.css';

export interface RemoteHostFolderBrowserProps {
  peerId?: string;
  initialPath?: string;
  onSelect: (remotePath: string) => void;
  onClose: () => void;
}

export const RemoteHostFolderBrowser: React.FC<RemoteHostFolderBrowserProps> = ({
  peerId,
  initialPath,
  onSelect,
  onClose,
}) => {
  const [pathInput, setPathInput] = useState(initialPath || '');
  const [currentPath, setCurrentPath] = useState('');
  const [parentPath, setParentPath] = useState<string | undefined>();
  const [entries, setEntries] = useState<RemoteDirEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const reqRef = useRef(0);

  const load = useCallback(
    async (target?: string) => {
      const seq = ++reqRef.current;
      setLoading(true);
      setError('');
      try {
        const res = await remotePeersClient.listRemoteDirs({ peerId, path: target });
        if (seq !== reqRef.current) return;
        if (!res.ok) {
          setError(res.error || 'Failed to read remote directory');
          return;
        }
        setCurrentPath(res.path);
        setPathInput(res.path);
        setParentPath(res.parent);
        setEntries((res.entries ?? []).filter((e) => e.isDir));
      } catch (e) {
        if (seq !== reqRef.current) return;
        setError(e instanceof Error ? e.message : String(e));
      } finally {
        if (seq === reqRef.current) setLoading(false);
      }
    },
    [peerId],
  );

  useEffect(() => {
    void load(initialPath);
  }, [initialPath, load]);

  return (
    <div className={styles.browserPanel} data-testid="remote-host-folder-browser">
      <div className={styles.browserHead}>
        <span className={styles.browserTitle}>{t('ui.chat-settings.remote-dir-title')}</span>
        <button
          type="button"
          className={styles.rowBtn}
          aria-label={t('ui.providers-schedule.close')}
          onClick={onClose}
        >
          <Icon icon={X} size={14} />
        </button>
      </div>
      <div className={styles.browserBar}>
        <button
          type="button"
          className={styles.rowBtn}
          disabled={!parentPath || loading}
          aria-label={t('ui.chat-settings.remote-dir-up')}
          onClick={() => parentPath && void load(parentPath)}
          data-testid="remote-host-folder-up"
        >
          <Icon icon={ArrowUp} size={14} />
        </button>
        <Input
          size="sm"
          value={pathInput}
          aria-label={t('ui.chat-settings.remote-dir-title')}
          onChange={(e) => setPathInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              void load(pathInput);
            }
          }}
          data-testid="remote-host-folder-path"
        />
        <Button
          variant="ghost"
          size="sm"
          disabled={loading}
          onClick={() => void load(pathInput)}
          data-testid="remote-host-folder-go"
        >
          {t('ui.cli-monitor.project-ssh-browse-go')}
        </Button>
      </div>
      <div className={styles.browserList}>
        {loading ? (
          <div className={styles.browserStatus}>
            {t('ui.cli-monitor.project-ssh-browse-loading')}
          </div>
        ) : error ? (
          <div className={styles.browserError} role="alert">
            {error}
          </div>
        ) : entries.length === 0 ? (
          <div className={styles.browserStatus}>{t('ui.chat-settings.remote-dir-empty')}</div>
        ) : (
          entries.map((entry) => (
            <button
              key={entry.path}
              type="button"
              className={styles.browserItem}
              onClick={() => void load(entry.path)}
              data-testid="remote-host-folder-entry"
            >
              <Icon icon={Folder} size={14} />
              <span className={styles.browserItemName}>{entry.name}</span>
            </button>
          ))
        )}
      </div>
      <div className={styles.browserFoot}>
        <span className={styles.browserCurrent} title={currentPath}>
          {currentPath || pathInput}
        </span>
        <Button
          variant="primary"
          size="sm"
          disabled={!currentPath || loading}
          onClick={() => {
            if (currentPath) onSelect(currentPath);
          }}
          data-testid="remote-host-folder-select"
        >
          {t('ui.chat-settings.remote-dir-select')}
        </Button>
      </div>
    </div>
  );
};
