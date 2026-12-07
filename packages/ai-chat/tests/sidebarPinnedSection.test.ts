/**
 * #503 顶部「已置顶」分区：置顶的会话按 pinnedAt 倒序集中列出，并从项目组 /「其他对话」里去重。
 * 这里只测分组纯函数（渲染见 sidebarProjectGroups 的「sidebar pinned sessions」）。
 */
import { describe, expect, it } from 'vitest';

import {
  collectPinned,
  groupByProject,
  pinnedFirst,
} from '../src/components/Sidebar/projectGrouping';
import type { Project } from '../src/services/projects';

const proj = (id: string, name: string): Project => ({
  id,
  name,
  primary: `/work/${name}`,
  folders: [],
  createdAt: 1,
  updatedAt: 1,
});
const PROJECTS = [proj('p_app', 'app'), proj('p_api', 'api'), proj('p_empty', 'empty')];

const m = (id: string, updatedAt: number, projectId?: string, pinnedAt?: number) =>
  ({ id, name: id, backend: 'nomi', createdAt: 0, updatedAt, projectId, pinnedAt }) as never;
const ids = (xs: readonly unknown[]) => xs.map((x) => (x as { id: string }).id);

describe('collectPinned', () => {
  it('只收置顶的，按 pinnedAt 倒序（后置顶的在上），顺序相同保持原先后', () => {
    const items = [
      m('a', 9),
      m('b', 8, 'p_app', 10),
      m('c', 7),
      m('d', 6, undefined, 20),
      m('e', 5, 'p_api', 10),
    ];
    expect(ids(collectPinned(items))).toEqual(['d', 'b', 'e']);
  });

  it('没有置顶时返回空数组（引用稳定，memo 不白跑）', () => {
    const items = [m('a', 9), m('b', 8)];
    expect(collectPinned(items)).toEqual([]);
    expect(collectPinned([])).toEqual([]);
  });

  it('不修改传入的数组', () => {
    const items = [m('a', 1, undefined, 5), m('b', 2, undefined, 9)];
    collectPinned(items);
    expect(ids(items)).toEqual(['a', 'b']);
  });
});

describe('groupByProject + pinnedInSection', () => {
  const items = [
    m('a1', 9, 'p_app'),
    m('a2', 8, 'p_app', 100),
    m('l1', 7),
    m('l2', 6, undefined, 50),
  ];

  it('去重：置顶的会话只出现在「已置顶」，项目组与「其他对话」里不再列', () => {
    const { groups, rest } = groupByProject(items, PROJECTS, (x) => x.projectId, {
      pinnedInSection: true,
    });
    const app = groups.find((g) => g.key === 'p_app')!;
    expect(ids(app.items)).toEqual(['a1']);
    expect(ids(rest)).toEqual(['l1']);
    // 项目组按组内最近活动排序：有置顶被挪走后仍是 p_app 有会话
    expect(groups[0]!.key).toBe('p_app');
  });

  it('不去重（默认）：置顶的留在各自组里排第一（「已置顶」分区收起时用）', () => {
    const { groups, rest } = groupByProject(pinnedFirst(items), PROJECTS, (x) => x.projectId, {
      pinnedInSection: false,
    });
    const app = groups.find((g) => g.key === 'p_app')!;
    expect(ids(app.items)).toEqual(['a2', 'a1']);
    expect(ids(rest)).toEqual(['l2', 'l1']);
  });

  it('去重后项目组里一条不剩：按全量视图里这一组的最新活动排序（不因为「被搬空」沉底）', () => {
    const all = [m('x1', 3, 'p_api'), m('a1', 9, 'p_app', 100)];
    const { groups } = groupByProject([m('a1', 9, 'p_app', 100)], PROJECTS, (x) => x.projectId, {
      pinnedInSection: true,
      allItems: all,
    });
    const app = groups.find((g) => g.key === 'p_app')!;
    expect(app.items).toEqual([]);
    expect(app.totalChats).toBe(1);
    expect(app.updatedAt).toBe(9);
    // p_app 搬空后仍比 p_api（最近活动 3）靠前
    expect(groups.map((g) => g.key)).toEqual(['p_app', 'p_api', 'p_empty']);
  });
});
