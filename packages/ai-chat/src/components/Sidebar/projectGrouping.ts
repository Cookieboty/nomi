/**
 * 侧栏「按项目」分组：分组来自项目列表（没有会话的项目也显示），会话按 projectId 归进去——
 * Nomi 对话看会话自己的，CLI 会话看它的标签。没有项目（或项目已被移除）的会话放在「其他对话」里。
 * 分组按组内最近一次更新排序，没有会话的项目按它自己的更新时间。
 *
 * 置顶的会话统一收进侧栏最上面的「已置顶」分区（按 pinnedAt 倒序），并从所属项目 /「其他对话」里
 * 去掉（去重，不重复出现）；只有「已置顶」分区自己收起时才留在原来的组里，免得折叠的项目里找不到它。
 */
import { useMemo } from 'react';

import type { HarnessTabMeta } from '../../services/harnessClient';
import { projectTitle, type Project } from '../../services/projects';
import type { ConversationBackend } from '../../types/chat';

import type { Meta } from './types';

export interface ProjectGroup {
  /** 项目 id：分组键与折叠记录的键 */
  key: string;
  project: Project;
  /** 悬停提示：项目名 + 全部文件夹 */
  title: string;
  items: Meta[];
  /** 跨 Nomi 与所有 CLI 的总聊天会话数（不含已归档） */
  totalChats: number;
  /** 项目置顶时间戳（有值时排在侧栏项目列表最前） */
  pinnedAt?: number;
  /** 组内最近一次更新（没有会话时是项目的更新时间） */
  updatedAt: number;
}

/**
 * 置顶的会话排到最前（后置顶的在上，按 pinnedAt 倒序），其余保持原来的先后（最近更新在上）。
 * 稳定排序：没有置顶时原样返回同一个数组。
 */
export function pinnedFirst<T extends Pick<Meta, 'pinnedAt'>>(items: readonly T[]): T[] {
  const pinned = items.filter((m) => m.pinnedAt);
  if (!pinned.length) return items as T[];
  pinned.sort((a, b) => (b.pinnedAt ?? 0) - (a.pinnedAt ?? 0));
  return [...pinned, ...items.filter((m) => !m.pinnedAt)];
}

/**
 * 「已置顶」分区里的会话：所有置顶的会话，按 pinnedAt 倒序（后置顶的在上）。
 * 结果只含置顶的；没有置顶时返回同一个空数组（引用稳定，调用方 memo 不白跑）。
 */
export function collectPinned<T extends Pick<Meta, 'pinnedAt'>>(items: readonly T[]): T[] {
  const pinned = items.filter((m) => m.pinnedAt);
  if (!pinned.length) return pinned as T[];
  return pinned.sort((a, b) => (b.pinnedAt ?? 0) - (a.pinnedAt ?? 0));
}

/**
 * items 已按 updatedAt 倒序；projectOf 取会话的项目 id（没有返回 undefined）。
 * 返回的 groups 与 rest 内部都保持原来的先后顺序；置顶的项目排在最前（后置顶的在上）。
 *
 * pinnedInSection：置顶的会话已经在顶部「已置顶」分区里列过 —— 从项目组与「其他对话」里去掉（去重）
 */
export function groupByProject(
  items: readonly Meta[],
  projects: readonly Project[],
  projectOf: (m: Meta) => string | undefined,
  opts?: {
    allItems?: readonly Meta[];
    pinnedProjects?: Readonly<Record<string, number>>;
    /** 过滤视图（CLI 模式按 agent 筛选）时把没会话的项目也隐藏掉 */
    dropEmpty?: boolean;
    /** 置顶的会话已在顶部「已置顶」分区里显示：这里不再重复列 */
    pinnedInSection?: boolean;
  },
): { groups: ProjectGroup[]; rest: Meta[] } {
  const byKey = new Map<string, ProjectGroup>();
  for (const p of projects) {
    byKey.set(p.id, {
      key: p.id,
      project: p,
      title: projectTitle(p),
      items: [],
      totalChats: 0,
      pinnedAt: opts?.pinnedProjects?.[p.id],
      updatedAt: 0,
    });
  }
  const rest: Meta[] = [];
  const dedupe = opts?.pinnedInSection === true;
  for (const m of items) {
    const g = byKey.get(projectOf(m) ?? '');
    if (!g) {
      if (!(dedupe && m.pinnedAt)) rest.push(m);
      continue;
    }
    if (dedupe && m.pinnedAt) continue;
    g.items.push(m);
    if (m.updatedAt > g.updatedAt) g.updatedAt = m.updatedAt;
  }
  const allUpdatedAt = new Map<string, number>();
  if (opts?.allItems) {
    for (const m of opts.allItems) {
      const g = byKey.get(projectOf(m) ?? '');
      if (!g) continue;
      g.totalChats += 1;
      if (m.updatedAt > (allUpdatedAt.get(g.key) ?? 0)) allUpdatedAt.set(g.key, m.updatedAt);
    }
  } else {
    for (const g of byKey.values()) g.totalChats = g.items.length;
  }
  for (const g of byKey.values()) {
    // 有会话时 g.updatedAt 已是组内最新；没有会话（或会话全在「已置顶」里）用全量视图的最新活动
    if (!g.items.length) g.updatedAt = allUpdatedAt.get(g.key) || g.project.updatedAt;
  }
  const groups = [...byKey.values()]
    .filter((g) => !opts?.dropEmpty || g.items.length > 0)
    .sort((a, b) => {
      if (a.pinnedAt && b.pinnedAt) return b.pinnedAt - a.pinnedAt;
      if (a.pinnedAt) return -1;
      if (b.pinnedAt) return 1;
      return b.updatedAt - a.updatedAt;
    });
  return { groups, rest };
}

/** 侧栏用：enabled = 「按项目分组」开着 */
export function useProjectGrouping(
  visible: readonly Meta[],
  projects: readonly Project[],
  tabById: Map<string, HarnessTabMeta>,
  enabled: boolean,
  allItems?: readonly Meta[],
  pinnedProjects?: Readonly<Record<string, number>>,
  /** 过滤视图（CLI 模式按 agent 筛选）：没会话的项目不占位置 */
  dropEmpty = false,
  /** 置顶的会话已在顶部「已置顶」分区里显示：项目组与「其他对话」里不重复列 */
  pinnedInSection = false,
): { groups: ProjectGroup[]; rest: Meta[]; pinned: Meta[]; grouped: boolean } {
  const r = useMemo(
    () =>
      groupByProject(
        visible,
        projects,
        (m) => m.projectId ?? (m.tabId ? tabById.get(m.tabId)?.projectId : undefined),
        { allItems, pinnedProjects, dropEmpty, pinnedInSection },
      ),
    [visible, projects, tabById, allItems, pinnedProjects, dropEmpty, pinnedInSection],
  );
  // noUncheckedIndexedAccess：空视图时也返回同一份空数组，引用稳定
  const pinned = useMemo(() => collectPinned(visible) ?? [], [visible]);
  return { ...r, pinned, grouped: enabled };
}

/** 项目上的「新建」用哪个端：普通模式只有 Nomi；开发模式沿用该项目最近一个会话的端 */
export function projectBackend(g: ProjectGroup, isNormal: boolean): ConversationBackend {
  return isNormal ? 'nomi' : (g.items[0]?.backend ?? 'nomi');
}
