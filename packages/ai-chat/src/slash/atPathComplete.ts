import type { WorkspaceTreeNode } from '../services/harnessClient';

export interface AtPathToken {
  start: number;
  end: number;
  query: string;
}

/**
 * Active @-token ending at caret: the nearest @ left of the caret, with no whitespace between @
 * and caret. The @ must start the text or follow whitespace, so emails / `user@host` never open
 * the palette (it swallows Enter while it has matches).
 */
export function atPathToken(text: string, caret: number): AtPathToken | null {
  const c = Math.max(0, Math.min(caret, text.length));
  const left = text.slice(0, c);
  const at = left.lastIndexOf('@');
  if (at < 0) return null;
  if (at > 0 && !/\s/.test(left[at - 1] ?? '')) return null;
  const between = left.slice(at + 1);
  if (/\s/.test(between)) return null;
  return { start: at, end: c, query: between };
}

export function replaceAtPathToken(
  text: string,
  token: AtPathToken,
  insert: string,
): { text: string; caret: number } {
  const next = text.slice(0, token.start) + insert + text.slice(token.end);
  return { text: next, caret: token.start + insert.length };
}

export type AtPathScope = 'all' | 'same_dir' | 'chats';

export interface AtPathOption {
  /** 插入的路径：工作目录里的是相对路径，项目其余文件夹里的是绝对路径；对话为 `nomi:<id>` */
  path: string;
  kind: 'file' | 'dir' | 'nomi';
  label: string;
  /** 面板里显示的路径（其余文件夹：「文件夹名/相对路径」；对话：「@对话标题」）；缺省 = path */
  display?: string;
  /** 当 kind === 'nomi' 时指向的目标主对话 id */
  conversationId?: string;
  /** 当 kind === 'nomi' 时：所属项目/目录展示名 */
  folderName?: string;
  /** 当 kind === 'nomi' 时：所属项目主目录路径（tooltip 与搜索匹配） */
  folderPath?: string;
  /** 当 kind === 'nomi' 时：是否与当前会话同工作区/目录 */
  sameWorkspace?: boolean;
  /** 当 kind === 'nomi' 时：是否已标记「可被蜂群」 */
  joinable?: boolean;
  /** 当 kind === 'nomi' 时：已披露的蜂群角色提示词 */
  rolePrompt?: string;
}

/**
 * 目录树摊平成候选。folder：项目里工作目录之外的文件夹——插入绝对路径（工作目录里的相对路径对不上它），
 * 显示成「文件夹名/相对路径」
 */
export function flattenWorkspacePaths(
  nodes: readonly WorkspaceTreeNode[],
  folder?: { root: string; name: string },
): AtPathOption[] {
  const out: AtPathOption[] = [];
  const root = folder?.root.replace(/\\/g, '/').replace(/\/+$/, '');
  const walk = (list: readonly WorkspaceTreeNode[]) => {
    for (const n of list) {
      const rel = n.path.replace(/\\/g, '/');
      out.push(
        folder
          ? {
              path: `${root}/${rel}`,
              kind: n.kind,
              label: n.name,
              display: `${folder.name}/${rel}`,
            }
          : { path: rel, kind: n.kind, label: n.name },
      );
      if (n.kind === 'dir' && n.children?.length) walk(n.children);
    }
  };
  walk(nodes);
  return out;
}

export function filterAtPathOptions(
  options: readonly AtPathOption[],
  query: string,
  limit = 50,
  scope: AtPathScope = 'all',
): AtPathOption[] {
  const scoped =
    scope === 'chats'
      ? options.filter((o) => o.kind === 'nomi')
      : scope === 'same_dir'
        ? options.filter((o) => o.kind === 'nomi' && o.sameWorkspace === true)
        : options;
  const tokens = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const scored = scoped
    .map((o, idx) => {
      if (!tokens.length) return { o, score: 1, idx };
      const label = o.label.toLowerCase();
      const folderName = (o.folderName ?? '').toLowerCase();
      const path = (o.display ?? o.path).toLowerCase();
      const folderPath = (o.folderPath ?? '').toLowerCase();
      const rolePrompt = (o.rolePrompt ?? '').toLowerCase();
      const haystack = `${label} ${path} ${folderName} ${folderPath} ${rolePrompt}`;
      if (!tokens.every((tok) => haystack.includes(tok))) return null;
      const score = tokens.every((tok) => label.includes(tok))
        ? 3
        : tokens.every((tok) => folderName.includes(tok))
          ? 2
          : 1;
      return { o, score, idx };
    })
    .filter((x): x is { o: AtPathOption; score: number; idx: number } => !!x)
    .sort((a, b) => {
      if (b.score !== a.score) return b.score - a.score;
      const kindDiff = (a.o.kind === 'nomi' ? -1 : 0) - (b.o.kind === 'nomi' ? -1 : 0);
      if (kindDiff !== 0) return kindDiff;
      if (a.o.kind === 'nomi' && b.o.kind === 'nomi') {
        const sameDiff = (b.o.sameWorkspace ? 1 : 0) - (a.o.sameWorkspace ? 1 : 0);
        if (sameDiff !== 0) return sameDiff;
        const joinDiff = (b.o.joinable ? 1 : 0) - (a.o.joinable ? 1 : 0);
        if (joinDiff !== 0) return joinDiff;
        return a.idx - b.idx;
      }
      return a.o.path.localeCompare(b.o.path);
    });
  return scored.slice(0, limit).map((x) => x.o);
}

export function formatAtPathInsert(option: AtPathOption): string {
  if (option.kind === 'nomi') {
    return `@[${option.label}] `;
  }
  const p = option.path.replace(/\\/g, '/').replace(/\/+$/, '');
  return option.kind === 'dir' ? `@${p}/` : `@${p}`;
}
