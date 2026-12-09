import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport } from './api';

const log = createLogger('hooks');

export type HookEventName =
  | 'prompt:beforeBuild'
  | 'prompt:afterBuild'
  | 'llm:beforeRequest'
  | 'llm:afterResponse'
  | 'tool:beforeCall'
  | 'tool:afterCall'
  | 'turn:finished'
  | 'mascot:moodChanged'
  | 'schedule:tick'
  | 'file:changed';

export type HookRuntime = 'declarative' | 'process' | 'http' | 'wasm';
export type HookAction = 'prepend' | 'append' | 'replace' | 'block' | 'log';

export interface HookRule {
  id: string;
  name: string;
  source: string;
  enabled: boolean;
  event: HookEventName;
  runtime: HookRuntime;
  priority: number;
  timeoutMs: number;
  command?: string;
  args?: string[];
  endpoint?: string;
  headers?: Record<string, string>;
  allowLoopback: boolean;
  wasmEntry?: string;
  pattern?: string;
  action?: HookAction;
  value?: string;
  updatedAt: number;
}

export interface HookExecution {
  hookId: string;
  hookName: string;
  runtime: string;
  status: 'applied' | 'skipped' | 'blocked' | 'error';
  output?: string;
  durationMs: number;
  error?: string;
}

export interface HookDispatchTrace {
  event: string;
  blocked: boolean;
  blockReason?: string;
  payload: Record<string, string>;
  steps: HookExecution[];
}

export const HOOK_EVENTS: HookEventName[] = [
  'prompt:beforeBuild',
  'prompt:afterBuild',
  'llm:beforeRequest',
  'llm:afterResponse',
  'tool:beforeCall',
  'tool:afterCall',
  'turn:finished',
  'mascot:moodChanged',
  'schedule:tick',
  'file:changed',
];

let hookRules: HookRule[] = [];
const listeners = new Set<() => void>();

function emit(next: HookRule[]): void {
  hookRules = next;
  for (const fn of listeners) fn();
}

export function getHookRules(): HookRule[] {
  return hookRules;
}

export function subscribeHookRules(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

let initialized = false;

export function initHooks(): void {
  if (initialized) return;
  initialized = true;
  if (!hasTransport()) return;

  api.hooks
    .list()
    .then(emit)
    .catch((err) => log.warn('hooks.list failed', { err: String(err) }));

  api.on('hooks.changed', emit);
}

export async function saveHookRule(rule: HookRule): Promise<HookRule> {
  const saved = await api.hooks.save(rule);
  await refreshHooks();
  return saved;
}

export async function deleteHookRule(id: string): Promise<void> {
  await api.hooks.delete({ id });
  await refreshHooks();
}

export async function dispatchHookDryRun(
  event: HookEventName,
  payload?: Record<string, string>,
): Promise<HookDispatchTrace> {
  return api.hooks.dispatch({ event, payload });
}

/** Run prompt lifecycle hooks around a system prompt string. Returns the (possibly mutated) text, or undefined when blocked. */
export async function applyPromptHooks(text: string): Promise<string | undefined> {
  if (!hasTransport()) return text;
  try {
    let payload: Record<string, string> = { text };
    const before = await api.hooks.dispatch({ event: 'prompt:beforeBuild', payload });
    if (before.blocked) {
      log.warn('prompt:beforeBuild blocked', { reason: before.blockReason });
      return undefined;
    }
    payload = before.payload ?? payload;
    const after = await api.hooks.dispatch({ event: 'prompt:afterBuild', payload });
    if (after.blocked) {
      log.warn('prompt:afterBuild blocked', { reason: after.blockReason });
      return undefined;
    }
    return after.payload?.text ?? payload.text ?? text;
  } catch (err) {
    log.warn('applyPromptHooks failed; using original prompt', { err: String(err) });
    return text;
  }
}

async function refreshHooks(): Promise<void> {
  if (!hasTransport()) return;
  const list = await api.hooks.list();
  emit(list);
}

/** Fire turn:finished lifecycle hooks (best-effort; never throws). */
export async function fireTurnFinishedHook(payload?: Record<string, string>): Promise<void> {
  if (!hasTransport()) return;
  try {
    await api.hooks.dispatch({ event: 'turn:finished', payload });
  } catch (err) {
    log.warn('turn:finished hook failed', { err: String(err) });
  }
}
