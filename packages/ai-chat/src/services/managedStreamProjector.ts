/**
 * 托管会话流式草稿基线拉取与投影复用层：
 * 收口 managedMainChat 与 useExternalManagedSync 两处重复的 display 基线合并逻辑。
 */
import type { AppClient } from '@nomi-ai/ai-sdk-client';

import type { ChatMessage } from '../types/chat';

import { DISPLAY_MAX_BYTES, DISPLAY_PAGE_LIMIT } from './conversationStore/types';

type DisplayMessagesPort = Pick<AppClient, 'conversations'>;

export interface ManagedBaseMessagesState {
  messages: ChatMessage[] | null;
  promise: Promise<ChatMessage[]> | null;
}

export function createManagedBaseMessagesState(): ManagedBaseMessagesState {
  return { messages: null, promise: null };
}

export function resetManagedBaseMessages(state: ManagedBaseMessagesState): void {
  state.messages = null;
  state.promise = null;
}

/** 仅拉取一次 display 视图作为流式期间草稿拼接基线；并发到达的帧共享同一个 inflight Promise。 */
export function loadManagedBaseMessagesOnce(
  api: DisplayMessagesPort,
  id: string,
  state: ManagedBaseMessagesState,
  onMeta?: (hasEarlier: boolean) => void,
  swallowError = false,
): Promise<ChatMessage[]> {
  if (state.messages !== null) {
    return Promise.resolve(state.messages);
  }
  if (!state.promise) {
    state.promise = api.conversations
      .messages({
        id,
        view: 'display',
        limit: DISPLAY_PAGE_LIMIT,
        maxBytes: DISPLAY_MAX_BYTES,
      })
      .then(
        (res) => {
          onMeta?.(Boolean(res.more || res.truncated));
          const fetched = (res.messages ?? []) as unknown as ChatMessage[];
          if (state.promise !== null) {
            state.messages = fetched;
            state.promise = null;
          }
          return fetched;
        },
        (err) => {
          state.promise = null;
          if (swallowError) return [] as ChatMessage[];
          throw err;
        },
      );
  }
  return state.promise;
}
