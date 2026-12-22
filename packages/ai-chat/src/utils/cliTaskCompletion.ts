import { getLocale, tIn, type Locale } from '@nomi-ai/ui';

import type { Task } from '../services/tasksClient';
import { LIVE_CONTEXT_ID } from '../slash/tokens';
import type { ConvMessage } from '../types/conversation';

import { turnCompletion } from './turnCompletion';
import { workspaceKey } from './workspacePath';

export interface CliTaskSuggestion {
  id: string;
  /** Esc 关闭只对来源轮次生效。 */
  turnId?: string;
  /** Short display label (optional; ghost-text mode uses prompt directly) */
  label?: string;
  /** Full completion prompt inserted into composer */
  prompt: string;
  /** Visual tone for subtle status indicator */
  tone: 'attention' | 'failed' | 'done' | 'turn';
  /** Searchable keywords (task title / goal snippet) for matching */
  keywords?: string;
}

const pathsOverlap = (a: string, b: string): boolean => {
  const na = workspaceKey(a);
  const nb = workspaceKey(b);
  if (!a.trim() || !b.trim() || na === '/' || nb === '/') return false;
  return na === nb || na.startsWith(`${nb}/`) || nb.startsWith(`${na}/`);
};

const clipText = (text: string, maxLen: number): string => {
  const clean = text.replace(/\s+/g, ' ').trim();
  if (clean.length <= maxLen) return clean;
  return `${clean.slice(0, maxLen - 1).trimEnd()}…`;
};

const statusPriority = (status: Task['status']): number => {
  if (status === 'awaiting_accept' || status === 'waiting_user' || status === 'needs_reconcile') {
    return 3;
  }
  if (status === 'failed' || status === 'cancelled' || status === 'expired') {
    return 2;
  }
  return 1;
};

function taskMatchesWorkspace(task: Task, roots: readonly string[]): boolean {
  const candidates: string[] = [];
  if (task.executor.kind === 'cli' && task.executor.cwd) candidates.push(task.executor.cwd);
  if (Array.isArray(task.grant?.paths)) {
    for (const p of task.grant.paths) {
      if (p) candidates.push(p);
    }
  }
  if (candidates.length === 0) return false;
  return candidates.some((c) => roots.some((r) => pathsOverlap(c, r)));
}

export function buildCliTaskSuggestions(input: {
  tasks: readonly Task[];
  messages: readonly ConvMessage[];
  cwd?: string | null;
  roots?: readonly string[] | null;
  mode?: 'cli' | 'nomi';
  conversationId?: string | null;
  locale?: Locale;
  limit?: number;
}): CliTaskSuggestion[] {
  const limit = input.limit ?? 3;
  const locale = input.locale ?? getLocale();
  const mode = input.mode ?? 'cli';
  const conversationId = input.conversationId ?? null;
  const workspaceRoots = [
    ...(input.cwd ? [input.cwd] : []),
    ...(input.roots ?? []).filter(Boolean),
  ];
  const end = input.messages.length;
  const last =
    input.messages[end - 1]?.id === LIVE_CONTEXT_ID
      ? input.messages[end - 2]
      : input.messages[end - 1];
  const out: CliTaskSuggestion[] = [];
  const seenPrompts = new Set<string>();
  const push = (s: CliTaskSuggestion) => {
    const key = s.prompt.trim().toLowerCase();
    if (!key || seenPrompts.has(key)) return;
    seenPrompts.add(key);
    out.push({ ...s, turnId: last?.id });
  };

  const turnStep = turnCompletion(last, locale);
  if (turnStep) {
    push({
      id: 'turn:next',
      prompt: turnStep,
      tone: 'turn',
      keywords: turnStep,
    });
  }

  const isSameConv = (task: Task): boolean =>
    Boolean(conversationId && task.origin?.conversationId === conversationId);

  const eligible = input.tasks
    .filter((task) => {
      if (task.archivedAt != null) return false;
      if (task.status === 'idle' || task.status === 'running' || task.status === 'queued')
        return false;
      if (mode === 'cli') {
        if (task.executor.kind !== 'cli') return false;
        return taskMatchesWorkspace(task, workspaceRoots);
      }
      if (task.executor.kind !== 'nomi' && task.executor.kind !== 'cli') return false;
      return isSameConv(task) || taskMatchesWorkspace(task, workspaceRoots);
    })
    .sort((a, b) => {
      if (mode === 'nomi' && conversationId) {
        const sameDiff = Number(isSameConv(b)) - Number(isSameConv(a));
        if (sameDiff !== 0) return sameDiff;
      }
      const pDiff = statusPriority(b.status) - statusPriority(a.status);
      if (pDiff !== 0) return pDiff;
      return (b.updatedAt ?? 0) - (a.updatedAt ?? 0);
    });

  for (const task of eligible) {
    if (out.length >= limit) break;
    const rawTitle = task.title?.trim() || task.goal?.trim() || '';
    const title = rawTitle.replace(/\s+/g, ' ');
    if (!title || title.length > 48 || /(?:…|\.\.\.)$/.test(title)) continue;
    const label = clipText(rawTitle, 24);
    const prio = statusPriority(task.status);
    let prompt: string;
    let tone: CliTaskSuggestion['tone'];
    if (prio === 3) {
      prompt =
        task.status === 'awaiting_accept'
          ? tIn(locale, 'ui.session-workspace.cli-task-completion-prompt-accept', title)
          : tIn(locale, 'ui.session-workspace.cli-task-completion-prompt-wait', title);
      tone = 'attention';
    } else if (prio === 2) {
      prompt = tIn(locale, 'ui.session-workspace.cli-task-completion-prompt-resume', title);
      tone = 'failed';
    } else {
      prompt = tIn(locale, 'ui.session-workspace.cli-task-completion-prompt-followup', title);
      tone = 'done';
    }
    push({
      id: `task:${task.id}`,
      label,
      prompt,
      tone,
      keywords: `${task.title ?? ''} ${task.goal ?? ''}`.trim(),
    });
  }

  return out.slice(0, limit);
}

export function resolveCliGhostCompletion(
  draft: string,
  suggestions: readonly CliTaskSuggestion[],
): { fullText: string; suffix: string; suggestion: CliTaskSuggestion } | null {
  if (!suggestions.length) return null;
  if (draft.includes('\n') || draft.startsWith('/') || draft.startsWith('@')) {
    return null;
  }
  if (draft === '') {
    const first = suggestions[0]!;
    return { fullText: first.prompt, suffix: first.prompt, suggestion: first };
  }
  const lower = draft.toLowerCase();
  const match = suggestions.find(
    (s) => s.prompt.length > draft.length && s.prompt.toLowerCase().startsWith(lower),
  );
  if (!match) return null;
  const suffix = match.prompt.slice(draft.length);
  return {
    fullText: draft + suffix,
    suffix,
    suggestion: match,
  };
}
