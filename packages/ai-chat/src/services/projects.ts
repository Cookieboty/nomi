/**
 * 项目（契约 `project.*`，内核 core/projects）：有名字的一组文件夹。
 *
 * - primary 是主文件夹：会话的工作目录、相对路径的基准、git / worktree / AGENTS.md 的来源；
 *   folders 是其余文件夹，Nomi 与 agent 在里面同样能读写；
 * - 会话（Nomi 对话的 meta、CLI 标签）只记 projectId，目录由内核每次实时取；改了项目，下一轮起生效；
 * - 移除项目只删记录，不碰磁盘；引用它的会话变成没有项目。
 *
 * 这里是视图侧的同步门面：第一次用时拉一次列表，之后跟着 `project.changed` 更新。
 * 先订阅事件再拉列表，迟到的快照只要中间改过本地状态就丢掉（否则会把刚移除的项目写回来）。
 */
import { useSyncExternalStore } from 'react';

import type { ProjectColor } from '../utils/projectColors';

import { api, hasTransport } from './api';
import { onHostTransportReconnect } from './hostReconnect';

export type ProjectSkillScopeDir = '.agents/skills' | '.claude/skills' | '.grok/skills';

export interface ProjectRuleFile {
  path: string;
  exists: boolean;
  size: number;
  updatedAt?: number;
}

export interface ProjectRuleContent {
  path: string;
  exists: boolean;
  content: string;
}

export interface ProjectSkillInfo {
  scopeDir: ProjectSkillScopeDir;
  name: string;
  description: string;
  version?: string;
  path: string;
  fileCount: number;
}

export interface ProjectSkillDoc {
  scopeDir: ProjectSkillScopeDir;
  meta: {
    name: string;
    description: string;
    version?: string;
  };
  body: string;
  files: string[];
}

export type ProjectKind = 'local' | 'ssh';
export type ProjectSshAuthKind = 'config' | 'agent' | 'key' | 'password';

export interface ProjectSshConfig {
  host: string;
  port?: number;
  user?: string;
  authKind?: ProjectSshAuthKind;
  keyPath?: string;
  configAlias?: string;
  hasPassword?: boolean;
  hasPassphrase?: boolean;
}

export interface ProjectSshInput {
  host: string;
  port?: number;
  user?: string;
  authKind?: ProjectSshAuthKind;
  keyPath?: string;
  configAlias?: string;
  password?: string;
  passphrase?: string;
  clearSecrets?: boolean;
}

export interface SshConfigHost {
  alias: string;
  hostName: string;
  user?: string;
  port?: number;
  identityFile?: string;
}

export interface ProjectSshDirEntry {
  name: string;
  path: string;
  isDir: boolean;
  symlink?: boolean;
}

export interface Project {
  id: string;
  name: string;
  kind?: ProjectKind;
  ssh?: ProjectSshConfig;
  color?: ProjectColor;
  primary: string;
  folders: string[];
  /** 此刻不存在或不再允许当项目目录的文件夹 */
  missing?: string[];
  createdAt: number;
  updatedAt: number;
}

/** 是否为 SSH 远程项目 */
export const isRemoteProject = (p: Pick<Project, 'kind' | 'primary'> | undefined): boolean =>
  !!p && (p.kind === 'ssh' || p.primary.toLowerCase().startsWith('ssh://'));

/** 将 ssh://user@host:2222/srv/app 格式化为易读显示（普通本地路径原样返回） */
export function formatProjectFolder(dir: string): string {
  if (!dir.toLowerCase().startsWith('ssh://')) return dir;
  try {
    const u = new URL(dir);
    const auth = u.username ? `${decodeURIComponent(u.username)}@` : '';
    const port = u.port && u.port !== '22' ? `:${u.port}` : '';
    return `${auth}${u.hostname}${port}:${decodeURIComponent(u.pathname || '/')}`;
  } catch {
    return dir;
  }
}

/** 规范化 SSH 主机键（user@host:port），用于分组与去重 */
export function sshHostKey(
  p: Pick<Project, 'kind' | 'primary' | 'ssh'> | undefined,
): string | null {
  if (!isRemoteProject(p) || !p) return null;
  if (p.ssh?.host) {
    const user = (p.ssh.user ?? '').trim();
    const host = p.ssh.host.trim().toLowerCase();
    const port = p.ssh.port && p.ssh.port > 0 ? p.ssh.port : 22;
    return `${user}@${host}:${port}`;
  }
  try {
    const u = new URL(p.primary);
    const user = u.username ? decodeURIComponent(u.username) : '';
    const host = u.hostname.toLowerCase();
    const port = u.port ? Number(u.port) : 22;
    return `${user}@${host}:${port}`;
  } catch {
    return null;
  }
}

/** 远程主机显示名：优先使用 configAlias，其次 user@host(:port) */
export function sshHostLabel(p: Pick<Project, 'kind' | 'primary' | 'ssh'>): string {
  if (p.ssh?.configAlias) return p.ssh.configAlias;
  if (p.ssh?.host) {
    const user = p.ssh.user ? `${p.ssh.user}@` : '';
    const port = p.ssh.port && p.ssh.port !== 22 ? `:${p.ssh.port}` : '';
    return `${user}${p.ssh.host}${port}`;
  }
  try {
    const u = new URL(p.primary);
    const user = u.username ? `${decodeURIComponent(u.username)}@` : '';
    const port = u.port && u.port !== '22' ? `:${u.port}` : '';
    return `${user}${u.hostname}${port}`;
  } catch {
    return p.primary;
  }
}

/** 提取非敏感 SSH 连接参数，用于在同主机新建项目时预填 */
export function sshInitialFromProject(
  p: Pick<Project, 'ssh'> | undefined,
): Partial<ProjectSshInput> | undefined {
  if (!p?.ssh) return undefined;
  return {
    host: p.ssh.host,
    port: p.ssh.port ?? 22,
    user: p.ssh.user ?? '',
    authKind: p.ssh.authKind ?? 'config',
    keyPath: p.ssh.keyPath ?? '',
    configAlias: p.ssh.configAlias,
  };
}

/** 规范化 ~/.ssh/config 主机键，用于与已保存的 SSH 项目主机去重 */
export function sshConfigHostKey(h: SshConfigHost): string {
  const user = (h.user ?? '').trim();
  const host = (h.hostName || h.alias).trim().toLowerCase();
  const port = h.port && h.port > 0 ? h.port : 22;
  return `${user}@${host}:${port}`;
}

let projects: readonly Project[] = [];
let byId = new Map<string, Project>();
let started = false;
/** 本地列表改过的次数：拉列表的结果回来时据此判断这份快照是不是已经过期 */
let rev = 0;
const subs = new Set<() => void>();

const norm = (list: readonly unknown[]): Project[] =>
  list.map((p) => {
    const o = p as Project;
    return { ...o, folders: o.folders ?? [] };
  });

function set(list: readonly unknown[]): void {
  rev += 1;
  projects = norm(list);
  byId = new Map(projects.map((p) => [p.id, p]));
  subs.forEach((f) => f());
}

function start(): void {
  if (started) return;
  started = true;
  if (!hasTransport()) return;
  // 先订阅再拉列表：请求还在路上时到达的 project.changed 不能丢
  const off = api.on('project.changed', (l) => set(l));
  const offReconnect = onHostTransportReconnect(() => {
    const reqAt = rev;
    const req = api?.project?.list?.();
    if (req) {
      void req
        .then((l) => {
          if (rev === reqAt) set(l);
        })
        .catch(() => undefined);
    }
  });
  import.meta.hot?.dispose(() => {
    off();
    offReconnect();
  });
  // 列表只是首帧快照。拉的过程中只要来过事件或本地改过（增删改、移除），rev 就变了，
  // 这份旧快照直接丢掉——否则迟到的结果会把刚移除的项目写回侧栏（要删两次才消失）。
  const at = rev;
  const listReq = api?.project?.list?.();
  if (listReq) {
    void listReq
      .then((l) => {
        if (rev === at) set(l);
      })
      .catch(() => undefined);
  }
}

const subscribe = (fn: () => void) => {
  start();
  subs.add(fn);
  return () => void subs.delete(fn);
};

/** 全部项目（创建先后） */
export function useProjects(): readonly Project[] {
  return useSyncExternalStore(
    subscribe,
    () => projects,
    () => projects,
  );
}

/** 按 id 取（非 React 场景） */
export function projectById(id: string | undefined): Project | undefined {
  start();
  return id ? byId.get(id) : undefined;
}

export function useProject(id: string | undefined): Project | undefined {
  useProjects();
  return id ? byId.get(id) : undefined;
}

const baseName = (p: string) =>
  p
    .replace(/[\\/]+$/, '')
    .split(/[\\/]/)
    .pop() || p;

/** 项目的悬停提示：名字 + 全部文件夹（主文件夹标 ★） */
export const projectTitle = (p: Project) => {
  const head = isRemoteProject(p)
    ? `${p.name} [SSH${p.ssh?.host ? ` · ${p.ssh.user ? `${p.ssh.user}@` : ''}${p.ssh.host}` : ''}]`
    : p.name;
  return [
    head,
    ...[p.primary, ...p.folders].map((d, i) =>
      i === 0 ? `★ ${formatProjectFolder(d)}` : `  ${formatProjectFolder(d)}`,
    ),
  ].join('\n');
};

/**
 * 会话在哪：有项目时是项目名（悬停看全部文件夹），否则是 agent 标签的工作目录（目录名）。
 * Nomi 对话的项目记在会话上，CLI 会话的记在标签上
 */
export function sessionPlace(
  meta: { projectId?: string },
  tab: { projectId?: string; cwd?: string } | undefined,
): { label: string; title: string; color?: ProjectColor } {
  const p = projectById(meta.projectId ?? tab?.projectId);
  if (p) return { label: p.name, title: projectTitle(p), color: p.color };
  const cwd = tab?.cwd ?? '';
  return { label: cwd ? baseName(cwd) : '', title: cwd };
}

/**
 * 会话的工作目录（顶栏右键菜单要拿它做路径守卫）：
 * 有项目时是项目主文件夹，否则是 agent 标签自己的工作目录。取不到时返回空串。
 */
export function sessionCwd(
  meta: { projectId?: string },
  tab: { projectId?: string; cwd?: string } | undefined,
): string {
  const p = projectById(meta.projectId ?? tab?.projectId);
  if (p) return p.primary || '';
  return tab?.cwd ?? '';
}

/** 项目的全部文件夹，主文件夹在前 */
export const projectRoots = (p: Project): string[] => [p.primary, ...p.folders];

const apply = (p: Project) => {
  // 等不及事件：先把结果并进本地列表，界面马上能用
  const next = projects.some((x) => x.id === p.id)
    ? projects.map((x) => (x.id === p.id ? p : x))
    : [...projects, p];
  set(next);
  return p;
};

export const projectsClient = {
  available: () => hasTransport(),
  create: async (input: {
    name?: string;
    kind?: ProjectKind;
    ssh?: ProjectSshInput;
    color?: ProjectColor;
    primary: string;
    folders?: string[];
  }) => apply(norm([await api.project.create(input)])[0]!),
  update: async (input: {
    id: string;
    name?: string;
    kind?: ProjectKind;
    ssh?: ProjectSshInput;
    color?: ProjectColor | '';
    primary?: string;
    folders?: string[];
  }) => apply(norm([await api.project.update(input)])[0]!),
  remove: async (id: string) => {
    await api.project.remove({ id });
    set(projects.filter((p) => p.id !== id));
  },
  sshConfigHosts: async (): Promise<SshConfigHost[]> => {
    if (!hasTransport() || !api?.project?.sshConfigHosts) return [];
    const list = await api.project.sshConfigHosts();
    return Array.isArray(list) ? list : [];
  },
  sshTest: (input: { projectId?: string; ssh: ProjectSshInput }) => api.project.sshTest(input),
  sshListDir: (input: { projectId?: string; ssh: ProjectSshInput; path?: string }) =>
    api.project.sshListDir(input),
};

export const projectRulesClient = {
  list: (projectId: string): Promise<ProjectRuleFile[]> => api.project.rulesList({ projectId }),
  read: (projectId: string, path: string): Promise<ProjectRuleContent> =>
    api.project.ruleRead({ projectId, path }),
  write: (projectId: string, path: string, content: string) =>
    api.project.ruleWrite({ projectId, path, content }),
  delete: (projectId: string, path: string) => api.project.ruleDelete({ projectId, path }),
};

export const projectSkillsClient = {
  list: (projectId: string): Promise<ProjectSkillInfo[]> => api.project.skillsList({ projectId }),
  read: (
    projectId: string,
    scopeDir: ProjectSkillScopeDir,
    name: string,
  ): Promise<ProjectSkillDoc> => api.project.skillRead({ projectId, scopeDir, name }),
  save: (input: {
    projectId: string;
    scopeDir: ProjectSkillScopeDir;
    meta: { name: string; description: string; version?: string };
    body: string;
    originalName?: string;
  }) => api.project.skillSave(input),
  delete: (projectId: string, scopeDir: ProjectSkillScopeDir, name: string) =>
    api.project.skillDelete({ projectId, scopeDir, name }),
};

/** 测试用：换掉本地列表 */
export function __setProjectsForTest(list: Project[]): void {
  started = true;
  set(list);
}

/** 测试用：回到「还没开始同步」的状态（给定本地已有的列表），用来演一遍首次拉列表 */
export function __resetProjectsForTest(list: Project[] = []): void {
  started = false;
  rev = 0;
  subs.clear();
  projects = norm(list);
  byId = new Map(projects.map((p) => [p.id, p]));
}
