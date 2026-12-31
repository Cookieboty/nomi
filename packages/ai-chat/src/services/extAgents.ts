import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport } from './api';
import { onHostTransportReconnect } from './hostReconnect';

const log = createLogger('extAgents');

export type ExternalAgentProtocol = 'acp' | 'stream-json' | 'exec' | 'http-openai' | 'http-sse';

export interface ExternalAgentDriver {
  id: string;
  name: string;
  description?: string;
  source: string;
  enabled: boolean;
  protocol: ExternalAgentProtocol;
  command?: string;
  args?: string[];
  endpoint?: string;
  headers?: Record<string, string>;
  env?: Record<string, string>;
  allowLoopback: boolean;
  timeoutMs: number;
  updatedAt: number;
}

export interface ExternalAgentProbeResult {
  id: string;
  available: boolean;
  protocol: string;
  binaryPath?: string;
  version?: string;
  httpStatus?: number;
  latencyMs: number;
  error?: string;
}

let drivers: ExternalAgentDriver[] = [];
const listeners = new Set<() => void>();

function emit(next: ExternalAgentDriver[]): void {
  drivers = next;
  for (const fn of listeners) fn();
}

export function getExternalAgentDrivers(): ExternalAgentDriver[] {
  return drivers;
}

export function subscribeExternalAgentDrivers(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

let initialized = false;

export function initExtAgents(): void {
  if (initialized) return;
  initialized = true;

  if (!hasTransport()) return;

  api.extAgents
    .list()
    .then(emit)
    .catch((err) => log.warn('extAgents.list failed', { err: String(err) }));

  api.on('extAgents.changed', emit);
  onHostTransportReconnect(() => {
    void refreshExternalDrivers().catch(() => undefined);
  });
}

export async function saveExternalAgentDriver(
  driver: ExternalAgentDriver,
): Promise<ExternalAgentDriver> {
  const saved = await api.extAgents.save(driver);
  await refreshExternalDrivers();
  return saved;
}

export async function deleteExternalAgentDriver(id: string): Promise<void> {
  await api.extAgents.delete({ id });
  await refreshExternalDrivers();
}

export async function probeExternalAgentDriver(id: string): Promise<ExternalAgentProbeResult> {
  return api.extAgents.probe({ id });
}

async function refreshExternalDrivers(): Promise<void> {
  if (!hasTransport()) return;
  const list = await api.extAgents.list();
  emit(list);
}
