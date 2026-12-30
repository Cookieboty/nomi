import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport } from './api';
import { onHostTransportReconnect } from './hostReconnect';

const log = createLogger('customAgents');

export type CustomAgentMemoryPolicy = 'shared' | 'isolated' | 'readonly' | 'none';
export type CustomAgentOutputStyle = 'concise' | 'balanced' | 'detailed';

export interface CustomAgent {
  id: string;
  name: string;
  description?: string;
  avatar?: string;
  source: string;
  enabled: boolean;
  systemPrompt: string;
  outputStyle: CustomAgentOutputStyle;
  variables?: string[];
  model: {
    providerId: string;
    modelId: string;
    temperature: number;
    maxTokens?: number;
    fallbackChainId?: string;
  };
  tools: {
    mcpServerIds?: string[];
    skillIds?: string[];
    kbCollection?: string;
    memoryPolicy: CustomAgentMemoryPolicy;
  };
  appearance: {
    characterPackId?: string;
    presetId?: string;
    badgeColor?: string;
  };
  squad?: Array<{ agentId: string; role: string }>;
  triggerPrefix?: string;
  updatedAt: number;
}

let agents: CustomAgent[] = [];
const listeners = new Set<() => void>();

function emit(next: CustomAgent[]): void {
  agents = next;
  for (const fn of listeners) fn();
}

export function getCustomAgents(): CustomAgent[] {
  return agents;
}

export function subscribeCustomAgents(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

let initialized = false;

export function initCustomAgents(): void {
  if (initialized) return;
  initialized = true;

  if (!hasTransport()) return;

  api.customAgents
    .list()
    .then(emit)
    .catch((err) => log.warn('customAgents.list failed', { err: String(err) }));

  api.on('customAgents.changed', emit);
  onHostTransportReconnect(() => {
    void refreshCustomAgents().catch(() => undefined);
  });
}

export async function listCustomAgentTemplates(): Promise<CustomAgent[]> {
  if (!hasTransport()) return [];
  return api.customAgents.templates();
}

export async function saveCustomAgent(agent: CustomAgent): Promise<CustomAgent> {
  const saved = await api.customAgents.save(agent);
  await refreshCustomAgents();
  return saved;
}

export async function deleteCustomAgent(id: string): Promise<void> {
  await api.customAgents.delete({ id });
  await refreshCustomAgents();
}

export async function renderCustomAgentPrompt(
  id: string,
  variables?: Record<string, string>,
): Promise<string> {
  const res = await api.customAgents.renderPrompt({ id, variables });
  return res.renderedPrompt;
}

async function refreshCustomAgents(): Promise<void> {
  if (!hasTransport()) return;
  const list = await api.customAgents.list();
  emit(list);
}

let activeChatAgentId: string | null = null;

export function setActiveChatCustomAgent(id: string | null): void {
  activeChatAgentId = id && id.trim() ? id.trim() : null;
}

export function getActiveChatCustomAgentId(): string | null {
  return activeChatAgentId;
}

export function getActiveChatCustomAgent(): CustomAgent | null {
  if (!activeChatAgentId) return null;
  return agents.find((a) => a.id === activeChatAgentId && a.enabled) ?? null;
}

export interface CustomAgentTriggerMatch {
  agent: CustomAgent;
  /** Message with the trigger prefix removed (trimmed). */
  rest: string;
}

/** Match an enabled agent by triggerPrefix at the start of the user message. */
export function matchCustomAgentTrigger(message: string): CustomAgentTriggerMatch | null {
  const text = message ?? '';
  const enabled = agents.filter((a) => a.enabled && a.triggerPrefix?.trim());
  // Longer prefixes win to avoid ambiguity.
  enabled.sort((a, b) => (b.triggerPrefix?.length ?? 0) - (a.triggerPrefix?.length ?? 0));
  for (const agent of enabled) {
    const prefix = agent.triggerPrefix!.trim();
    if (text === prefix || text.startsWith(prefix + ' ') || text.startsWith(prefix + '\n')) {
      return { agent, rest: text.slice(prefix.length).trimStart() };
    }
  }
  return null;
}

export interface CustomAgentModelOverride {
  providerId?: string;
  modelId?: string;
  temperature?: number;
  maxTokens?: number;
  /** Original fallbackChainId when set (may be unresolvable). */
  fallbackChainId?: string;
  /** Resolved from fallbackChainId when it is a gateway provider/model ref. */
  fallbackProviderId?: string;
  fallbackModelId?: string;
}

/**
 * Interpret fallbackChainId as a gateway `provider/model` ref.
 * There is no fallback-chain registry in-repo (provider-level chains were removed).
 */
export function resolveFallbackChainId(
  raw: string | undefined | null,
): { providerId: string; modelId: string } | undefined {
  const id = raw?.trim() ?? '';
  if (!id) return undefined;
  const i = id.indexOf('/');
  if (i <= 0 || i >= id.length - 1) return undefined;
  const providerId = id.slice(0, i).trim();
  const modelId = id.slice(i + 1).trim();
  if (!providerId || !modelId) return undefined;
  return { providerId, modelId };
}

export interface CustomAgentTurnExtras {
  extra?: string;
  message: string;
  modelOverride?: CustomAgentModelOverride;
  agentId?: string;
}

export interface WireModelOverride {
  providerId?: string;
  modelId?: string;
  temperature?: number;
  maxTokens?: number;
  fallbackProviderId?: string;
  fallbackModelId?: string;
}

/** Map a CustomAgentModelOverride to wire-format fields (returns undefined when empty). */
export function toWireModelOverride(
  override?: CustomAgentModelOverride | null,
): WireModelOverride | undefined {
  if (!override) return undefined;
  const out: WireModelOverride = {
    ...(override.providerId ? { providerId: override.providerId } : {}),
    ...(override.modelId ? { modelId: override.modelId } : {}),
    ...(typeof override.temperature === 'number' ? { temperature: override.temperature } : {}),
    ...(typeof override.maxTokens === 'number' && override.maxTokens > 0
      ? { maxTokens: override.maxTokens }
      : {}),
    ...(override.fallbackProviderId ? { fallbackProviderId: override.fallbackProviderId } : {}),
    ...(override.fallbackModelId ? { fallbackModelId: override.fallbackModelId } : {}),
  };
  return Object.keys(out).length > 0 ? out : undefined;
}

/** Resolve matched custom agent and stripped message locally without issuing a renderPrompt RPC. */
export function resolveActiveCustomAgentTurn(message: string): {
  agent?: CustomAgent;
  message: string;
  modelOverride?: CustomAgentModelOverride;
} {
  const triggered = matchCustomAgentTrigger(message);
  const agent = triggered?.agent ?? getActiveChatCustomAgent();
  if (!agent) return { message };
  return {
    agent,
    message: triggered ? triggered.rest : message,
    modelOverride: customAgentModelOverride(agent),
  };
}

/** Collect non-empty model routing fields from an enabled custom agent. */
export function customAgentModelOverride(agent: CustomAgent): CustomAgentModelOverride | undefined {
  const providerId = agent.model?.providerId?.trim() || undefined;
  const modelId = agent.model?.modelId?.trim() || undefined;
  const maxTokens =
    typeof agent.model?.maxTokens === 'number' && agent.model.maxTokens > 0
      ? agent.model.maxTokens
      : undefined;
  const fallbackChainId = agent.model?.fallbackChainId?.trim() || undefined;
  const fallback = resolveFallbackChainId(fallbackChainId);
  const hasTemp = typeof agent.model?.temperature === 'number';
  if (
    !providerId &&
    !modelId &&
    maxTokens === undefined &&
    !hasTemp &&
    !fallbackChainId &&
    !fallback
  ) {
    return undefined;
  }
  return {
    ...(providerId ? { providerId } : {}),
    ...(modelId ? { modelId } : {}),
    ...(hasTemp ? { temperature: agent.model.temperature } : {}),
    ...(maxTokens !== undefined ? { maxTokens } : {}),
    ...(fallbackChainId ? { fallbackChainId } : {}),
    ...(fallback
      ? { fallbackProviderId: fallback.providerId, fallbackModelId: fallback.modelId }
      : {}),
  };
}

/** Resolve extra system prompt text from active agent and/or trigger prefix. */
export async function resolveCustomAgentSystemExtra(
  message: string,
): Promise<CustomAgentTurnExtras> {
  const triggered = matchCustomAgentTrigger(message);
  const agent = triggered?.agent ?? getActiveChatCustomAgent();
  if (!agent) return { message };
  const modelOverride = customAgentModelOverride(agent);
  try {
    const rendered = await renderCustomAgentPrompt(agent.id, {
      message: triggered?.rest ?? message,
    });
    return {
      extra: rendered,
      message: triggered ? triggered.rest : message,
      ...(modelOverride ? { modelOverride } : {}),
      agentId: agent.id,
    };
  } catch (err) {
    log.warn('resolveCustomAgentSystemExtra failed', { err: String(err), id: agent.id });
    return {
      message: triggered ? triggered.rest : message,
      ...(modelOverride ? { modelOverride } : {}),
      agentId: agent.id,
    };
  }
}

/** @internal test-only */
export function __setCustomAgentsForTest(next: CustomAgent[]): void {
  emit(next);
}
