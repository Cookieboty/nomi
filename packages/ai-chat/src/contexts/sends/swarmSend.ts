import { isContractError } from '@nomi-ai/contract';

import {
  bindNextSwarmConversation,
  consumePendingSwarmPeers,
  getNextSwarm,
  swarmClient,
  type NextSwarmPin,
} from '../../services/swarmClient';

/** 读取当前会话的蜂群模式开关（会话级持久生效，后台自动跟进不触发） */
export function resolveSwarmPin(
  convoId: string | undefined,
  bgFollow: boolean,
): NextSwarmPin | null {
  if (bgFollow) return null;
  bindNextSwarmConversation(convoId);
  return getNextSwarm();
}

/** 在用户消息发出前先向内核激活或联结该会话的蜂群实例及 @点名 的对端对话 */
export async function activateSwarmBeforeTurn(opts: {
  convoId: string;
  projectId?: string;
  goal: string;
  pin: NextSwarmPin;
}): Promise<void> {
  if (!swarmClient.available() || !opts.convoId) return;
  const linkedPeerIds = consumePendingSwarmPeers(opts.convoId);
  const preferredRunners = opts.pin.preferredRunners?.length
    ? opts.pin.preferredRunners.map((r) => ({
        cli: r.cli,
        ...(r.id ? { id: r.id } : {}),
        ...(r.label ? { label: r.label } : {}),
        ...(r.source ? { source: r.source } : {}),
        ...(r.accountId ? { accountId: r.accountId } : {}),
        ...(r.model ? { model: r.model } : {}),
        ...(r.reasoningEffort ? { reasoningEffort: r.reasoningEffort } : {}),
      }))
    : undefined;
  try {
    await swarmClient.start({
      conversationId: opts.convoId,
      ...(opts.projectId ? { projectId: opts.projectId } : {}),
      goal: opts.goal.slice(0, 4000),
      ...(opts.pin.preferredCLIs.length ? { preferredCLIs: opts.pin.preferredCLIs } : {}),
      ...(preferredRunners ? { preferredRunners } : {}),
      ...(linkedPeerIds.length ? { linkedPeerIds } : {}),
    });
  } catch (err) {
    if (isContractError(err, 'SWARM_ALREADY_ACTIVE')) {
      for (const peerId of linkedPeerIds) {
        await swarmClient
          .linkPeer({ fromConversationId: opts.convoId, conversationId: peerId })
          .catch(() => undefined);
      }
      return;
    }
    throw err;
  }
}
