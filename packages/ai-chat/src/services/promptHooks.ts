import { createLogger, t } from '@nomi-ai/ui';

import { hasTransport } from './api';
import { api } from './api';
import { ensureHooksLoaded, hasEnabledHookForEvent } from './hooks';

const log = createLogger('promptHooks');

export class PromptHookBlockedError extends Error {
  readonly code = 'PROMPT_HOOK_BLOCKED' as const;
  readonly blockReason?: string;

  constructor(blockReason?: string) {
    const trimmed = blockReason?.trim();
    const message = trimmed
      ? t('ui.chat-settings.prompt-hook-blocked', trimmed)
      : t('ui.chat-settings.prompt-hook-blocked-default');
    super(message);
    this.name = 'PromptHookBlockedError';
    this.blockReason = trimmed;
  }
}

export function isPromptHookBlockedError(err: unknown): err is PromptHookBlockedError {
  return (
    err instanceof PromptHookBlockedError ||
    (typeof err === 'object' &&
      err !== null &&
      (err as { code?: string }).code === 'PROMPT_HOOK_BLOCKED')
  );
}

/** Returns true if any prompt:beforeBuild or prompt:afterBuild hook rule is enabled. */
export async function hasEnabledPromptHooks(): Promise<boolean> {
  if (!hasTransport()) return false;
  await ensureHooksLoaded();
  return (
    hasEnabledHookForEvent('prompt:beforeBuild') || hasEnabledHookForEvent('prompt:afterBuild')
  );
}

/**
 * Shared prompt hook pipeline for both managed and non-managed turns (C9).
 * - Short-circuits with 0 RPC calls when no prompt:* hooks are enabled.
 * - Throws PromptHookBlockedError when any matching hook blocks sending.
 */
export async function runPromptHooks(text: string): Promise<string> {
  if (!hasTransport()) return text;
  await ensureHooksLoaded();
  const hasBefore = hasEnabledHookForEvent('prompt:beforeBuild');
  const hasAfter = hasEnabledHookForEvent('prompt:afterBuild');
  if (!hasBefore && !hasAfter) {
    return text;
  }

  let payload: Record<string, string> = { text };
  try {
    if (hasBefore) {
      const before = await api.hooks.dispatch({ event: 'prompt:beforeBuild', payload });
      if (before.blocked) {
        log.warn('prompt:beforeBuild blocked', { reason: before.blockReason });
        throw new PromptHookBlockedError(before.blockReason);
      }
      payload = before.payload ?? payload;
    }
    if (hasAfter) {
      const after = await api.hooks.dispatch({ event: 'prompt:afterBuild', payload });
      if (after.blocked) {
        log.warn('prompt:afterBuild blocked', { reason: after.blockReason });
        throw new PromptHookBlockedError(after.blockReason);
      }
      payload = after.payload ?? payload;
    }
    return payload.text ?? text;
  } catch (err) {
    if (isPromptHookBlockedError(err)) {
      throw err;
    }
    log.warn('runPromptHooks RPC failed; using original prompt', { err: String(err) });
    return text;
  }
}
