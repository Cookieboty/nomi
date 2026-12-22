import { useEffect, useState } from 'react';

import { api, hasTransport } from '../../services/api';

import { hasExecutableSteps } from './botDefaults';
import type { BotSpec } from './DagEditor/types';

type Turn = Awaited<ReturnType<typeof api.bots.chat>>;

export function useBotDialogue(bot: BotSpec) {
  const [dialogue, setDialogue] = useState<Turn[]>([]);
  const [mode, setMode] = useState('auto');
  const id = bot.id;
  const tasks = [
    { id: 'primary', name: bot.name, playbook: bot.playbook },
    ...(bot.workflows ?? []),
  ];
  const selected = tasks.find((w) => w.id === mode);
  // Preserve the configured model / CLI for ordinary two-node conversational Bots,
  // and keep broken trigger-only single-flow Bots on the direct execution path so
  // sending a message auto-repairs the missing reply node instead of routing to chat-only.
  const brokenTriggerOnly = !hasExecutableSteps(bot.playbook);
  const simple =
    (brokenTriggerOnly && tasks.length === 1) ||
    (!brokenTriggerOnly &&
      bot.playbook.nodes.length <= 2 &&
      bot.playbook.nodes.some((n) => n.id === 'n_reply') &&
      bot.playbook.nodes.every(
        (n) =>
          n.type === 'trigger' ||
          (n.id === 'n_reply' &&
            (n.type === 'agent' || n.type === 'llm') &&
            bot.playbook.edges.some((e) => e.id === 'e_starter_1' && e.target === n.id)),
      ));
  const routing = !simple || tasks.length > 1;
  useEffect(() => {
    if (!id || !hasTransport()) return;
    let alive = true;
    void api.bots
      .dialogue({ id })
      .then((turns) => {
        if (alive)
          setDialogue((current) => [
            ...turns.filter((item) => !current.some((t) => t.id === item.id)),
            ...current,
          ]);
      })
      .catch(() => {
        /* Keep live messages available during reconnect. */
      });
    return () => {
      alive = false;
    };
  }, [id]);
  const chat = async (message: string) => {
    if (!id || !hasTransport()) throw new Error('offline');
    const turn = await api.bots.chat({ botId: id, message, chatOnly: mode === 'chat' });
    setDialogue((prev) => [...prev, turn]);
    return turn;
  };
  return {
    dialogue,
    chat,
    mode: selected || mode === 'chat' ? mode : 'auto',
    setMode,
    tasks,
    selected,
    routing,
  };
}
