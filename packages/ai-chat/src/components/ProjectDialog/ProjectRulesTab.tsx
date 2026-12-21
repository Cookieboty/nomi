import { Badge, Button, Textarea, t } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useState } from 'react';

import { projectRulesClient, type ProjectRuleFile } from '../../services/projects';
import { confirmDialog } from '../ConfirmDialog';

import styles from './ProjectRulesTab.module.css';

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));

export interface ProjectRulesTabProps {
  projectId: string;
  onDirtyChange?: (dirty: boolean) => void;
}

export const ProjectRulesTab: React.FC<ProjectRulesTabProps> = ({ projectId, onDirtyChange }) => {
  const [files, setFiles] = useState<ProjectRuleFile[]>([]);
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [savedContent, setSavedContent] = useState('');
  const [draft, setDraft] = useState('');
  const [exists, setExists] = useState(false);
  const [loadingList, setLoadingList] = useState(true);
  const [loadingFile, setLoadingFile] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const dirty = selectedPath !== null && draft !== savedContent;

  useEffect(() => {
    onDirtyChange?.(dirty);
    return () => onDirtyChange?.(false);
  }, [dirty, onDirtyChange]);

  const loadFile = useCallback(
    async (relPath: string) => {
      setLoadingFile(true);
      setError('');
      try {
        const res = await projectRulesClient.read(projectId, relPath);
        setSelectedPath(res.path);
        setExists(res.exists);
        setSavedContent(res.content);
        setDraft(res.content);
      } catch (e) {
        setError(errText(e));
      } finally {
        setLoadingFile(false);
      }
    },
    [projectId],
  );

  const loadList = useCallback(
    async (preferredPath?: string) => {
      setLoadingList(true);
      setError('');
      try {
        const list = await projectRulesClient.list(projectId);
        setFiles(list);
        const target =
          (preferredPath && list.find((f) => f.path === preferredPath)?.path) ??
          list.find((f) => f.exists)?.path ??
          list[0]?.path ??
          null;
        if (target) await loadFile(target);
      } catch (e) {
        setError(errText(e));
      } finally {
        setLoadingList(false);
      }
    },
    [loadFile, projectId],
  );

  useEffect(() => {
    queueMicrotask(() => void loadList());
  }, [loadList]);

  const selectFile = async (relPath: string) => {
    if (relPath === selectedPath || saving) return;
    if (dirty) {
      const ok = await confirmDialog({
        message: t('ui.cli-monitor.project-unsaved-confirm'),
        danger: true,
      });
      if (!ok) return;
    }
    await loadFile(relPath);
  };

  const save = async () => {
    if (!selectedPath || saving) return;
    setSaving(true);
    setError('');
    try {
      await projectRulesClient.write(projectId, selectedPath, draft);
      setSavedContent(draft);
      setExists(true);
      const list = await projectRulesClient.list(projectId);
      setFiles(list);
    } catch (e) {
      setError(errText(e));
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    if (!selectedPath || !exists || saving) return;
    const ok = await confirmDialog({
      message: t('ui.cli-monitor.project-rules-delete-confirm', selectedPath),
      confirmLabel: t('ui.foundation.delete'),
      danger: true,
    });
    if (!ok) return;
    setSaving(true);
    setError('');
    try {
      await projectRulesClient.delete(projectId, selectedPath);
      setExists(false);
      setSavedContent('');
      setDraft('');
      const list = await projectRulesClient.list(projectId);
      setFiles(list);
    } catch (e) {
      setError(errText(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className={styles.wrap} data-testid="project-rules-tab">
      <p className={styles.hint}>{t('ui.cli-monitor.project-rules-hint')}</p>
      <div className={styles.layout}>
        <div
          className={styles.sidebar}
          role="listbox"
          aria-label={t('ui.cli-monitor.project-tab-rules')}
        >
          {loadingList && files.length === 0 ? (
            <div className={styles.loading}>{t('ui.mascot-theme.loading')}</div>
          ) : (
            files.map((f) => {
              const active = f.path === selectedPath;
              return (
                <button
                  key={f.path}
                  type="button"
                  role="option"
                  aria-selected={active}
                  className={styles.fileBtn}
                  data-active={active || undefined}
                  data-exists={f.exists || undefined}
                  data-testid={`project-rule-item-${f.path}`}
                  onClick={() => void selectFile(f.path)}
                >
                  <span className={styles.fileDot} aria-hidden />
                  <span className={styles.filePath}>{f.path}</span>
                </button>
              );
            })
          )}
        </div>
        <div className={styles.editor}>
          {selectedPath && (
            <>
              <div className={styles.editorHead}>
                <code className={styles.pathCode}>{selectedPath}</code>
                <Badge tone={exists ? 'success' : 'neutral'}>
                  {exists
                    ? t('ui.cli-monitor.project-rules-created')
                    : t('ui.cli-monitor.project-rules-not-created')}
                </Badge>
                <span className={styles.spacer} />
                {exists && (
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={saving || loadingFile}
                    onClick={() => void remove()}
                    data-testid="project-rule-delete"
                  >
                    {t('ui.foundation.delete')}
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="primary"
                  disabled={saving || loadingFile || (!dirty && exists)}
                  onClick={() => void save()}
                  data-testid="project-rule-save"
                >
                  {t('ui.foundation.save')}
                </Button>
              </div>
              <Textarea
                rows={12}
                value={draft}
                disabled={loadingFile || saving}
                placeholder={t('ui.cli-monitor.project-rules-placeholder')}
                aria-label={selectedPath}
                className={styles.textarea}
                data-testid="project-rule-editor"
                onChange={(e) => setDraft(e.target.value)}
                onKeyDown={(e) => {
                  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
                    e.preventDefault();
                    void save();
                  }
                }}
              />
              <span className={styles.shortcut}>{t('ui.foundation.ctrl-s-to-save')}</span>
            </>
          )}
        </div>
      </div>
      {error && (
        <p className={styles.error} role="alert" data-testid="project-rule-error">
          {error}
        </p>
      )}
    </div>
  );
};
