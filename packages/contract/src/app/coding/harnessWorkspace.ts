import { z } from 'zod';

import type { ProcedureMap } from '../../contract';

import {
  GitBranchList,
  GitBranchResult,
  GitDiffResult,
  GitOpResult,
  GitRepoList,
  GitSummaryResult,
  GitSyncStatus,
  GitWorktreeList,
  WorkspaceClipboardResult,
  WorkspaceDragOutResult,
  WorkspaceDragUrlResult,
  WorkspaceFileResult,
  WorkspaceRevealResult,
  WorkspaceTrashResult,
  WorkspaceTreeResult,
} from './schemas';
import { cwd, cwdFile, cwdPaths } from './shared';

export const harnessWorkspaceProcedures = {
  // 右栏「改动」（cli/gitOps.ts）：cwd 必须是已知工作区，主进程核对
  'harness.gitDiff': { kind: 'query', surfaces: ['chat'], input: cwd, output: GitDiffResult },
  'harness.gitSummary': { kind: 'query', surfaces: ['chat'], input: cwd, output: GitSummaryResult },
  /** 一个文件夹下直接子目录里各自是 git 仓库（一个目录放了多个项目）：右栏按这些子仓库分段；空数组 = 照常显示 cwd */
  'harness.gitRepos': { kind: 'query', surfaces: ['chat'], input: cwd, output: GitRepoList },
  'harness.gitBranch': {
    kind: 'query',
    surfaces: ['chat'],
    input: cwd,
    output: GitBranchResult.nullable(),
  },
  /** 分支切换下拉：本地分支列表；不是 git 仓库时 null */
  'harness.gitBranches': {
    kind: 'query',
    surfaces: ['chat'],
    input: cwd,
    output: GitBranchList.nullable(),
  },
  /** 切到已有分支，或 create 时从当前 HEAD 新建并切过去；有会被覆盖的改动时 code dirty（不丢改动） */
  'harness.gitCheckout': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      cwd: z.string(),
      branch: z.string().max(255),
      create: z.boolean().optional(),
    }),
    output: GitOpResult,
  },
  'harness.gitSyncStatus': {
    kind: 'query',
    surfaces: ['chat'],
    input: cwd,
    output: GitSyncStatus.nullable(),
  },
  'harness.gitStage': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwdPaths,
    output: GitOpResult,
  },
  'harness.gitUnstage': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwdPaths,
    output: GitOpResult,
  },
  /** 给了 paths 就先暂存它们再提交，否则只提交已暂存的 */
  'harness.gitCommit': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({
      cwd: z.string(),
      message: z.string(),
      paths: z.array(z.string()).nullable().optional(),
    }),
    output: GitOpResult,
  },
  'harness.gitCommitUndo': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({ cwd: z.string(), sha: z.string() }),
    output: GitOpResult,
  },
  'harness.gitFetch': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwd,
    output: GitOpResult,
  },
  'harness.gitPull': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwd,
    output: GitOpResult,
  },
  'harness.gitPush': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwd,
    output: GitOpResult,
  },
  /** 放弃未暂存的改动（存进 stash，可撤销） */
  'harness.gitDiscard': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwdPaths,
    output: GitOpResult,
  },
  'harness.gitDiscardUndo': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({ cwd: z.string(), stashes: z.array(z.string()) }),
    output: GitOpResult,
  },
  /** 辅助模型根据要提交的 diff 写提交信息（经网关，受外发保护） */
  'harness.gitSuggestMessage': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({ cwd: z.string(), paths: z.array(z.string()).nullable().optional() }),
    output: GitOpResult,
  },
  /** 同一仓库的 worktree；列出来的目录之后也算已知工作区（所以是 mutation） */
  'harness.gitWorktrees': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwd,
    output: GitWorktreeList.nullable(),
  },

  // 工作区文件（cli/workspaceFiles.ts）
  'harness.workspaceList': {
    kind: 'query',
    surfaces: ['chat'],
    input: cwd,
    output: WorkspaceTreeResult,
  },
  'harness.workspaceRead': {
    kind: 'query',
    surfaces: ['chat'],
    input: cwdFile,
    output: WorkspaceFileResult,
  },
  /**
   * 拖到系统磁盘：给一个工作区内的文件发一条 WebKit 能 fetch 的能力地址。
   * 只发地址不读内容（拖落时 WebKit 自己去拉），所以不是 dangerous。
   */
  'harness.workspaceDragUrl': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: cwdFile,
    output: WorkspaceDragUrlResult,
  },
  /**
   * 从窗口起一次**原生**文件拖拽（真实文件拖到访达 / 桌面）。
   *
   * 为什么需要它：网页拖拽只能往 DataTransfer 放数据，WebKit 转交系统时只会写字符串类型
   * —— text/plain 让访达按路径文本建一个空文件，File 与 DownloadURL 在 WebKit 也不生效。
   * 真实文件必须由宿主用 NSDraggingSession + NSPasteboardTypeFileURL 起拖。
   * 平台不支持时返回 supported=false，前端退回网页拖拽。
   */
  'harness.workspaceDragOut': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({ cwd: z.string(), paths: z.array(z.string()).min(1).max(100) }),
    output: WorkspaceDragOutResult,
  },
  'harness.workspaceWrite': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: z.object({ cwd: z.string(), path: z.string(), content: z.string() }),
    output: WorkspaceFileResult,
  },
  'harness.workspaceDelete': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwdFile,
    output: WorkspaceFileResult,
  },
  'harness.workspaceGitCheckout': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwdFile,
    output: WorkspaceFileResult,
  },
  /**
   * 文件列表 / 顶栏右键菜单：在文件管理器里定位文件或目录。
   * cwd 必须是已知工作区（主进程核对），path 是相对 cwd 的路径（空串 = cwd 自己）。
   * 不写磁盘，所以不算 dangerous。
   */
  'harness.workspaceReveal': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: cwdFile,
    output: WorkspaceRevealResult,
  },
  /**
   * 右键菜单的「复制 / 剪切」：把**文件本身**写进系统剪贴板（不是路径文本）。
   * 只读磁盘、不改文件，所以不算 dangerous；写剪贴板是应用外的副作用，但可撤销。
   * 平台不支持时返回 supported=false + reason，界面据此把菜单项置灰。
   */
  'harness.workspaceClipboardFiles': {
    kind: 'mutation',
    surfaces: ['chat'],
    input: z.object({
      cwd: z.string(),
      paths: z.array(z.string()).min(1).max(500),
      cut: z.boolean().optional(),
    }),
    output: WorkspaceClipboardResult,
  },
  /**
   * 文件列表右键菜单的「删除文件」：移到系统废纸篓（可「放回原处」），不是永久删除。
   * 只接受普通文件（目录返回 code=is-dir），避免一次右键带走一整棵子树。
   */
  'harness.workspaceTrash': {
    kind: 'mutation',
    dangerous: true,
    surfaces: ['chat'],
    input: cwdFile,
    output: WorkspaceTrashResult,
  },
} as const satisfies ProcedureMap;
