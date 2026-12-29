/**
 * Bot 标题栏下拉与侧栏右键共用的轻量菜单：
 * - 窗口顶栏仅保留 Bot 名称触发器（`小熊饼干 ▾`），去掉静态「Bot 编排」和对话态二级顶栏；
 * - 点击顶栏名称或右键侧栏 Bot 项弹出同一套动作菜单（Bot 详情 / 工作流 / 运行记录 / 记录表 / 返回大厅或停止运行）。
 */
import { Icon, t } from '@nomi-ai/ui';
import {
  IconChevronDown,
  IconGitFork,
  IconHistory,
  IconInfoSquareRounded,
  IconLayoutGrid,
  IconPlayerStop,
  IconTable,
} from '@tabler/icons-react';
import React, { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { BotAvatar } from './BotAvatar';
import type { BotAvatarExpression, BotAvatarMood } from './botAvatarExpression';
import type { BotTab } from './botDefaults';
import styles from './BotTitleMenu.module.css';

export interface BotStudioHeaderState {
  botId: string;
  name: string;
  icon?: string;
  enabled: boolean;
  running: boolean;
  mood?: BotAvatarMood;
  expression?: BotAvatarExpression | null;
  dirty: boolean;
  botTab: BotTab;
  onToggleSettings: () => void;
  onSelectTab: (tab: BotTab) => void;
  onBackToHub: () => void;
}

const SUBVIEW_TITLE_KEY: Record<Exclude<BotTab, 'chat'>, string> = {
  dag: 'ui.bots.tab-dag',
  runs: 'ui.bots.tab-runs',
  ledger: 'ui.bots.tab-ledger',
  dlq: 'ui.bots.tab-dlq',
};

export interface BotActionPopoverMenuProps {
  x: number;
  y: number;
  dirty?: boolean;
  testId?: string;
  anchor?: React.RefObject<HTMLElement | null> | HTMLElement | null;
  onDismiss: () => void;
  onOpenSettings?: () => void;
  onOpenDag?: () => void;
  onOpenRuns?: () => void;
  onOpenLedger?: () => void;
  onBackToHub?: () => void;
  onStopRun?: () => void;
  stopLabel?: string;
}

export const BotActionPopoverMenu: React.FC<BotActionPopoverMenuProps> = ({
  x,
  y,
  dirty = false,
  testId = 'bot-title-menu',
  anchor,
  onDismiss,
  onOpenSettings,
  onOpenDag,
  onOpenRuns,
  onOpenLedger,
  onBackToHub,
  onStopRun,
  stopLabel,
}) => {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    ref.current?.querySelector<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')?.focus();
  }, []);

  useEffect(() => {
    const onDown = (e: MouseEvent) => {
      const target = e.target as Node;
      const anchorEl = anchor && 'current' in anchor ? anchor.current : anchor;
      if (ref.current?.contains(target) || anchorEl?.contains(target)) return;
      onDismiss();
    };
    window.addEventListener('mousedown', onDown);
    window.addEventListener('blur', onDismiss);
    return () => {
      window.removeEventListener('mousedown', onDown);
      window.removeEventListener('blur', onDismiss);
    };
  }, [onDismiss, anchor]);

  const dismiss = (restoreFocus = false) => {
    onDismiss();
    if (restoreFocus) {
      const anchorEl = anchor && 'current' in anchor ? anchor.current : anchor;
      anchorEl?.focus();
    }
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      dismiss(true);
      e.stopPropagation();
      return;
    }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    const items = Array.from(
      ref.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)') ?? [],
    );
    if (!items.length) return;
    const idx = items.indexOf(document.activeElement as HTMLButtonElement);
    const nextIdx = (idx + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length;
    items[nextIdx]?.focus();
    e.preventDefault();
  };

  const act = (fn?: () => void) => () => {
    onDismiss();
    fn?.();
  };

  const left = Math.max(4, Math.min(x, window.innerWidth - 208));
  const estHeight = onBackToHub || onStopRun ? 240 : 184;
  const top = Math.max(4, Math.min(y, window.innerHeight - estHeight));

  return createPortal(
    <div
      ref={ref}
      role="menu"
      className={styles.menu}
      style={{ left, top }}
      data-testid={testId}
      onKeyDown={onKeyDown}
    >
      {onOpenSettings && (
        <button
          type="button"
          role="menuitem"
          className={styles.item}
          data-testid="bot-menu-settings"
          onClick={act(onOpenSettings)}
        >
          <Icon icon={IconInfoSquareRounded} size={15} className={styles.itemIcon} />
          <span className={styles.itemLabel}>{t('ui.bots.bot-settings')}</span>
          {dirty && <span className={styles.dirtyDot} aria-hidden="true" />}
        </button>
      )}
      {onOpenDag && (
        <button
          type="button"
          role="menuitem"
          className={styles.item}
          data-testid="bot-menu-dag"
          onClick={act(onOpenDag)}
        >
          <Icon icon={IconGitFork} size={15} className={styles.itemIcon} />
          <span className={styles.itemLabel}>{t('ui.bots.tab-dag')}</span>
        </button>
      )}
      {onOpenRuns && (
        <button
          type="button"
          role="menuitem"
          className={styles.item}
          data-testid="bot-menu-runs"
          onClick={act(onOpenRuns)}
        >
          <Icon icon={IconHistory} size={15} className={styles.itemIcon} />
          <span className={styles.itemLabel}>{t('ui.bots.tab-runs')}</span>
        </button>
      )}
      {onOpenLedger && (
        <button
          type="button"
          role="menuitem"
          className={styles.item}
          data-testid="bot-menu-ledger"
          onClick={act(onOpenLedger)}
        >
          <Icon icon={IconTable} size={15} className={styles.itemIcon} />
          <span className={styles.itemLabel}>{t('ui.bots.tab-ledger')}</span>
        </button>
      )}
      {(onBackToHub || onStopRun) && <div className={styles.sep} role="separator" />}
      {onStopRun && (
        <button
          type="button"
          role="menuitem"
          className={`${styles.item} ${styles.danger}`}
          data-testid="bot-menu-stop"
          onClick={act(onStopRun)}
        >
          <Icon icon={IconPlayerStop} size={15} className={styles.itemIcon} />
          <span className={styles.itemLabel}>{stopLabel || t('ui.bots.cancel-run')}</span>
        </button>
      )}
      {onBackToHub && (
        <button
          type="button"
          role="menuitem"
          className={styles.item}
          data-testid="bot-menu-hub"
          onClick={act(onBackToHub)}
        >
          <Icon icon={IconLayoutGrid} size={15} className={styles.itemIcon} />
          <span className={styles.itemLabel}>{t('ui.bots.back-to-hub')}</span>
        </button>
      )}
    </div>,
    document.body,
  );
};

export const BotTitleBarTrigger: React.FC<{ state: BotStudioHeaderState }> = ({ state }) => {
  const [at, setAt] = useState<{ x: number; y: number } | null>(null);
  const btn = useRef<HTMLButtonElement>(null);

  const openMenu = () => {
    const rect = btn.current?.getBoundingClientRect();
    if (!rect) return;
    setAt({ x: rect.left, y: rect.bottom + 6 });
  };

  return (
    <>
      <button
        ref={btn}
        type="button"
        className="app-titlebar-session-trigger"
        aria-label={[state.name, t('ui.bots.bot-settings')].filter(Boolean).join(' · ')}
        aria-haspopup="menu"
        aria-expanded={Boolean(at)}
        data-testid="titlebar-bot-menu"
        onKeyDown={(e) => {
          if (e.key !== 'ArrowDown') return;
          e.preventDefault();
          openMenu();
        }}
        onClick={() => {
          if (at) setAt(null);
          else openMenu();
        }}
      >
        <span className="app-titlebar-session">
          <BotAvatar
            seed={state.botId || state.name}
            icon={state.icon}
            size="xs"
            pointerFollow
            pointerRangePx={220}
            mood={state.mood}
            expression={state.expression}
            badge={!state.enabled ? 'disabled' : state.running ? 'running' : 'none'}
          />
          <span className="app-titlebar-session-name" title={state.name}>
            {state.name}
          </span>
          {state.botTab !== 'chat' && (
            <span className="app-titlebar-session-cwd">{t(SUBVIEW_TITLE_KEY[state.botTab])}</span>
          )}
          {!state.enabled && state.botTab === 'chat' && (
            <span className="app-titlebar-session-cwd">{t('ui.bots.filter-disabled')}</span>
          )}
          {state.dirty && <span className={styles.dirtyDot} aria-hidden="true" />}
          <Icon icon={IconChevronDown} size={16} className="app-titlebar-session-chevron" />
        </span>
      </button>
      {at && (
        <BotActionPopoverMenu
          x={at.x}
          y={at.y}
          dirty={state.dirty}
          anchor={btn}
          onDismiss={() => setAt(null)}
          onOpenSettings={state.onToggleSettings}
          onOpenDag={() => state.onSelectTab('dag')}
          onOpenRuns={() => state.onSelectTab('runs')}
          onOpenLedger={() => state.onSelectTab('ledger')}
          onBackToHub={state.onBackToHub}
        />
      )}
    </>
  );
};
