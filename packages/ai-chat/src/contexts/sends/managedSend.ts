/**
 * 托管主对话发送与重发（`sendManagedConversation` / `rewindManagedConversation`），
 * 以及 sends 子模块共用的消息 id、取消错误判定与 options 类型。
 */
import { t } from '@nomi-ai/ui';
import { useCallback, type Dispatch, type MutableRefObject } from 'react';

import { api, hasTransport } from '../../services/api';
import type { RestoredChatImage } from '../../services/chatImages';
import { isCompaction } from '../../services/compaction';
import {
  resolveActiveCustomAgentTurn,
  type CustomAgentModelOverride,
} from '../../services/customAgents';
import type { HarnessTraceEvent } from '../../services/harnessClient';
import { createManagedMessageId } from '../../services/managedMainChat';
import { maybeStartManagedSmartTitle } from '../../services/nomiSmartTitle';
import {
  hasEnabledPromptHooks,
  isPromptHookBlockedError,
  runPromptHooks,
} from '../../services/promptHooks';
import { stopReplySpeech } from '../../services/replySpeech';
import type { ImageAttachment } from '../../services/screenClient';
import type { ArtifactRef } from '../../services/studio';
import type { ChatMessage } from '../../types/chat';
import type { IPCClient } from '../../types/ipc';
import {
  convoKey,
  errorMessage,
  type AiChatAction,
  type AiChatState,
  type ConvoOutcome,
} from '../aiChatState';
import {
  newReqId,
  openTurn,
  type ActiveStream,
  type ConversationTurn,
  type HandoffSnapshot,
  type InflightTurn,
} from '../chatTurn';
import { attachSteer, type SteerLedger } from '../nomiSteer';

let lastMessageId = 0;

/** 生成单调递增的消息 id（同毫秒内连续调用也保证唯一） */
export function nextMessageId(): string {
  const now = Date.now();
  lastMessageId = now <= lastMessageId && lastMessageId - now < 60_000 ? lastMessageId + 1 : now;
  return String(lastMessageId);
}

/** 判断错误是否为流式中途取消（AbortError） */
export const isAbortError = (err: unknown): boolean =>
  err instanceof Error && err.name === 'AbortError';

export interface SendsOptions {
  stateRef: MutableRefObject<AiChatState>;
  dispatch: Dispatch<AiChatAction>;
  activeStream: MutableRefObject<Map<string, ActiveStream>>;
  inflight: MutableRefObject<Map<string, InflightTurn>>;
  maybeIngest: (msgs: ChatMessage[], convoId?: string) => void;
  /** 当前会话这一轮的工具开始订阅（见 contexts/nomiSteer） */
  notifyToolStart: (key: string) => void;
  /** 这一轮里交给模型的用户插入（按对话键；见 contexts/nomiSteer.DeliveredSteer） */
  steering: MutableRefObject<SteerLedger>;
}

export type ManagedTurnExtras = {
  text: string;
  systemExtra?: string;
  customAgentId?: string;
  customAgentVars?: Record<string, string>;
  modelOverride?: CustomAgentModelOverride;
};

/** Build stripped user text + customAgentId/vars & modified prompt-hook delta for managed API turns. */
export async function prepareManagedTurnExtras(
  content: string,
  backend?: string | null,
): Promise<ManagedTurnExtras> {
  // Custom agents / prompt hooks apply to the managed Nomi API runtime only.
  if (backend && backend !== 'api') {
    return { text: content };
  }
  const resolved = resolveActiveCustomAgentTurn(content);
  let hookedExtra: string | undefined;
  if (hasTransport() && (await hasEnabledPromptHooks())) {
    try {
      const persona = (await api.persona.systemPrompt()) ?? '';
      const hooked = await runPromptHooks(persona);
      // Go managed_agent already injects the active persona; forward hook output only when modified.
      if (hooked !== persona && hooked.trim()) {
        hookedExtra = hooked;
      }
    } catch (err) {
      if (isPromptHookBlockedError(err)) {
        throw err;
      }
      hookedExtra = undefined;
    }
  }
  return {
    text: resolved.message,
    ...(hookedExtra ? { systemExtra: hookedExtra } : {}),
    ...(resolved.agent
      ? {
          customAgentId: resolved.agent.id,
          customAgentVars: { message: resolved.message },
        }
      : {}),
  };
}

export interface ManagedSendParams {
  artifactRefs?: ArtifactRef[];
  client: IPCClient;
  turn: ConversationTurn & { convoId: string };
  reqId: string;
  content: string;
  images?: RestoredChatImage[];
  encodedImages?: string[];
  systemExtra?: string;
  customAgentId?: string;
  customAgentVars?: Record<string, string>;
  modelOverride?: CustomAgentModelOverride;
  baseMessagesOverride?: ChatMessage[];
  /** 显式重试同一轮（复用原来的用户条目，不新增、不改写） */
  retry?: { messageId: string; turnId: string };
  stateRef: MutableRefObject<AiChatState>;
  dispatch: Dispatch<AiChatAction>;
  inflight: MutableRefObject<Map<string, InflightTurn>>;
  signal?: AbortSignal;
}

/**
 * 托管主对话发送共享入口：仅在内存中乐观上屏（绝不写入旧视图存储或触发 ADD_MESSAGE），
 * 使用客户端预生成的幂等 messageId 登记 inflight 并在收到权威投影后整体替换；
 * 若在首帧权威投影前失败，则从权威存储对齐回滚未落盘的乐观消息。
 */

export async function runManagedSend({
  artifactRefs,
  client,
  turn,
  reqId,
  content,
  images,
  encodedImages,
  systemExtra,
  customAgentId,
  customAgentVars,
  modelOverride,
  baseMessagesOverride,
  retry,
  stateRef,
  dispatch,
  inflight,
  signal,
}: ManagedSendParams): Promise<void> {
  if (typeof client.sendManagedConversation !== 'function')
    throw new Error(t('ui.chat-settings.managed-ingress'));

  // 重试复用原来那条用户条目的 id：内核不会新增一条用户消息，而是接着这一轮往下跑
  const messageId = retry?.messageId ?? createManagedMessageId();
  const turnKey = convoKey(turn.convoId);
  const optimisticImages = images
    ?.map((i) => {
      const url =
        i.url ||
        (i.attachmentId ? `chat-asset://attachments/${turn.convoId}/${i.attachmentId}` : undefined);
      const thumb = i.thumb || url || '';
      if (!thumb) return null;
      return {
        thumb,
        width: i.width,
        height: i.height,
        ...(i.source ? { source: i.source } : {}),
        ...(url ? { url } : {}),
      };
    })
    .filter((x): x is NonNullable<typeof x> => x !== null);
  const optimisticUser: ChatMessage = {
    id: messageId,
    role: 'user',
    content,
    timestamp: Date.now(),
    ...(optimisticImages?.length ? { images: optimisticImages } : {}),
  };
  const cachedMessages = client.conversationStore?.()?.getMessages?.(turn.convoId);
  const baseMessages: ChatMessage[] =
    baseMessagesOverride !== undefined
      ? baseMessagesOverride
      : turn.isActive()
        ? stateRef.current.messages
        : Array.isArray(cachedMessages)
          ? cachedMessages
          : [];

  inflight.current.set(turnKey, {
    reqId,
    convoId: turn.convoId,
    messages: [optimisticUser],
  });
  if (turn.isActive()) {
    dispatch({
      type: 'SET_MESSAGES',
      payload: [...baseMessages, optimisticUser],
      convoId: turn.convoId,
      hasEarlier: stateRef.current.hasEarlier,
    });
  }
  void maybeStartManagedSmartTitle(client, turn.convoId, content);

  let authoritativeReceived = false;
  let windowHasEarlier = Boolean(stateRef.current.hasEarlier);
  const onUpdate = (messages: ChatMessage[]): void => {
    authoritativeReceived = true;
    if (inflight.current.get(turnKey)?.reqId === reqId) {
      const liveTail = messages.filter((m) => m.id === messageId || m.id.startsWith('draft_'));
      if (liveTail.length) {
        inflight.current.set(turnKey, { reqId, convoId: turn.convoId, messages: liveTail });
      } else {
        inflight.current.delete(turnKey);
      }
    }
    if (turn.isActive()) {
      dispatch({
        type: 'SET_MESSAGES',
        payload: messages,
        convoId: turn.convoId,
        hasEarlier: windowHasEarlier,
      });
    }
  };

  try {
    await client.sendManagedConversation(turn.convoId, content, onUpdate, signal, {
      ...(artifactRefs?.length ? { artifactRefs } : {}),
      messageId,
      ...(systemExtra?.trim() ? { systemExtra } : {}),
      ...(customAgentId ? { customAgentId, customAgentVars } : {}),
      ...(modelOverride ? { modelOverride } : {}),
      ...(encodedImages?.length ? { images: encodedImages } : {}),
      ...(retry ? { retry } : {}),
      onWindowMeta: (meta) => {
        windowHasEarlier = meta.hasEarlier;
      },
    });
  } catch (err) {
    if (inflight.current.get(turnKey)?.reqId === reqId) {
      inflight.current.delete(turnKey);
    }
    if (!authoritativeReceived && turn.isActive()) {
      let reconciled: ChatMessage[] = baseMessages;
      if (typeof client.getChatHistory === 'function') {
        try {
          reconciled = await client.getChatHistory();
        } catch {
          reconciled = baseMessages;
        }
      }
      if (turn.isActive()) {
        dispatch({
          type: 'SET_MESSAGES',
          payload: reconciled,
          convoId: turn.convoId,
          hasEarlier: client.hasEarlierChatHistory?.() ?? false,
        });
      }
    }
    throw err;
  } finally {
    if (inflight.current.get(turnKey)?.reqId === reqId) {
      inflight.current.delete(turnKey);
    }
  }
}

/**
 * 托管一轮的插入轨迹（reply 容器要用它把 interject 画进这一轮的轨迹）：
 * 插入通道挂上后由 attachManagedSteer 写入；reply 每次刷新读末尾的 trace。
 */
const managedSteerTraces = new WeakMap<ActiveStream, HarnessTraceEvent[]>();

export function managedSteerTrace(
  stream: ActiveStream | undefined,
): HarnessTraceEvent[] | undefined {
  return stream ? managedSteerTraces.get(stream) : undefined;
}

export interface ManagedStreamSendParams {
  /** 这一轮回复的轨迹（reply 容器持有）：托管下插入的内核轨迹也追加在这里 */
  trace?: HarnessTraceEvent[];
  client: IPCClient;
  turn: ConversationTurn & { convoId: string };
  reqId: string;
  content: string;
  images?: ImageAttachment[];
  override?: { history: ChatMessage[]; backgroundFollowUp?: boolean };
  artifactRefs?: ManagedSendParams['artifactRefs'];
  controller: AbortController;
  stateRef: MutableRefObject<AiChatState>;
  dispatch: Dispatch<AiChatAction>;
  activeStream: MutableRefObject<Map<string, ActiveStream>>;
  inflight: MutableRefObject<Map<string, InflightTurn>>;
  markOwned: () => void;
  /** 插入交给内核（IPCClient.steerManagedConversation）；不给时用 client 上的同名方法 */
  steerManaged?: ManagedSteerDeliver;
}

/** 托管主对话插入通道的投递：交给内核这一轮（runtimeSteer），false = 交不出去（改为排队） */
export type ManagedSteerDeliver = (
  convoId: string,
  text: string,
  opts?: { silent?: boolean },
) => Promise<boolean>;

/**
 * 给托管这一轮挂上插入通道（在 runtimeSend 之前，这一轮运行中随时可插入）：
 * - 只有内核声明 capabilities.steer 且这一轮已有 attempt token 时才挂；
 * - 不串行等待 runtimeState：查询在后台完成，成功且仍是同一路流时补挂；
 * - 托管这一轮的轨迹由 reply 容器持有：insertSteerTrace 把 interject 追加进它的 trace。
 */
export function attachManagedSteer({
  client,
  convoId,
  reqId,
  controller: _controller,
  activeStream,
  steerManaged,
  trace: hostTrace,
}: {
  client: IPCClient;
  convoId: string;
  reqId: string;
  controller: AbortController;
  activeStream: MutableRefObject<Map<string, ActiveStream>>;
  steerManaged?: ManagedSteerDeliver;
  /** 这一轮 reply 容器的轨迹：插入成功后追加 interject */
  trace?: HarnessTraceEvent[];
}): void {
  if (!hasTransport() || typeof api.conversations?.runtimeSteer !== 'function') return;
  const live = () => {
    const stream = activeStream.current.get(convoKey(convoId));
    return stream?.reqId === reqId && !stream.controller.signal.aborted ? stream : undefined;
  };
  if (!live()) return;
  const trace: HarnessTraceEvent[] = hostTrace ?? [];
  void api.conversations
    .runtimeState({ id: convoId })
    .then((state) => {
      if (state.capabilities?.steer !== true) return;
      const target = live();
      if (!target || target.steer) return;
      const deliver: ManagedSteerDeliver =
        steerManaged ??
        (async (id, text, opts) => {
          let activeToken = state.token;
          let canSteerNow = true;
          try {
            const latest = await api.conversations.runtimeState({ id });
            canSteerNow = latest.capabilities?.steer === true;
            if (latest.token) activeToken = latest.token;
          } catch {
            /* keep initial token fallback if refresh fails */
          }
          if (!canSteerNow || !activeToken) return false;
          const out = await client.steerManagedConversation?.(id, text, {
            token: activeToken,
            ...(opts?.silent ? { mode: 'queue' as const } : {}),
          });
          return out ?? false;
        });
      attachSteer(target, {
        trace,
        // 这一轮正文长度的快照：托管下由 reply 容器维护（见 setManagedSteerTextLength）
        textLength: () => traceLengths.get(target)?.() ?? trace.length,
        // attachSteer 的 deliver 第一个参数是这一轮的 reqId：托管下交给内核 session 自带的 token，
        // 所以这里忽略它、按发起时的 convoId 投递（token 已确认是同一轮）
        deliver: (_reqId, text, opts) => deliver(convoId, text, opts),
        onChange: () => undefined,
      });
    })
    .catch(() => undefined);
}

/** 每路流当前的正文长度（托管下 reply 容器每次刷新时更新；插入按发生先后进轨迹） */
const traceLengths = new WeakMap<ActiveStream, () => number>();

export function setManagedSteerTextLength(stream: ActiveStream, read: () => number): void {
  traceLengths.set(stream, read);
}

const MAX_HANDOFF_IMAGES = 8;
const HANDOFF_IMAGE_MIMES = new Set<string>(['image/jpeg', 'image/png', 'image/webp', 'image/gif']);

/** 为托管会话构建转后台时的上下文快照（已生成的局部回复、工具进度、近期历史与原图） */
export function buildManagedHandoffSnapshot(
  messages: readonly ChatMessage[],
  userGoal: string,
  images?: ImageAttachment[],
): HandoffSnapshot {
  let draftIdx = -1;
  for (let i = messages.length - 1; i >= 0; i--) {
    const m = messages[i]!;
    if (m.id.startsWith('draft_')) {
      draftIdx = i;
      break;
    }
    if (
      m.role === 'assistant' &&
      !m.stopped &&
      !m.error &&
      !m.interrupted &&
      m.durationMs === undefined
    ) {
      draftIdx = i;
      break;
    }
  }
  const draft = draftIdx >= 0 ? messages[draftIdx] : undefined;
  let currentUserIdx = -1;
  for (let i = (draftIdx >= 0 ? draftIdx : messages.length) - 1; i >= 0; i--) {
    const m = messages[i]!;
    if (m.role === 'user' && (!userGoal || m.content === userGoal)) {
      currentUserIdx = i;
      break;
    }
  }
  const historyEnd =
    currentUserIdx >= 0 ? currentUserIdx : draftIdx >= 0 ? draftIdx : messages.length;
  const historyContext = messages
    .slice(0, historyEnd)
    .filter((m) => !isCompaction(m) && !m.hidden && m.content.trim())
    .slice(-4)
    .map((m) => `${m.role}: ${m.content.slice(0, 300)}`)
    .join('\n');
  const progressSummary = (draft?.trace ?? [])
    .filter((x) => x.type === 'tool')
    .slice(-15)
    .map((x) => `${x.name ?? 'tool'}(${x.status ?? 'start'})`)
    .join(' -> ');
  const handoffImages = (images ?? [])
    .slice(0, MAX_HANDOFF_IMAGES)
    .filter(
      (i): i is ImageAttachment & { data: string } =>
        typeof i.data === 'string' &&
        i.data.length > 0 &&
        !!i.mime &&
        HANDOFF_IMAGE_MIMES.has(i.mime),
    )
    .map((i) => ({ mime: i.mime, data: i.data }));
  return {
    partialContent: draft?.content ?? '',
    progressSummary,
    historyContext,
    ...(handoffImages.length ? { images: handoffImages } : {}),
  };
}

/** 托管主对话的流式发送入口（含附件能力校验与 data URL 编码） */
export async function runManagedStreamSend({
  artifactRefs,
  client,
  turn,
  reqId,
  content,
  images,
  override,
  controller,
  stateRef,
  dispatch,
  activeStream,
  inflight,
  markOwned,
  steerManaged,
}: ManagedStreamSendParams): Promise<void> {
  if (override) throw new Error(t('ui.chat-settings.managed-unsupported'));
  if (!client.sendManagedConversation) throw new Error(t('ui.chat-settings.managed-ingress'));

  let runtimeBackend: string | undefined;
  let hasRuntimeBackend = false;
  let encodedImages: string[] | undefined;
  if (images?.length) {
    if (!hasTransport()) throw new Error(t('ui.chat-settings.managed-unsupported'));
    const runtime = await api.conversations.runtimeState({ id: turn.convoId });
    runtimeBackend = runtime.backend;
    hasRuntimeBackend = true;
    if (!runtime.capabilities.attachments) {
      throw new Error(
        t('ui.chat-settings.managed-attachments-unsupported', runtime.backend || 'runtime'),
      );
    }
    encodedImages = images.map((img) =>
      img.data.startsWith('conversation-attachment:')
        ? img.data
        : `data:${img.mime};base64,${img.data}`,
    );
  }

  activeStream.current.set(convoKey(turn.convoId), {
    reqId,
    convoId: turn.convoId,
    ...(turn.projectId ? { projectId: turn.projectId } : {}),
    userGoal: content,
    controller,
    getHandoffSnapshot: () =>
      buildManagedHandoffSnapshot(stateRef.current.messages, content, images),
  });
  // 托管主对话「插入」：底座真的支持（capabilities.steer）才挂上通道 —— 交出去走 conversations.runtimeSteer，
  // 内核把 interject 记进这一轮轨迹；不支持时 activeStream 没有 steer，前端一律按「排队」说话（不再假标插入）。
  attachManagedSteer({
    client,
    convoId: turn.convoId,
    reqId,
    controller,
    activeStream,
    steerManaged,
  });
  markOwned();
  dispatch({ type: 'SET_STREAMING', payload: true, convoId: turn.convoId });
  let sendContent = content;
  let systemExtra: string | undefined;
  let customAgentId: string | undefined;
  let customAgentVars: Record<string, string> | undefined;
  let modelOverride: CustomAgentModelOverride | undefined;
  if (hasTransport()) {
    try {
      if (!hasRuntimeBackend) {
        const runtime = await api.conversations.runtimeState({ id: turn.convoId });
        runtimeBackend = runtime.backend;
      }
      const prepared = await prepareManagedTurnExtras(content, runtimeBackend);
      sendContent = prepared.text;
      systemExtra = prepared.systemExtra;
      customAgentId = prepared.customAgentId;
      customAgentVars = prepared.customAgentVars;
      modelOverride = prepared.modelOverride;
    } catch (err) {
      if (isPromptHookBlockedError(err)) {
        throw err;
      }
      // Fall back to the original content when non-blocking runtime/state prep fails.
    }
  }
  await runManagedSend({
    client,
    turn,
    reqId,
    content: sendContent,
    artifactRefs,
    images,
    encodedImages,
    systemExtra,
    customAgentId,
    customAgentVars,
    modelOverride,
    stateRef,
    dispatch,
    inflight,
    signal: controller.signal,
  });
  const curStream = activeStream.current.get(convoKey(turn.convoId));
  if (curStream?.reqId === reqId && curStream.handoffPromise) {
    const tid = await curStream.handoffPromise.catch(() => null);
    if (tid) curStream.handoffDone = true;
  }
}

/** 托管主对话编辑/重试重发 Hook */
export function useManagedResend({
  stateRef,
  dispatch,
  activeStream,
  inflight,
}: Pick<SendsOptions, 'stateRef' | 'dispatch' | 'activeStream' | 'inflight'>) {
  return useCallback(
    /**
     * resume = 这一轮是因为掉线 / 网关断开没跑完，用户只是点重试（内容没改）：
     * 不 rewind、不丢已完成的步骤，直接用同一个用户条目重启这一轮 ——
     * 内核把半截的回复挡在上下文外，从最后一个完整步骤接着往下跑。
     * 编辑后重发（内容改过）走原来的 rewind + 重发。
     */
    async (
      userMessageId: string,
      content: string,
      options?: { resume?: boolean; images?: RestoredChatImage[] },
    ) => {
      const s = stateRef.current;
      const client = s.ipcClient;
      const turn = openTurn(client);
      if (!turn.convoId || !client.isManagedConversation?.(turn.convoId)) return;
      const images = options?.images?.length ? options.images : undefined;
      const encodedImages = images?.map((img) =>
        img.data.startsWith('conversation-attachment:')
          ? img.data
          : `data:${img.mime};base64,${img.data}`,
      );
      const reqId = newReqId();
      const controller = new AbortController();
      let owned = false;
      let outcome: ConvoOutcome = 'done';
      stopReplySpeech();
      try {
        dispatch({ type: 'SET_LOADING', payload: true, convoId: turn.convoId });
        dispatch({ type: 'SET_ERROR', payload: undefined });
        if (
          typeof client.rewindManagedConversation !== 'function' ||
          typeof client.sendManagedConversation !== 'function'
        ) {
          throw new Error(t('ui.chat-settings.managed-ingress'));
        }
        const resume = options?.resume === true;
        if (
          !resume &&
          encodedImages?.length &&
          hasTransport() &&
          typeof api.conversations?.runtimeState === 'function'
        ) {
          const runtime = await api.conversations.runtimeState({ id: turn.convoId });
          if (!runtime.capabilities.attachments) {
            throw new Error(
              t('ui.chat-settings.managed-attachments-unsupported', runtime.backend || 'runtime'),
            );
          }
        }
        activeStream.current.set(convoKey(turn.convoId), {
          reqId,
          convoId: turn.convoId,
          ...(turn.projectId ? { projectId: turn.projectId } : {}),
          userGoal: content,
          controller,
          getHandoffSnapshot: () =>
            buildManagedHandoffSnapshot(stateRef.current.messages, content, images),
        });
        owned = true;
        dispatch({ type: 'SET_STREAMING', payload: true, convoId: turn.convoId });
        let rewoundHasEarlier = false;
        let rewound: ChatMessage[] | undefined;
        if (!resume) {
          rewound = await client.rewindManagedConversation(turn.convoId, userMessageId, (meta) => {
            rewoundHasEarlier = meta.hasEarlier;
          });
          if (turn.isActive()) {
            dispatch({
              type: 'SET_MESSAGES',
              payload: rewound,
              convoId: turn.convoId,
              hasEarlier: rewoundHasEarlier,
            });
          }
        }
        if (controller.signal.aborted) {
          outcome = 'stopped';
          return;
        }
        // 重发这一轮同样可以插入（与首次发送一致的通道：capabilities.steer 才挂上）
        attachManagedSteer({ client, convoId: turn.convoId, reqId, controller, activeStream });
        await runManagedSend({
          client,
          turn: { ...turn, convoId: turn.convoId },
          reqId,
          content,
          images,
          encodedImages,
          ...(resume ? {} : { baseMessagesOverride: rewound }),
          ...(resume
            ? { retry: { messageId: userMessageId, turnId: `turn_${userMessageId}` } }
            : {}),
          stateRef,
          dispatch,
          inflight,
          signal: controller.signal,
        });
      } catch (error) {
        outcome = controller.signal.aborted || isAbortError(error) ? 'stopped' : 'error';
        if (!isAbortError(error)) dispatch({ type: 'SET_ERROR', payload: errorMessage(error) });
      } finally {
        if (controller.signal.aborted && outcome === 'done') outcome = 'stopped';
        const key = convoKey(turn.convoId);
        const curStream = activeStream.current.get(key);
        const handedOff = Boolean(owned && curStream?.reqId === reqId && curStream?.handoffDone);
        if (owned && curStream?.reqId === reqId) activeStream.current.delete(key);
        if (inflight.current.get(key)?.reqId === reqId) inflight.current.delete(key);
        dispatch({ type: 'SET_STREAMING', payload: false, convoId: turn.convoId });
        dispatch({
          type: 'SET_LOADING',
          payload: false,
          convoId: turn.convoId,
          outcome,
          ...(handedOff ? { handoff: true } : {}),
        });
      }
    },
    [stateRef, dispatch, activeStream, inflight],
  );
}
