import { useEffect, useEffectEvent, useRef, useState, useSyncExternalStore } from 'react';

import type { ManagedRuntimeView } from '../components/ManagedRuntimeDock/types';
import { getAiSuggestions, subscribeAiSuggestions } from '../services/chatPrefs';
import type { HarnessTabMeta } from '../services/harnessClient';
import { normalizeSwitchBackend } from '../services/modelSwitchTip';
import { generatePromptSuggestion, suggestionTarget } from '../services/promptSuggestion';
import { explicitBackendOfMessage, LIVE_CONTEXT_ID } from '../slash/tokens';
import type { ConvMessage } from '../types/conversation';
import type { CliTaskSuggestion } from '../utils/cliTaskCompletion';

/** 仅当前窗口亲历的新一轮。打开历史、切换会话或打开设置都不触发计费请求。 */
export function useAiPromptSuggestion(opts: {
  tab?: HarnessTabMeta | null;
  view?: ManagedRuntimeView | null;
  messages?: readonly ConvMessage[];
  scope: string;
  busy: boolean;
  editing: boolean;
  dismissed: string | null;
}): CliTaskSuggestion | null {
  const enabled = useSyncExternalStore(subscribeAiSuggestions, getAiSuggestions, getAiSuggestions);
  const { tab, view, messages, scope, busy, editing, dismissed } = opts;
  const target = enabled && tab !== undefined ? suggestionTarget(tab, view) : null;
  const backend = normalizeSwitchBackend(
    tab?.backend ?? (view?.managed ? view.backend : undefined),
  );
  const key = target && JSON.stringify([scope, tab?.id, backend, target]);
  const end = messages?.length ?? 0;
  const index = messages?.[end - 1]?.id === LIVE_CONTEXT_ID ? end - 2 : end - 1;
  const reply = messages?.[index];
  const request = messages?.[index - 1];
  const replyId = reply?.id;
  const replyRole = reply?.role;
  const userId = request?.role === 'user' ? request.id : undefined;
  const recordedBackend = reply && explicitBackendOfMessage(reply);
  const eligible = !!(
    reply?.text.trim() &&
    !reply.origin &&
    !reply.interrupted &&
    !reply.error &&
    !reply.stopped &&
    (!recordedBackend || recordedBackend === backend)
  );
  const armed = useRef<{ key: string; userId: string; dismissed: string | null } | null>(null);
  const [result, setResult] = useState<{ key: string; item: CliTaskSuggestion } | null>(null);

  const generate = useEffectEvent(async (signal: AbortSignal) =>
    target && request && reply ? generatePromptSuggestion(target, request, reply, signal) : null,
  );

  useEffect(() => {
    if (!key) {
      armed.current = null;
      return;
    }
    if (armed.current?.key !== key) armed.current = null;
    if (busy) {
      // 发送失败时尾部可能仍是上一轮的回复，只记录实际出现过的待回复消息。
      if (replyRole === 'user' && replyId) armed.current = { key, userId: replyId, dismissed };
      return;
    }
    if (!armed.current || replyRole !== 'assistant' || !replyId) return;
    if (
      editing ||
      !eligible ||
      armed.current.dismissed !== dismissed ||
      armed.current.userId !== userId
    ) {
      armed.current = null;
      return;
    }
    const controller = new AbortController();
    const timer = setTimeout(() => {
      armed.current = null;
      void generate(controller.signal)
        .then((prompt) => {
          if (!controller.signal.aborted && prompt)
            setResult({ key, item: { id: 'turn:ai', turnId: replyId, tone: 'turn', prompt } });
        })
        .catch(() => {
          /* 生成失败保留本地候选 */
        });
    }, 350);
    const expiry = setTimeout(() => controller.abort(), 16000);
    return () => {
      controller.abort();
      clearTimeout(timer);
      clearTimeout(expiry);
    };
  }, [key, busy, editing, userId, replyId, replyRole, eligible, dismissed]);

  return !busy && eligible && result && result.key === key && result.item.turnId === replyId
    ? result.item
    : null;
}
