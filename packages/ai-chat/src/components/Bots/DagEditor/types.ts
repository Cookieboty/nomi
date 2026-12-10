export type DagNodeType =
  | 'trigger'
  | 'router'
  | 'parallel_map'
  | 'evaluator_loop'
  | 'hitl_gate'
  | 'llm'
  | 'agent'
  | 'connector_action'
  | 'transform'
  | 'ledger_op'
  | 'blackboard_op'
  | 'emit_event';

export type NodeCategory = 'trigger' | 'flow' | 'intelligence' | 'state';

export interface NodePosition {
  x: number;
  y: number;
}

export interface DAGNode {
  id: string;
  type: DagNodeType | string;
  label: string;
  position: NodePosition;
  config?: Record<string, unknown>;
}

export interface DAGEdge {
  id: string;
  source: string;
  sourceHandle?: string;
  target: string;
  targetHandle?: string;
  label?: string;
}

export interface DAGViewport {
  x: number;
  y: number;
  zoom: number;
}

export interface PlaybookDAG {
  schemaVersion?: number;
  nodes: DAGNode[];
  edges: DAGEdge[];
  viewport?: DAGViewport;
}

export interface TriggerSpec {
  id: string;
  kind: string;
  enabled: boolean;
  config?: Record<string, unknown>;
}

export interface SchedulePolicy {
  mode: string;
  maxConcurrency?: number;
  dedupeKeyExpr?: string;
  batchWindowMs?: number;
  batchMaxItems?: number;
  debounceMs?: number;
  maxRetries?: number;
  circuitBreaker?: {
    consecutiveFailures: number;
    cooldownMs: number;
    pauseOnTrip: boolean;
  };
}

export interface SafeOutputRule {
  action: string;
  mode: string;
  allowWhenTainted?: boolean;
}

export interface CapabilityGrant {
  projectId?: string;
  allowedPaths?: string[];
  allowedTools?: string[];
  allowedCustomAgents?: string[];
  connections?: Array<{
    connectionId: string;
    capabilities: string[];
    resources: string[];
  }>;
  safeOutputs?: SafeOutputRule[];
}

export interface BudgetPolicy {
  maxStepsPerRun?: number;
  maxLoopIterations?: number;
  maxHops?: number;
  maxTokensPerRun?: number;
  dailyTokenLimit?: number;
  dailyCostUsdLimit?: number;
  stepTimeoutMs?: number;
}

export interface BotSpec {
  id?: string;
  name: string;
  description?: string;
  icon?: string;
  enabled: boolean;
  source?: string;
  version?: number;
  triggers: TriggerSpec[];
  schedulePolicy: SchedulePolicy;
  playbook: PlaybookDAG;
  ledgerSchema?: unknown;
  capabilities: CapabilityGrant;
  budget: BudgetPolicy;
  createdAt?: number;
  updatedAt?: number;
}

export interface ValidationIssue {
  severity: string;
  nodeId?: string;
  edgeId?: string;
  code: string;
  message: string;
}

export interface ValidationResult {
  valid: boolean;
  issues: ValidationIssue[];
}

export interface StepCheckpoint {
  runId: string;
  nodeId: string;
  attempt: number;
  status: string;
  input?: unknown;
  output?: unknown;
  selectedPorts?: string[];
  startedAt: number;
  finishedAt?: number | null;
  durationMs: number;
  tokensUsed: number;
  error?: string;
}

export interface BotRun {
  id: string;
  botId: string;
  status: string;
  triggerKind: string;
  triggerPayload?: unknown;
  causationId?: string;
  correlationId?: string;
  hopCount: number;
  taintedFromExternal: boolean;
  usage: {
    inputTokens: number;
    outputTokens: number;
    totalTokens: number;
    costUsd: number;
  };
  startedAt: number;
  finishedAt?: number | null;
  error?: string;
}

export interface BotRunDetail {
  run: BotRun;
  checkpoints: StepCheckpoint[];
}

export interface LedgerRecord {
  botId: string;
  entityKey: string;
  status: string;
  title: string;
  data?: Record<string, unknown>;
  tags?: string[];
  lastRunId?: string;
  version?: number;
  createdAt?: number;
  updatedAt?: number;
}

export interface HITLInboxItem {
  id: string;
  botId: string;
  runId: string;
  nodeId: string;
  title: string;
  targetAction?: string;
  status: string;
  provenance: {
    triggerKind: string;
    causationId?: string;
    summary: string;
    tainted: boolean;
  };
  impactDiff?: Record<string, unknown>;
  allowedActions: string[];
  resolution?: {
    action: string;
    feedback?: string;
    payload?: Record<string, unknown>;
  } | null;
  createdAt: number;
  resolvedAt?: number | null;
}

export interface DLQEntry {
  id: string;
  botId: string;
  runId: string;
  failedNodeId?: string;
  errorCode?: string;
  errorMessage: string;
  triggerPayload?: unknown;
  checkpoints?: StepCheckpoint[];
  ledgerSnapshot?: LedgerRecord[];
  retryCount: number;
  status: string;
  createdAt: number;
}

export interface BotTemplate {
  id: string;
  name: string;
  description: string;
  category: string;
  source: string;
  pluginId?: string;
  board?: unknown;
  bots: BotSpec[];
}

export interface Blackboard {
  id?: string;
  name: string;
  description?: string;
  scope: string;
  schema?: unknown;
  acl: { readers?: string[]; writers?: string[] };
  createdAt?: number;
  updatedAt?: number;
}

export interface BlackboardEntry {
  boardId: string;
  key: string;
  kind: string;
  value?: unknown;
  version: number;
  authorBotId?: string;
  authorRunId?: string;
  causationId?: string;
  hopCount: number;
  tainted: boolean;
  tags?: string[];
  expiresAt?: number | null;
  updatedAt: number;
}

export interface BlackboardRevision {
  id: string;
  boardId: string;
  key: string;
  prevVersion: number;
  newVersion: number;
  value?: unknown;
  authorType: string;
  authorId: string;
  runId?: string;
  reason?: string;
  createdAt: number;
}

export interface BlackboardLease {
  boardId: string;
  key: string;
  botId: string;
  runId: string;
  token: string;
  expiresAt: number;
  createdAt: number;
}

export interface ConnectorConfig {
  id: string;
  provider: string;
  name: string;
  enabled: boolean;
  settings: Record<string, unknown>;
  hasSecret: boolean;
  status: string;
  lastError?: string;
  createdAt: number;
  updatedAt: number;
}

export interface WebhookRouteStatus {
  listening: boolean;
  listenAddr: string;
  port: number;
  tunnelBaseUrl?: string;
  routes: Array<{
    connectorId: string;
    name: string;
    routeId: string;
    localUrl: string;
    publicUrl: string;
    authMode: string;
    tunnelBaseUrl?: string;
  }>;
}

export interface NodeCatalogEntry {
  type: DagNodeType;
  category: NodeCategory;
  titleKey: string;
  defaultLabel: string;
  defaultConfig: Record<string, unknown>;
}

export const NODE_CATALOG: NodeCatalogEntry[] = [
  {
    type: 'trigger',
    category: 'trigger',
    titleKey: 'ui.bots.node-trigger',
    defaultLabel: 'Trigger',
    defaultConfig: {},
  },
  {
    type: 'router',
    category: 'flow',
    titleKey: 'ui.bots.node-router',
    defaultLabel: 'Router',
    defaultConfig: {
      mode: 'expr',
      routes: [{ port: 'match', label: 'Match', condition: 'true' }],
      defaultPort: 'default',
    },
  },
  {
    type: 'parallel_map',
    category: 'flow',
    titleKey: 'ui.bots.node-parallel-map',
    defaultLabel: 'Parallel Map',
    defaultConfig: {
      itemsExpr: 'trigger.payload.items',
      maxConcurrency: 3,
      subNodeType: 'transform',
      subConfig: { template: '{{ item }}' },
    },
  },
  {
    type: 'evaluator_loop',
    category: 'flow',
    titleKey: 'ui.bots.node-evaluator-loop',
    defaultLabel: 'Evaluator Loop',
    defaultConfig: {
      maxIterations: 3,
      generator: { prompt: 'Generate candidate for {{ trigger.payload }}' },
      evaluator: { prompt: 'Evaluate quality' },
    },
  },
  {
    type: 'hitl_gate',
    category: 'flow',
    titleKey: 'ui.bots.node-hitl-gate',
    defaultLabel: 'HITL Gate',
    defaultConfig: { title: 'Approval Required', summary: '' },
  },
  {
    type: 'llm',
    category: 'intelligence',
    titleKey: 'ui.bots.node-llm',
    defaultLabel: 'LLM Step',
    defaultConfig: { prompt: 'Analyze {{ trigger.payload }}' },
  },
  {
    type: 'agent',
    category: 'intelligence',
    titleKey: 'ui.bots.node-agent',
    defaultLabel: 'Agent Task',
    defaultConfig: { brief: 'Complete task cleanly', worktree: false },
  },
  {
    type: 'connector_action',
    category: 'intelligence',
    titleKey: 'ui.bots.node-connector-action',
    defaultLabel: 'Connector Action',
    defaultConfig: { connectionId: '', action: 'github.read', params: {} },
  },
  {
    type: 'transform',
    category: 'intelligence',
    titleKey: 'ui.bots.node-transform',
    defaultLabel: 'Transform',
    defaultConfig: { template: '{{ trigger.payload }}' },
  },
  {
    type: 'ledger_op',
    category: 'state',
    titleKey: 'ui.bots.node-ledger-op',
    defaultLabel: 'Ledger Op',
    defaultConfig: { op: 'upsert', entityKey: 'item-{{ run.id }}', status: 'done', title: 'Item' },
  },
  {
    type: 'blackboard_op',
    category: 'state',
    titleKey: 'ui.bots.node-blackboard-op',
    defaultLabel: 'Blackboard Op',
    defaultConfig: {
      op: 'write',
      boardId: 'intel-board',
      key: 'note/{{ run.id }}',
      kind: 'finding',
    },
  },
  {
    type: 'emit_event',
    category: 'state',
    titleKey: 'ui.bots.node-emit-event',
    defaultLabel: 'Emit Event',
    defaultConfig: { eventName: 'bot.completed', targetBotId: '' },
  },
];

export type BotDLQEntry = DLQEntry;
export type BotHITLInboxItem = HITLInboxItem;
export type BotLedgerRecord = LedgerRecord;

export function nodeCategoryOf(type: string): NodeCategory {
  return NODE_CATALOG.find((c) => c.type === type)?.category ?? 'intelligence';
}
