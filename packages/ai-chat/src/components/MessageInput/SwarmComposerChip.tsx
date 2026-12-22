import { FloatingTip, Icon, t as tr, usePresence } from '@nomi-ai/ui';
import {
  IconBinaryTree2 as SwarmIcon,
  IconCheck as CheckIcon,
  IconChevronDown as ChevronDown,
  IconHierarchy2 as OrchestraIcon,
  IconPencil as PencilIcon,
} from '@tabler/icons-react';
import React, { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { usePrismRim } from '../../hooks/usePrismRim';

import styles from './SwarmComposerChip.module.css';

const HOVER_DELAY_MS = 120;

export interface SwarmComposerChipProps {
  active: boolean;
  muted?: boolean;
  onSelectMode?: (swarm: boolean) => void;
  /** 兼容旧调用，未传 onSelectMode 时作为回落 */
  onToggle?: () => void;
  joinable?: boolean;
  joinableRolePrompt?: string;
  onToggleJoinable?: () => void;
  onEditJoinableRole?: () => void;
}

/**
 * 紧挨权限档位的协作模式胶囊：
 * 点击展开弹出浮层（单选「编排 / 蜂群」+「可被其他蜂群调用」开关与角色提示词）；
 * 未展开时悬停展示 Portal FloatingTip 结构化说明。
 */
export const SwarmComposerChip: React.FC<SwarmComposerChipProps> = ({
  active,
  muted = false,
  onSelectMode,
  onToggle,
  joinable = false,
  joinableRolePrompt,
  onToggleJoinable,
  onEditJoinableRole,
}) => {
  const mode = active ? 'swarm' : 'orchestra';
  const tipId = useId();
  const wrapRef = useRef<HTMLDivElement>(null);
  const btnRef = useRef<HTMLButtonElement>(null);
  const [buttonElement, setButtonElement] = useState<HTMLButtonElement | null>(null);
  const setButtonRef = useCallback((node: HTMLButtonElement | null) => {
    btnRef.current = node;
    setButtonElement(node);
  }, []);
  const menuRef = useRef<HTMLDivElement>(null);
  const timerRef = useRef<number | null>(null);
  const [tipOpen, setTipOpen] = useState(false);
  const [open, setOpen] = useState(false);
  const menuP = usePresence(open);
  const { onPointerMove: onRimMove, onPointerLeave: onRimLeave } = usePrismRim<HTMLDivElement>();
  const [pos, setPos] = useState<React.CSSProperties>({});

  const label = active
    ? tr('ui.session-workspace.swarm-sidebar-badge')
    : tr('ui.session-workspace.swarm-topology-orchestra');
  const tipTitle = active
    ? tr('ui.session-workspace.swarm-tip-swarm-title')
    : tr('ui.session-workspace.swarm-tip-orchestra-title');
  const tipDesc = active
    ? tr('ui.session-workspace.swarm-tip-swarm-desc')
    : tr('ui.session-workspace.swarm-tip-orchestra-desc');
  const tipHint = active
    ? tr('ui.session-workspace.swarm-tip-swarm-hint')
    : tr('ui.session-workspace.swarm-tip-orchestra-hint');
  const ariaLabel = [
    tr('ui.session-workspace.swarm-topology-menu-label'),
    label,
    joinable ? tr('ui.session-workspace.swarm-joinable-tag') : undefined,
  ]
    .filter(Boolean)
    .join(' · ');

  const clearTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  useEffect(() => () => clearTimer(), []);

  useLayoutEffect(() => {
    if (!open || !btnRef.current) return;
    const r = btnRef.current.getBoundingClientRect();
    const left = Math.max(8, Math.min(r.left, window.innerWidth - 328));
    setPos({ left, bottom: window.innerHeight - r.top + 6 });
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const close = (e: Event) => {
      if (e instanceof KeyboardEvent) {
        if (e.key !== 'Escape') return;
        setOpen(false);
        btnRef.current?.focus();
        return;
      }
      const target = e.target as Node;
      if (wrapRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    window.addEventListener('mousedown', close);
    window.addEventListener('keydown', close);
    return () => {
      window.removeEventListener('mousedown', close);
      window.removeEventListener('keydown', close);
    };
  }, [open]);

  const openDelayed = () => {
    if (open) return;
    clearTimer();
    timerRef.current = window.setTimeout(() => setTipOpen(true), HOVER_DELAY_MS);
  };

  const closeTip = () => {
    clearTimer();
    setTipOpen(false);
  };

  const selectMode = (swarm: boolean) => {
    setOpen(false);
    if (onSelectMode) {
      onSelectMode(swarm);
      return;
    }
    if (swarm !== active) onToggle?.();
  };

  const onMenuKeyDown = (e: React.KeyboardEvent) => {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    const items = Array.from(
      menuRef.current?.querySelectorAll<HTMLButtonElement>(
        '[role=menuitemradio]:not(:disabled), [role=menuitemcheckbox]:not(:disabled), [role=menuitem]:not(:disabled)',
      ) ?? [],
    );
    if (!items.length) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    items[(idx + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length]?.focus();
    e.preventDefault();
  };

  const trimmedRole = joinableRolePrompt?.trim() ?? '';

  return (
    <div className={styles.wrap} ref={wrapRef}>
      <button
        ref={setButtonRef}
        type="button"
        className={`${styles.chip} ${active ? styles.swarmActive : ''} ${muted ? styles.muted : ''}`}
        onClick={() => {
          closeTip();
          setOpen((v) => !v);
        }}
        onMouseEnter={openDelayed}
        onMouseLeave={closeTip}
        onFocus={(e) => {
          if (!open && e.currentTarget.matches(':focus-visible')) setTipOpen(true);
        }}
        onBlur={closeTip}
        onMouseDown={closeTip}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label={ariaLabel}
        aria-describedby={!open && tipOpen ? tipId : undefined}
        data-mode={mode}
        data-joinable={joinable ? 'true' : 'false'}
        data-testid="composer-topology-chip"
      >
        <Icon icon={active ? SwarmIcon : OrchestraIcon} size={15} />
        <span className={styles.label}>{label}</span>
        {joinable && (
          <span
            className={styles.joinableDot}
            data-testid="composer-topology-joinable-dot"
            aria-hidden="true"
          />
        )}
        <Icon icon={ChevronDown} size={12} className={styles.chevron} />
      </button>
      <FloatingTip
        anchor={!open && tipOpen ? buttonElement : null}
        placement="bottom"
        id={tipId}
        className={styles.tip}
      >
        <span className={styles.tipTitle}>{tipTitle}</span>
        <span className={styles.tipDesc}>{tipDesc}</span>
        <span className={styles.tipHint}>{tipHint}</span>
      </FloatingTip>
      {menuP.value &&
        createPortal(
          <div
            ref={menuRef}
            className={`${styles.menu} cd-motion-pop`}
            data-closing={menuP.closing || undefined}
            style={pos}
            role="menu"
            aria-label={tr('ui.session-workspace.swarm-topology-menu-label')}
            data-testid="composer-topology-menu"
            onPointerMove={onRimMove}
            onPointerLeave={onRimLeave}
            onKeyDown={onMenuKeyDown}
          >
            <button
              type="button"
              role="menuitemradio"
              aria-checked={!active}
              className={styles.item}
              data-testid="composer-topology-orchestra"
              onClick={() => selectMode(false)}
            >
              <span className={styles.itemIcon}>
                <Icon icon={OrchestraIcon} size={15} />
              </span>
              <span className={styles.itemText}>
                <span className={styles.itemLabel}>
                  {tr('ui.session-workspace.swarm-topology-orchestra')}
                </span>
                <span className={styles.itemHint}>
                  {tr('ui.session-workspace.swarm-tip-orchestra-desc')}
                </span>
              </span>
              {!active && (
                <span className={styles.itemCheck}>
                  <Icon icon={CheckIcon} size={14} />
                </span>
              )}
            </button>
            <button
              type="button"
              role="menuitemradio"
              aria-checked={active}
              className={styles.item}
              data-testid="composer-topology-swarm"
              onClick={() => selectMode(true)}
            >
              <span className={styles.itemIcon}>
                <Icon icon={SwarmIcon} size={15} />
              </span>
              <span className={styles.itemText}>
                <span className={styles.itemLabel}>
                  {tr('ui.session-workspace.swarm-sidebar-badge')}
                </span>
                <span className={styles.itemHint}>
                  {tr('ui.session-workspace.swarm-tip-swarm-desc')}
                </span>
              </span>
              {active && (
                <span className={styles.itemCheck}>
                  <Icon icon={CheckIcon} size={14} />
                </span>
              )}
            </button>
            {onToggleJoinable && (
              <>
                <div className={styles.divider} role="separator" aria-hidden="true" />
                <button
                  type="button"
                  role="menuitemcheckbox"
                  aria-checked={Boolean(joinable)}
                  className={styles.joinableRow}
                  data-testid="composer-topology-joinable-toggle"
                  onClick={() => {
                    setOpen(false);
                    onToggleJoinable();
                  }}
                >
                  <span className={styles.itemText}>
                    <span className={styles.itemLabel}>
                      {tr('ui.session-workspace.swarm-joinable-menu-title')}
                    </span>
                    <span className={styles.itemHint}>
                      {tr('ui.session-workspace.swarm-joinable-menu-desc')}
                    </span>
                  </span>
                  <span className={styles.switchTrack} aria-hidden="true">
                    <span className={styles.switchThumb} />
                  </span>
                </button>
                {joinable && onEditJoinableRole && (
                  <button
                    type="button"
                    role="menuitem"
                    className={styles.roleRow}
                    data-testid="composer-topology-role-prompt"
                    onClick={() => {
                      setOpen(false);
                      onEditJoinableRole();
                    }}
                  >
                    <Icon icon={PencilIcon} size={13} />
                    <span
                      className={
                        trimmedRole
                          ? `${styles.roleText} ${styles.roleTextFilled}`
                          : styles.roleText
                      }
                      title={trimmedRole || undefined}
                    >
                      {trimmedRole || tr('ui.session-workspace.swarm-joinable-role-add-hint')}
                    </span>
                  </button>
                )}
              </>
            )}
          </div>,
          document.body,
        )}
    </div>
  );
};
