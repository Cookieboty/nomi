import { z } from 'zod';

import type { ProcedureMap } from '../../contract';

import {
  HistoryDeleteResult,
  HistoryOpenResult,
  HistoryPage,
  HistoryPageOptions,
  Project,
  ProjectCreateInput,
  ProjectRuleContent,
  ProjectRuleFile,
  ProjectSkillDoc,
  ProjectSkillInfo,
  ProjectSkillMetaInput,
  ProjectSkillSaveResult,
  ProjectSkillScopeDir,
  ProjectSshListDirInput,
  ProjectSshListDirResult,
  ProjectSshProbeInput,
  ProjectSshTestResult,
  ProjectUpdateInput,
  SshConfigHost,
  WorkspaceCheckpointInput,
  WorkspaceCheckpointRestoreResult,
  WorkspaceCheckpointStatus,
} from './schemas';
import { byId } from './shared';

/**
 * 项目（core/projects，userData/projects.json）。项目里的文件夹就是 Nomi 与 agent 被授权读写的范围：
 * 新建 / 编辑时内核逐个校验（拒绝过宽的根、受保护目录、不存在的目录、彼此嵌套），所以算 dangerous。
 * 移除只删记录，不碰磁盘上的文件；引用它的会话变成没有项目。
 */
export const projectProcedures = {
  'project.list': { kind: 'query', surfaces: ['chat'], input: z.void(), output: z.array(Project) },
  'project.create': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: ProjectCreateInput,
    output: Project,
  },
  'project.update': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: ProjectUpdateInput,
    output: Project,
  },
  'project.remove': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: byId,
    output: z.void(),
  },
  'project.rulesList': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.object({ projectId: z.string().min(1).max(200) }),
    output: z.array(ProjectRuleFile),
  },
  'project.ruleRead': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.object({
      projectId: z.string().min(1).max(200),
      path: z.string().min(1).max(200),
    }),
    output: ProjectRuleContent,
  },
  'project.ruleWrite': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      projectId: z.string().min(1).max(200),
      path: z.string().min(1).max(200),
      content: z.string().max(524_288),
    }),
    output: z.object({ ok: z.boolean() }),
  },
  'project.ruleDelete': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      projectId: z.string().min(1).max(200),
      path: z.string().min(1).max(200),
    }),
    output: z.object({ ok: z.boolean() }),
  },
  'project.skillsList': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.object({ projectId: z.string().min(1).max(200) }),
    output: z.array(ProjectSkillInfo),
  },
  'project.skillRead': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.object({
      projectId: z.string().min(1).max(200),
      scopeDir: ProjectSkillScopeDir,
      name: z.string().min(1).max(64),
    }),
    output: ProjectSkillDoc,
  },
  'project.skillSave': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      projectId: z.string().min(1).max(200),
      scopeDir: ProjectSkillScopeDir,
      meta: ProjectSkillMetaInput,
      body: z.string().max(524_288),
      originalName: z.string().min(1).max(64).optional(),
    }),
    output: ProjectSkillSaveResult,
  },
  'project.skillDelete': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      projectId: z.string().min(1).max(200),
      scopeDir: ProjectSkillScopeDir,
      name: z.string().min(1).max(64),
    }),
    output: z.object({ ok: z.boolean() }),
  },
  'project.sshConfigHosts': {
    kind: 'query',
    surfaces: ['chat'],
    input: z.void(),
    output: z.array(SshConfigHost),
  },
  'project.sshTest': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: ProjectSshProbeInput,
    output: ProjectSshTestResult,
  },
  'project.sshListDir': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: ProjectSshListDirInput,
    output: ProjectSshListDirResult,
  },
} as const satisfies ProcedureMap;

const historySession = z.object({ backend: z.string(), sessionId: z.string() });
const historyPage = z.object({ backend: z.string(), options: HistoryPageOptions.optional() });

export const historyProcedures = {
  'history.list': {
    kind: 'query',
    surfaces: ['chat'],
    input: historyPage,
    output: HistoryPage,
  },
  /** 搜索用的紧凑索引（主进程增量解析，分块返回） */
  'history.index': {
    kind: 'query',
    surfaces: ['chat'],
    input: historyPage,
    output: HistoryPage,
  },
  'history.open': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: historySession,
    output: HistoryOpenResult,
  },
  /** 终止对应会话进程并等待退出，再永久删除 CLI 的会话记录 */
  'history.delete': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: historySession,
    output: HistoryDeleteResult,
  },
  /** 按标签当前的原生会话标识终止进程并删除记录 */
  'history.deleteTab': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: byId,
    output: HistoryDeleteResult,
    dangerous: true,
  },
} as const satisfies ProcedureMap;

export const workspaceProcedures = {
  'workspace.checkpointStatus': {
    kind: 'query',
    surfaces: ['chat'],
    input: WorkspaceCheckpointInput,
    output: WorkspaceCheckpointStatus,
  },
  'workspace.checkpointRestore': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: WorkspaceCheckpointInput,
    output: WorkspaceCheckpointRestoreResult,
  },
} as const satisfies ProcedureMap;
