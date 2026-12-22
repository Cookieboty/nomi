import { useLocale } from '@nomi-ai/ui';
import { useMemo } from 'react';

import { useTasks } from '../components/Tasks';
import type { ConvMessage } from '../types/conversation';
import { buildCliTaskSuggestions, type CliTaskSuggestion } from '../utils/cliTaskCompletion';

const EMPTY: readonly CliTaskSuggestion[] = [];

export function useCliTaskCompletions(opts: {
  enabled: boolean;
  mode?: 'cli' | 'nomi';
  conversationId?: string | null;
  cwd?: string | null;
  roots?: readonly string[] | null;
  messages: readonly ConvMessage[];
}): readonly CliTaskSuggestion[] {
  const { enabled, mode, conversationId, cwd, roots, messages } = opts;
  const { data } = useTasks(enabled);
  const locale = useLocale();

  return useMemo(() => {
    if (!enabled) return EMPTY;
    return buildCliTaskSuggestions({
      tasks: data?.tasks ?? [],
      locale,
      messages,
      cwd,
      roots,
      mode,
      conversationId,
    });
  }, [enabled, data?.tasks, locale, messages, cwd, roots, mode, conversationId]);
}
