import { t } from '@nomi-ai/ui';

import type { Task } from '../services/tasksClient';
import type { ConvMessage } from '../types/conversation';

export interface CliTaskSuggestion {
  id: string;
  /** Short display label (optional; ghost-text mode uses prompt directly) */
  label?: string;
  /** Full completion prompt inserted into composer */
  prompt: string;
  /** Visual tone for subtle status indicator */
  tone: 'attention' | 'failed' | 'done' | 'turn';
  /** Searchable keywords (task title / goal snippet) for matching */
  keywords?: string;
}

const normPath = (p: string): string => p.replace(/\\/g, '/').replace(/\/+$/, '').toLowerCase();

const pathsOverlap = (a: string, b: string): boolean => {
  const na = normPath(a);
  const nb = normPath(b);
  if (!na || !nb) return false;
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

const NEXT_STEP_HEADING_RE =
  /(下一步|建议|没做完|未完成|需要你决定|next steps?|todo|follow[- ]?up)/i;
const EMPTY_STEP_RE = /^(?:无|none\.?)$/i;
const BULLET_LINE_RE = /^\s*(?:[-*•]|\d+[.)])\s+(.+)$/;

function extractLastTurnNextStep(messages: readonly ConvMessage[]): string | null {
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i];
    if (!m || m.role !== 'assistant' || m.error || !m.text?.trim()) continue;
    const lines = m.text.split(/\r?\n/);
    let inSection = false;
    for (const raw of lines) {
      const line = raw.trim();
      if (!line) continue;
      if (NEXT_STEP_HEADING_RE.test(line)) {
        inSection = true;
        const afterColon = line.split(/[：:]/).slice(1).join(':').trim();
        if (afterColon && !EMPTY_STEP_RE.test(afterColon)) {
          return clipText(afterColon.replace(/^[*_`]+|[*_`]+$/g, ''), 48);
        }
        continue;
      }
      if (inSection) {
        const bullet = BULLET_LINE_RE.exec(raw);
        if (bullet?.[1]) {
          const item = bullet[1].replace(/\*\*/g, '').replace(/`/g, '').trim();
          if (item && !EMPTY_STEP_RE.test(item)) {
            return clipText(item, 48);
          }
        }
        if (/^#{1,6}\s/.test(line)) {
          inSection = false;
        }
      }
    }
    return null;
  }
  return null;
}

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
  limit?: number;
}): CliTaskSuggestion[] {
  const limit = input.limit ?? 3;
  const mode = input.mode ?? 'cli';
  const conversationId = input.conversationId ?? null;
  const workspaceRoots = [
    ...(input.cwd ? [input.cwd] : []),
    ...(input.roots ?? []).filter(Boolean),
  ];
  const out: CliTaskSuggestion[] = [];
  const seenPrompts = new Set<string>();
  const push = (s: CliTaskSuggestion) => {
    const key = s.prompt.trim().toLowerCase();
    if (!key || seenPrompts.has(key)) return;
    seenPrompts.add(key);
    out.push(s);
  };

  // Optional suggestion derived from last assistant message's next-step item.
  const turnStep = extractLastTurnNextStep(input.messages);
  if (turnStep) {
    push({
      id: 'turn:next',
      prompt: t('ui.session-workspace.cli-task-completion-prompt-turn', turnStep),
      tone: 'turn',
      keywords: turnStep,
    });
  }

  const isSameConv = (task: Task): boolean =>
    Boolean(conversationId && task.origin?.conversationId === conversationId);

  const eligible = input.tasks
    .filter((task) => {
      if (task.archivedAt != null) return false;
      if (task.status === 'running' || task.status === 'queued') return false;
      if (mode === 'cli') {
        if (task.executor.kind !== 'cli') return false;
        if (workspaceRoots.length > 0 && !taskMatchesWorkspace(task, workspaceRoots)) {
          return false;
        }
        return true;
      }
      if (task.executor.kind !== 'nomi' && task.executor.kind !== 'cli') return false;
      if (workspaceRoots.length > 0) {
        return isSameConv(task) || taskMatchesWorkspace(task, workspaceRoots);
      }
      return true;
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
    if (!rawTitle) continue;
    const title = clipText(rawTitle, 48);
    const label = clipText(rawTitle, 24);
    const prio = statusPriority(task.status);
    let prompt: string;
    let tone: CliTaskSuggestion['tone'];
    if (prio === 3) {
      prompt = t('ui.session-workspace.cli-task-completion-prompt-accept', title);
      tone = 'attention';
    } else if (prio === 2) {
      prompt = t('ui.session-workspace.cli-task-completion-prompt-resume', title);
      tone = 'failed';
    } else {
      prompt = t('ui.session-workspace.cli-task-completion-prompt-followup', title);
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
  return {
    fullText: match.prompt,
    suffix: match.prompt.slice(draft.length),
    suggestion: match,
  };
}
