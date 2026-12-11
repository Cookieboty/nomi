import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport, type AppClient } from './api';
import { onHostTransportReconnect } from './hostReconnect';

const log = createLogger('hooks');

export type HookRule = Parameters<AppClient['hooks']['save']>[0];
export type HookEventName = HookRule['event'];
export type HookRuntime = HookRule['runtime'];
export type HookAction = NonNullable<HookRule['action']>;
export type HookDispatchTrace = Awaited<ReturnType<AppClient['hooks']['dispatch']>>;
export type HookExecution = HookDispatchTrace['steps'][number];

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
let loadedOnce = false;
let inflightLoad: Promise<HookRule[]> | null = null;
let loadSeq = 0;
let initialized = false;
const listeners = new Set<() => void>();

function emit(next: HookRule[]): void {
  hookRules = next;
  loadedOnce = true;
  for (const fn of listeners) fn();
}

export function getHookRules(): HookRule[] {
  return hookRules;
}

export function hasEnabledHookForEvent(event: HookEventName): boolean {
  return hookRules.some((r) => r.enabled && r.event === event);
}

export function subscribeHookRules(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export async function refreshHooks(): Promise<HookRule[]> {
  if (!hasTransport()) {
    loadedOnce = true;
    return hookRules;
  }
  const seq = ++loadSeq;
  try {
    const list = await api.hooks.list();
    if (seq === loadSeq) {
      emit(list);
    }
    return hookRules;
  } catch (err) {
    log.warn('hooks.list failed', { err: String(err) });
    return hookRules;
  }
}

export async function ensureHooksLoaded(): Promise<HookRule[]> {
  initHooks();
  if (!hasTransport() || loadedOnce) {
    return hookRules;
  }
  if (!inflightLoad) {
    inflightLoad = refreshHooks().finally(() => {
      inflightLoad = null;
    });
  }
  return inflightLoad;
}

export function initHooks(): void {
  if (initialized) return;
  initialized = true;
  if (!hasTransport()) return;

  void refreshHooks();
  api.on('hooks.changed', (next) => {
    loadSeq += 1;
    emit(next);
  });
  onHostTransportReconnect(() => {
    void refreshHooks();
  });
}

/** Test-only helper to reset cached hook rules between vitest runs. */
export function resetHooksCacheForTest(): void {
  hookRules = [];
  loadedOnce = false;
  inflightLoad = null;
  loadSeq = 0;
  initialized = false;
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

/** Fire turn:finished lifecycle hooks only when at least one enabled rule listens for turn:finished. */
export async function fireTurnFinishedHook(payload?: Record<string, string>): Promise<void> {
  if (!hasTransport()) return;
  try {
    await ensureHooksLoaded();
    if (!hasEnabledHookForEvent('turn:finished')) {
      return;
    }
    await api.hooks.dispatch({ event: 'turn:finished', payload });
  } catch (err) {
    log.warn('turn:finished hook failed', { err: String(err) });
  }
}
