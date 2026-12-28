import { Button, Icon, Input, t } from '@nomi-ai/ui';
import { IconArrowUp as ArrowUp, IconFolder as Folder, IconX as X } from '@tabler/icons-react';
import React, { useCallback, useEffect, useRef, useState } from 'react';

import {
  projectsClient,
  type ProjectSshDirEntry,
  type ProjectSshInput,
} from '../../services/projects';

import styles from './index.module.css';

export interface SshFolderBrowserProps {
  projectId?: string;
  ssh: ProjectSshInput;
  initialPath?: string;
  onSelect: (remotePath: string) => void;
  onClose: () => void;
}

export const SshFolderBrowser: React.FC<SshFolderBrowserProps> = ({
  projectId,
  ssh,
  initialPath,
  onSelect,
  onClose,
}) => {
  const startPath = initialPath || '~';
  const [pathInput, setPathInput] = useState(startPath);
  const [currentPath, setCurrentPath] = useState('');
  const [parentPath, setParentPath] = useState<string | undefined>();
  const [entries, setEntries] = useState<ProjectSshDirEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const reqRef = useRef(0);

  const load = useCallback(
    async (target: string, quietStart = false) => {
      const seq = ++reqRef.current;
      if (!quietStart) {
        setLoading(true);
        setError('');
      }
      try {
        const res = await projectsClient.sshListDir({ projectId, ssh, path: target });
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
    [projectId, ssh],
  );

  useEffect(() => {
    const seq = ++reqRef.current;
    let alive = true;
    void projectsClient
      .sshListDir({ projectId, ssh, path: startPath })
      .then((res) => {
        if (!alive || seq !== reqRef.current) return;
        if (!res.ok) {
          setError(res.error || 'Failed to read remote directory');
          return;
        }
        setCurrentPath(res.path);
        setPathInput(res.path);
        setParentPath(res.parent);
        setEntries((res.entries ?? []).filter((e) => e.isDir));
      })
      .catch((e) => {
        if (!alive || seq !== reqRef.current) return;
        setError(e instanceof Error ? e.message : String(e));
      })
      .finally(() => {
        if (alive && seq === reqRef.current) setLoading(false);
      });
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  return (
    <div className={styles.browserPanel} data-testid="project-ssh-browser">
      <div className={styles.browserHead}>
        <span className={styles.browserTitle}>{t('ui.cli-monitor.project-ssh-browse-title')}</span>
        <button
          type="button"
          className={styles.rowBtn}
          aria-label={t('ui.foundation.cancel')}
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
          aria-label={t('ui.cli-monitor.project-ssh-browse-up')}
          onClick={() => parentPath && void load(parentPath)}
          data-testid="project-ssh-browser-up"
        >
          <Icon icon={ArrowUp} size={14} />
        </button>
        <Input
          size="sm"
          value={pathInput}
          aria-label={t('ui.cli-monitor.project-ssh-path-placeholder')}
          onChange={(e) => setPathInput(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              void load(pathInput);
            }
          }}
          data-testid="project-ssh-browser-path"
        />
        <Button
          variant="ghost"
          size="sm"
          disabled={loading}
          onClick={() => void load(pathInput)}
          data-testid="project-ssh-browser-go"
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
          <div className={styles.browserStatus}>{t('ui.cli-monitor.project-ssh-browse-empty')}</div>
        ) : (
          entries.map((entry) => (
            <button
              key={entry.path}
              type="button"
              className={styles.browserItem}
              onClick={() => void load(entry.path)}
              data-testid="project-ssh-browser-entry"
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
          data-testid="project-ssh-browser-select"
        >
          {t('ui.cli-monitor.project-ssh-browse-select')}
        </Button>
      </div>
    </div>
  );
};
