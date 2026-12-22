import { Badge, Button, EmptyState, Icon, Input, Select, Textarea, t } from '@nomi-ai/ui';
import { IconPlus as Plus, IconSparkles as Sparkles } from '@tabler/icons-react';
import React, { useCallback, useEffect, useState } from 'react';

import {
  projectSkillsClient,
  type ProjectSkillInfo,
  type ProjectSkillScopeDir,
} from '../../services/projects';
import { confirmDialog } from '../ConfirmDialog';

import styles from './ProjectSkillsTab.module.css';

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));

const SCOPE_OPTIONS: readonly { value: ProjectSkillScopeDir; label: string }[] = [
  { value: '.agents/skills', label: '.agents/skills' },
  { value: '.claude/skills', label: '.claude/skills' },
  { value: '.grok/skills', label: '.grok/skills' },
];

interface SkillDraft {
  originalName?: string;
  scopeDir: ProjectSkillScopeDir;
  name: string;
  description: string;
  version: string;
  body: string;
  files: string[];
}

export interface ProjectSkillsTabProps {
  projectId: string;
  onDirtyChange?: (dirty: boolean) => void;
}

export const ProjectSkillsTab: React.FC<ProjectSkillsTabProps> = ({ projectId, onDirtyChange }) => {
  const [skills, setSkills] = useState<ProjectSkillInfo[]>([]);
  const [draft, setDraft] = useState<SkillDraft | null>(null);
  const [snapshot, setSnapshot] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');

  const serialize = (d: SkillDraft | null) =>
    d ? JSON.stringify([d.scopeDir, d.name, d.description, d.version, d.body]) : '';

  const dirty = draft !== null && serialize(draft) !== snapshot;

  useEffect(() => {
    onDirtyChange?.(dirty);
    return () => onDirtyChange?.(false);
  }, [dirty, onDirtyChange]);

  const openSkill = useCallback(
    async (scopeDir: ProjectSkillScopeDir, name: string) => {
      setError('');
      try {
        const doc = await projectSkillsClient.read(projectId, scopeDir, name);
        const next: SkillDraft = {
          originalName: name,
          scopeDir: doc.scopeDir,
          name: doc.meta.name,
          description: doc.meta.description,
          version: doc.meta.version ?? '',
          body: doc.body,
          files: doc.files,
        };
        setDraft(next);
        setSnapshot(serialize(next));
      } catch (e) {
        setError(errText(e));
      }
    },
    [projectId],
  );

  const loadList = useCallback(
    async (select?: { scopeDir: ProjectSkillScopeDir; name: string }) => {
      setLoading(true);
      setError('');
      try {
        const list = await projectSkillsClient.list(projectId);
        setSkills(list);
        if (select) {
          await openSkill(select.scopeDir, select.name);
        } else if (list[0]) {
          await openSkill(list[0].scopeDir, list[0].name);
        } else {
          setDraft(null);
          setSnapshot('');
        }
      } catch (e) {
        setError(errText(e));
      } finally {
        setLoading(false);
      }
    },
    [openSkill, projectId],
  );

  useEffect(() => {
    queueMicrotask(() => void loadList());
  }, [loadList]);

  const confirmDiscardIfDirty = async () => {
    return confirmDialog({
      message: t('ui.cli-monitor.project-unsaved-confirm'),
      danger: true,
    });
  };

  const startNew = async () => {
    if (saving || (dirty && !(await confirmDiscardIfDirty()))) return;
    setError('');
    const next: SkillDraft = {
      scopeDir: '.agents/skills',
      name: '',
      description: '',
      version: '',
      body: '',
      files: [],
    };
    setDraft(next);
    setSnapshot(serialize(next));
  };

  const selectSkill = async (s: ProjectSkillInfo) => {
    if (
      saving ||
      (draft?.originalName === s.name && draft?.scopeDir === s.scopeDir) ||
      (dirty && !(await confirmDiscardIfDirty()))
    ) {
      return;
    }
    await openSkill(s.scopeDir, s.name);
  };

  const save = async () => {
    if (!draft || saving) return;
    setSaving(true);
    setError('');
    try {
      const res = await projectSkillsClient.save({
        projectId,
        scopeDir: draft.scopeDir,
        meta: {
          name: draft.name.trim(),
          description: draft.description.trim(),
          version: draft.version.trim() || undefined,
        },
        body: draft.body,
        originalName: draft.originalName,
      });
      await loadList({ scopeDir: res.scopeDir, name: res.meta.name });
    } catch (e) {
      setError(errText(e));
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    if (!draft?.originalName || saving) return;
    const ok = await confirmDialog({
      message: t('ui.cli-monitor.project-skills-delete-confirm', draft.originalName),
      confirmLabel: t('ui.foundation.delete'),
      danger: true,
    });
    if (!ok) return;
    setSaving(true);
    setError('');
    try {
      await projectSkillsClient.delete(projectId, draft.scopeDir, draft.originalName);
      await loadList();
    } catch (e) {
      setError(errText(e));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className={styles.wrap} data-testid="project-skills-tab">
      <div className={styles.toolbar}>
        <p className={styles.hint}>{t('ui.cli-monitor.project-skills-hint')}</p>
        <Button
          size="sm"
          variant="primary"
          disabled={saving}
          onClick={() => void startNew()}
          data-testid="project-skill-new"
        >
          <Icon icon={Plus} size={14} />
          {t('ui.foundation.new-skill')}
        </Button>
      </div>
      <div className={styles.layout}>
        <div className={styles.sidebar} role="listbox" aria-label={t('ui.foundation.skills-label')}>
          {loading && skills.length === 0 ? (
            <div className={styles.loading}>{t('ui.mascot-theme.loading')}</div>
          ) : skills.length === 0 ? (
            <div className={styles.loading}>{t('ui.cli-monitor.project-skills-empty')}</div>
          ) : (
            skills.map((s) => {
              const active = draft?.originalName === s.name && draft?.scopeDir === s.scopeDir;
              return (
                <button
                  key={`${s.scopeDir}/${s.name}`}
                  type="button"
                  role="option"
                  aria-selected={active}
                  className={styles.skillBtn}
                  data-active={active || undefined}
                  data-testid={`project-skill-item-${s.name}`}
                  onClick={() => void selectSkill(s)}
                >
                  <span className={styles.skillName}>{s.name}</span>
                  <Badge tone="neutral">{s.scopeDir}</Badge>
                </button>
              );
            })
          )}
        </div>
        <div className={styles.editor}>
          {!draft ? (
            <EmptyState
              icon={Sparkles}
              title={t('ui.cli-monitor.project-skills-empty')}
              description={t('ui.cli-monitor.project-skills-select-or-new')}
            />
          ) : (
            <div
              className={styles.form}
              onKeyDown={(e) => {
                if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
                  e.preventDefault();
                  void save();
                }
              }}
            >
              <div className={styles.row}>
                <label className={styles.field}>
                  {t('ui.mascot-theme.folder')}
                  <Select
                    size="sm"
                    value={draft.scopeDir}
                    disabled={!!draft.originalName || saving}
                    options={[...SCOPE_OPTIONS]}
                    data-testid="project-skill-scope"
                    onChange={(e) =>
                      setDraft({ ...draft, scopeDir: e.target.value as ProjectSkillScopeDir })
                    }
                  />
                </label>
                <label className={styles.field}>
                  {t('ui.foundation.name-lowercase-letters-digits-hyphens')}
                  <Input
                    value={draft.name}
                    disabled={saving}
                    placeholder="travel-planner"
                    data-testid="project-skill-name"
                    onChange={(e) => setDraft({ ...draft, name: e.target.value })}
                  />
                </label>
              </div>
              <label className={styles.field}>
                {t('ui.foundation.when-to-use-description')}
                <Input
                  value={draft.description}
                  disabled={saving}
                  placeholder={t('ui.foundation.use-when-the-user-wants-to-plan-a')}
                  data-testid="project-skill-desc"
                  onChange={(e) => setDraft({ ...draft, description: e.target.value })}
                />
              </label>
              <label className={styles.field}>
                {t('ui.foundation.instructions-markdown-steps-for-the-assistant')}
                <Textarea
                  rows={9}
                  value={draft.body}
                  disabled={saving}
                  className={styles.textarea}
                  data-testid="project-skill-body"
                  onChange={(e) => setDraft({ ...draft, body: e.target.value })}
                />
              </label>
              <div className={styles.actions}>
                <span className={styles.shortcut}>{t('ui.foundation.ctrl-s-to-save')}</span>
                <span className={styles.spacer} />
                {draft.originalName && (
                  <Button
                    size="sm"
                    variant="danger"
                    disabled={saving}
                    onClick={() => void remove()}
                    data-testid="project-skill-delete"
                  >
                    {t('ui.foundation.delete')}
                  </Button>
                )}
                <Button
                  size="sm"
                  variant="primary"
                  disabled={saving || !draft.name.trim()}
                  onClick={() => void save()}
                  data-testid="project-skill-save"
                >
                  {t('ui.foundation.save')}
                </Button>
              </div>
            </div>
          )}
        </div>
      </div>
      {error && (
        <p className={styles.error} role="alert" data-testid="project-skill-error">
          {error}
        </p>
      )}
    </div>
  );
};
