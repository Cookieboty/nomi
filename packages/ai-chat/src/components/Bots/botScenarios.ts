import { t } from '@nomi-ai/ui';

import { EXTERNAL_TRIGGER_KINDS } from './botDefaults';
import type { BotTemplate } from './DagEditor/types';

export const scenes = {
  all: 'ui.providers-schedule.all',
  office: 'ui.bots.scene-office',
  dev: 'ui.bots.scene-dev',
  study: 'ui.bots.scene-study',
  personal: 'ui.bots.scene-personal',
  other: 'ui.mascot-theme.role-other',
} as const;
export type Scene = keyof typeof scenes;
export interface StarterScenario {
  name: string;
  role: string;
  scene: Scene;
}
export function starters(): StarterScenario[] {
  return [
    { name: t('ui.bots.scene-notes'), role: t('ui.bots.scene-notes-role'), scene: 'office' },
    {
      name: t('ui.bots.create-example-dev-name'),
      role: t('ui.bots.create-example-dev-role'),
      scene: 'dev',
    },
    { name: t('ui.bots.scene-tutor'), role: t('ui.bots.scene-tutor-role'), scene: 'study' },
    { name: t('ui.bots.scene-plan'), role: t('ui.bots.scene-plan-role'), scene: 'personal' },
  ];
}
export function scenarioFor(tpl: BotTemplate) {
  const scene: Scene =
    (
      {
        engineering: 'dev',
        development: 'dev',
        dev: 'dev',
        inbox: 'office',
        office: 'office',
        research: 'study',
        study: 'study',
        learning: 'study',
        personal: 'personal',
      } as Record<string, Scene>
    )[tpl.category.toLowerCase()] ?? 'other';
  const builtin = tpl.source === 'builtin';
  const text = builtin
    ? (
        {
          'github-repo-collab': [t('ui.bots.scene-github'), t('ui.bots.scene-github-desc')],
          'inbox-webhook-triage': [t('ui.bots.scene-inbox'), t('ui.bots.scene-inbox-desc')],
          'intel-blackboard-team': [t('ui.bots.scene-research'), t('ui.bots.scene-research-desc')],
        } as Record<string, string[]>
      )[tpl.id]
    : null;
  const needs = new Set<string>();
  if (tpl.board) needs.add(t('ui.bots.node-blackboard-op'));
  for (const bot of tpl.bots) {
    for (const tr of bot.triggers)
      if (tr.enabled && EXTERNAL_TRIGGER_KINDS.has(tr.kind))
        needs.add(
          tr.kind === 'github'
            ? 'GitHub'
            : tr.kind === 'email'
              ? t('ui.bots.trigger-kind-email')
              : 'Webhook',
        );
    const caps = bot.capabilities;
    if (caps.projectId || caps.allowedPaths?.length) needs.add(t('ui.bots.create-projects-title'));
    for (const tool of [...(caps.allowedTools ?? []), ...(caps.allowedCustomAgents ?? [])])
      needs.add(tool);
    for (const c of caps.connections ?? [])
      needs.add([c.connectionId, ...c.capabilities].join(' · '));
    for (const node of bot.playbook.nodes) {
      if (node.type === 'connector_action')
        needs.add(String(node.config?.action || t('ui.bots.create-connectors-title')));
      if (node.type === 'agent') needs.add(t('ui.bots.node-agent'));
      if (node.type === 'hitl_gate') needs.add(t('ui.bots.hitl-review'));
      if (node.type === 'blackboard_op') needs.add(t('ui.bots.node-blackboard-op'));
    }
  }
  return {
    name: text?.[0] ?? tpl.name,
    description: text?.[1] ?? tpl.description,
    scene,
    needs: [...needs],
  };
}
