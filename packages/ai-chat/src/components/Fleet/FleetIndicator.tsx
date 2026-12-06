import { Icon, t } from '@nomi-ai/ui';
import { IconBinaryTree2 as SwarmIcon, IconChevronRight, IconGauge } from '@tabler/icons-react';
import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { formatBytes, formatCpu, summarize, type FleetState } from '../../services/fleetClient';
import { SIDEBAR_ICONS } from '../Sidebar/icons';

import { agentTitle, UsageLine } from './AgentCard';
import styles from './Fleet.module.css';

/** 浮层里最多列几个正在跑的 */
const POPOVER_MAX = 6;
const GAP = 6;
const EDGE = 8;

/**
 * 标题栏右侧的负载指示：「在跑的数量 · 占用」，负载高时变色；点开是小浮层，列出正在跑的与要你处理的，
 * 底部进完整看板。浮层挂到 body 上（标题栏整条可拖动，放在原地点不到），贴在按钮下方右对齐。
 */
export const FleetIndicator: React.FC<{
  state: FleetState | null;
  swarmClusterCount?: number;
  onOpenBoard: () => void;
  onOpenSwarms?: () => void;
  onOpenTasks?: () => void;
  tasksOpen?: boolean;
  tasksRunning?: number;
  tasksNeedsYou?: number;
  /** 浮层开关（开着时宿主加快刷新） */
  onOpenChange: (open: boolean) => void;
  /** 已经在看板上：浮层不再提供「Agents」跳转 */
  boardOpen?: boolean;
  chatName?: (conversationId: string) => string;
}> = ({
  state,
  swarmClusterCount = 0,
  onOpenBoard,
  onOpenSwarms,
  onOpenTasks,
  tasksOpen,
  tasksRunning = 0,
  tasksNeedsYou = 0,
  onOpenChange,
  boardOpen,
  chatName,
}) => {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const [pos, setPos] = useState<React.CSSProperties>({ visibility: 'hidden' });
  const sum = summarize(state);

  const setOpenBoth = (v: boolean) => {
    setOpen(v);
    onOpenChange(v);
  };

  useLayoutEffect(() => {
    if (!open || !btn.current || !pop.current) return;
    const a = btn.current.getBoundingClientRect();
    const w = pop.current.offsetWidth;
    const left = Math.max(EDGE, Math.min(a.right - w, window.innerWidth - EDGE - w));
    setPos({ left, top: a.bottom + GAP });
  }, [open, state]);

  useEffect(() => {
    if (!open) return;
    pop.current?.querySelector<HTMLElement>('button')?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return;
      e.preventDefault();
      setOpen(false);
      onOpenChange(false);
      btn.current?.focus();
    };
    const onDown = (e: MouseEvent) => {
      const n = e.target as Node;
      if (pop.current?.contains(n) || btn.current?.contains(n)) return;
      setOpen(false);
      onOpenChange(false);
    };
    window.addEventListener('keydown', onKey);
    window.addEventListener('mousedown', onDown);
    const showTasksNav = Boolean(onOpenTasks && !tasksOpen);
    const showBoardNav = !boardOpen;
    const showSwarmsNav = Boolean((swarmClusterCount > 0 || !boardOpen) && onOpenSwarms);
    const hasNav = showTasksNav || showBoardNav || showSwarmsNav;

    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('mousedown', onDown);
    };
  }, [open, onOpenChange]);

  if (!state) return null;
  const total = sum.managedBytes + sum.externalBytes;
  const cpu = formatCpu(state.system.cpuPercent);
  const label = t('ui.cli-monitor.fleet-indicator', sum.running, formatBytes(total), cpu);
  const running = state.agents
    .filter((a) => a.column === 'running' || a.needsYou)
    .sort((a, b) => (b.usage?.rssBytes ?? 0) - (a.usage?.rssBytes ?? 0));

  const showTasksNav = Boolean(onOpenTasks && !tasksOpen);
  const showBoardNav = !boardOpen;
  const showSwarmsNav = Boolean((swarmClusterCount > 0 || !boardOpen) && onOpenSwarms);
  const hasNav = showTasksNav || showBoardNav || showSwarmsNav;

  return (
    <>
      <button
        ref={btn}
        type="button"
        className={styles.indicator}
        data-level={sum.level}
        data-running={sum.running > 0 || undefined}
        aria-label={label}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={() => setOpenBoth(!open)}
        data-testid="fleet-indicator"
      >
        <span className={styles.indicatorSeg}>
          <span className={styles.statusLed} aria-hidden />
          <span>{sum.running}</span>
        </span>
        <span className={styles.indicatorSep} aria-hidden>
          {' · '}
        </span>
        <span className={styles.indicatorSeg}>{formatBytes(total)}</span>
        <span className={styles.indicatorSep} aria-hidden>
          {' · '}
        </span>
        <span className={styles.indicatorSeg}>
          <Icon icon={IconGauge} size={13} />
          <span>{cpu}</span>
        </span>
        {swarmClusterCount > 0 && (
          <>
            <span className={styles.indicatorSep} aria-hidden>
              {' · '}
            </span>
            <span
              className={`${styles.indicatorSeg} ${styles.indicatorSwarm}`}
              data-testid="fleet-indicator-swarm"
            >
              <Icon icon={SwarmIcon} size={12} />
              <span>{swarmClusterCount}</span>
            </span>
          </>
        )}
        {sum.needsYou > 0 && <span className={styles.indicatorDot} aria-hidden />}
      </button>
      {open &&
        createPortal(
          <div
            ref={pop}
            role="dialog"
            aria-label={t('ui.cli-monitor.fleet-board')}
            className={styles.popover}
            style={{ position: 'fixed', ...pos }}
            data-testid="fleet-popover"
          >
            <div className={styles.popoverStatusSection}>
              <div className={styles.popoverHeadRow}>
                <p className={styles.popoverHead}>{t('ui.chat-settings.in-progress')}</p>
                <span className={styles.popoverMeta}>
                  {formatBytes(total)} · {cpu}
                </span>
              </div>
              {running.length ? (
                <ul className={styles.popoverList}>
                  {running.slice(0, POPOVER_MAX).map((a) => (
                    <li key={a.id} className={styles.popoverItem}>
                      <span className={styles.popoverTitle}>{agentTitle(a, chatName)}</span>
                      <UsageLine a={a} />
                    </li>
                  ))}
                </ul>
              ) : (
                <p className={styles.empty}>{t('ui.cli-monitor.fleet-none-running')}</p>
              )}
            </div>
            {hasNav && (
              <>
                <div className={styles.popoverDivider} role="separator" />
                <div className={styles.popoverNav}>
                  {showTasksNav && (
                    <button
                      type="button"
                      className={styles.navRow}
                      onClick={() => {
                        setOpenBoth(false);
                        onOpenTasks?.();
                      }}
                      data-testid="fleet-popover-open-tasks"
                    >
                      <span className={styles.navIcon} aria-hidden>
                        <Icon icon={SIDEBAR_ICONS.tasks} size={16} />
                      </span>
                      <span className={styles.navLabel}>{t('ui.providers-schedule.tasks')}</span>
                      {tasksNeedsYou > 0 ? (
                        <span className={styles.navBadgeAlert}>{tasksNeedsYou}</span>
                      ) : tasksRunning > 0 ? (
                        <span className={styles.navBadgeCount}>{tasksRunning}</span>
                      ) : null}
                      <span className={styles.navArrow} aria-hidden>
                        <Icon icon={IconChevronRight} size={14} />
                      </span>
                    </button>
                  )}
                  {showBoardNav && (
                    <button
                      type="button"
                      className={styles.navRow}
                      onClick={() => {
                        setOpenBoth(false);
                        onOpenBoard();
                      }}
                      data-testid="fleet-popover-open-board"
                    >
                      <span className={styles.navIcon} aria-hidden>
                        <Icon icon={SIDEBAR_ICONS.agents} size={16} />
                      </span>
                      <span className={styles.navLabel}>{t('ui.cli-monitor.fleet')}</span>
                      {sum.needsYou > 0 ? (
                        <span className={styles.navBadgeAlert}>{sum.needsYou}</span>
                      ) : sum.running > 0 ? (
                        <span className={styles.navBadgeCount}>{sum.running}</span>
                      ) : null}
                      <span className={styles.navArrow} aria-hidden>
                        <Icon icon={IconChevronRight} size={14} />
                      </span>
                    </button>
                  )}
                  {showSwarmsNav && (
                    <button
                      type="button"
                      className={styles.navRow}
                      onClick={() => {
                        setOpenBoth(false);
                        onOpenSwarms?.();
                      }}
                      data-testid="fleet-popover-open-swarms"
                    >
                      <span
                        className={styles.navIcon}
                        data-accent={swarmClusterCount > 0 ? 'true' : undefined}
                        aria-hidden
                      >
                        <Icon icon={SwarmIcon} size={16} />
                      </span>
                      <span className={styles.navLabel}>
                        {swarmClusterCount > 0
                          ? t('ui.cli-monitor.fleet-swarms-popover-btn', swarmClusterCount)
                          : t('ui.cli-monitor.fleet-view-swarms')}
                      </span>
                      <span className={styles.navArrow} aria-hidden>
                        <Icon icon={IconChevronRight} size={14} />
                      </span>
                    </button>
                  )}
                </div>
              </>
            )}
          </div>,
          document.body,
        )}
    </>
  );
};
