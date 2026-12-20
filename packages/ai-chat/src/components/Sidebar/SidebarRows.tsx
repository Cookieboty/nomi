import { t, Icon, Tooltip, useLocale } from '@nomi-ai/ui';
import {
  IconBellRinging as SwarmNotifyIcon,
  IconBinaryTree2 as SwarmIcon,
  IconDots as Ellipsis,
  IconLayoutBoard as LayoutBoard,
  IconPinned as Pin,
  IconPinnedOff as PinOff,
} from '@tabler/icons-react';
import React from 'react';
import { type RowComponentProps } from 'react-window';

import type { ConvoOutcome } from '../../contexts/aiChatState';
import type { HarnessTabMeta } from '../../services/harnessClient';
import type { HistorySession } from '../../services/historyClient';
import type { SwarmJoinableSession, SwarmSummary } from '../../services/swarmClient';
import type { ConversationBackend } from '../../types/chat';
import { endpointDisplayName, endpointKeyOf } from '../../utils/endpointBadge';
import { isImeComposing } from '../../utils/keyboard';
import { type ProjectColor, projectColorVar } from '../../utils/projectColors';
import { useIsSessionDragging } from '../../utils/sessionPaneDrag';
import { EndpointIcon } from '../EndpointIcon';

import { historyOrigin, routeInitial, routeTag } from './historyRoute';
import styles from './index.module.css';
import rowStyles from './rows.module.css';
import { badgeLabel, badgeText, isUnreadLive, liveBadge } from './rowVisual';
import type { Meta } from './types';

export const rel = (ts: number) => {
  const d = Date.now() - ts;
  if (d < 60_000) return t('ui.chat-settings.just-now');
  if (d < 3_600_000) return t('ui.chat-settings.min-ago', Math.floor(d / 60_000));
  if (d < 86_400_000) return t('ui.chat-settings.h-ago', Math.floor(d / 3_600_000));
  return t('ui.chat-settings.d-ago', Math.floor(d / 86_400_000));
};

/**
 * 会话行的状态：CLI 标签看标签自己的状态；Nomi 对话没有标签，
 * 由调用方传 running（该会话在 AiChat 的 busyConvos 里）才显示「进行中」，
 * 传 unread（刚跑完一轮还没点进去，或手动「标记为未读」）显示未读。
 * 置顶的会话最近一轮还在跑 / 排队 / 出错 / 有未读时，照样显示那个状态（不压成「已置顶」）。
 */
export function rowLive(
  tab: HarnessTabMeta | undefined,
  running?: boolean,
  unread?: boolean,
  outcome?: ConvoOutcome,
): string {
  const resolved = outcome ?? (unread ? 'done' : undefined);
  const live = liveOf(tab) || (running ? 'running' : (resolved ?? ''));
  if (!live) return '';
  // 置顶的会话：状态比「置顶」更重要 —— 运行中 / 排队 / 出错 / 未读照常显示
  if (tab && tab.status !== 'running' && tab.status !== 'queued' && tab.status !== 'error') {
    if (!(tab.finished || tab.unreadAt || tab.unread > 0 || unread)) return '';
    return live === 'background' || live === 'dormant' ? '' : live;
  }
  return live;
}

export function liveOf(tab: HarnessTabMeta | undefined): string {
  if (!tab) return '';
  if (tab.status === 'running' || tab.status === 'queued' || tab.status === 'error')
    return tab.status;
  // 跑完一轮留下的完成点 / 手动标未读：点进这个会话就消（取消 / 失败不会留）
  if (tab.finished || tab.unreadAt) return 'done';
  if (tab.unread > 0) return 'unread';
  if (tab.background) return 'background';
  return tab.dormant ? 'dormant' : '';
}

/** 行尾角标的读屏 / 可见文字（文案与 @nomi-ai/i18n 同步） */
function badgeLabels() {
  return {
    running: t('ui.chat-settings.in-progress'),
    queued: t('ui.mascot-theme.queued'),
    done: t('ui.foundation.done'),
    error: t('ui.chat-settings.error'),
    stopped: t('ui.chat-settings.stopped'),
    unread: t('ui.cli-monitor.unread-state'),
  };
}

/**
 * 行标题左侧常驻的 agent 底座图标：跟随接管 / 切回底座换图形。
 * 每一行都画自己那一行的底座，不再只在当前会话显示。
 */
const LeadBackendIcon: React.FC<{ backend: ConversationBackend | undefined }> = ({ backend }) => {
  if (!backend) return null;
  return (
    <span
      className={styles.threadLeadIcon}
      data-testid="thread-backend"
      data-endpoint={backend}
      role="img"
      aria-label={t('ui.cli-monitor.active-backend', endpointDisplayName(backend))}
    >
      <EndpointIcon backend={endpointKeyOf(backend)} size={14} variant="color" decorative />
    </span>
  );
};

/** 行内操作的图标（描边，随文字色） */
const PinIcon = () => <Icon icon={Pin} size={14} />;
const UnpinIcon = () => <Icon icon={PinOff} size={14} />;
const MoreIcon = () => <Icon icon={Ellipsis} size={14} />;

export interface RowActionHandlers {
  /** 置顶 / 取消置顶（改标题在悬停卡片里点标题） */
  onPin?: () => void;
  pinned?: boolean;
  /** 「更多」按钮本身：菜单锚在它下方，再点它关掉菜单 */
  onMore: (anchor: HTMLElement) => void;
}

/**
 * 行尾仅显示置顶 / 更多。悬浮、行内键盘焦点时显示；
 * 删除保留在更多菜单中，沿用原有确认流程。
 */
export const RowActions: React.FC<RowActionHandlers & { kind: 'conv' | 'tab' | 'hist' }> = ({
  onPin,
  pinned,
  onMore,
}) => {
  const pinLabel = pinned ? t('ui.knowledge-local.unpin') : t('ui.cli-monitor.pin-chat');
  return (
    <div
      className={styles.rowActions}
      role="group"
      aria-label={t('ui.cli-monitor.conversation-actions')}
      data-testid="row-actions"
    >
      {onPin && (
        <button
          type="button"
          className={styles.rowBtn}
          aria-label={pinLabel}
          aria-pressed={pinned}
          onClick={onPin}
          data-testid="row-pin"
        >
          {pinned ? <UnpinIcon /> : <PinIcon />}
        </button>
      )}
      <button
        type="button"
        className={styles.rowBtn}
        aria-label={t('ui.cli-monitor.more-actions')}
        aria-haspopup="menu"
        onClick={(e) => onMore(e.currentTarget)}
        data-testid="row-more"
      >
        <MoreIcon />
      </button>
    </div>
  );
};

const ThreadItemImpl: React.FC<{
  c: Meta;
  active: boolean;
  tab?: HarnessTabMeta;
  /** Nomi 对话正在回复（没有标签，状态从 AiChat 的 busyConvos 来） */
  running?: boolean;
  /** 未读：刚跑完一轮还没点进去看（doneConvos）或手动标为未读（unreadConvos） */
  done?: boolean;
  /** 最近一轮结束的结果（done / error / stopped） */
  outcome?: ConvoOutcome;
  onOpen: (id: string) => void;
  onCtx: (id: string, e: React.MouseEvent) => void;
  renaming?: boolean;
  onRename?: (id: string, name: string | null) => void;
  /** 行内的置顶 / 取消置顶 */
  onPinToggle?: (id: string) => void;
  onMore?: (id: string, anchor: HTMLElement) => void;
  /** 悬停 / 聚焦：el 为 null 时收起详情卡片 */
  onPeek?: (id: string, el: HTMLElement | null) => void;
  /** 按下拖出分屏 */
  onDragPointerDown?: (id: string, e: React.PointerEvent) => void;
  /**
   * 这一行实际使用的 agent 底座：每行标题左侧常驻它的图标，
   * 换底座（接管 / 切回 Nomi）时图标跟着换。
   */
  backend?: ConversationBackend;
  swarm?: SwarmSummary;
  joinable?: boolean;
  joinableRolePrompt?: string;
  unreadSwarmNotifyCount?: number;
  /**
   * 「已置顶」分区里的行：行尾不再重复画图钉（分区标题已经说明），
   * 标题前换成项目的轻量名字角标，保留归属上下文。
   */
  pinnedSection?: boolean;
  /** 这一行所在项目名（「已置顶」分区的角标用） */
  projectName?: string;
  /** 这一行所在项目颜色（「已置顶」分区的角标点用） */
  projectColor?: ProjectColor;
  /** 项目树里的会话行：左侧让出一点内边距，行首状态点 / 底座图标不贴住树形导引线 */
  tree?: boolean;
  /** 关联 Studio 文档/条目数量（由父级统一订阅后按行下传，避免每行订阅外部 store） */
  studioCount?: number;
  style?: React.CSSProperties;
}> = ({
  c,
  active,
  tab,
  running,
  done,
  outcome,
  onOpen,
  onCtx,
  renaming,
  onRename,
  onPinToggle,
  onMore,
  onPeek,
  onDragPointerDown,
  backend,
  swarm,
  joinable = false,
  joinableRolePrompt,
  unreadSwarmNotifyCount = 0,
  pinnedSection = false,
  projectName,
  projectColor,
  tree = false,
  studioCount = 0,
  style,
}) => {
  // 语言切换时重渲染：memo 挡住了根组件的更新，这里自己订阅（#140）
  useLocale();
  const dragging = useIsSessionDragging(c.id);
  const cls = `${styles.thread} ${active ? styles.threadActive : ''}`;
  const live = rowLive(tab, running, done, outcome);
  // 每行标题左侧常驻自己的底座图标：一眼看出这行跑在哪个 agent 上（不再只给当前会话画）
  const leadBackend = backend;
  // 「已置顶」分区里有项目名角标：前面不再画底座图标，把位置让给角标（否则一行两个图标）
  const showLeadIcon = Boolean(leadBackend) && !(pinnedSection && projectName);
  const layout = showLeadIcon ? 'icon' : 'plain';
  const unread = isUnreadLive(live);
  const badge = liveBadge(live);
  const labels = badge ? badgeLabels() : undefined;
  const badgeKind = badge;
  // 行尾的状态角标：运行的转圈、排队的字样、出错的警示、未读的实心点……读屏文字常驻
  const liveBadgeEl =
    badgeKind && labels ? (
      <span
        className={rowStyles.threadLiveBadge}
        data-live={live}
        data-kind={badgeKind}
        data-testid="thread-live"
      >
        {badgeKind === 'unread' ? (
          <span className={rowStyles.threadUnreadDot} aria-hidden />
        ) : (
          <span className={rowStyles.threadLiveIcon} aria-hidden>
            {badgeKind === 'running' ? (
              <span className={rowStyles.spinner} />
            ) : badgeKind === 'error' ? (
              '!'
            ) : (
              badgeText(badgeKind, labels)
            )}
          </span>
        )}
        <span className={styles.srOnly}>{badgeLabel(live, labels)}</span>
      </span>
    ) : null;
  const dotColor = projectColorVar(projectColor);
  const projectBadge =
    pinnedSection && projectName ? (
      <span className={rowStyles.threadProjectBadge} data-testid="thread-project-badge">
        {dotColor && (
          <span
            className={rowStyles.threadProjectDot}
            style={{ background: dotColor }}
            data-testid="thread-project-dot"
            aria-hidden
          />
        )}
        <span className={rowStyles.threadProjectName}>{projectName}</span>
      </span>
    ) : null;
  if (renaming) {
    return (
      <div
        className={cls}
        style={style}
        data-layout={layout}
        data-in-tree={tree || undefined}
        data-testid="history-item"
        data-backend={c.backend}
      >
        {showLeadIcon ? <LeadBackendIcon backend={leadBackend} /> : null}
        <input
          className={styles.renameInput}
          data-testid="conversation-rename-input"
          defaultValue={c.name ? t(c.name) : ''}
          aria-label={t('ui.cli-monitor.rename')}
          maxLength={60}
          autoFocus
          onFocus={(e) => e.currentTarget.select()}
          onBlur={(e) => onRename?.(c.id, e.currentTarget.value.trim() || null)}
          onKeyDown={(e) => {
            e.stopPropagation();
            if (e.key === 'Enter' && !isImeComposing(e.nativeEvent))
              onRename?.(c.id, e.currentTarget.value.trim() || null);
            if (e.key === 'Escape') onRename?.(c.id, null);
          }}
        />
      </div>
    );
  }
  return (
    <div
      className={styles.row}
      style={style}
      data-active={active || undefined}
      data-dragging={dragging || undefined}
      data-testid="conversation-row"
      data-pinned={c.pinnedAt ? true : undefined}
      onMouseEnter={onPeek ? (e) => onPeek(c.id, e.currentTarget) : undefined}
      onMouseLeave={onPeek ? () => onPeek(c.id, null) : undefined}
    >
      <button
        className={cls}
        onPointerDown={onDragPointerDown ? (e) => onDragPointerDown(c.id, e) : undefined}
        onClick={() => {
          onPeek?.(c.id, null);
          void onOpen(c.id);
        }}
        onContextMenu={(e) => {
          onPeek?.(c.id, null);
          onCtx(c.id, e);
        }}
        data-layout={layout}
        data-in-tree={tree || undefined}
        data-testid="history-item"
        data-backend={c.backend}
        data-conversation-id={c.id}
        data-live={live || undefined}
        data-unread={unread || undefined}
      >
        {showLeadIcon ? <LeadBackendIcon backend={leadBackend} /> : null}
        <span className={rowStyles.threadMain}>
          {projectBadge}
          {c.botOrigin?.botName ? (
            <span className={rowStyles.threadBotBadge} data-testid="thread-bot-origin-badge">
              {t('ui.bots.bot-origin-badge', c.botOrigin.botName)}
            </span>
          ) : null}
          <span className={styles.threadName}>
            {c.name ? t(c.name) : t('ui.chat-settings.new-chat')}
          </span>
        </span>
        {/* 行尾：状态角标（未读 / 出错 / 停止）、跨对话通知、蜂群徽标与置顶标记；悬停时让位给行内操作 */}
        {liveBadgeEl ||
        c.pinnedAt ||
        swarm ||
        joinable ||
        unreadSwarmNotifyCount > 0 ||
        studioCount > 0 ? (
          <span className={styles.threadTail}>
            {liveBadgeEl}
            {studioCount > 0 && (
              <span className={rowStyles.threadStudioBadge} data-testid="thread-studio-badge">
                <Icon icon={LayoutBoard} size={12} />
                <span>{studioCount}</span>
              </span>
            )}
            {unreadSwarmNotifyCount > 0 && (
              <span
                className={styles.threadSwarmNotify}
                title={t('ui.session-workspace.swarm-inbox-sidebar-badge', unreadSwarmNotifyCount)}
                data-testid="thread-swarm-notify-badge"
              >
                <Icon icon={SwarmNotifyIcon} size={12} />
                <span>{unreadSwarmNotifyCount}</span>
              </span>
            )}
            {swarm && (
              <span
                className={styles.threadSwarm}
                data-active={swarm.status === 'active' || undefined}
                data-testid="thread-swarm-badge"
              >
                <Icon icon={SwarmIcon} size={12} />
                {swarm.status === 'active' && swarm.activeWorkerCount > 0 ? (
                  <span>
                    {t('ui.session-workspace.swarm-sidebar-badge-active', swarm.activeWorkerCount)}
                  </span>
                ) : (
                  <span className={styles.srOnly}>
                    {t('ui.session-workspace.swarm-sidebar-badge')}
                  </span>
                )}
              </span>
            )}
            {!swarm && joinable && (
              <Tooltip
                content={
                  joinableRolePrompt
                    ? `${t('ui.session-workspace.swarm-joinable-badge-tip')}：${joinableRolePrompt}`
                    : t('ui.session-workspace.swarm-joinable-badge-tip')
                }
              >
                <span
                  className={styles.threadSwarmJoinable}
                  aria-label={t('ui.session-workspace.swarm-joinable-tag')}
                  data-testid="thread-swarm-joinable-badge"
                >
                  <Icon icon={SwarmIcon} size={12} />
                  <span className={styles.srOnly}>
                    {t('ui.session-workspace.swarm-joinable-tag')}
                  </span>
                </span>
              </Tooltip>
            )}
            {c.pinnedAt && !pinnedSection && (
              <span
                className={styles.threadPin}
                data-testid="thread-pinned"
                title={t('ui.knowledge-local.pinned-state')}
              >
                <Icon icon={Pin} size={12} />
                <span className={styles.srOnly}>{t('ui.knowledge-local.pinned-state')}</span>
              </span>
            )}
          </span>
        ) : (
          <span />
        )}
      </button>
      {onMore && (
        <RowActions
          kind={c.tabId ? 'tab' : 'conv'}
          onPin={onPinToggle ? () => onPinToggle(c.id) : undefined}
          pinned={Boolean(c.pinnedAt)}
          onMore={(r) => onMore(c.id, r)}
        />
      )}
    </div>
  );
};

/** Memoized: a sidebar rerender only rerenders rows whose props changed. */
export const ThreadItem = React.memo(ThreadItemImpl);

export type VirtualProps = {
  items: Meta[];
  current?: string;
  tabById: Map<string, HarnessTabMeta>;
  /** 正在回复的 Nomi 会话 id（Nomi 对话没有标签，状态只能从这里取） */
  runningIds?: ReadonlySet<string>;
  /** 未读的 Nomi 会话 id（刚跑完一轮还没看 + 手动标为未读） */
  doneIds?: ReadonlySet<string>;
  /** Nomi 会话最近一轮结束状态 */
  outcomes?: Readonly<Record<string, ConvoOutcome>>;
  open: (id: string) => void;
  onCtx: (id: string, e: React.MouseEvent) => void;
  renamingId: string | null;
  onRename: (id: string, name: string | null) => void;
  onPinToggle: (id: string) => void;
  onMore: (id: string, anchor: HTMLElement) => void;
  onPeek?: (id: string, el: HTMLElement | null) => void;
  onDragPointerDown?: (id: string, e: React.PointerEvent) => void;
  /** 会话 id → 这一行实际使用的底座（行标题左侧常驻图标） */
  backends?: ReadonlyMap<string, ConversationBackend>;
  /** 会话 id → 关联的蜂群摘要 */
  swarms?: ReadonlyMap<string, SwarmSummary>;
  /** 会话 id → 已标记可被蜂群待命的会话 */
  swarmJoinables?: ReadonlyMap<string, SwarmJoinableSession>;
  /** 会话 id → 未读跨对话通知数 */
  swarmInboxCounts?: ReadonlyMap<string, number>;
  /** 会话 id → 项目名（「已置顶」分区行上的角标） */
  projectNames?: ReadonlyMap<string, string>;
  /** 会话 id → 项目颜色（「已置顶」分区行上的角标点） */
  projectColors?: ReadonlyMap<string, ProjectColor>;
  /** 会话 id → Studio 摘要映射（由列表容器单次订阅下传） */
  studioBySession?: Readonly<Record<string, { itemCount: number; docCount: number }>>;
};

/** react-window 2 already memoizes rowComponent (shallow props compare); no extra memo here. */
export const VirtualRow = ({
  index,
  style,
  items,
  current,
  tabById,
  runningIds,
  doneIds,
  outcomes,
  open,
  onCtx,
  renamingId,
  onRename,
  onPinToggle,
  onMore,
  onPeek,
  onDragPointerDown,
  backends,
  swarms,
  swarmJoinables,
  swarmInboxCounts,
  projectNames,
  projectColors,
  studioBySession,
  ariaAttributes,
}: RowComponentProps<VirtualProps>) => {
  const c = items[index]!;
  const studioBucket = studioBySession?.[c.id];
  const studioCount = studioBucket ? studioBucket.itemCount || studioBucket.docCount : 0;
  return (
    <div style={style} {...ariaAttributes}>
      <ThreadItem
        c={c}
        active={c.id === current}
        tab={c.tabId ? tabById.get(c.tabId) : undefined}
        running={c.tabId ? undefined : runningIds?.has(c.id)}
        done={c.tabId ? undefined : doneIds?.has(c.id)}
        outcome={c.tabId ? undefined : outcomes?.[c.id]}
        onOpen={open}
        onCtx={onCtx}
        renaming={renamingId === c.id}
        onRename={onRename}
        onPinToggle={onPinToggle}
        onMore={onMore}
        onPeek={onPeek}
        onDragPointerDown={onDragPointerDown}
        backend={backends?.get(c.id)}
        swarm={c.tabId ? undefined : swarms?.get(c.id)}
        joinable={c.tabId ? false : Boolean(swarmJoinables?.has(c.id))}
        joinableRolePrompt={c.tabId ? undefined : swarmJoinables?.get(c.id)?.rolePrompt}
        unreadSwarmNotifyCount={c.tabId ? 0 : (swarmInboxCounts?.get(c.id) ?? 0)}
        projectName={projectNames?.get(c.id)}
        projectColor={projectColors?.get(c.id)}
        studioCount={studioCount}
      />
    </div>
  );
};

/**
 * 「本机历史」里的一行（磁盘上的 CLI 会话）：点开在标签里打开；右键 / 「更多」出菜单；
 * 没有重命名，删除 = 把 CLI 的会话记录移到废纸篓。
 */
export const HistoryRow: React.FC<{
  h: HistorySession;
  /** 正在打开这一条 */
  busy: boolean;
  onOpen: () => void;
  /** 在 (x, y) 打开这一行的菜单（右键或「更多」） */
  onMenu: (x: number, y: number, anchor?: HTMLElement) => void;
}> = ({ h, busy, onOpen, onMenu }) => {
  const tag = routeTag(h);
  return (
    <div className={`${styles.row} ${styles.histRow}`} data-testid="history-session-row">
      <button
        type="button"
        className={styles.thread}
        data-testid="history-session-item"
        data-layout="plain"
        data-backend={h.backend}
        data-session-id={h.sessionId}
        data-cwd-missing={h.cwdMissing || undefined}
        aria-busy={busy}
        onClick={onOpen}
        onContextMenu={(e) => {
          e.preventDefault();
          onMenu(e.clientX, e.clientY);
        }}
      >
        {/* 标签放在标题格里 */}
        <span className={styles.histTitle}>
          <span
            className={styles.threadName}
            title={[
              h.title,
              h.cwd,
              ...(h.cwdMissing ? [t('ui.cli-monitor.project-folder-missing')] : []),
              ...historyOrigin(h),
            ]
              .filter(Boolean)
              .join('\n')}
          >
            {h.title}
          </span>
          {tag && (
            <span className={styles.histTag} aria-label={tag} data-testid="history-route-tag">
              {routeInitial(h)}
            </span>
          )}
        </span>
        <span className={styles.threadTail}>
          <span className={styles.threadEp} aria-hidden>
            <EndpointIcon backend={h.backend} size={12} decorative />
          </span>
          <span className={styles.threadTime}>{rel(h.updatedAt)}</span>
        </span>
      </button>
      <RowActions
        kind="hist"
        onMore={(a) => {
          const r = a.getBoundingClientRect();
          onMenu(r.right - 184, r.bottom + 2, a);
        }}
      />
    </div>
  );
};
