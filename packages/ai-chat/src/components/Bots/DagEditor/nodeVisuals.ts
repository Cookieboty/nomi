import { t } from '@nomi-ai/ui';
import {
  IconBolt,
  IconArrowsSplit,
  IconLayoutGrid,
  IconRefresh,
  IconUserCheck,
  IconSparkles,
  IconRobot,
  IconPlugConnected,
  IconTransform,
  IconDatabase,
  IconChalkboard,
  IconSend,
  type TablerIcon,
} from '@tabler/icons-react';

import { NODE_CATALOG, type DagNodeType } from './types';
import { formatTriggerKind } from './xrayFormat';

const NODE_ICONS: Record<DagNodeType, TablerIcon> = {
  trigger: IconBolt,
  router: IconArrowsSplit,
  parallel_map: IconLayoutGrid,
  evaluator_loop: IconRefresh,
  hitl_gate: IconUserCheck,
  llm: IconSparkles,
  agent: IconRobot,
  connector_action: IconPlugConnected,
  transform: IconTransform,
  ledger_op: IconDatabase,
  blackboard_op: IconChalkboard,
  emit_event: IconSend,
};

export function nodeIconOf(nodeType: string): TablerIcon {
  return NODE_ICONS[nodeType as DagNodeType] ?? IconSparkles;
}

export function nodeTypeTitle(nodeType: string): string {
  const entry = NODE_CATALOG.find((c) => c.type === nodeType);
  return entry ? String(t(entry.titleKey)) : nodeType;
}

export function summarizeNodeConfig(nodeType: string, config?: Record<string, unknown>): string {
  if (!config) return '';
  switch (nodeType) {
    case 'trigger': {
      const kind = typeof config.kind === 'string' && config.kind ? config.kind : 'manual';
      return `${t('ui.bots.node-trigger-kind')}: ${formatTriggerKind(kind)}`;
    }
    case 'llm':
      return typeof config.prompt === 'string' ? config.prompt.trim() : '';
    case 'agent':
      return typeof config.brief === 'string' ? config.brief.trim() : '';
    case 'connector_action': {
      const action = typeof config.action === 'string' ? config.action : '';
      const conn = typeof config.connectionId === 'string' ? config.connectionId : '';
      return [conn, action].filter(Boolean).join(' · ');
    }
    case 'transform':
      return typeof config.template === 'string' ? config.template.trim() : '';
    case 'blackboard_op': {
      const op = typeof config.op === 'string' ? config.op : 'write';
      const key = typeof config.key === 'string' ? config.key : '';
      const bid = typeof config.boardId === 'string' ? config.boardId : '';
      return [op, bid, key].filter(Boolean).join(' · ');
    }
    case 'ledger_op': {
      const op = typeof config.op === 'string' ? config.op : 'upsert';
      const key = typeof config.entityKey === 'string' ? config.entityKey : '';
      return [op, key].filter(Boolean).join(' · ');
    }
    case 'emit_event': {
      const ev = typeof config.eventName === 'string' ? config.eventName : '';
      const target = typeof config.targetBotId === 'string' ? config.targetBotId : '';
      return [ev, target].filter(Boolean).join(' → ');
    }
    case 'hitl_gate':
      return typeof config.title === 'string' ? config.title.trim() : '';
    case 'router': {
      const count = Array.isArray(config.routes) ? config.routes.length : 0;
      const mode = typeof config.mode === 'string' ? config.mode : 'expr';
      return `${mode} · ${count}`;
    }
    case 'parallel_map':
      return typeof config.itemsExpr === 'string' ? config.itemsExpr : '';
    case 'evaluator_loop': {
      const maxIter = typeof config.maxIterations === 'number' ? config.maxIterations : 3;
      return `${t('ui.bots.node-max-iterations')}: ${maxIter}`;
    }
    default:
      return '';
  }
}
