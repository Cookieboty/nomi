/**
 * 分支切换（Codex 式）：按钮显示当前分支，点开是可搜索的本地分支列表（当前分支打勾），
 * 底部「创建并检出新分支…」。新会话输入框上方的工作区条与右栏「改动」顶部共用。
 * 有会被覆盖的未提交改动时 git 会拒绝切换（不丢改动），错误留在菜单里，可以改了再试。
 */
import { Icon, t, usePresence } from '@nomi-ai/ui';
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronLeft,
  IconGitBranch as GitBranch,
  IconPlus as Plus,
  IconSearch as Search,
} from '@tabler/icons-react';
import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { GIT_BRANCH_CHANGED_EVENT } from '../../services/gitEvents';
import { harnessClient, type GitBranchList, type GitOpCode } from '../../services/harnessClient';
import { isImeComposing } from '../../utils/keyboard';
import { promptDialog } from '../ConfirmDialog';
import { gitErrorText } from '../SessionWorkspace/GitCommitBox';

import styles from './index.module.css';
import { baseName, RepositoryList, type Repository } from './repositories';

/** 切换 / 新建分支失败的说明：切换特有的几种，其余沿用右栏 git 操作的文案 */
export function checkoutErrorText(code: GitOpCode | undefined): string {
  switch (code) {
    case 'dirty':
      return t('ui.session-workspace.git-error-checkout-dirty');
    case 'exists':
      return t('ui.session-workspace.git-error-branch-exists');
    case 'invalid':
      return t('ui.session-workspace.git-error-branch-invalid');
    default:
      return gitErrorText(code);
  }
}

export const BranchPicker: React.FC<{
  cwd: string;
  repositories?: Repository[];
  /** 当前分支（按钮上显示）；还没读到时为空 */
  branch: string | null;
  /** 菜单向上展开（输入框上方） */
  up?: boolean;
  /** 正在跑（助手可能在改仓库）：不让切 */
  disabled?: boolean;
  size?: 'sm' | 'ms';
  /** 按钮尾部显示下拉箭头（用于三栏胶囊栏） */
  chevron?: boolean;
  className?: string;
  testId?: string;
  /** 切换成功后（例如右栏据此重读改动） */
  onSwitched?: (branch: string) => void;
}> = ({
  cwd: initialCwd,
  repositories,
  branch,
  up = false,
  disabled,
  size = 'ms',
  chevron = false,
  className,
  testId = 'branch-picker',
  onSwitched,
}) => {
  const [open, setOpen] = useState(false);
  const [selected, setSelected] = useState<string>();
  const repo = repositories?.find((row) => row.cwd === selected && row.branch);
  const cwd = repositories ? repo?.cwd : initialCwd;
  const more = repositories ? repositories.filter((row) => row.branch).length - 1 : 0;
  // 收起时先放完淡出动画再卸载
  const menuP = usePresence(open);
  const [list, setList] = useState<GitBranchList | null>(null);
  const [query, setQuery] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const ref = useRef<HTMLSpanElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<React.CSSProperties>({});

  // 菜单挂到 body 并用 fixed 定位：输入框一带与右栏都有 overflow，会把菜单裁掉
  useLayoutEffect(() => {
    if (!open || !ref.current) return;
    const r = ref.current.getBoundingClientRect();
    const left = Math.max(8, Math.min(r.left, window.innerWidth - 336));
    setPos(up ? { left, bottom: window.innerHeight - r.top + 4 } : { left, top: r.bottom + 4 });
  }, [open, up]);

  useEffect(() => {
    if (!open) return;
    let alive = true;
    if (cwd)
      void harnessClient
        .gitBranches(cwd)
        .then((l) => {
          if (!alive) return;
          if (l) setList(l);
          else setError(t('ui.session-workspace.could-not-read-git-status'));
        })
        .catch(() => alive && setError(t('ui.session-workspace.could-not-read-git-status')));
    const onDown = (e: MouseEvent) => {
      const el = e.target as Node;
      if (!ref.current?.contains(el) && !menuRef.current?.contains(el)) setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      setOpen(false);
      ref.current?.querySelector('button')?.focus();
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('keydown', onKey);
    return () => {
      alive = false;
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('keydown', onKey);
    };
  }, [open, cwd]);

  const selectRepo = (next?: string) => {
    setList(null);
    setQuery('');
    setError(null);
    setSelected(next);
  };
  const current = list ? list.current : (repo?.branch ?? branch);
  const q = query.trim().toLowerCase();
  const shown = (list?.branches ?? []).filter((b) => !q || b.toLowerCase().includes(q));

  const checkout = async (name: string, create: boolean) => {
    if (!cwd || busy || disabled) return;
    if (!create && name === current) {
      setOpen(false);
      return;
    }
    setBusy(true);
    setError(null);
    const r = await harnessClient
      .gitCheckout(cwd, name, create)
      .catch(() => ({ ok: false, code: 'error' as const }));
    setBusy(false);
    if (!r.ok) {
      setError(checkoutErrorText(r.code));
      return;
    }
    setOpen(false);
    window.dispatchEvent(new CustomEvent(GIT_BRANCH_CHANGED_EVENT, { detail: { cwd } }));
    onSwitched?.(name);
  };
  const createNew = async () => {
    const name = (
      await promptDialog({
        title: t('ui.session-workspace.create-and-checkout-branch'),
        label: t('ui.session-workspace.new-branch-name'),
        defaultValue: query.trim(),
      })
    )?.trim();
    if (name) await checkout(name, true);
  };

  const label = branch ?? list?.detached ?? '';
  const suffix = more > 0 ? t('ui.session-workspace.branch-more', more) : '';
  return (
    <span className={`${styles.wrap} ${className ?? ''}`} ref={ref} data-testid={testId}>
      <button
        type="button"
        className={styles.chip}
        data-size={size}
        disabled={disabled || busy || !label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={
          repositories
            ? `${t('ui.session-workspace.branch-repos')}: ${label} ${suffix}`
            : t('ui.session-workspace.switch-branch', label)
        }
        data-testid={`${testId}-button`}
        onClick={() => {
          selectRepo();
          setOpen((v) => !v);
        }}
      >
        <Icon icon={GitBranch} size={14} />
        <span className={styles.name}>{label}</span>
        {suffix && <span className={styles.more}>{suffix}</span>}
        {chevron && <Icon icon={ChevronDown} size={12} className={styles.chevron} />}
      </button>
      {menuP.value &&
        createPortal(
          <div
            ref={menuRef}
            className={`${styles.menu} cd-motion-pop`}
            data-closing={menuP.closing || undefined}
            style={pos}
            role="menu"
            aria-busy={busy}
            data-testid={`${testId}-menu`}
          >
            {!cwd && repositories ? (
              <RepositoryList rows={repositories} select={selectRepo} />
            ) : (
              cwd && (
                <>
                  {repo && (
                    <button
                      className={`${styles.item} ${styles.back}`}
                      type="button"
                      role="menuitem"
                      aria-label={t('ui.session-workspace.artifacts-back')}
                      disabled={busy}
                      onClick={() => selectRepo()}
                    >
                      <Icon icon={IconChevronLeft} size={14} />
                      <span className={styles.itemName} title={repo.root}>
                        {repo.root}
                      </span>
                    </button>
                  )}
                  <label className={styles.search}>
                    <Icon icon={Search} size={14} />
                    <input
                      className={styles.searchInput}
                      value={query}
                      autoFocus
                      placeholder={t(
                        'ui.session-workspace.search-branches',
                        baseName(repo?.root ?? cwd),
                      )}
                      aria-label={t(
                        'ui.session-workspace.search-branches',
                        baseName(repo?.root ?? cwd),
                      )}
                      data-testid={`${testId}-search`}
                      onChange={(e) => setQuery(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' && !isImeComposing(e.nativeEvent) && shown[0])
                          void checkout(shown[0], false);
                      }}
                    />
                  </label>
                  <div className={styles.group}>{t('ui.session-workspace.branches')}</div>
                  <div className={styles.list}>
                    {list && shown.length === 0 && (
                      <div className={styles.empty}>
                        {t('ui.session-workspace.no-matching-branches')}
                      </div>
                    )}
                    {shown.map((b) => (
                      <button
                        key={b}
                        type="button"
                        role="menuitemradio"
                        aria-checked={b === current}
                        className={styles.item}
                        disabled={busy}
                        data-testid="branch-item"
                        onClick={() => void checkout(b, false)}
                      >
                        <Icon icon={GitBranch} size={14} />
                        <span className={styles.itemName}>{b}</span>
                        <span className={styles.check}>
                          {b === current ? <Icon icon={Check} size={14} /> : null}
                        </span>
                      </button>
                    ))}
                  </div>
                  {error && (
                    <p className={styles.error} role="alert" data-testid={`${testId}-error`}>
                      {error}
                    </p>
                  )}
                  <button
                    type="button"
                    role="menuitem"
                    className={`${styles.item} ${styles.create}`}
                    disabled={busy}
                    data-testid={`${testId}-create`}
                    onClick={() => void createNew()}
                  >
                    <Icon icon={Plus} size={14} />
                    <span className={styles.itemName}>
                      {t('ui.session-workspace.create-and-checkout-branch-ellipsis')}
                    </span>
                  </button>
                </>
              )
            )}
          </div>,
          document.body,
        )}
    </span>
  );
};
