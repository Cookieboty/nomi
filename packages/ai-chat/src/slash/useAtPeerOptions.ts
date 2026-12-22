import { t } from '@nomi-ai/ui';
import { useEffect, useMemo, useState } from 'react';

import { useSwarmJoinables } from '../hooks/useSwarm';
import {
  CONVERSATIONS_CHANGED_EVENT,
  type ConversationMeta,
  type ConversationStore,
} from '../services/conversationStore';
import { useProjects, type Project } from '../services/projects';
import type { IPCClient } from '../types/ipc';

import type { AtPathOption } from './atPathComplete';

const normPath = (p: string): string => p.replace(/\\/g, '/').replace(/\/+$/, '').toLowerCase();
const baseName = (p: string): string =>
  p.replace(/\\/g, '/').replace(/\/+$/, '').split('/').pop() || p;

/**
 * 为输入框 `@` 补全提供可联结/点名的其他主 Nomi 对话候选（含所属目录信息，同工作区及开启「可被蜂群」的对话优先）。
 */
export function useAtPeerOptions(
  active: boolean,
  ipc: IPCClient | undefined,
  currentConvoId: string | undefined,
  currentProjectId: string | undefined,
  currentCwd?: string,
): AtPathOption[] {
  const joinables = useSwarmJoinables();
  const projects = useProjects();
  const [peers, setPeers] = useState<ConversationMeta[]>([]);

  useEffect(() => {
    if (!active) {
      // The menu must close synchronously when the @ candidate disappears.
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setPeers([]);
      return;
    }
    const store = ipc?.conversationStore?.() as ConversationStore | undefined;
    if (!store?.list) {
      setPeers([]);
      return;
    }
    const load = () => {
      const list = store
        .list()
        .filter((c) => c.backend === 'nomi' && !c.archivedAt && c.id !== currentConvoId);
      setPeers(list);
    };
    load();
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, load);
    return () => window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, load);
  }, [active, ipc, currentConvoId]);

  return useMemo(() => {
    if (!active || peers.length === 0) return [];
    const projMap = new Map<string, Project>();
    for (const p of projects) projMap.set(p.id, p);
    const normCwd = currentCwd ? normPath(currentCwd) : '';

    const enriched = peers.map((c) => {
      const proj = c.projectId ? projMap.get(c.projectId) : undefined;
      const folderName = proj ? proj.name || baseName(proj.primary) : undefined;
      const folderPath = proj?.primary;
      const sameWorkspace = Boolean(
        (currentProjectId && c.projectId === currentProjectId) ||
        (normCwd && proj && [proj.primary, ...proj.folders].some((d) => normPath(d) === normCwd)),
      );
      const meta = joinables.get(c.id);
      const joinable = Boolean(meta);
      const rolePrompt = meta?.rolePrompt?.trim() || undefined;
      return { c, folderName, folderPath, sameWorkspace, joinable, rolePrompt };
    });

    enriched.sort((a, b) => {
      if (a.sameWorkspace !== b.sameWorkspace) return a.sameWorkspace ? -1 : 1;
      if (a.joinable !== b.joinable) return a.joinable ? -1 : 1;
      const aHasFolder = Boolean(a.folderName);
      const bHasFolder = Boolean(b.folderName);
      if (aHasFolder !== bHasFolder) return aHasFolder ? -1 : 1;
      return (b.c.updatedAt ?? 0) - (a.c.updatedAt ?? 0);
    });

    return enriched.map(({ c, folderName, folderPath, sameWorkspace, joinable, rolePrompt }) => {
      const title = c.name ? t(c.name) : t('ui.chat-settings.new-chat');
      return {
        path: `nomi:${c.id}`,
        kind: 'nomi' as const,
        label: title,
        display: title,
        ...(folderName ? { folderName } : {}),
        ...(folderPath ? { folderPath } : {}),
        sameWorkspace,
        joinable,
        ...(rolePrompt ? { rolePrompt } : {}),
        conversationId: c.id,
      };
    });
  }, [active, peers, projects, currentProjectId, currentCwd, joinables]);
}
