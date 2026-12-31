/**
 * Bot platform, Shared Blackboard, and Multi-Protocol Connectors contract schemas.
 */
import { z } from 'zod';

export const BotNodePosition = z.object({
  x: z.number(),
  y: z.number(),
});

export const BotDAGNode = z.object({
  id: z.string().min(1),
  type: z.string().min(1),
  label: z.string(),
  position: BotNodePosition,
  config: z.record(z.string(), z.unknown()).optional(),
});

export const BotDAGEdge = z.object({
  id: z.string(),
  source: z.string().min(1),
  sourceHandle: z.string().optional(),
  target: z.string().min(1),
  targetHandle: z.string().optional(),
  label: z.string().optional(),
});

export const BotDAGViewport = z.object({
  x: z.number(),
  y: z.number(),
  zoom: z.number(),
});

export const BotPlaybookDAG = z.object({
  schemaVersion: z.number().int().optional(),
  nodes: z.array(BotDAGNode),
  edges: z.array(BotDAGEdge),
  viewport: BotDAGViewport.optional(),
});

export const BotTriggerSpec = z.object({
  id: z.string(),
  kind: z.string(),
  enabled: z.boolean(),
  config: z.record(z.string(), z.unknown()).optional(),
});

export const BotCircuitBreakerPolicy = z.object({
  consecutiveFailures: z.number().int().min(1),
  cooldownMs: z.number().int().min(0),
  pauseOnTrip: z.boolean(),
});

export const BotSchedulePolicy = z.object({
  mode: z.string(),
  maxConcurrency: z.number().int().optional(),
  dedupeKeyExpr: z.string().optional(),
  batchWindowMs: z.number().int().optional(),
  batchMaxItems: z.number().int().optional(),
  debounceMs: z.number().int().optional(),
  maxRetries: z.number().int().optional(),
  circuitBreaker: BotCircuitBreakerPolicy.optional(),
});

export const BotSafeOutputRule = z.object({
  action: z.string(),
  mode: z.string(),
  allowWhenTainted: z.boolean().optional(),
});

export const BotConnectionGrant = z.object({
  connectionId: z.string(),
  capabilities: z.array(z.string()),
  resources: z.array(z.string()),
});

export const BotComputerPolicy = z.object({
  allowAx: z.boolean().optional(),
  allowPointer: z.boolean().optional(),
  allowedApps: z.array(z.string()).optional(),
  requireIsolation: z.boolean().optional(),
  maxActionsPerStep: z.number().int().nonnegative().optional(),
});

export const BotCapabilityGrant = z.object({
  projectId: z.string().optional(),
  allowedPaths: z.array(z.string()).optional(),
  scheduledPage: z.string().max(2000).optional(),
  projectOps: z.boolean().optional(),
  delegation: z.boolean().optional(),
  browser: z.boolean().optional(),
  computer: BotComputerPolicy.optional(),
  allowedTools: z.array(z.string()).optional(),
  allowedCustomAgents: z.array(z.string()).optional(),
  connections: z.array(BotConnectionGrant).optional(),
  safeOutputs: z.array(BotSafeOutputRule).optional(),
});

export const BotBudgetPolicy = z.object({
  maxStepsPerRun: z.number().int().optional(),
  maxLoopIterations: z.number().int().optional(),
  maxHops: z.number().int().optional(),
  maxTokensPerRun: z.number().int().optional(),
  dailyTokenLimit: z.number().int().optional(),
  dailyCostUsdLimit: z.number().optional(),
  stepTimeoutMs: z.number().int().optional(),
});

export const BotRuntimeSpec = z.object({
  kind: z.enum(['nomi', 'cli']),
  modelRef: z.string().max(300).nullable().optional(),
  cli: z.string().min(1).max(64).optional(),
  source: z.enum(['local', 'official', 'thirdParty']).optional(),
  accountId: z.string().max(256).optional(),
  model: z.string().max(300).optional(),
  reasoningEffort: z.string().max(32).optional(),
});

export const BotSpecSchema = z.looseObject({
  workflows: z
    .array(
      z.object({
        id: z.string().min(1),
        name: z.string().min(1),
        description: z.string().optional(),
        playbook: BotPlaybookDAG,
        triggers: z.array(BotTriggerSpec),
        capabilities: BotCapabilityGrant,
      }),
    )
    .optional(),
  id: z.string().optional(),
  name: z.string().min(1),
  description: z.string().optional(),
  icon: z.string().optional(),
  enabled: z.boolean(),
  source: z.string().optional(),
  version: z.number().int().optional(),
  runtime: BotRuntimeSpec.optional(),
  triggers: z.array(BotTriggerSpec),
  schedulePolicy: BotSchedulePolicy,
  playbook: BotPlaybookDAG,
  ledgerSchema: z.unknown().optional(),
  capabilities: BotCapabilityGrant,
  budget: BotBudgetPolicy,
  createdAt: z.number().optional(),
  updatedAt: z.number().optional(),
});

export const BotValidationIssue = z.looseObject({
  severity: z.string(),
  nodeId: z.string().optional(),
  edgeId: z.string().optional(),
  code: z.string(),
  message: z.string(),
});

export const BotValidationResult = z.looseObject({
  valid: z.boolean(),
  issues: z.array(BotValidationIssue),
});

export const BotRunView = z.looseObject({
  workflowId: z.string().optional(),
  workflowName: z.string().optional(),
  id: z.string(),
  botId: z.string(),
  status: z.string(),
  triggerKind: z.string(),
  triggerPayload: z.unknown().optional(),
  causationId: z.string().optional(),
  correlationId: z.string().optional(),
  hopCount: z.number().int(),
  taintedFromExternal: z.boolean(),
  usage: z.looseObject({
    inputTokens: z.number().int(),
    outputTokens: z.number().int(),
    totalTokens: z.number().int(),
    costUsd: z.number(),
  }),
  startedAt: z.number(),
  activeStartedAt: z.number().optional(),
  activeDurationMs: z.number().int().optional(),
  finishedAt: z.number().nullable().optional(),
  error: z.string().optional(),
});

export const BotStepCheckpointView = z.looseObject({
  runId: z.string(),
  nodeId: z.string(),
  attempt: z.number().int(),
  status: z.string(),
  input: z.unknown().optional(),
  output: z.unknown().optional(),
  trace: z.array(z.record(z.string(), z.unknown())).optional(),
  selectedPorts: z.array(z.string()).optional(),
  startedAt: z.number(),
  finishedAt: z.number().nullable().optional(),
  durationMs: z.number().int(),
  tokensUsed: z.number().int(),
  error: z.string().optional(),
});

export const BotRunLiveStateView = z.looseObject({
  nodeId: z.string().optional(),
  seq: z.number().int(),
  text: z.string().optional(),
  thinking: z.boolean().optional(),
  trace: z.array(z.record(z.string(), z.unknown())).optional(),
  startedAt: z.number().optional(),
  updatedAt: z.number().optional(),
});

export const BotRunDetailView = z.looseObject({
  run: BotRunView,
  checkpoints: z.array(BotStepCheckpointView),
  live: BotRunLiveStateView.nullable().optional(),
});

export const BotLedgerRecord = z.looseObject({
  botId: z.string(),
  entityKey: z.string(),
  status: z.string(),
  title: z.string(),
  data: z.record(z.string(), z.unknown()).optional(),
  tags: z.array(z.string()).optional(),
  lastRunId: z.string().optional(),
  version: z.number().int().optional(),
  createdAt: z.number().optional(),
  updatedAt: z.number().optional(),
});

export const BotHITLResolution = z.object({
  action: z.string(),
  feedback: z.string().optional(),
  payload: z.record(z.string(), z.unknown()).optional(),
});

export const BotHITLInboxItem = z.looseObject({
  id: z.string(),
  botId: z.string(),
  runId: z.string(),
  nodeId: z.string(),
  title: z.string(),
  targetAction: z.string().optional(),
  status: z.string(),
  provenance: z.looseObject({
    triggerKind: z.string(),
    causationId: z.string().optional(),
    summary: z.string(),
    tainted: z.boolean(),
  }),
  impactDiff: z.record(z.string(), z.unknown()).optional(),
  allowedActions: z.array(z.string()),
  resolution: BotHITLResolution.nullable().optional(),
  createdAt: z.number(),
  resolvedAt: z.number().nullable().optional(),
});

export const BotDLQEntry = z.looseObject({
  id: z.string(),
  botId: z.string(),
  runId: z.string(),
  failedNodeId: z.string().optional(),
  errorCode: z.string().optional(),
  errorMessage: z.string(),
  triggerKind: z.string().optional(),
  taintedFromExternal: z.boolean().optional(),
  causationId: z.string().optional(),
  correlationId: z.string().optional(),
  hopCount: z.number().int().optional(),
  triggerPayload: z.unknown().optional(),
  checkpoints: z.array(BotStepCheckpointView).optional(),
  ledgerSnapshot: z.array(BotLedgerRecord).optional(),
  retryCount: z.number().int(),
  status: z.string(),
  createdAt: z.number(),
});

export const BotTemplateView = z.looseObject({
  id: z.string(),
  name: z.string(),
  description: z.string(),
  category: z.string(),
  source: z.string(),
  pluginId: z.string().optional(),
  board: z.unknown().optional(),
  bots: z.array(BotSpecSchema),
});

export const BotNLCompileResult = z.looseObject({
  bot: BotSpecSchema,
  validation: BotValidationResult,
});

export const BlackboardACL = z.object({
  readers: z.array(z.string()).optional(),
  writers: z.array(z.string()).optional(),
});

export const BlackboardView = z.looseObject({
  id: z.string().optional(),
  name: z.string(),
  description: z.string().optional(),
  scope: z.string(),
  schema: z.unknown().optional(),
  acl: BlackboardACL,
  createdAt: z.number().optional(),
  updatedAt: z.number().optional(),
});

export const BlackboardEntryView = z.looseObject({
  boardId: z.string(),
  key: z.string(),
  kind: z.string(),
  value: z.unknown().optional(),
  version: z.number().int(),
  authorBotId: z.string().optional(),
  authorRunId: z.string().optional(),
  causationId: z.string().optional(),
  hopCount: z.number().int(),
  tainted: z.boolean(),
  tags: z.array(z.string()).optional(),
  expiresAt: z.number().nullable().optional(),
  updatedAt: z.number(),
});

export const BlackboardRevisionView = z.looseObject({
  id: z.string(),
  boardId: z.string(),
  key: z.string(),
  prevVersion: z.number().int(),
  newVersion: z.number().int(),
  value: z.unknown().optional(),
  authorType: z.string(),
  authorId: z.string(),
  runId: z.string().optional(),
  reason: z.string().optional(),
  createdAt: z.number(),
});

export const BlackboardLeaseView = z.looseObject({
  boardId: z.string(),
  key: z.string(),
  botId: z.string(),
  runId: z.string(),
  token: z.string(),
  expiresAt: z.number(),
  createdAt: z.number(),
});

export const ConnectorConfigView = z.looseObject({
  id: z.string(),
  provider: z.string(),
  name: z.string(),
  enabled: z.boolean(),
  settings: z.record(z.string(), z.unknown()),
  hasSecret: z.boolean(),
  status: z.string(),
  lastError: z.string().optional(),
  createdAt: z.number(),
  updatedAt: z.number(),
});

export const ConnectorCreateInput = z.object({
  id: z.string().optional(),
  provider: z.string(),
  name: z.string().min(1),
  enabled: z.boolean(),
  settings: z.record(z.string(), z.unknown()),
  secret: z.string().optional(),
  webhookSecret: z.string().optional(),
});

export const ConnectorUpdateInput = z.object({
  id: z.string(),
  name: z.string().optional(),
  enabled: z.boolean().optional(),
  settings: z.record(z.string(), z.unknown()).optional(),
  secret: z.string().optional(),
  webhookSecret: z.string().optional(),
  clearSecret: z.boolean().optional(),
});

export const ConnectorTestResult = z.looseObject({
  ok: z.boolean(),
  message: z.string(),
});

export const WebhookRouteStatusView = z.looseObject({
  listening: z.boolean(),
  listenAddr: z.string(),
  port: z.number().int(),
  tunnelBaseUrl: z.string().optional(),
  routes: z.array(
    z.looseObject({
      connectorId: z.string(),
      name: z.string(),
      routeId: z.string(),
      localUrl: z.string(),
      publicUrl: z.string(),
      authMode: z.string(),
      tunnelBaseUrl: z.string().optional(),
    }),
  ),
});
