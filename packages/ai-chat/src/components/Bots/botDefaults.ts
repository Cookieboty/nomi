import { isBuiltinCliId } from '@nomi-ai/cli-catalog';
import type { ReasoningEffort } from '@nomi-ai/types';
import { t } from '@nomi-ai/ui';

import type { RunnerSource } from '../../services/delegateClient';
import { splitFileAttachments } from '../../services/fileAttachments';

import type { BotAvatarExpression, BotAvatarMood } from './botAvatarExpression';
import type { BotRuntimeModelValue } from './BotRuntimeModelPicker';
import type {
  BotRun,
  BotRunDetail,
  BotRuntimeSpec,
  BotSpec,
  PlaybookDAG,
  TriggerSpec,
} from './DagEditor/types';

export const EXTERNAL_TRIGGER_KINDS = new Set(['webhook', 'github', 'email']);

export function findUnboundExternalTriggers(triggers: readonly TriggerSpec[]): TriggerSpec[] {
  return triggers.filter((tr) => {
    if (!tr.enabled || !EXTERNAL_TRIGGER_KINDS.has(tr.kind)) return false;
    const cid = tr.config?.connectorId;
    return typeof cid !== 'string' || !cid.trim();
  });
}

export const BOT_STARTER_EXAMPLES = [
  {
    id: 'assistant',
    nameKey: 'ui.bots.create-example-assistant-name',
    roleKey: 'ui.bots.create-example-assistant-role',
  },
  {
    id: 'dev',
    nameKey: 'ui.bots.create-example-dev-name',
    roleKey: 'ui.bots.create-example-dev-role',
  },
  {
    id: 'digest',
    nameKey: 'ui.bots.create-example-digest-name',
    roleKey: 'ui.bots.create-example-digest-role',
  },
] as const;

export type BotTab = 'chat' | 'dag' | 'runs' | 'ledger' | 'dlq';

export interface SidebarBotItem {
  id: string;
  name: string;
  description?: string;
  icon?: string;
  enabled: boolean;
  preview?: string;
  pendingCount: number;
  running?: boolean;
  activeRunId?: string;
  queuedOnly?: boolean;
  multipleRuns?: boolean;
  mood?: BotAvatarMood;
  expression?: BotAvatarExpression | null;
}

export type BotsRouteTarget =
  | { mode: 'hub'; nonce: number }
  | { mode: 'create'; nonce: number; returnToChat?: boolean }
  | { mode: 'studio'; botId: string; tab: BotTab; nonce: number; openSettings?: boolean };

export const BOT_PREVIEW_EVENT = 'nomi:bot-preview-updated';
const PREVIEW_STORAGE_KEY = 'nomi.bots.preview.v1';

const memoryPreviews = new Map<string, string>();

export const BUILTIN_BROWSER_TOOLS = [
  'browser_open',
  'browser_read',
  'browser_scroll',
  'browser_click',
  'browser_type',
  'browser_close',
] as const;

export const GENERAL_ASSISTANT_TOOLS = [
  'office_create',
  'kb_search',
  'memory_search',
  'reminder_list',
  'reminder_create',
  'reminder_snooze',
  'reminder_cancel',
  ...BUILTIN_BROWSER_TOOLS,
] as const;

export const DIGEST_ASSISTANT_TOOLS = ['office_create', 'kb_search', 'memory_search'] as const;

export type BotStarterPreset = 'assistant' | 'dev' | 'digest' | 'custom';

export interface NewBotDraftOptions {
  name: string;
  icon?: string;
  roleText?: string;
  model?: string;
  runtime?: BotRuntimeModelValue;
  triggerKind?: string;
  triggerConnectorId?: string;
  everyMinutes?: number;
  projectId?: string;
  connectorIds?: string[];
  preset?: BotStarterPreset;
}

export function extractRoleSummary(roleText?: string): string | undefined {
  if (!roleText) return undefined;
  const firstLine = roleText
    .split(/\r?\n/)
    .map((s) => s.trim())
    .find(Boolean);
  if (!firstLine) return undefined;
  return firstLine.length > 120 ? `${firstLine.slice(0, 120)}...` : firstLine;
}

export function hasExecutableSteps(dag?: PlaybookDAG | null): boolean {
  const nodes = dag?.nodes ?? [];
  if (!nodes.length) return false;
  const nodeMap = new Map(nodes.filter((n) => n.id).map((n) => [n.id, n]));
  const queue: string[] = [];
  const seen = new Set<string>();
  for (const n of nodeMap.values()) {
    if (n.type === 'trigger') {
      queue.push(n.id);
      seen.add(n.id);
    }
  }
  if (!queue.length) return false;
  const adj = new Map<string, string[]>();
  for (const e of dag?.edges ?? []) {
    if (e.source === e.target || !nodeMap.has(e.source) || !nodeMap.has(e.target)) continue;
    const list = adj.get(e.source);
    if (list) list.push(e.target);
    else adj.set(e.source, [e.target]);
  }
  while (queue.length > 0) {
    const cur = queue.shift()!;
    for (const nxt of adj.get(cur) ?? []) {
      if (seen.has(nxt)) continue;
      if (nodeMap.get(nxt)?.type !== 'trigger') return true;
      seen.add(nxt);
      queue.push(nxt);
    }
  }
  return false;
}

export function ensurePlaybookExecutable(
  dag: PlaybookDAG,
  opts?: {
    triggerKind?: string;
    roleText?: string;
    model?: string;
    runtime?: BotRuntimeModelValue;
  },
): PlaybookDAG {
  if (hasExecutableSteps(dag)) return dag;
  const starter = createStarterDag(opts);
  const triggerNode = dag.nodes.find((n) => n.type === 'trigger');
  if (!triggerNode) return starter;
  const starterReply = starter.nodes.find((n) => n.type !== 'trigger');
  if (!starterReply) return starter;
  const usedNodeIds = new Set(dag.nodes.map((n) => n.id));
  let replyId = starterReply.id || 'n_reply';
  let nIdx = 2;
  while (usedNodeIds.has(replyId)) {
    replyId = `n_reply_${nIdx++}`;
  }
  const usedEdgeIds = new Set(dag.edges.map((e) => e.id));
  let edgeId = 'e_starter_1';
  let eIdx = 2;
  while (usedEdgeIds.has(edgeId)) {
    edgeId = `e_starter_${eIdx++}`;
  }
  const replyNode = {
    ...starterReply,
    id: replyId,
    position: {
      x: (triggerNode.position?.x ?? 80) + 300,
      y: triggerNode.position?.y ?? 140,
    },
  };
  return {
    ...dag,
    schemaVersion: dag.schemaVersion || 1,
    nodes: [...dag.nodes, replyNode],
    edges: [...dag.edges, { id: edgeId, source: triggerNode.id, target: replyNode.id }],
  };
}

export function ensureBotExecutablePlaybook(bot: BotSpec, workflowId?: string): BotSpec {
  const runtime = readBotRuntime(bot);
  const withCliCaps = (caps: BotSpec['capabilities']): BotSpec['capabilities'] => {
    if (runtime.kind !== 'cli') return caps;
    const prevAllowed = caps.allowedCustomAgents ?? [];
    const customOnly = prevAllowed.filter((id) => !isBuiltinCliId(id));
    return {
      ...caps,
      allowedCustomAgents: Array.from(new Set([...customOnly, runtime.cli])),
      ...(caps.projectOps === false ? { projectOps: true } : {}),
      ...(caps.delegation === false ? { delegation: true } : {}),
    };
  };
  if (workflowId && workflowId !== 'primary') {
    const target = bot.workflows?.find((w) => w.id === workflowId);
    if (!target || hasExecutableSteps(target.playbook)) return bot;
    const nextPlaybook = ensurePlaybookExecutable(target.playbook, {
      triggerKind: target.triggers?.[0]?.kind || bot.triggers[0]?.kind || 'manual',
      roleText: target.description || bot.description,
      runtime,
    });
    return {
      ...bot,
      workflows: bot.workflows?.map((w) =>
        w.id === workflowId
          ? {
              ...w,
              playbook: nextPlaybook,
              capabilities: withCliCaps(w.capabilities),
            }
          : w,
      ),
    };
  }
  if (hasExecutableSteps(bot.playbook)) return bot;
  const nextPlaybook = ensurePlaybookExecutable(bot.playbook, {
    triggerKind: bot.triggers[0]?.kind || 'manual',
    roleText: bot.description,
    runtime,
  });
  return {
    ...bot,
    playbook: nextPlaybook,
    capabilities: withCliCaps(bot.capabilities),
  };
}

export function createStarterDag(opts?: {
  triggerKind?: string;
  roleText?: string;
  model?: string;
  runtime?: BotRuntimeModelValue;
}): PlaybookDAG {
  const triggerKind = opts?.triggerKind || 'manual';
  const roleText = opts?.roleText?.trim() ?? '';
  const model = opts?.model?.trim() ?? '';
  const rt = opts?.runtime;

  const input =
    triggerKind === 'manual' ? '{{ trigger.payload.message }}' : '{{ trigger.payload }}';
  const replyNode =
    rt && rt.kind === 'cli'
      ? {
          id: 'n_reply',
          type: 'agent',
          label: String(t('ui.bots.starter-reply-label')),
          position: { x: 380, y: 140 },
          config: {
            driver: rt.cli,
            agentId: rt.cli,
            source: rt.source,
            ...(rt.accountId ? { accountId: rt.accountId } : {}),
            ...(rt.model ? { model: rt.model } : {}),
            ...(rt.reasoningEffort ? { reasoningEffort: rt.reasoningEffort } : {}),
            brief: roleText ? `${roleText}\n\n${input}` : input,
            worktree: false,
          },
        }
      : {
          id: 'n_reply',
          type: 'llm',
          label: String(t('ui.bots.starter-reply-label')),
          position: { x: 380, y: 140 },
          config: {
            prompt:
              triggerKind === 'manual'
                ? String(t('ui.bots.starter-reply-prompt'))
                : String(t('ui.bots.starter-event-prompt')),
            ...(roleText ? { system: roleText } : {}),
            ...(rt?.kind === 'nomi' && rt.modelRef
              ? { model: rt.modelRef }
              : model
                ? { model }
                : {}),
          },
        };

  return {
    schemaVersion: 1,
    nodes: [
      {
        id: 'n_trigger',
        type: 'trigger',
        label: String(t('ui.bots.node-trigger')),
        position: { x: 80, y: 140 },
        config: { kind: triggerKind },
      },
      replyNode,
    ],
    edges: [
      {
        id: 'e_starter_1',
        source: 'n_trigger',
        target: 'n_reply',
      },
    ],
  };
}

export function toBotRuntimeSpec(rt: BotRuntimeModelValue): BotRuntimeSpec {
  if (rt.kind === 'cli') {
    return {
      kind: 'cli',
      cli: rt.cli,
      source: rt.source,
      ...(rt.accountId ? { accountId: rt.accountId } : {}),
      ...(rt.model ? { model: rt.model } : {}),
      ...(rt.reasoningEffort ? { reasoningEffort: rt.reasoningEffort } : {}),
    };
  }
  return {
    kind: 'nomi',
    ...(rt.modelRef ? { modelRef: rt.modelRef } : { modelRef: null }),
  };
}

export function buildNewBotSpec(opts: NewBotDraftOptions): BotSpec {
  const triggerKind = opts.triggerKind || 'manual';
  const roleText = opts.roleText?.trim() ?? '';
  const description = extractRoleSummary(roleText);
  const connectorId = EXTERNAL_TRIGGER_KINDS.has(triggerKind) ? opts.triggerConnectorId : undefined;
  const config =
    triggerKind === 'schedule'
      ? { everyMinutes: opts.everyMinutes ?? 60 }
      : connectorId
        ? { connectorId }
        : undefined;
  const connections = [
    ...new Set([...(opts.connectorIds ?? []), ...(connectorId ? [connectorId] : [])]),
  ]
    .filter(Boolean)
    .map((connectionId) => ({ connectionId, capabilities: ['read'], resources: ['*'] }));
  const allowedCustomAgents = opts.runtime?.kind === 'cli' ? [opts.runtime.cli] : undefined;
  const nonEngineeringPreset =
    (opts.preset === 'assistant' || opts.preset === 'digest') &&
    !opts.projectId &&
    opts.runtime?.kind !== 'cli';
  const presetTools =
    opts.preset === 'digest' ? [...DIGEST_ASSISTANT_TOOLS] : [...GENERAL_ASSISTANT_TOOLS];

  return {
    name: opts.name.trim(),
    ...(description ? { description } : {}),
    ...(opts.icon ? { icon: opts.icon } : {}),
    enabled: triggerKind === 'manual',
    ...(opts.runtime ? { runtime: toBotRuntimeSpec(opts.runtime) } : {}),
    triggers: [{ id: 'tr1', kind: triggerKind, enabled: true, ...(config ? { config } : {}) }],
    schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
    playbook: createStarterDag({
      triggerKind,
      roleText,
      model: opts.model,
      runtime: opts.runtime,
    }),
    capabilities: {
      ...(opts.projectId ? { projectId: opts.projectId } : {}),
      ...(nonEngineeringPreset
        ? {
            projectOps: false,
            delegation: false,
            allowedTools: presetTools,
          }
        : {}),
      ...(allowedCustomAgents ? { allowedCustomAgents } : {}),
      ...(connections.length > 0 ? { connections } : {}),
    },
    budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
  };
}

export function createStarterBotInput(index: number): BotSpec {
  return buildNewBotSpec({
    name: String(t('ui.bots.default-bot-name', index)),
  });
}

export function extractTriggerMessage(payload: unknown): string {
  if (typeof payload === 'string') return payload.trim();
  if (!payload || typeof payload !== 'object' || Array.isArray(payload)) return '';
  const obj = payload as Record<string, unknown>;
  for (const key of ['message', 'text', 'prompt', 'query', 'content']) {
    const val = obj[key];
    if (typeof val === 'string' && val.trim()) return val.trim();
  }
  const keys = Object.keys(obj);
  if (keys.length === 0) return '';
  try {
    return JSON.stringify(obj);
  } catch {
    return '';
  }
}

function looksLikeRawJson(text: string): boolean {
  const trimmed = text.trim();
  if (!trimmed) return false;
  if (!(trimmed.startsWith('{') || trimmed.startsWith('['))) return false;
  if (trimmed.endsWith('}') || trimmed.endsWith(']')) {
    try {
      JSON.parse(trimmed);
      return true;
    } catch {
      return false;
    }
  }
  return /^\{\s*"[a-zA-Z0-9_]+"/.test(trimmed);
}

export function isRawTriggerOutput(value: unknown): boolean {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false;
  const rec = value as Record<string, unknown>;
  return (
    'kind' in rec && 'payload' in rec && !('output' in rec) && !('text' in rec) && !('reply' in rec)
  );
}

function stringifyOutput(value: unknown): string {
  if (value == null) return '';
  if (typeof value === 'string') return value.trim();
  if (typeof value === 'object' && !Array.isArray(value)) {
    const rec = value as Record<string, unknown>;
    for (const k of ['output', 'text', 'message', 'summary', 'content', 'reply']) {
      if (typeof rec[k] === 'string' && String(rec[k]).trim()) {
        return String(rec[k]).trim();
      }
    }
  }
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

export function isUnsuccessfulRun(run: BotRun): boolean {
  return ['failed', 'cancelled', 'dead_lettered'].includes(run.status);
}

export function extractRunReplyText(run: BotRun, detail?: BotRunDetail | null): string {
  if (isUnsuccessfulRun(run)) {
    return (
      run.error ||
      detail?.run.error ||
      [...(detail?.checkpoints ?? [])].reverse().find((cp) => cp.error)?.error ||
      ''
    );
  }
  if (detail && detail.checkpoints.length > 0) {
    let receipt = '';
    let structured = '';
    for (const cp of [...detail.checkpoints].reverse()) {
      if (
        (cp.status !== 'completed' && cp.status !== 'waiting_approval') ||
        cp.output == null ||
        cp.nodeId === 'n_trigger' ||
        isRawTriggerOutput(cp.output)
      )
        continue;
      if (
        typeof cp.output === 'object' &&
        'approved' in cp.output &&
        typeof cp.output.approved === 'boolean' &&
        ('payload' in cp.output || 'feedback' in cp.output)
      ) {
        if (!cp.output.approved)
          return t(
            'ui.bots.chat-rejected',
            String('feedback' in cp.output ? cp.output.feedback : ''),
          );
        receipt = t('ui.bots.chat-approved');
        continue;
      }
      const text = stringifyOutput(cp.output);
      if (!text || text === '{}') continue;
      if (!looksLikeRawJson(text)) return text;
      if (!structured) structured = text;
    }
    if (receipt || structured) return receipt || structured;
    const failed = detail.checkpoints.find((cp) => cp.error);
    if (failed?.error) return failed.error;
  }
  if (run.error) return run.error;
  return '';
}

export function extractRunPreviewText(run: BotRun, detail?: BotRunDetail | null): string {
  const reply = extractRunReplyText(run, detail).replace(/\s+/g, ' ').trim();
  if (reply && !looksLikeRawJson(reply)) return reply;
  const rawPrompt = extractTriggerMessage(run.triggerPayload);
  if (rawPrompt) {
    const parsed = splitFileAttachments(rawPrompt);
    const cleanText = parsed.text.replace(/\s+/g, ' ').trim();
    if (cleanText && !looksLikeRawJson(cleanText)) return cleanText;
    if (parsed.files.length > 0) {
      return parsed.files
        .map((f) => f.name)
        .filter(Boolean)
        .join(', ');
    }
  }
  return '';
}

export function readBotPreview(botId: string): string {
  if (!botId) return '';
  const cached = memoryPreviews.get(botId);
  if (cached !== undefined) return looksLikeRawJson(cached) ? '' : cached;
  try {
    const raw = localStorage.getItem(PREVIEW_STORAGE_KEY);
    if (!raw) return '';
    const map = JSON.parse(raw) as Record<string, string>;
    const val = typeof map[botId] === 'string' ? map[botId] : '';
    if (looksLikeRawJson(val)) return '';
    if (val) memoryPreviews.set(botId, val);
    return val;
  } catch {
    return '';
  }
}

export function writeBotPreview(botId: string, preview: string): void {
  const trimmed = preview.replace(/\s+/g, ' ').trim().slice(0, 140);
  if (!botId || !trimmed || looksLikeRawJson(trimmed)) return;
  if (memoryPreviews.get(botId) === trimmed) return;
  memoryPreviews.set(botId, trimmed);
  try {
    const raw = localStorage.getItem(PREVIEW_STORAGE_KEY);
    const map = raw ? (JSON.parse(raw) as Record<string, string>) : {};
    map[botId] = trimmed;
    localStorage.setItem(PREVIEW_STORAGE_KEY, JSON.stringify(map));
  } catch {
    /* ignore storage error */
  }
  if (typeof window !== 'undefined') {
    window.dispatchEvent(
      new CustomEvent(BOT_PREVIEW_EVENT, { detail: { botId, preview: trimmed } }),
    );
  }
}

const VALID_RUNNER_SOURCES = new Set<string>(['local', 'official', 'thirdParty']);
const VALID_EFFORTS = new Set<string>([
  'minimal',
  'low',
  'medium',
  'high',
  'xhigh',
  'max',
  'ultra',
]);
const TRIGGER_INPUT_SUFFIXES = ['\n\n{{ trigger.payload.message }}', '\n\n{{ trigger.payload }}'];
const BARE_TRIGGER_INPUTS = new Set(['{{ trigger.payload.message }}', '{{ trigger.payload }}']);

function asTrimmed(value: unknown): string {
  return typeof value === 'string' ? value.trim() : '';
}

function findPrimaryRuntimeNodeIndex(bot: BotSpec): number {
  const nodes = bot.playbook.nodes;
  const replyIdx = nodes.findIndex(
    (n) => n.id === 'n_reply' && (n.type === 'llm' || n.type === 'agent'),
  );
  if (replyIdx >= 0) return replyIdx;
  for (let i = nodes.length - 1; i >= 0; i -= 1) {
    if (nodes[i].type === 'agent' || nodes[i].type === 'llm') return i;
  }
  return -1;
}

function isCliAgentNodeConfig(cfg: Record<string, unknown> | undefined): boolean {
  if (!cfg) return false;
  const rawCli = (asTrimmed(cfg.driver) || asTrimmed(cfg.agentId)).toLowerCase();
  return isBuiltinCliId(rawCli);
}

function stripTriggerInputFromBrief(brief: string): string {
  const trimmed = brief.trim();
  if (!trimmed || BARE_TRIGGER_INPUTS.has(trimmed)) return '';
  for (const suffix of TRIGGER_INPUT_SUFFIXES) {
    if (trimmed.endsWith(suffix)) {
      return trimmed.slice(0, -suffix.length).trim();
    }
  }
  return trimmed;
}

export function readBotRuntime(bot: BotSpec): BotRuntimeModelValue {
  if (bot.runtime?.kind === 'cli' && bot.runtime.cli && isBuiltinCliId(bot.runtime.cli)) {
    const rawSource = asTrimmed(bot.runtime.source);
    const source: RunnerSource = VALID_RUNNER_SOURCES.has(rawSource)
      ? (rawSource as RunnerSource)
      : 'official';
    const accountId = asTrimmed(bot.runtime.accountId);
    const model = asTrimmed(bot.runtime.model);
    const rawEffort = asTrimmed(bot.runtime.reasoningEffort);
    return {
      kind: 'cli',
      cli: bot.runtime.cli,
      source,
      ...(accountId ? { accountId } : {}),
      ...(model ? { model } : {}),
      ...(VALID_EFFORTS.has(rawEffort) ? { reasoningEffort: rawEffort as ReasoningEffort } : {}),
    };
  }
  if (bot.runtime?.kind === 'nomi') {
    return {
      kind: 'nomi',
      modelRef: asTrimmed(bot.runtime.modelRef) || null,
    };
  }
  const idx = findPrimaryRuntimeNodeIndex(bot);
  const node = idx >= 0 ? bot.playbook.nodes[idx] : undefined;
  const cfg = (node?.config ?? {}) as Record<string, unknown>;
  if (node?.type === 'agent') {
    const rawCli = (asTrimmed(cfg.driver) || asTrimmed(cfg.agentId)).toLowerCase();
    if (isBuiltinCliId(rawCli)) {
      const rawSource = asTrimmed(cfg.source);
      const source: RunnerSource = VALID_RUNNER_SOURCES.has(rawSource)
        ? (rawSource as RunnerSource)
        : 'official';
      const accountId = asTrimmed(cfg.accountId);
      const model = asTrimmed(cfg.model);
      const rawEffort = asTrimmed(cfg.reasoningEffort);
      return {
        kind: 'cli',
        cli: rawCli,
        source,
        ...(accountId ? { accountId } : {}),
        ...(model ? { model } : {}),
        ...(VALID_EFFORTS.has(rawEffort) ? { reasoningEffort: rawEffort as ReasoningEffort } : {}),
      };
    }
  }
  return {
    kind: 'nomi',
    modelRef: asTrimmed(cfg.model) || null,
  };
}

export function applyBotRuntime(bot: BotSpec, next: BotRuntimeModelValue): BotSpec {
  const triggerKind = bot.triggers[0]?.kind || 'manual';
  const inputExpr =
    triggerKind === 'manual' ? '{{ trigger.payload.message }}' : '{{ trigger.payload }}';
  let basePlaybook = bot.playbook;
  let targetIdx = findPrimaryRuntimeNodeIndex(bot);
  if (targetIdx < 0 && !hasExecutableSteps(basePlaybook)) {
    basePlaybook = ensurePlaybookExecutable(basePlaybook, {
      triggerKind,
      roleText: bot.description,
      runtime: next,
    });
    targetIdx = findPrimaryRuntimeNodeIndex({ ...bot, playbook: basePlaybook });
  }

  if (next.kind === 'cli') {
    const nextNodes =
      targetIdx >= 0
        ? basePlaybook.nodes.map((node, i) => {
            if (i !== targetIdx) return node;
            const prevCfg = (node.config ?? {}) as Record<string, unknown>;
            let brief: string;
            if (node.type === 'llm') {
              const sys = asTrimmed(prevCfg.system);
              brief = sys ? `${sys}\n\n${inputExpr}` : inputExpr;
            } else {
              brief = asTrimmed(prevCfg.brief) || inputExpr;
            }
            const nextCfg: Record<string, unknown> = {
              driver: next.cli,
              agentId: next.cli,
              source: next.source,
              ...(next.accountId ? { accountId: next.accountId } : {}),
              ...(next.model ? { model: next.model } : {}),
              ...(next.reasoningEffort ? { reasoningEffort: next.reasoningEffort } : {}),
              brief,
              worktree: typeof prevCfg.worktree === 'boolean' ? prevCfg.worktree : false,
            };
            if (node.type === 'agent') {
              if (prevCfg.cwd !== undefined) nextCfg.cwd = prevCfg.cwd;
              if (prevCfg.projectId !== undefined) nextCfg.projectId = prevCfg.projectId;
              if (prevCfg.tools !== undefined) nextCfg.tools = prevCfg.tools;
            }
            return {
              ...node,
              type: 'agent',
              config: nextCfg,
            };
          })
        : basePlaybook.nodes;
    const prevAllowed = bot.capabilities.allowedCustomAgents ?? [];
    const customOnly = prevAllowed.filter((id) => !isBuiltinCliId(id));
    const allowedCustomAgents = Array.from(new Set([...customOnly, next.cli]));
    return {
      ...bot,
      runtime: toBotRuntimeSpec(next),
      playbook: { ...basePlaybook, nodes: nextNodes },
      capabilities: {
        ...bot.capabilities,
        allowedCustomAgents,
        ...(bot.capabilities.projectOps === false ? { projectOps: true } : {}),
        ...(bot.capabilities.delegation === false ? { delegation: true } : {}),
      },
    };
  }

  const nextNodes = basePlaybook.nodes.map((node, i) => {
    const prevCfg = (node.config ?? {}) as Record<string, unknown>;
    if (i === targetIdx && node.type === 'agent' && isCliAgentNodeConfig(prevCfg)) {
      const recoveredSystem = stripTriggerInputFromBrief(asTrimmed(prevCfg.brief));
      const nextCfg: Record<string, unknown> = {
        prompt: String(
          t(
            triggerKind === 'manual'
              ? 'ui.bots.starter-reply-prompt'
              : 'ui.bots.starter-event-prompt',
          ),
        ),
        ...(recoveredSystem ? { system: recoveredSystem } : {}),
        ...(next.modelRef ? { model: next.modelRef } : {}),
      };
      return {
        ...node,
        type: 'llm',
        config: nextCfg,
      };
    }
    if (node.type === 'llm' || (node.type === 'agent' && !isCliAgentNodeConfig(prevCfg))) {
      const nextCfg = { ...prevCfg };
      if (next.modelRef) nextCfg.model = next.modelRef;
      else delete nextCfg.model;
      return { ...node, config: nextCfg };
    }
    return node;
  });

  const nextCaps = { ...bot.capabilities };
  if (nextCaps.allowedCustomAgents) {
    const filtered = nextCaps.allowedCustomAgents.filter((id) => !isBuiltinCliId(id));
    if (filtered.length > 0) nextCaps.allowedCustomAgents = filtered;
    else delete nextCaps.allowedCustomAgents;
  }

  return {
    ...bot,
    runtime: toBotRuntimeSpec(next),
    playbook: { ...basePlaybook, nodes: nextNodes },
    capabilities: nextCaps,
  };
}
