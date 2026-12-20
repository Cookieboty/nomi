import type { api } from '../../../services/api';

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

export type BotSpec = Awaited<ReturnType<typeof api.bots.list>>[number];
export type BotRuntimeSpec = NonNullable<BotSpec['runtime']>;
export type PlaybookDAG = BotSpec['playbook'];
export type DAGNode = PlaybookDAG['nodes'][number];
export type DAGEdge = PlaybookDAG['edges'][number];
export type DAGViewport = PlaybookDAG['viewport'];
export type NodePosition = DAGNode['position'];
export type TriggerSpec = BotSpec['triggers'][number];
export type SchedulePolicy = BotSpec['schedulePolicy'];
export type CapabilityGrant = BotSpec['capabilities'];
export type SafeOutputRule = NonNullable<CapabilityGrant['safeOutputs']>[number];
export type BudgetPolicy = BotSpec['budget'];
export type ValidationResult = Awaited<ReturnType<typeof api.bots.validateDag>>;
export type ValidationIssue = ValidationResult['issues'][number];
export type BotRun = Awaited<ReturnType<typeof api.bots.listRuns>>[number];
export type BotRunDetail = Awaited<ReturnType<typeof api.bots.getRunDetail>>;
export type StepCheckpoint = BotRunDetail['checkpoints'][number];
export type LedgerRecord = Awaited<ReturnType<typeof api.bots.listLedger>>[number];
export type HITLInboxItem = Awaited<ReturnType<typeof api.bots.listInbox>>[number];
export type DLQEntry = Awaited<ReturnType<typeof api.bots.listDlq>>[number];
export type BotTemplate = Awaited<ReturnType<typeof api.bots.listTemplates>>[number];
export type Blackboard = Awaited<ReturnType<typeof api.blackboards.list>>[number];
export type BlackboardEntry = Awaited<ReturnType<typeof api.blackboards.listEntries>>[number];
export type BlackboardRevision = Awaited<ReturnType<typeof api.blackboards.listRevisions>>[number];
export type BlackboardLease = Awaited<ReturnType<typeof api.blackboards.listLeases>>[number];
export type ConnectorConfig = Awaited<ReturnType<typeof api.connectors.list>>[number];
export type WebhookRouteStatus = Awaited<ReturnType<typeof api.connectors.webhookStatus>>;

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
