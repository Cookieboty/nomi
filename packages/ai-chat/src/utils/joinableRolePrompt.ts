import { t } from '@nomi-ai/ui';

import { promptDialog } from '../components/ConfirmDialog';
import { swarmClient, type SwarmJoinableSession } from '../services/swarmClient';

/**
 * 切换「可被蜂群」状态（二合一交互）：
 * - 开启时弹出多行输入框供选填角色提示词（留空也可直接开启，点击取消则放弃开启）；
 * - 关闭时直接一键关闭，保留已配置角色提示词。
 */
export async function toggleJoinableWithRolePrompt(opts: {
  conversationId: string;
  currentJoinable: boolean;
  currentRolePrompt?: string;
  onToast?: (msg: string) => void;
}): Promise<SwarmJoinableSession | null> {
  if (!opts.conversationId || !swarmClient.available()) return null;
  if (opts.currentJoinable) {
    return swarmClient.setJoinable({
      conversationId: opts.conversationId,
      joinable: false,
    });
  }
  const raw = await promptDialog({
    title: t('ui.session-workspace.swarm-joinable-role-title'),
    message: t('ui.session-workspace.swarm-joinable-role-desc'),
    label: t('ui.session-workspace.swarm-joinable-role-btn'),
    defaultValue: opts.currentRolePrompt ?? '',
    placeholder: t('ui.session-workspace.swarm-joinable-role-placeholder'),
    multiline: true,
    rows: 4,
    confirmLabel: t('ui.session-workspace.swarm-joinable-enable-confirm'),
  });
  if (raw === null) return null;
  const trimmed = raw.trim();
  const res = await swarmClient.setJoinable({
    conversationId: opts.conversationId,
    joinable: true,
    rolePrompt: trimmed,
  });
  if (trimmed) {
    opts.onToast?.(t('ui.session-workspace.swarm-joinable-role-saved'));
  }
  return res;
}

/**
 * 微调已开启「可被蜂群」会话的角色提示词（由抽屉内横幅点击触发）。
 */
export async function editJoinableRolePrompt(opts: {
  conversationId: string;
  currentRolePrompt?: string;
  onToast?: (msg: string) => void;
}): Promise<SwarmJoinableSession | null> {
  if (!opts.conversationId || !swarmClient.available()) return null;
  const raw = await promptDialog({
    title: t('ui.session-workspace.swarm-joinable-role-title'),
    message: t('ui.session-workspace.swarm-joinable-role-desc'),
    label: t('ui.session-workspace.swarm-joinable-role-btn'),
    defaultValue: opts.currentRolePrompt ?? '',
    placeholder: t('ui.session-workspace.swarm-joinable-role-placeholder'),
    multiline: true,
    rows: 4,
    confirmLabel: t('ui.foundation.save'),
  });
  if (raw === null) return null;
  const trimmed = raw.trim();
  const res = await swarmClient.setJoinable({
    conversationId: opts.conversationId,
    joinable: true,
    rolePrompt: trimmed,
  });
  if (trimmed) {
    opts.onToast?.(t('ui.session-workspace.swarm-joinable-role-saved'));
  }
  return res;
}
