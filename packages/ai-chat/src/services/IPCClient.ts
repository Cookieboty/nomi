import { ClientAIClient } from '@nomi-ai/ai-sdk-client';
import { t } from '@nomi-ai/ui';
import { createLogger } from '@nomi-ai/ui';

import {
  type ChatMessage,
  type ChatConfig,
  type ChatSession,
  type ConversationBackend,
} from '../types/chat';
import { type IPCClient, type StreamSendOptions } from '../types/ipc';
import { chunkToTrace, chunkToUsage } from '../utils/chunkTrace';

import { api, hasTransport } from './api';
import { createConversationStore } from './conversationBoot';
import { resolveCustomAgentSystemExtra, toWireModelOverride } from './customAgents';
import { buildProviderMessages, type ProviderMessage } from './history';
import { applyPromptHooks } from './hooks';
import { nomiContextTokensOverride, nomiLongContextOverride } from './longContext';
import {
  rewindManagedConversation as rewindManaged,
  sendManagedConversation as sendManaged,
  steerManagedConversation as steerManaged,
  type ManagedSendOptions,
} from './managedMainChat';
import { currentNomiThinking } from './thinkingDepth';
import { upstreamErrorText } from './upstreamErrorText';

const log = createLogger('IPC');

const LOCAL_CONFIG_KEY = 'ai-chat:config';

type SdkChatFacade = {
  sendMessage: (opts: SdkChatOptions) => Promise<{ content?: string } & Record<string, unknown>>;
  stream: (opts: SdkChatOptions) => AsyncIterable<SdkChatChunk>;
  /** 工具循环（桌面文件工具 / 桌面角色工具）；旧主进程没有该通道时退回 stream */
  agentStream?: (opts: SdkChatOptions & { role?: string }) => AsyncIterable<SdkChatChunk>;
  abort: (reqId: string) => void;
  steer?: (reqId: string, text: string) => Promise<boolean>;
};

interface SdkChatOptions {
  reqId?: string;
  provider?: string;
  model?: string;
  temperature?: number;
  maxTokens?: number;
  messages: ProviderMessage[];
  signal?: AbortSignal;
  /** 透传至 ChatRequest.extra（如 conversationId，#116） */
  extra?: Record<string, unknown>;
  /** 按角色路由（chat / agent-tools / summary） */
  role?: string;
}

type SdkChatChunk =
  | { type: 'delta'; content: string }
  | { type: 'done'; finishReason?: string }
  | { type: 'error'; error: string }
  | { type: string; [k: string]: unknown };

type SdkUserProfileFacade = {
  get: () => Record<string, unknown> | undefined;
  set: (input: { patch: Record<string, unknown>; source?: string }) => Promise<unknown>;
};

const readStorage = <T>(key: string): T | undefined => {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return undefined;
    const raw = window.localStorage.getItem(key);
    if (!raw) return undefined;
    return JSON.parse(raw) as T;
  } catch {
    return undefined;
  }
};

const writeStorage = (key: string, value: unknown): void => {
  try {
    if (typeof window === 'undefined' || !window.localStorage) return;
    window.localStorage.setItem(key, JSON.stringify(value));
  } catch {
    /* ignore */
  }
};

/**
 * systemPrompt 没有默认值：未自定义时用内核拼装的默认系统提示（契约 `persona.systemPrompt`：当前角色的
 * 身份段 + 与角色无关的对话要求，docs/character-pack/CONTRACT.md）。界面包里不写任何角色人设。
 */
const DEFAULT_CONFIG: ChatConfig = {
  theme: 'light',
  language: 'zh-CN',
  fontSize: 14,
  autoSave: true,
  maxHistoryLength: 1000,
};

/**
 * 旧版本把默认人设存成这个翻译 key（会随 updateConfig 写进本地配置 / 用户画像），词典里已删除。
 * 读到它等同于「没有自定义」，改用当前角色的人设。
 */
const LEGACY_DEFAULT_SYSTEM_PROMPT = 'ui.chat-settings.you-are-nomi-an-ai-companion-who-lives'; // i18n-ignore

const withDefaults = (cfg: Partial<ChatConfig>): ChatConfig => {
  const merged: ChatConfig = { ...DEFAULT_CONFIG, ...cfg };
  if (merged.systemPrompt === LEGACY_DEFAULT_SYSTEM_PROMPT) delete merged.systemPrompt;
  return merged;
};

/** 内核拼装的默认系统提示；取不到（没有内核连接）时返回 undefined，不发系统提示 */
export type SystemPromptGetter = () => Promise<string | undefined>;

const systemPromptFromCore: SystemPromptGetter = async () => {
  try {
    if (!hasTransport()) return undefined;
    const base = (await api.persona.systemPrompt()) ?? '';
    const hooked = await applyPromptHooks(base);
    if (!hooked) return undefined;
    return hooked;
  } catch (e) {
    log.warn('default system prompt unavailable', e);
    return undefined;
  }
};

/**
 * 将前端传入的发送历史对齐到内核完整历史（含 steps）：
 * - 空数组视为显式清空/首条编辑重发，原样返回 `[]`；
 * - 从后往前找最后一个在 `full` 里命中的消息作为锚点，前面补齐更早的 `full`（含 steps），后面保留尚未落盘的临时消息。
 */
export function alignSendHistoryWithFull(
  fallback: ChatMessage[],
  full: ChatMessage[],
): ChatMessage[] {
  if (!fallback.length) return [];
  if (!full.length) return fallback;
  let fullAt = -1;
  let fallbackAt = -1;
  for (let i = fallback.length - 1; i >= 0; i--) {
    const mid = fallback[i]?.id;
    if (!mid) continue;
    const idx = full.findIndex((m) => m.id === mid);
    if (idx >= 0) {
      fullAt = idx;
      fallbackAt = i;
      break;
    }
  }
  if (fullAt >= 0) {
    const head = full.slice(0, fullAt + 1);
    const tail = fallback.slice(fallbackAt + 1);
    return tail.length ? [...head, ...tail] : head;
  }
  return fallback;
}

export class SdkIPCClient implements IPCClient {
  private readonly client: ClientAIClient;
  private readonly owned: boolean;
  private readonly store = createConversationStore();
  private readonly defaultSystemPrompt: SystemPromptGetter;

  constructor(client?: ClientAIClient, opts: { defaultSystemPrompt?: SystemPromptGetter } = {}) {
    this.defaultSystemPrompt = opts.defaultSystemPrompt ?? systemPromptFromCore;
    if (client) {
      this.client = client;
      this.owned = false;
    } else {
      this.client = new ClientAIClient();
      this.owned = true;
    }
  }

  async dispose(): Promise<void> {
    // 会话存储：等排着的写入写进内核，再停掉变更通知、释放消息缓存
    await this.store.flush();
    this.store.dispose();
    this.store.invalidate();
    if (this.owned) await this.client.dispose();
  }

  private get chat(): SdkChatFacade {
    return this.client.chat as unknown as SdkChatFacade;
  }

  private get userProfile(): SdkUserProfileFacade {
    return this.client.memory.userProfile as unknown as SdkUserProfileFacade;
  }

  private async buildMessages(
    message: string,
    history: ChatMessage[] = [],
    extra?: string,
    images?: Array<{ mime: string; data: string }>,
    memory?: string,
    conversationId?: string,
  ): Promise<{
    messages: ProviderMessage[];
    modelOverride?: {
      providerId?: string;
      modelId?: string;
      temperature?: number;
      maxTokens?: number;
      fallbackProviderId?: string;
      fallbackModelId?: string;
    };
  }> {
    const { systemPrompt } = await this.getConfig();
    // 没有自定义时每轮现取内核的默认系统提示（换角色包 / 换界面语言即时生效）；用户自填的原样保留（含清空）
    let base = systemPrompt === undefined ? await this.defaultSystemPrompt() : systemPrompt;
    // Custom prompts still go through lifecycle hooks; default path already applied them.
    if (base !== undefined && systemPrompt !== undefined) {
      base = await applyPromptHooks(base);
    }
    if (base === undefined && systemPrompt !== undefined) {
      // Hook blocked the custom prompt — fall back to empty system section.
      base = '';
    }
    const agent = await resolveCustomAgentSystemExtra(message);
    const sys = [base, agent.extra, extra].filter((s) => s && s.trim()).join('\n\n');
    // 首屏 display 去掉了 steps：发送前按会话再取 full，提示缓存才对得上
    const sendHistory = await this.resolveSendHistory(history, conversationId);
    const modelOverride = toWireModelOverride(agent.modelOverride);
    return {
      messages: buildProviderMessages(sendHistory, agent.message, sys, images, memory),
      ...(modelOverride ? { modelOverride } : {}),
    };
  }

  /**
   * 发送用历史：优先内核 full（含 steps）；若调用方刻意截断（编辑重发），按锚点 id 对齐裁切。
   */
  private async resolveSendHistory(
    fallback: ChatMessage[],
    conversationId?: string,
  ): Promise<ChatMessage[]> {
    if (!fallback.length) return [];
    const id = conversationId ?? this.currentConversationId();
    if (!id) return fallback;
    try {
      const full = await this.store.loadMessagesForSend(id);
      return alignSendHistoryWithFull(fallback, full);
    } catch {
      return fallback;
    }
  }

  currentConversationId(): string | undefined {
    try {
      return this.store.currentId();
    } catch {
      return undefined;
    }
  }

  /** 上下文压缩：用 summary 角色的模型流式生成摘要（避免长摘要非流式等待触发 60s 502），无 stream 能力时退回非流式 */
  async summarize(messages: ProviderMessage[], signal?: AbortSignal): Promise<string> {
    if (typeof this.chat.stream !== 'function') {
      const resp = await this.chat.sendMessage({ messages, role: 'summary' });
      return typeof resp?.content === 'string' ? resp.content.trim() : '';
    }
    const reqId = `sum_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`;
    const iterable = this.chat.stream({
      reqId,
      messages,
      role: 'summary',
      ...(signal ? { signal } : {}),
    });
    const it = iterable[Symbol.asyncIterator]();
    let out = '';
    let onAbort: (() => void) | undefined;
    const aborted = new Promise<'aborted'>((resolve) => {
      onAbort = () => {
        this.abortStream(reqId);
        resolve('aborted');
      };
      if (signal) signal.addEventListener('abort', onAbort, { once: true });
    });
    try {
      for (;;) {
        const r = await (signal ? Promise.race([it.next(), aborted]) : it.next());
        if (r === 'aborted' || signal?.aborted) break;
        if (r.done) break;
        const chunk = r.value;
        if (!chunk || typeof chunk !== 'object') continue;
        const c = chunk as SdkChatChunk;
        if (c.type === 'delta' && typeof (c as { content?: string }).content === 'string') {
          out += (c as { content: string }).content;
        } else if (c.type === 'error') {
          throw new Error((c as { error: string }).error);
        }
      }
      return out.trim();
    } finally {
      if (onAbort) signal?.removeEventListener('abort', onAbort);
      void Promise.resolve(it.return?.()).catch(() => undefined);
    }
  }

  /** 短补全：走 chat 路由（当前已选模型），不进工具循环 */
  async completeChatText(
    messages: Array<{ role: 'system' | 'user' | 'assistant'; content: string }>,
  ): Promise<string> {
    const resp = await this.chat.sendMessage({ messages, role: 'chat' });
    return typeof resp?.content === 'string' ? resp.content.trim() : '';
  }

  async sendMessage(
    message: string,
    history?: ChatMessage[],
    extraSystem?: string,
    memory?: string,
    conversation?: { id: string },
  ): Promise<string> {
    try {
      const id = conversation?.id ?? this.currentConversationId();
      if (id && this.store.isManaged(id)) throw new Error(t('ui.chat-settings.managed-ingress'));
      const built = await this.buildMessages(message, history, extraSystem, undefined, memory, id);
      const baseReq = {
        messages: built.messages,
        ...(typeof built.modelOverride?.temperature === 'number'
          ? { temperature: built.modelOverride.temperature }
          : {}),
        ...(typeof built.modelOverride?.maxTokens === 'number'
          ? { maxTokens: built.modelOverride.maxTokens }
          : {}),
        ...(id ? { extra: { conversationId: id } } : {}),
      };
      let resp;
      try {
        resp = await this.chat.sendMessage({
          ...baseReq,
          ...(built.modelOverride?.providerId ? { provider: built.modelOverride.providerId } : {}),
          ...(built.modelOverride?.modelId ? { model: built.modelOverride.modelId } : {}),
        });
      } catch (primaryErr) {
        const fp = built.modelOverride?.fallbackProviderId;
        const fm = built.modelOverride?.fallbackModelId;
        if (!fp || !fm) throw primaryErr;
        resp = await this.chat.sendMessage({
          ...baseReq,
          provider: fp,
          model: fm,
        });
      }
      return typeof resp?.content === 'string' ? resp.content : '';
    } catch (error) {
      throw Object.assign(
        new Error(
          t('ui.chat-settings.failed-to-send-message', (error as Error).message ?? String(error)),
        ),
        {
          cause: error,
        },
      );
    }
  }

  async sendStreamMessage(
    message: string,
    onChunk?: (chunk: string) => void,
    history?: ChatMessage[],
    extraSystem?: string,
    images?: Array<{ mime: string; data: string }>,
    streamOpts?: StreamSendOptions,
  ): Promise<void> {
    const reqId = streamOpts?.reqId;
    const signal = streamOpts?.signal;
    try {
      const fixed = streamOpts?.conversation;
      const conversationId = fixed ? fixed.id : this.currentConversationId();
      if (conversationId && this.store.isManaged(conversationId))
        throw new Error(t('ui.chat-settings.managed-ingress'));
      // 固定会话在准备期间被删了：不发送，更不能落到别的会话上
      if (fixed?.id && !this.store.get(fixed.id))
        throw new Error(t('ui.chat-settings.conversation-deleted-message-not-sent'));
      // Nomi 对话的项目：内核按它实时取文件夹（文件工具限在里面，命令与委派的 agent 从主文件夹启动）
      const meta = conversationId ? this.store.get(conversationId) : undefined;
      const projectId = fixed ? fixed.projectId : meta?.projectId;
      // 思考深度按这一轮所属的会话取（准备期间用户可能已切走），模型不支持时不带这个字段
      const reasoningEffort = conversationId
        ? currentNomiThinking(meta?.reasoningEffort)
        : undefined;
      const longContext = conversationId ? nomiLongContextOverride(meta?.longContext) : undefined;
      const contextTokens = conversationId
        ? nomiContextTokensOverride(meta?.longContext)
        : undefined;
      const built = await this.buildMessages(
        message,
        history,
        extraSystem,
        images,
        streamOpts?.memory,
        conversationId,
      );
      const opts = {
        messages: built.messages,
        ...(built.modelOverride?.providerId ? { provider: built.modelOverride.providerId } : {}),
        ...(built.modelOverride?.modelId ? { model: built.modelOverride.modelId } : {}),
        ...(typeof built.modelOverride?.temperature === 'number'
          ? { temperature: built.modelOverride.temperature }
          : {}),
        ...(typeof built.modelOverride?.maxTokens === 'number'
          ? { maxTokens: built.modelOverride.maxTokens }
          : {}),
        ...(reqId ? { reqId } : {}),
        ...(conversationId
          ? {
              extra: {
                conversationId,
                ...(projectId ? { projectId } : {}),
                ...(fixed?.userMessageId ? { userMessageId: fixed.userMessageId } : {}),
                ...(reasoningEffort ? { reasoningEffort } : {}),
                ...(longContext !== undefined ? { longContext } : {}),
                ...(contextTokens !== undefined ? { contextTokens } : {}),
              },
            }
          : {}),
      };
      if (signal?.aborted) return;
      const runStreamPass = async (passOpts: typeof opts): Promise<void> => {
        let producedOutput = false;
        const iterable =
          typeof this.chat.agentStream === 'function'
            ? this.chat.agentStream({ ...passOpts, role: 'chat' })
            : this.chat.stream(passOpts);
        const it = iterable[Symbol.asyncIterator]();
        let onAbort: (() => void) | undefined;
        const aborted = new Promise<'aborted'>((resolve) => {
          onAbort = () => {
            if (reqId) this.abortStream(reqId);
            resolve('aborted');
          };
          if (signal) signal.addEventListener('abort', onAbort, { once: true });
        });
        let thinking: boolean | undefined;
        const noteThinking = (active: boolean) => {
          if (thinking === active) return;
          thinking = active;
          streamOpts?.onThinking?.(active);
        };
        try {
          for (;;) {
            const r = await Promise.race([it.next(), aborted]);
            if (r === 'aborted' || signal?.aborted) break;
            if (r.done) break;
            const chunk = r.value;
            if (!chunk || typeof chunk !== 'object') continue;
            const c = chunk as SdkChatChunk;
            if (c.type === 'reasoning') noteThinking(c.phase !== 'end');
            else if (
              ['delta', 'tool_call.delta', 'tool_call.result', 'done', 'error'].includes(c.type)
            )
              noteThinking(false);
            if (c.type === 'delta' && typeof (c as { content?: string }).content === 'string') {
              producedOutput = true;
              onChunk?.((c as { content: string }).content);
            } else if (c.type === 'steps') {
              const steps = (c as { steps?: unknown }).steps;
              if (typeof steps === 'string' && steps) streamOpts?.onSteps?.(steps);
            } else if (c.type === 'error') {
              const streamErr = new Error((c as { error: string }).error);
              throw Object.assign(streamErr, { producedOutput });
            } else if (streamOpts?.onTrace || streamOpts?.onUsage) {
              if (c.type === 'tool_call.delta' || c.type === 'tool_call.result') {
                producedOutput = true;
              }
              const ev = chunkToTrace(c);
              if (ev) streamOpts.onTrace?.(ev);
              const u = chunkToUsage(c);
              if (u) streamOpts.onUsage?.(u);
            }
          }
        } catch (error) {
          if (!signal?.aborted) {
            throw Object.assign(error instanceof Error ? error : new Error(String(error)), {
              producedOutput,
            });
          }
        } finally {
          noteThinking(false);
          if (onAbort) signal?.removeEventListener('abort', onAbort);
          void Promise.resolve(it.return?.()).catch(() => undefined);
        }
      };

      try {
        await runStreamPass(opts);
      } catch (primaryErr) {
        const hadOutput = Boolean(
          primaryErr &&
          typeof primaryErr === 'object' &&
          (primaryErr as { producedOutput?: boolean }).producedOutput,
        );
        const fp = built.modelOverride?.fallbackProviderId;
        const fm = built.modelOverride?.fallbackModelId;
        if (signal?.aborted || hadOutput || !fp || !fm) throw primaryErr;
        await runStreamPass({ ...opts, provider: fp, model: fm });
      }
    } catch (error) {
      const msg = (error as Error).message ?? String(error);
      throw Object.assign(
        new Error(
          upstreamErrorText(msg) ?? t('ui.chat-settings.failed-to-send-streaming-message', msg),
        ),
        {
          cause: error,
        },
      );
    }
  }

  async steerStream(reqId: string, text: string): Promise<boolean> {
    try {
      return (await this.chat.steer?.(reqId, text)) === true;
    } catch (e) {
      log.warn('steer failed', e);
      return false;
    }
  }

  async steerManagedConversation(
    convoId: string,
    text: string,
    turn: {
      token: { conversationId: string; attemptId: string; generation: number };
      mode?: 'steer' | 'queue';
    },
  ): Promise<boolean> {
    return steerManaged(api, convoId, text, turn.token, turn.mode);
  }

  abortStream(reqId: string): void {
    try {
      this.chat.abort(reqId);
    } catch (e) {
      log.warn('abort failed', e);
    }
  }

  async getChatHistory(): Promise<ChatMessage[]> {
    // 没缓存的会话从内核读（不会把没加载的会话当成空的）
    return this.store.loadMessages();
  }

  /** 当前会话 display 窗口之上是否还有更早历史 */
  hasEarlierChatHistory(): boolean {
    return this.store.hasEarlierMessages();
  }

  /** 向上翻页：再取更早一页 display 消息 */
  async loadEarlierChatHistory(
    beforeId?: string,
    currentMessages?: readonly ChatMessage[],
  ): Promise<ChatMessage[]> {
    return this.store.loadEarlierMessages(undefined, { beforeId, currentMessages });
  }

  /** 发送 / 压缩用的完整近期历史（含 steps） */
  async getChatHistoryForSend(id?: string): Promise<ChatMessage[]> {
    return this.store.loadMessagesForSend(id ?? this.currentConversationId());
  }

  async clearChatHistory(): Promise<void> {
    this.store.clear();
  }

  async saveMessage(message: ChatMessage): Promise<void> {
    this.store.maxMessages = (await this.getConfig()).maxHistoryLength;
    this.store.append(message, this.store.nomiTarget());
  }

  isManagedConversation(id: string): boolean {
    return this.store.isManaged(id);
  }
  async rewindManagedConversation(
    id: string,
    messageId: string,
    onWindowMeta?: (meta: { hasEarlier: boolean }) => void,
  ): Promise<ChatMessage[]> {
    await this.store.flush();
    try {
      return await rewindManaged(api, id, messageId, (meta) => {
        this.store.setEarlierHint(id, meta.hasEarlier);
        onWindowMeta?.(meta);
      });
    } finally {
      await this.store.refreshManaged(id);
    }
  }
  async sendManagedConversation(
    id: string,
    text: string,
    onUpdate: (messages: ChatMessage[]) => void,
    signal?: AbortSignal,
    options?: ManagedSendOptions,
  ): Promise<void> {
    await this.store.flush();
    try {
      const wrappedOptions: ManagedSendOptions = {
        ...options,
        onWindowMeta: (meta) => {
          this.store.setEarlierHint(id, meta.hasEarlier);
          options?.onWindowMeta?.(meta);
        },
      };
      await sendManaged(api, id, text, onUpdate, signal, wrappedOptions);
    } finally {
      await this.store.refreshManaged(id);
    }
  }
  async saveMessageTo(message: ChatMessage, conversationId: string): Promise<void> {
    this.store.maxMessages = (await this.getConfig()).maxHistoryLength;
    // 会话在流式期间被删除：不要复活它，也不要把消息写进别的会话
    if (!this.store.get(conversationId)) return;
    // CLI 标签的镜像项只存元信息，消息在 harness 里：Nomi 轮次不能写进去（#19）
    if (!this.store.isNomi(conversationId)) {
      log.warn('refusing to save a Nomi message into a non-Nomi conversation', conversationId);
      return;
    }
    // 按 id 写入：一轮开始时先存了用户消息（应用中途重启也不丢），结束时再存不会多出一条
    await this.store.upsert(message, conversationId);
  }

  async saveMessageAfterTo(
    message: ChatMessage,
    conversationId: string,
    afterId: string,
  ): Promise<void> {
    if (!this.nomiTargetExists(conversationId)) return;
    await this.store.upsertAfter(message, conversationId, afterId);
  }

  async saveMessageBeforeTo(
    message: ChatMessage,
    conversationId: string,
    beforeId: string,
  ): Promise<void> {
    if (!this.nomiTargetExists(conversationId)) return;
    await this.store.upsertBefore(message, conversationId, beforeId);
  }

  async removeMessageFrom(messageId: string, conversationId: string): Promise<void> {
    if (!this.nomiTargetExists(conversationId)) return;
    await this.store.removeMessage(messageId, conversationId);
  }

  /** 写进 Nomi 对话的条件（会话还在、不是 CLI 标签的镜像项，见 saveMessageTo） */
  private nomiTargetExists(conversationId: string): boolean {
    if (!this.store.get(conversationId)) return false;
    if (!this.store.isNomi(conversationId)) {
      log.warn('refusing to save a Nomi message into a non-Nomi conversation', conversationId);
      return false;
    }
    return true;
  }

  /**
   * 回写这个会话的待发列表（存进元信息，见 services/pendingSendsStore）。只改指名的那个会话：
   * 元信息按当前索引 + 改动写回（一次只带元信息的 put），别的会话存下的不动。
   */
  async savePendingSendsTo?(
    conversationId: string,
    items: ReadonlyArray<{
      id: string;
      text: string;
      mode: 'steer' | 'queue';
      kb?: true;
      attachmentsMissing?: true;
      imageOnly?: true;
    }>,
  ): Promise<void> {
    const meta = this.store.get(conversationId);
    // 会话已被删（或不是 Nomi 对话 / 已托管给内核）：不再复活或直写它
    if (!meta || !this.store.isNomi(conversationId) || this.store.isManaged(conversationId)) return;
    // 不推进 updatedAt：待发列表不是一次活动（重启后不会把空会话顶到列表最前，侧栏的排序不变）
    this.store.updateMeta(conversationId, {
      pendingSends: items.length ? [...items] : undefined,
      updatedAt: meta.updatedAt,
    });
  }

  /**
   * 回写已经交给这一轮的插入（元信息，不推进 updatedAt）。payload 为空则删掉这个字段。
   */
  async saveDeliveredSteersTo(
    conversationId: string,
    payload: ChatSession['deliveredSteers'] | undefined,
  ): Promise<void> {
    const meta = this.store.get(conversationId);
    if (!meta || !this.store.isNomi(conversationId) || this.store.isManaged(conversationId)) return;
    this.store.updateMeta(conversationId, {
      deliveredSteers: payload?.items.length ? payload : undefined,
      updatedAt: meta.updatedAt,
    });
  }

  ensureConversationId(): string {
    return this.store.nomiTarget();
  }

  async listConversations(): Promise<Array<Omit<ChatSession, 'messages'>>> {
    return this.store.list();
  }

  async newConversation(
    name?: string,
    opts?: {
      backend?: ConversationBackend;
      tabId?: string;
      projectId?: string | null;
      notReuse?: string | readonly string[];
    },
  ): Promise<string> {
    // 新的 Nomi 对话没给项目时沿用当前 Nomi 对话的项目（defaultNomiProject）
    // 这个项目已经有还没说话的空对话：切过去（挪到最上面），不再新建一个
    if ((opts?.backend ?? 'nomi') === 'nomi' && !opts?.tabId) {
      // notReuse：界面上有消息 / 正在准备或生成回复的会话（含后台的；这一轮还没落盘，看起来是空的）
      const empty = this.store.findEmptyNomi(
        opts?.projectId === undefined
          ? this.store.defaultNomiProject()
          : (opts.projectId ?? undefined),
        opts?.notReuse,
      );
      if (empty) {
        if (!this.store.isManaged(empty.id)) {
          this.store.updateMeta(empty.id, {});
        }
        this.store.switchTo(empty.id);
        return empty.id;
      }
    }
    return this.store.create({
      name,
      backend: opts?.backend,
      tabId: opts?.tabId,
      ...(opts?.projectId !== undefined ? { projectId: opts.projectId } : {}),
    }).id;
  }

  async switchConversation(id: string): Promise<void> {
    // 切换后预先加载消息：之后的 getChatHistory 直接命中缓存
    await this.store.open(id);
  }

  async updateConversation(
    id: string,
    patch: Partial<
      Pick<ChatSession, 'name' | 'backend' | 'tabId' | 'cliSessionId' | 'updatedAt' | 'projectId'>
    >,
  ) {
    return this.store.updateMeta(id, patch);
  }

  async forkConversation(
    id: string,
    opts?: {
      backend?: ConversationBackend;
      tabId?: string;
      name?: string;
      projectId?: string;
      messages?: ChatMessage[];
    },
  ) {
    // 源会话的消息要先加载（没传 messages 时复制它的全部消息）
    if (!opts?.messages) await this.store.loadMessages(id);
    return this.store.fork(id, opts);
  }

  async deleteConversation(id: string): Promise<void> {
    this.store.delete(id);
  }

  conversationStore() {
    return this.store;
  }

  async getConfig(): Promise<ChatConfig> {
    const local = readStorage<ChatConfig>(LOCAL_CONFIG_KEY);
    if (local) return withDefaults(local);
    try {
      const profile = await this.userProfile.get();
      const chatCfg = (profile as { chat?: Partial<ChatConfig> } | undefined)?.chat;
      if (chatCfg) return withDefaults(chatCfg);
    } catch {
      /* ignore */
    }
    return withDefaults({});
  }

  async updateConfig(config: Partial<ChatConfig>): Promise<void> {
    const current = await this.getConfig();
    const merged = { ...current, ...config };
    writeStorage(LOCAL_CONFIG_KEY, merged);
    try {
      await this.userProfile.set({
        patch: { chat: merged } as unknown as Record<string, unknown>,
        source: 'user',
      });
    } catch {
      /* profile may not accept `chat` field yet — 本地缓存已保存，允许失败 */
    }
  }
}

export class MockIPCClient implements IPCClient {
  private history: ChatMessage[] = [
    { id: '1', role: 'user', content: t('ui.chat-settings.hello'), timestamp: Date.now() - 60000 },
    {
      id: '2',
      role: 'assistant',
      content: t('ui.chat-settings.hello-how-can-i-help-you'),
      timestamp: Date.now() - 50000,
    },
  ];
  private config: ChatConfig = { ...DEFAULT_CONFIG };

  async sendMessage(message: string, history?: ChatMessage[]): Promise<string> {
    log.info('[Mock] Send message:', message, 'history:', history?.length ?? 0);
    await new Promise((r) => setTimeout(r, 500));
    return t('ui.chat-settings.mock-reply', message);
  }

  async sendStreamMessage(message: string, onChunk?: (chunk: string) => void): Promise<void> {
    const chunks = [
      t('ui.chat-settings.mock'),
      t('ui.chat-settings.streaming'),
      t('ui.chat-settings.reply'),
      t('ui.chat-settings.content'),
    ];
    for (const c of chunks) {
      await new Promise((r) => setTimeout(r, 200));
      onChunk?.(c + ' ');
    }
  }

  async getChatHistory(): Promise<ChatMessage[]> {
    return [...this.history];
  }

  async clearChatHistory(): Promise<void> {
    this.history = [];
  }

  async saveMessage(message: ChatMessage): Promise<void> {
    this.history.push(message);
  }

  async listConversations(): Promise<Array<Omit<ChatSession, 'messages'>>> {
    return [
      {
        id: 'mock',
        name: t('ui.chat-settings.mock-conversation'),
        createdAt: 0,
        updatedAt: 0,
        backend: 'nomi',
      },
    ];
  }

  async newConversation(): Promise<string> {
    this.history = [];
    return 'mock';
  }

  async switchConversation(): Promise<void> {
    /* mock 只有一个会话 */
  }

  async getConfig(): Promise<ChatConfig> {
    return { ...this.config };
  }

  async updateConfig(config: Partial<ChatConfig>): Promise<void> {
    this.config = { ...this.config, ...config };
  }
}

export const createIPCClient = (client?: ClientAIClient): IPCClient => {
  if (client) return new SdkIPCClient(client);
  if (hasTransport()) return new SdkIPCClient();
  log.warn('契约传输未就绪，使用 Mock 客户端（开发/测试模式）');
  return new MockIPCClient();
};
