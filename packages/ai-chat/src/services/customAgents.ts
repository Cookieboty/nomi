import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport } from './api';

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
