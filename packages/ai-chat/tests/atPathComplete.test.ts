import { describe, expect, it } from 'vitest';

import type { WorkspaceTreeNode } from '../src/services/harnessClient';
import {
  atPathToken,
  filterAtPathOptions,
  flattenWorkspacePaths,
  formatAtPathInsert,
  replaceAtPathToken,
} from '../src/slash/atPathComplete';

describe('atPathToken', () => {
  it('finds @query under the caret', () => {
    expect(atPathToken('see @src/Ap', 11)).toEqual({ start: 4, end: 11, query: 'src/Ap' });
  });
  it('ignores mid-word @ (email-like)', () => {
    expect(atPathToken('a@b', 3)).toBeNull();
    expect(atPathToken('mail me@host.com', 16)).toBeNull();
  });
  it('opens on @ at the start or after whitespace', () => {
    expect(atPathToken('@b', 2)).toEqual({ start: 0, end: 2, query: 'b' });
    expect(atPathToken('x\n@b', 4)).toEqual({ start: 2, end: 4, query: 'b' });
  });
  it('returns null when caret is not inside an @ token', () => {
    expect(atPathToken('hello', 5)).toBeNull();
    expect(atPathToken('x @y z', 1)).toBeNull();
  });
});

describe('replaceAtPathToken', () => {
  it('replaces the token and places caret after the insert', () => {
    const r = replaceAtPathToken(
      'see @src/Ap please',
      { start: 4, end: 11, query: 'src/Ap' },
      '@src/App.tsx',
    );
    expect(r).toEqual({ text: 'see @src/App.tsx please', caret: 16 });
  });
});

const tree: WorkspaceTreeNode[] = [
  {
    kind: 'dir',
    name: 'src',
    path: 'src',
    children: [
      { kind: 'file', name: 'App.tsx', path: 'src/App.tsx' },
      { kind: 'file', name: 'main.ts', path: 'src/main.ts' },
    ],
  },
  { kind: 'file', name: 'README.md', path: 'README.md' },
];

describe('flattenWorkspacePaths', () => {
  it('lists files and dirs with relative paths', () => {
    const flat = flattenWorkspacePaths(tree);
    expect(flat).toEqual(
      expect.arrayContaining([
        { path: 'src', kind: 'dir', label: 'src' },
        { path: 'src/App.tsx', kind: 'file', label: 'App.tsx' },
        { path: 'README.md', kind: 'file', label: 'README.md' },
      ]),
    );
  });
});

describe('filterAtPathOptions', () => {
  it('prefers basename hits over path-only hits', () => {
    const all = flattenWorkspacePaths(tree);
    const hit = filterAtPathOptions(all, 'app');
    expect(hit[0]?.path).toBe('src/App.tsx');
  });
  it('matches path substrings case-insensitively', () => {
    const all = flattenWorkspacePaths(tree);
    expect(filterAtPathOptions(all, 'SRC/').some((o) => o.path === 'src/main.ts')).toBe(true);
  });
});

describe('formatAtPathInsert', () => {
  it('prefixes @ and adds trailing slash for dirs', () => {
    expect(formatAtPathInsert({ path: 'src/App.tsx', kind: 'file', label: 'App.tsx' })).toBe(
      '@src/App.tsx',
    );
    expect(formatAtPathInsert({ path: 'src', kind: 'dir', label: 'src' })).toBe('@src/');
  });
});

describe('multi-folder projects', () => {
  it('multi-folder projects: other folders insert absolute paths and show “folder/rel”; filtering matches the shown path', () => {
    const nodes = [
      { kind: 'file', name: 'main.go', path: 'cmd/main.go' },
    ] as unknown as WorkspaceTreeNode[];
    const opts = flattenWorkspacePaths(nodes, { root: '/w/api/', name: 'api' });
    expect(opts).toEqual([
      { path: '/w/api/cmd/main.go', kind: 'file', label: 'main.go', display: 'api/cmd/main.go' },
    ]);
    expect(filterAtPathOptions(opts, 'api/cmd')).toHaveLength(1);
    expect(formatAtPathInsert(opts[0]!)).toBe('@/w/api/cmd/main.go');
  });

  it('peer chats: filters by folderName, multi-token query, scope, and preserves sameWorkspace/joinable priority', () => {
    const peers = [
      {
        path: 'nomi:c1',
        kind: 'nomi' as const,
        label: '新对话',
        folderName: 'other-repo',
        folderPath: '/work/other-repo',
        sameWorkspace: false,
        joinable: false,
      },
      {
        path: 'nomi:c2',
        kind: 'nomi' as const,
        label: '新对话',
        folderName: 'nomi-ai',
        folderPath: '/work/nomi-ai',
        sameWorkspace: true,
        joinable: true,
        rolePrompt: '专职端到端回归与契约审计',
      },
      {
        path: 'src/index.ts',
        kind: 'file' as const,
        label: 'index.ts',
      },
    ];
    // 无查询按 sameWorkspace + joinable 优先
    const all = filterAtPathOptions(peers, '', 50, 'all');
    expect(all[0]?.path).toBe('nomi:c2');
    // 多词组合按目录名 + 标题匹配
    const multi = filterAtPathOptions(peers, 'nomi-ai 新对话');
    expect(multi.map((o) => o.path)).toEqual(['nomi:c2']);
    // 支持按 rolePrompt 角色提示词关键词命中
    expect(filterAtPathOptions(peers, '回归 审计').map((o) => o.path)).toEqual(['nomi:c2']);
    // scope: same_dir 只看同目录对话
    expect(filterAtPathOptions(peers, '', 50, 'same_dir').map((o) => o.path)).toEqual(['nomi:c2']);
    // scope: chats 过滤掉文件
    expect(filterAtPathOptions(peers, '', 50, 'chats').map((o) => o.path)).toEqual([
      'nomi:c2',
      'nomi:c1',
    ]);
  });
});
