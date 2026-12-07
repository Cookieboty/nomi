/**
 * 会话行状态的视觉映射（纯函数，行组件、悬停卡片与测试共用）。
 *
 * 状态不再只靠行首那一枚 6px 小圆点：
 *   · 运行中 / 排队：行变（脉冲高亮），标题前一枚旋转的小圈 + 文字
 *   · 完成待看 / 未读：标题加粗（600），行尾一枚高对比度圆点 / 角标
 *   · 出错：行尾红色警示角标；已停止：灰色小徽标（与「完成」区分开）
 * 这些可见元素与行尾操作都在同一块区域里：悬停 / 键盘焦点时让位给操作按钮。
 */
import type { ConvoOutcome } from '../../contexts/aiChatState';

/** 行的运行状态（行首小点 / 行尾角标 / 读屏文字共用） */
export type LiveStatus = '' | 'running' | 'queued' | 'done' | 'error' | 'stopped' | 'unread';

/** 会显示状态的行：其余（background / dormant / 空）按普通行画 */
export const LIVE_STATES: ReadonlySet<string> = new Set<LiveStatus>([
  'running',
  'queued',
  'done',
  'error',
  'stopped',
  'unread',
]);

/** 还没看过的行：标题加粗 + 行尾未读角标（运行中 / 出错有自己的标识，不重复画） */
export function isUnreadLive(live: string): boolean {
  return live === 'done' || live === 'unread';
}

/** 行尾状态角标：运行中 / 排队 / 出错 / 停止 / 未读各一枚，读屏文字常驻 */
export type LiveBadgeKind = 'running' | 'queued' | 'error' | 'stopped' | 'unread';

export function liveBadge(live: string): LiveBadgeKind | null {
  switch (live) {
    case 'running':
    case 'queued':
    case 'error':
    case 'stopped':
      return live;
    case 'done':
    case 'unread':
      return 'unread';
    default:
      return null;
  }
}

/**
 * 行尾角标上的文字：只在有字数意义的角标里显示（排队 / 停止各两字），其余画图形。
 * 返回 null 表示只画图形与读屏文字。
 */
export function badgeText(kind: LiveBadgeKind, labels: BadgeLabels): string | null {
  switch (kind) {
    case 'queued':
      return labels.queued;
    case 'stopped':
      return labels.stopped;
    default:
      return null;
  }
}

export interface BadgeLabels {
  running: string;
  queued: string;
  done: string;
  error: string;
  stopped: string;
  unread: string;
}

/** 角标的读屏文字（含「未读」与「已完成」：两者显示同一枚圆点，读屏各说各的） */
export function badgeLabel(live: string, labels: BadgeLabels): string {
  switch (live) {
    case 'running':
      return labels.running;
    case 'queued':
      return labels.queued;
    case 'error':
      return labels.error;
    case 'stopped':
      return labels.stopped;
    case 'done':
      return labels.done;
    case 'unread':
      return labels.unread;
    default:
      return '';
  }
}

/** 最近一轮结束结果 → 行状态（没有结果时为空） */
export function outcomeLive(outcome: ConvoOutcome | undefined): string {
  return outcome ?? '';
}
