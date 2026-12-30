/**
 * 创建 / 编辑项目：名称 + 源文件夹（第一个加进来的是主文件夹，可以改）。
 *
 * 主文件夹是会话的工作目录、相对路径的基准，git / worktree / AGENTS.md 以它为准；其余文件夹 Nomi 与
 * Agents 同样能读写。文件夹由内核逐个校验（过宽的根、受保护目录、彼此嵌套都会被拒），出错时显示内核给的原因。
 * 移除项目只删记录，不碰磁盘上的文件。
 */
import { Button, Icon, Modal, SegmentedControl, t, useLocale } from '@nomi-ai/ui';
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconCloud as Cloud,
  IconDeviceDesktop as Desktop,
  IconFolder as Folder,
  IconFolderOpen as FolderOpen,
  IconPlus as Plus,
  IconStar as Star,
  IconX as X,
} from '@tabler/icons-react';
import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { harnessClient } from '../../services/harnessClient';
import {
  formatProjectFolder,
  isRemoteProject,
  projectRoots,
  projectsClient,
  type Project,
  type ProjectKind,
  type ProjectSshInput,
} from '../../services/projects';
import { useRemotePeersState } from '../../services/remotePeersClient';
import { isImeComposing } from '../../utils/keyboard';
import { PROJECT_COLORS, projectColorVar, type ProjectColor } from '../../utils/projectColors';
import { workspaceKey } from '../../utils/workspacePath';
import { confirmDialog } from '../ConfirmDialog';

import styles from './index.module.css';
import { placeAddFolderMenu } from './placeMenu';
import { ProjectRulesTab } from './ProjectRulesTab';
import { ProjectSkillsTab } from './ProjectSkillsTab';
import { RemoteHostFolderBrowser } from './RemoteHostFolderBrowser';
import { SshFolderBrowser } from './SshFolderBrowser';
import { RemoteResourceEmpty, SshConnectionFields } from './SshProjectSection';

const PROJECT_COLOR_KEYS = {
  blue: 'ui.cli-monitor.project-color-blue',
  purple: 'ui.cli-monitor.project-color-purple',
  green: 'ui.cli-monitor.project-color-green',
  amber: 'ui.cli-monitor.project-color-amber',
  rose: 'ui.cli-monitor.project-color-rose',
  teal: 'ui.cli-monitor.project-color-teal',
  orange: 'ui.cli-monitor.project-color-orange',
  slate: 'ui.cli-monitor.project-color-slate',
} as const;

export const baseName = (p: string) =>
  p
    .replace(/[\\/]+$/, '')
    .split(/[\\/]/)
    .pop() || p;

const errText = (e: unknown) => (e instanceof Error ? e.message : String(e));

/** 「在此电脑上添加文件夹」：预加载最近用过的目录；有可用最近目录时弹菜单，否则直接打开系统选择器 */
const AddFolderMenu: React.FC<{
  exclude: readonly string[];
  recent: readonly string[];
  ensureRecent: () => Promise<string[]>;
  onAddMany: (dirs: string[]) => void;
  onBrowseOverride?: () => void;
  variant: 'empty' | 'row';
}> = ({ exclude, recent, ensureRecent, onAddMany, onBrowseOverride, variant }) => {
  const multi = variant === 'row';
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const [box, setBox] = useState<React.CSSProperties | null>(null);
  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => {
      const node = e.target as Node;
      if (ref.current?.contains(node) || menuRef.current?.contains(node)) return;
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      // 只收起菜单，不关整个弹窗
      e.stopPropagation();
      setOpen(false);
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey, true);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey, true);
    };
  }, [open]);

  const taken = new Set(exclude.map(workspaceKey));
  const shown = recent.filter((p) => !taken.has(workspaceKey(p)));
  useLayoutEffect(() => {
    if (!open) return;
    const place = (scrollIntoView: boolean) => {
      const anchor = triggerRef.current;
      if (!anchor) return;
      // 只在打开时把按钮滚进可视区。滚动过程中再滚会跟用户抢位置。
      if (scrollIntoView) anchor.scrollIntoView({ block: 'nearest', inline: 'nearest' });
      setBox(
        placeAddFolderMenu(anchor.getBoundingClientRect(), {
          width: window.innerWidth,
          height: window.innerHeight,
        }),
      );
    };
    place(true);
    const follow = () => place(false);
    window.addEventListener('resize', follow);
    const scroller = triggerRef.current?.closest('.cd-modal__body');
    scroller?.addEventListener('scroll', follow);
    return () => {
      window.removeEventListener('resize', follow);
      scroller?.removeEventListener('scroll', follow);
    };
  }, [open, shown.length]);
  const browse = async () => {
    setOpen(false);
    if (onBrowseOverride) {
      onBrowseOverride();
      return;
    }
    if (!multi) {
      const single = await harnessClient.pickDir().catch(() => null);
      if (single) onAddMany([single]);
      return;
    }
    const picked = await harnessClient.pickDirs().catch(() => null);
    if (picked === null) {
      const single = await harnessClient.pickDir().catch(() => null);
      if (single) onAddMany([single]);
      return;
    }
    if (picked.length > 0) onAddMany(picked);
  };

  const onTriggerClick = async () => {
    if (open) {
      setOpen(false);
      return;
    }
    const list = recent.length > 0 ? recent : await ensureRecent();
    const avail = list.filter((p) => !taken.has(workspaceKey(p)));
    if (avail.length === 0) {
      void browse();
      return;
    }
    setOpen(true);
  };

  const menu =
    open &&
    shown.length > 0 &&
    createPortal(
      <div
        ref={menuRef}
        className={styles.menu}
        role="menu"
        data-testid="project-add-menu"
        data-nested-popover="true"
        data-placement={box?.bottom != null ? 'above' : 'below'}
        style={box ?? { position: 'fixed', visibility: 'hidden' }}
      >
        <div className={styles.menuScroll}>
          <div className={styles.menuGroup}>{t('ui.cli-monitor.recent')}</div>
          {shown.map((p) => (
            <button
              key={p}
              type="button"
              role="menuitem"
              className={styles.menuItem}
              data-testid="project-add-recent"
              onClick={() => {
                setOpen(false);
                onAddMany([p]);
              }}
            >
              <Icon icon={Folder} size={14} />
              <span className={styles.menuName}>{baseName(p)}</span>
              <span className={styles.menuPath}>{p}</span>
            </button>
          ))}
        </div>
        <button
          type="button"
          role="menuitem"
          className={`${styles.menuItem} ${styles.menuPin}`}
          data-testid="project-add-browse"
          onClick={() => void browse()}
        >
          <Icon icon={FolderOpen} size={14} />
          <span className={styles.menuName}>{t('ui.cli-monitor.choose-folder-ellipsis')}</span>
        </button>
      </div>,
      document.body,
    );

  if (variant === 'row') {
    return (
      <div className={styles.addRowWrap} ref={ref}>
        <button
          ref={triggerRef}
          type="button"
          className={styles.addRow}
          aria-haspopup={shown.length > 0 ? 'menu' : undefined}
          aria-expanded={shown.length > 0 ? open : undefined}
          onClick={() => void onTriggerClick()}
          data-testid="project-add-folder"
        >
          <Icon icon={Plus} size={16} />
          {t('ui.cli-monitor.project-add-folder')}
        </button>
        {menu}
      </div>
    );
  }
  if (shown.length === 0) {
    return (
      <div className={styles.empty} ref={ref}>
        <button
          ref={triggerRef}
          type="button"
          className={styles.emptyAdd}
          onClick={() => void onTriggerClick()}
          data-testid="project-add-folder"
        >
          <Icon icon={Plus} size={16} />
          {t('ui.cli-monitor.project-add-folder')}
        </button>
      </div>
    );
  }
  return (
    <div className={styles.empty} ref={ref}>
      <button
        ref={triggerRef}
        type="button"
        className={styles.emptyLabel}
        aria-haspopup="menu"
        aria-expanded={open}
        onClick={() => void onTriggerClick()}
        data-testid="project-add-recent-toggle"
      >
        {t('ui.cli-monitor.project-add-on-this-computer')}
        <Icon icon={ChevronDown} size={14} />
      </button>
      <button
        type="button"
        className={styles.emptyAdd}
        onClick={() => void browse()}
        data-testid="project-add-folder"
      >
        <Icon icon={Plus} size={16} />
        {t('ui.foundation.add')}
      </button>
      {menu}
    </div>
  );
};

export interface ProjectDialogProps {
  /** 编辑哪个项目；不给 = 新建 */
  project?: Project;
  /** 新建时初始环境类型（默认 local） */
  initialKind?: ProjectKind;
  /** 新建远程项目时预填的非敏感 SSH 参数 */
  initialSsh?: Partial<ProjectSshInput>;
  onClose: () => void;
  /** 新建 / 保存成功后 */
  onSaved?: (p: Project) => void;
}

type ProjectDialogTab = 'basic' | 'rules' | 'skills';

export const ProjectDialog: React.FC<ProjectDialogProps> = ({
  project,
  initialKind,
  initialSsh,
  onClose,
  onSaved,
}) => {
  useLocale();
  const editing = !!project;
  const [tab, setTab] = useState<ProjectDialogTab>('basic');
  const [subTabDirty, setSubTabDirty] = useState(false);
  const [kind, setKind] = useState<ProjectKind>(
    isRemoteProject(project) ? 'ssh' : (initialKind ?? 'local'),
  );
  const [ssh, setSsh] = useState<ProjectSshInput>({
    host: project?.ssh?.host ?? initialSsh?.host ?? '',
    port: project?.ssh?.port ?? initialSsh?.port ?? 22,
    user: project?.ssh?.user ?? initialSsh?.user ?? '',
    authKind: project?.ssh?.authKind ?? initialSsh?.authKind ?? 'config',
    keyPath: project?.ssh?.keyPath ?? initialSsh?.keyPath ?? '',
    configAlias: project?.ssh?.configAlias ?? initialSsh?.configAlias,
  });
  const formRef = useRef<HTMLFormElement>(null);
  const remotePeers = useRemotePeersState();
  const isRemoteHost = Boolean(remotePeers.activeHostId && remotePeers.activeHostId !== 'local');
  const [browsingRemote, setBrowsingRemote] = useState(false);
  const [browsingRemoteHost, setBrowsingRemoteHost] = useState(false);
  const [remoteHome, setRemoteHome] = useState<string | undefined>();
  const [name, setName] = useState(project?.name ?? '');
  const [color, setColor] = useState<ProjectColor | ''>(project?.color ?? '');
  const [folders, setFolders] = useState<string[]>(project ? projectRoots(project) : []);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [recentCwds, setRecentCwds] = useState<string[]>([]);
  const recentPromiseRef = useRef<Promise<string[]>>(Promise.resolve([]));
  const missing = new Set((project?.missing ?? []).map(workspaceKey));
  const isSSH = kind === 'ssh';

  useEffect(() => {
    let alive = true;
    const p = harnessClient
      .recentCwds()
      .then((list) => {
        if (alive) setRecentCwds(list);
        return list;
      })
      .catch(() => [] as string[]);
    recentPromiseRef.current = p;
    return () => {
      alive = false;
    };
  }, []);

  const primary = folders[0];
  const placeholder = primary ? baseName(primary) : t('ui.cli-monitor.project-name');

  const addMany = (dirs: string[]) => {
    setError('');
    setFolders((l) => {
      const seen = new Set(l.map(workspaceKey));
      const next = [...l];
      for (const dir of dirs) {
        const key = workspaceKey(dir);
        if (!key || seen.has(key)) continue;
        seen.add(key);
        next.push(dir);
      }
      return next;
    });
  };
  const remove = (dir: string) => setFolders((l) => l.filter((p) => p !== dir));
  const makePrimary = (dir: string) => setFolders((l) => [dir, ...l.filter((p) => p !== dir)]);

  const confirmLeaveSubTab = async () => {
    if (!subTabDirty) return true;
    return confirmDialog({
      message: t('ui.cli-monitor.project-unsaved-confirm'),
      danger: true,
    });
  };

  const requestClose = async () => {
    if (!(await confirmLeaveSubTab())) return;
    onClose();
  };

  const switchTab = async (next: ProjectDialogTab) => {
    if (next === tab) return;
    if (!(await confirmLeaveSubTab())) return;
    setSubTabDirty(false);
    setTab(next);
  };

  const submit = async () => {
    if (!primary || busy) return;
    if (isSSH && !ssh.host.trim()) {
      setError(t('ui.cli-monitor.project-ssh-host-required'));
      return;
    }
    setBusy(true);
    setError('');
    const base = {
      name: name.trim() || baseName(primary),
      primary,
      folders: folders.slice(1),
      ...(isSSH ? { kind: 'ssh' as const, ssh } : {}),
    };
    try {
      const saved = project
        ? await projectsClient.update({ id: project.id, ...base, color })
        : await projectsClient.create({ ...base, color: color || undefined });
      onSaved?.(saved);
      onClose();
    } catch (e) {
      setError(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const removeProject = async () => {
    if (!project || busy) return;
    const ok = await confirmDialog({
      title: t('ui.cli-monitor.project-remove-confirm-title', project.name),
      message: t('ui.cli-monitor.project-remove-confirm-body'),
      confirmLabel: t('ui.cli-monitor.project-remove'),
      danger: true,
    });
    if (!ok) return;
    setBusy(true);
    setError('');
    try {
      await projectsClient.remove(project.id);
      onClose();
    } catch (e) {
      setError(errText(e));
    } finally {
      setBusy(false);
    }
  };

  const footer = (
    <div className={styles.footer}>
      {editing && (
        <Button
          variant="danger"
          disabled={busy}
          onClick={() => void removeProject()}
          data-testid="project-remove"
        >
          {t('ui.cli-monitor.project-remove')}
        </Button>
      )}
      <span className={styles.spacer} />
      <Button variant="ghost" onClick={() => void requestClose()}>
        {t('ui.foundation.cancel')}
      </Button>
      <Button
        variant="primary"
        disabled={!primary || busy || (isSSH && !ssh.host.trim())}
        onClick={() => void submit()}
        data-testid="project-submit"
      >
        {editing ? t('ui.foundation.save') : t('ui.cli-monitor.project-create-title')}
      </Button>
    </div>
  );

  return (
    <Modal
      open
      size={editing && tab !== 'basic' ? 'lg' : 'md'}
      layer="top"
      onClose={() => void requestClose()}
      title={
        editing ? t('ui.cli-monitor.project-edit-title') : t('ui.cli-monitor.project-create-title')
      }
      footer={tab === 'basic' ? footer : undefined}
      data-testid="project-dialog"
    >
      {editing && project && (
        <div className={styles.tabBar}>
          <SegmentedControl
            value={tab}
            aria-label={t('ui.cli-monitor.project-edit-title')}
            data-testid="project-dialog-tabs"
            onChange={(next) => void switchTab(next)}
            options={[
              {
                value: 'basic',
                label: t('ui.cli-monitor.project-tab-basic'),
                testId: 'project-tab-basic',
              },
              {
                value: 'rules',
                label: t('ui.cli-monitor.project-tab-rules'),
                testId: 'project-tab-rules',
              },
              {
                value: 'skills',
                label: t('ui.foundation.skills-label'),
                testId: 'project-tab-skills',
              },
            ]}
          />
        </div>
      )}
      {tab === 'rules' && project ? (
        <ProjectRulesTab projectId={project.id} onDirtyChange={setSubTabDirty} />
      ) : tab === 'skills' && project ? (
        <ProjectSkillsTab projectId={project.id} onDirtyChange={setSubTabDirty} />
      ) : (
        <form
          ref={formRef}
          className={styles.form}
          onSubmit={(e) => {
            e.preventDefault();
            void submit();
          }}
        >
          {!editing && (
            <div className={styles.kindSwitch}>
              <SegmentedControl
                block
                value={kind}
                aria-label={t('ui.cli-monitor.project-create-title')}
                data-testid="project-kind-tabs"
                onChange={(next) => {
                  setKind(next);
                  setFolders([]);
                  setBrowsingRemote(false);
                  setError('');
                }}
                options={[
                  {
                    value: 'local',
                    label: (
                      <span className={styles.kindOption}>
                        <Icon icon={Desktop} size={15} />
                        <span>{t('ui.cli-monitor.project-location-local')}</span>
                      </span>
                    ),
                    testId: 'project-kind-local',
                  },
                  {
                    value: 'ssh',
                    label: (
                      <span className={styles.kindOption}>
                        <Icon icon={Cloud} size={15} />
                        <span>{t('ui.cli-monitor.project-location-remote')}</span>
                      </span>
                    ),
                    testId: 'project-kind-ssh',
                  },
                ]}
              />
            </div>
          )}
          <label className={styles.nameField}>
            <span
              className={styles.nameIcon}
              style={color ? { color: projectColorVar(color) } : undefined}
              aria-hidden
            >
              <Icon icon={isSSH ? Cloud : Folder} size={16} />
            </span>
            <input
              className={styles.nameInput}
              value={name}
              placeholder={placeholder}
              aria-label={t('ui.cli-monitor.project-name')}
              autoFocus
              onChange={(e) => setName(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && isImeComposing(e.nativeEvent)) e.preventDefault();
              }}
              data-testid="project-name"
            />
          </label>
          <div className={styles.colorField}>
            <span className={styles.sectionLabel}>{t('ui.cli-monitor.project-color')}</span>
            <div
              className={styles.colorRow}
              role="radiogroup"
              aria-label={t('ui.cli-monitor.project-color')}
              data-testid="project-color-group"
            >
              <button
                type="button"
                role="radio"
                aria-checked={color === ''}
                aria-label={t('ui.cli-monitor.project-color-none')}
                className={`${styles.colorSwatch} ${styles.colorSwatchNone}`}
                data-selected={color === '' || undefined}
                data-testid="project-color-none"
                onClick={() => setColor('')}
              >
                {color === '' && <Icon icon={Check} size={12} />}
              </button>
              {PROJECT_COLORS.map((c) => {
                const selected = color === c;
                return (
                  <button
                    key={c}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    aria-label={t(PROJECT_COLOR_KEYS[c])}
                    className={styles.colorSwatch}
                    style={{ background: projectColorVar(c) }}
                    data-selected={selected || undefined}
                    data-testid={`project-color-${c}`}
                    onClick={() => setColor(c)}
                  >
                    {selected && <Icon icon={Check} size={12} />}
                  </button>
                );
              })}
            </div>
          </div>
          {isSSH && (
            <SshConnectionFields
              projectId={project?.id}
              value={ssh}
              hasPassword={project?.ssh?.hasPassword}
              hasPassphrase={project?.ssh?.hasPassphrase}
              onChange={(next) => {
                setError('');
                setSsh(next);
              }}
              onTested={(h) => {
                if (h) setRemoteHome(h);
              }}
            />
          )}
          <div className={styles.sectionLabel}>
            {isSSH
              ? t('ui.cli-monitor.project-ssh-remote-resources')
              : t('ui.cli-monitor.project-folders')}
          </div>
          <div className={styles.box} data-testid="project-folders">
            {isSSH && browsingRemote ? (
              <SshFolderBrowser
                projectId={project?.id}
                ssh={ssh}
                initialPath={remoteHome || '~'}
                onSelect={(selected) => {
                  addMany([selected]);
                  setBrowsingRemote(false);
                }}
                onClose={() => setBrowsingRemote(false)}
              />
            ) : !isSSH && isRemoteHost && browsingRemoteHost ? (
              <RemoteHostFolderBrowser
                peerId={remotePeers.activeHostId}
                onSelect={(selected) => {
                  addMany([selected]);
                  setBrowsingRemoteHost(false);
                }}
                onClose={() => setBrowsingRemoteHost(false)}
              />
            ) : folders.length === 0 ? (
              isSSH ? (
                <RemoteResourceEmpty
                  onBrowse={() => {
                    if (!ssh.host.trim()) {
                      setError(t('ui.cli-monitor.project-ssh-host-required'));
                      formRef.current
                        ?.querySelector<HTMLInputElement>('[data-testid="project-ssh-host"]')
                        ?.focus();
                      return;
                    }
                    setError('');
                    setBrowsingRemote(true);
                  }}
                  onAddManual={(p) => addMany([p])}
                />
              ) : (
                <AddFolderMenu
                  exclude={folders}
                  recent={recentCwds}
                  ensureRecent={() => recentPromiseRef.current}
                  onAddMany={addMany}
                  onBrowseOverride={isRemoteHost ? () => setBrowsingRemoteHost(true) : undefined}
                  variant="empty"
                />
              )
            ) : (
              <>
                <div className={styles.folderList}>
                  {folders.map((p, i) => {
                    const bad = missing.has(workspaceKey(p));
                    const shownPath = isSSH ? formatProjectFolder(p) : p;
                    return (
                      <div
                        key={p}
                        className={styles.row}
                        data-testid="project-folder"
                        data-primary={i === 0 || undefined}
                        data-missing={bad || undefined}
                      >
                        <Icon icon={isSSH ? Cloud : Folder} size={16} />
                        <span className={styles.rowName} title={shownPath}>
                          {baseName(p)}
                        </span>
                        <span className={styles.rowPath} title={shownPath}>
                          {bad ? t('ui.cli-monitor.project-folder-missing') : shownPath}
                        </span>
                        {i === 0 ? (
                          <span
                            className={styles.primaryTag}
                            title={t('ui.cli-monitor.project-primary-hint')}
                          >
                            {t('ui.cli-monitor.project-primary')}
                          </span>
                        ) : (
                          <button
                            type="button"
                            className={styles.rowBtn}
                            aria-label={t('ui.cli-monitor.project-set-primary')}
                            onClick={() => makePrimary(p)}
                            data-testid="project-set-primary"
                          >
                            <Icon icon={Star} size={14} />
                          </button>
                        )}
                        <button
                          type="button"
                          className={styles.rowBtn}
                          aria-label={t('ui.providers-schedule.task-folders-remove', baseName(p))}
                          onClick={() => remove(p)}
                          data-testid="project-remove-folder"
                        >
                          <Icon icon={X} size={14} />
                        </button>
                      </div>
                    );
                  })}
                </div>
                {isSSH ? (
                  <button
                    type="button"
                    className={styles.addRow}
                    disabled={!ssh.host.trim()}
                    onClick={() => setBrowsingRemote(true)}
                    data-testid="project-ssh-add-folder"
                  >
                    <Icon icon={Plus} size={16} />
                    {t('ui.cli-monitor.project-ssh-add-folder')}
                  </button>
                ) : (
                  <AddFolderMenu
                    exclude={folders}
                    recent={recentCwds}
                    ensureRecent={() => recentPromiseRef.current}
                    onAddMany={addMany}
                    onBrowseOverride={isRemoteHost ? () => setBrowsingRemoteHost(true) : undefined}
                    variant="row"
                  />
                )}
              </>
            )}
          </div>
          {folders.length > 1 && (
            <p className={styles.hint}>{t('ui.cli-monitor.project-primary-hint')}</p>
          )}
          {error && (
            <p className={styles.error} role="alert" data-testid="project-error">
              {error}
            </p>
          )}
        </form>
      )}
    </Modal>
  );
};
