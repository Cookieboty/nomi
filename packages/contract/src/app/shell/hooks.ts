import { z } from 'zod';

export const HookEventName = z.enum([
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
]);

export const HookRuntime = z.enum(['declarative', 'process', 'http', 'wasm']);
export const HookAction = z.enum(['prepend', 'append', 'replace', 'block', 'log']);
export const HookStepStatus = z.enum(['applied', 'skipped', 'blocked', 'error']);

export const HookRule = z.object({
  id: z.string(),
  name: z.string(),
  source: z.string(),
  enabled: z.boolean(),
  event: HookEventName,
  runtime: HookRuntime,
  priority: z.number().int(),
  timeoutMs: z.number().int(),
  command: z.string().optional(),
  args: z.array(z.string()).optional(),
  endpoint: z.string().optional(),
  headers: z.record(z.string(), z.string()).optional(),
  allowLoopback: z.boolean(),
  wasmEntry: z.string().optional(),
  pattern: z.string().optional(),
  action: HookAction.optional(),
  value: z.string().optional(),
  updatedAt: z.number().int(),
});

export const HookIdInput = z.object({
  id: z.string(),
});

export const HookDispatchInput = z.object({
  event: HookEventName,
  payload: z.record(z.string(), z.string()).optional(),
});

export const HookExecution = z.object({
  hookId: z.string(),
  hookName: z.string(),
  runtime: z.string(),
  status: HookStepStatus,
  output: z.string().optional(),
  durationMs: z.number().int(),
  error: z.string().optional(),
});

export const HookDispatchTrace = z.object({
  event: z.string(),
  blocked: z.boolean(),
  blockReason: z.string().optional(),
  payload: z.record(z.string(), z.string()),
  steps: z.array(HookExecution),
});
