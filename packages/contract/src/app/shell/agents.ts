import { z } from 'zod';

export const CustomAgentMemoryPolicy = z.enum(['shared', 'isolated', 'readonly', 'none']);
export const CustomAgentOutputStyle = z.enum(['concise', 'balanced', 'detailed']);

export const CustomAgentModelRoute = z.object({
  providerId: z.string(),
  modelId: z.string(),
  temperature: z.number(),
  maxTokens: z.number().int().optional(),
  fallbackChainId: z.string().optional(),
});

export const CustomAgentToolScope = z.object({
  mcpServerIds: z.array(z.string()).optional(),
  skillIds: z.array(z.string()).optional(),
  kbCollection: z.string().optional(),
  memoryPolicy: CustomAgentMemoryPolicy,
});

export const CustomAgentAppearanceLink = z.object({
  characterPackId: z.string().optional(),
  presetId: z.string().optional(),
  badgeColor: z.string().optional(),
});

export const CustomAgentSquadMember = z.object({
  agentId: z.string(),
  role: z.string(),
});

export const CustomAgent = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string().optional(),
  avatar: z.string().optional(),
  source: z.string(),
  enabled: z.boolean(),
  systemPrompt: z.string(),
  outputStyle: CustomAgentOutputStyle,
  variables: z.array(z.string()).optional(),
  model: CustomAgentModelRoute,
  tools: CustomAgentToolScope,
  appearance: CustomAgentAppearanceLink,
  squad: z.array(CustomAgentSquadMember).optional(),
  triggerPrefix: z.string().optional(),
  updatedAt: z.number().int(),
});

export const CustomAgentIdInput = z.object({
  id: z.string(),
});

export const CustomAgentRenderPromptInput = z.object({
  id: z.string(),
  variables: z.record(z.string(), z.string()).optional(),
});

export const CustomAgentRenderPromptOutput = z.object({
  renderedPrompt: z.string(),
});

export const ExternalAgentProtocol = z.enum([
  'acp',
  'stream-json',
  'exec',
  'http-openai',
  'http-sse',
]);

export const ExternalAgentDriver = z.object({
  id: z.string(),
  name: z.string(),
  description: z.string().optional(),
  source: z.string(),
  enabled: z.boolean(),
  protocol: ExternalAgentProtocol,
  command: z.string().optional(),
  args: z.array(z.string()).optional(),
  endpoint: z.string().optional(),
  headers: z.record(z.string(), z.string()).optional(),
  env: z.record(z.string(), z.string()).optional(),
  allowLoopback: z.boolean(),
  timeoutMs: z.number().int(),
  updatedAt: z.number().int(),
});

export const ExternalAgentProbeResult = z.object({
  id: z.string(),
  available: z.boolean(),
  protocol: z.string(),
  binaryPath: z.string().optional(),
  version: z.string().optional(),
  httpStatus: z.number().int().optional(),
  latencyMs: z.number().int(),
  error: z.string().optional(),
});
