/**
 * Nomi 对话的 state / action / reducer（从 AiChatContext 拆出）。
 * 这里只有纯数据与纯函数，不依赖 React 渲染。
 */
import type { ClientAIClient } from '@nomi-ai/ai-sdk-client';

import {
  boundDisplayMessages,
  DISPLAY_SESSION_LIMIT,
  slimChatMessageForDisplay,
  slimChatMessagesForDisplay,
} from '../services/conversationStore/displayBounds';
import { createIPCClient } from '../services/IPCClient';
import type { ChatConfig, ChatMessage } from '../types/chat';
import type { IPCClient } from '../types/ipc';

/** 这一轮结束时的结果：只有 `'done'` 在侧栏显示绿色完成点，失败与手动停止不显示绿点 */
export type ConvoOutcome = 'done' | 'error' | 'stopped';

export interface AiChatState {
  messages: ChatMessage[];
  config: ChatConfig;
  /** 有任意会话在回复（桌面角色的思考姿势、侧栏主标签状态用）；当前会话看 selectBusyHere */
  isLoading: boolean;
  /** 有任意会话在流式生成（可中止）；当前会话看 selectStreamingHere */
  streaming: boolean;
  /** 正在回复的会话（发起这一轮的会话 id；没有会话 id 的旧实现记为 ''）：不同会话可以同时回复 */
  busyConvos: string[];
  /** 正在流式生成、可以停止的会话 */
  streamingConvos: string[];
  /**
   * 后台跑完一轮、还没进去看过的会话（侧栏未读圆点；仅限 outcome === 'done'）。
   * 正处于查看中的会话完成不打点，切走后也不显示完成提示。
   */
  doneConvos: string[];
  /**
   * 手动「标记为未读」的会话（侧栏右键 /「更多」菜单）。行上一律显示未读（标题加粗 + 行尾角标），
   * 点进会话或「标记为已读」时清除；同时落盘在元信息 `unreadAt` 上（services/unreadMarks）。
   */
  unreadConvos: string[];
  /** 最近一轮结束但尚未查看的会话结果（done / error / stopped），点进会话或开始新轮时清除 */
  convoOutcomes?: Record<string, ConvoOutcome>;
  error?: string;
  ipcClient: IPCClient;
  /** messages 当前展示的是哪个会话 */
  viewConvoId?: string;
  /**
   * 本会话展示列表因进行中边界裁掉过更早消息（与 hasEarlier 一起驱动「加载更早」）。
   * 换会话 / 重新 loadChatHistory 时清掉。
   */
  displayTruncated?: boolean;
  /** 内核窗口之上是否还有更早历史（响应式同步给界面，避免 render 阶段读 ref） */
  hasEarlier?: boolean;
}

export type AiChatAction =
  /** convoId：这批消息属于哪个会话（切换会话时带上；不带则沿用当前展示的会话） */
  | { type: 'SET_MESSAGES'; payload: ChatMessage[]; convoId?: string; hasEarlier?: boolean }
  | {
      type: 'ADD_MESSAGE';
      payload: ChatMessage;
      /** 插到这条之前（压缩卡片要盖在刚发的新消息上方） */ beforeId?: string;
    }
  | { type: 'UPDATE_MESSAGE'; payload: { id: string; content: string } }
  /** 按 id 覆盖，不存在则追加（流式期间切走又切回来时，补回这一轮的消息） */
  | { type: 'UPSERT_MESSAGES'; payload: ChatMessage[] }
  | { type: 'SET_STREAMING'; payload: boolean; convoId?: string }
  | { type: 'SET_CONFIG'; payload: ChatConfig }
  /** convoId：这次忙碌属于哪个会话（切走后别的会话不显示「回复中」）；结束时附带 outcome；viewing=true 表示用户正看着该会话完成；handoff=true 表示本轮已转入后台任务 */
  | {
      type: 'SET_LOADING';
      payload: boolean;
      convoId?: string;
      outcome?: ConvoOutcome;
      viewing?: boolean;
      handoff?: boolean;
    }
  /** 后台任务 / 委派完成后标记来源会话结果（不覆盖正在前台生成的会话） */
  | {
      type: 'MARK_CONVO_OUTCOME';
      convoId: string;
      outcome: 'done' | 'error';
      viewing?: boolean;
    }
  | { type: 'SET_ERROR'; payload: string | undefined }
  | { type: 'SET_IPC_CLIENT'; payload: IPCClient }
  /** 进过这个会话了：行首的「已完成 / 失败 / 已停止」状态点去摸 */
  | { type: 'CLEAR_DONE'; convoId: string }
  /** 手动标记未读 / 已读（内存；落盘由 services/unreadMarks 负责） */
  | { type: 'SET_UNREAD'; convoId: string; unread: boolean }
  /** 从元信息补回未读（启动 / 别处标过）：done = 刚跑完一轮（带完成点），manual = 手动标未读 */
  | { type: 'HYDRATE_UNREAD'; entries: ReadonlyArray<{ id: string; kind: 'done' | 'manual' }> }
  | { type: 'CLEAR_MESSAGES'; convoId?: string };

export const errorMessage = (error: unknown): string =>
  error instanceof Error ? error.message : String(error);

/**
 * 首屏状态。有外层 <AIProvider> 的 client 时直接绑定它：不再另建一个自带 ClientAIClient 的
 * IPCClient（那会在同一窗口多开一个契约会话，见 contract 的 maxSessionsPerSender）。
 */
export const buildInitialState = (client?: ClientAIClient): AiChatState => ({
  messages: [],
  config: {
    theme: 'light',
    language: 'zh-CN',
    fontSize: 14,
    autoSave: true,
    maxHistoryLength: 1000,
  },
  isLoading: false,
  streaming: false,
  busyConvos: [],
  streamingConvos: [],
  doneConvos: [],
  unreadConvos: [],
  convoOutcomes: {},
  ipcClient: createIPCClient(client),
});

/** Every field of `patch` is already identical on `cur`. */
function sameFields(cur: ChatMessage, patch: ChatMessage): boolean {
  for (const k of Object.keys(patch) as Array<keyof ChatMessage>)
    if (cur[k] !== patch[k]) return false;
  return true;
}

/** 会话 → 回复中列表的键：没有会话 id 的旧实现记为 '' */
export const convoKey = (convoId: string | undefined): string => convoId ?? '';

function toggleKey(list: string[] | undefined, convoId: string | undefined, on: boolean): string[] {
  const k = convoKey(convoId);
  list ??= [];
  if (on) return list.includes(k) ? list : [...list, k];
  return list.includes(k) ? list.filter((x) => x !== k) : list;
}

/** 标记「刚完成」：同一个会话只留一个标记（重复跑完不叠加） */
function markDone(list: string[] | undefined, convoId: string): string[] {
  const k = convoKey(convoId);
  list ??= [];
  return list.includes(k) ? list : [...list, k];
}

function setOutcome(
  map: Record<string, ConvoOutcome> | undefined,
  convoId: string | undefined,
  outcome: ConvoOutcome | undefined,
): Record<string, ConvoOutcome> | undefined {
  if (!convoId) return map;
  const k = convoKey(convoId);
  if (!k) return map;
  const cur = map ?? {};
  if (outcome === undefined) {
    if (!(k in cur)) return map;
    const next = { ...cur };
    delete next[k];
    return next;
  }
  if (cur[k] === outcome) return map;
  return { ...cur, [k]: outcome };
}

/** 某个会话是否在回复（'' 表示旧实现没有会话 id，视为当前会话） */
export function busyIn(
  s: Pick<AiChatState, 'busyConvos' | 'isLoading'>,
  convoId: string | undefined,
): boolean {
  if (!s.busyConvos) return s.isLoading;
  return s.busyConvos.includes('') || s.busyConvos.includes(convoKey(convoId));
}

export function aiChatReducer(state: AiChatState, action: AiChatAction): AiChatState {
  switch (action.type) {
    case 'SET_MESSAGES': {
      const done = state.doneConvos ?? [];
      const seen =
        action.convoId && done.includes(action.convoId)
          ? done.filter((id) => id !== action.convoId)
          : done;
      const outcomes =
        state.convoOutcomes && action.convoId && action.convoId in state.convoOutcomes
          ? setOutcome(state.convoOutcomes, action.convoId, undefined)
          : state.convoOutcomes;
      const manual = state.unreadConvos ?? [];
      const unreadConvos =
        action.convoId && manual.includes(action.convoId)
          ? manual.filter((id) => id !== action.convoId)
          : manual;
      // 切换 / 重载 / 向上翻页：只瘦身，不按会话窗口再裁（否则 load-earlier 刚拼上的更早消息会被立刻丢掉）
      const messages = slimChatMessagesForDisplay(action.payload);
      return {
        ...state,
        messages,
        displayTruncated: undefined,
        hasEarlier: action.hasEarlier ?? false,
        ...('convoId' in action ? { viewConvoId: action.convoId } : {}),
        // 进了这个会话就是看过了（完成点与手动未读一起清）
        doneConvos: seen,
        unreadConvos,
        ...(outcomes ? { convoOutcomes: outcomes } : {}),
      };
    }
    case 'ADD_MESSAGE': {
      // beforeId：插到指定消息之前（发送前压缩时，摘要卡不能排到刚发的新消息下面）
      const at = action.beforeId ? state.messages.findIndex((m) => m.id === action.beforeId) : -1;
      const payload = slimChatMessageForDisplay(action.payload);
      let merged: ChatMessage[];
      if (at < 0) merged = [...state.messages, payload];
      else {
        merged = state.messages.slice();
        merged.splice(at, 0, payload);
      }
      const bounded = boundDisplayMessages(merged);
      return {
        ...state,
        messages: bounded.messages,
        displayTruncated: state.displayTruncated || bounded.dropped > 0 || undefined,
      };
    }
    case 'UPDATE_MESSAGE':
      return {
        ...state,
        messages: state.messages.map((msg) =>
          msg.id === action.payload.id ? { ...msg, content: action.payload.content } : msg,
        ),
      };
    case 'UPSERT_MESSAGES': {
      let messages = state.messages;
      let touched = false;
      for (const raw of action.payload) {
        const m = slimChatMessageForDisplay(raw);
        const i = messages.findIndex((x) => x.id === m.id);
        if (i >= 0 && sameFields(messages[i]!, m)) continue; // unchanged: keep identity (memoized rows)
        touched = true;
        messages =
          i < 0 ? [...messages, m] : messages.map((x, idx) => (idx === i ? { ...x, ...m } : x));
      }
      if (!touched) return state;
      // 流式帧很频繁：未超条数时只瘦身；超了再裁尾部窗口（字节预算在一轮结束时再收）
      if (messages.length <= DISPLAY_SESSION_LIMIT) {
        return { ...state, messages };
      }
      const bounded = boundDisplayMessages(messages);
      return {
        ...state,
        messages: bounded.messages,
        displayTruncated: true,
      };
    }
    case 'SET_STREAMING': {
      const streamingConvos = toggleKey(state.streamingConvos, action.convoId, action.payload);
      return { ...state, streamingConvos, streaming: streamingConvos.length > 0 };
    }
    case 'SET_CONFIG':
      return { ...state, config: action.payload };
    case 'SET_LOADING': {
      const next = toggleKey(state.busyConvos, action.convoId, action.payload);
      if (action.payload) {
        const k = action.convoId ? convoKey(action.convoId) : '';
        const nextDone =
          k && (state.doneConvos ?? []).includes(k)
            ? (state.doneConvos ?? []).filter((id) => id !== k)
            : state.doneConvos;
        const nextOutcomes = setOutcome(state.convoOutcomes, action.convoId, undefined);
        return {
          ...state,
          busyConvos: next,
          isLoading: next.length > 0,
          doneConvos: nextDone,
          ...(nextOutcomes !== undefined ? { convoOutcomes: nextOutcomes } : {}),
          // 一轮总是从当前展示的会话发起：新对话的 id 在发送时才生成（ensureConversationId），
          // 这时 viewConvoId 还没有，认领它，否则首个对话被当成「别的会话在回复」（没有状态行）
          ...(action.convoId && state.viewConvoId === undefined
            ? { viewConvoId: action.convoId }
            : {}),
        };
      }
      if (action.handoff) {
        const k = action.convoId ? convoKey(action.convoId) : '';
        const nextDone =
          k && (state.doneConvos ?? []).includes(k)
            ? (state.doneConvos ?? []).filter((id) => id !== k)
            : state.doneConvos;
        const nextOutcomes = action.convoId
          ? setOutcome(state.convoOutcomes, action.convoId, undefined)
          : state.convoOutcomes;
        const sameView =
          !action.convoId ||
          state.viewConvoId === undefined ||
          action.convoId === state.viewConvoId;
        const bounded = sameView ? boundDisplayMessages(state.messages) : null;
        return {
          ...state,
          busyConvos: next,
          isLoading: next.length > 0,
          doneConvos: nextDone,
          ...(nextOutcomes !== undefined ? { convoOutcomes: nextOutcomes } : {}),
          ...(bounded
            ? {
                messages: bounded.messages,
                displayTruncated: state.displayTruncated || bounded.dropped > 0 || undefined,
              }
            : {}),
        };
      }
      const outcome: ConvoOutcome | undefined = action.convoId
        ? (action.outcome ?? (state.error ? 'error' : 'done'))
        : undefined;
      const showDone = outcome === 'done' && !action.viewing;
      const doneConvos =
        showDone && action.convoId
          ? markDone(state.doneConvos, action.convoId)
          : action.convoId
            ? (state.doneConvos ?? []).filter((id) => id !== convoKey(action.convoId))
            : state.doneConvos;
      const recordedOutcome = outcome === 'done' && action.viewing ? undefined : outcome;
      const nextOutcomes = action.convoId
        ? setOutcome(state.convoOutcomes, action.convoId, recordedOutcome)
        : state.convoOutcomes;
      // 一轮结束：按条数 + 字节预算收一次展示窗口（流式帧里只做条数快路径）
      const sameView =
        !action.convoId || state.viewConvoId === undefined || action.convoId === state.viewConvoId;
      const bounded = sameView ? boundDisplayMessages(state.messages) : null;
      return {
        ...state,
        busyConvos: next,
        isLoading: next.length > 0,
        doneConvos,
        ...(nextOutcomes !== undefined ? { convoOutcomes: nextOutcomes } : {}),
        ...(bounded
          ? {
              messages: bounded.messages,
              displayTruncated: state.displayTruncated || bounded.dropped > 0 || undefined,
            }
          : {}),
      };
    }
    case 'SET_ERROR':
      // 同值不换引用：切换会话时每次都会清一次错误，新 state 会让所有选择器重跑
      if (action.payload === state.error) return state;
      return { ...state, error: action.payload };
    case 'SET_IPC_CLIENT':
      return { ...state, ipcClient: action.payload };
    case 'MARK_CONVO_OUTCOME': {
      const k = convoKey(action.convoId);
      if (!k || busyIn(state, k)) return state;
      if (action.outcome === 'done') {
        const showDone = !action.viewing;
        const doneConvos = showDone
          ? markDone(state.doneConvos, k)
          : (state.doneConvos ?? []).filter((id) => id !== k);
        const curOutcome = state.convoOutcomes?.[k];
        const nextOutcome = showDone
          ? 'done'
          : curOutcome === 'stopped' || curOutcome === 'error'
            ? undefined
            : curOutcome;
        const nextOutcomes = setOutcome(state.convoOutcomes, k, nextOutcome);
        if (doneConvos === state.doneConvos && nextOutcomes === state.convoOutcomes) return state;
        return {
          ...state,
          doneConvos,
          ...(nextOutcomes !== undefined ? { convoOutcomes: nextOutcomes } : {}),
        };
      }
      const doneConvos = (state.doneConvos ?? []).includes(k)
        ? (state.doneConvos ?? []).filter((id) => id !== k)
        : state.doneConvos;
      const nextOutcomes = setOutcome(state.convoOutcomes, k, 'error');
      if (doneConvos === state.doneConvos && nextOutcomes === state.convoOutcomes) return state;
      return {
        ...state,
        doneConvos,
        ...(nextOutcomes !== undefined ? { convoOutcomes: nextOutcomes } : {}),
      };
    }
    case 'CLEAR_DONE': {
      const k = convoKey(action.convoId);
      const done = state.doneConvos ?? [];
      const hasDone = done.includes(k);
      const hasOutcome = Boolean(state.convoOutcomes && k in state.convoOutcomes);
      if (!hasDone && !hasOutcome) return state;
      return {
        ...state,
        doneConvos: hasDone ? done.filter((id) => id !== k) : done,
        ...(hasOutcome ? { convoOutcomes: setOutcome(state.convoOutcomes, k, undefined) } : {}),
      };
    }
    case 'SET_UNREAD': {
      const k = convoKey(action.convoId);
      const cur = state.unreadConvos ?? [];
      const has = cur.includes(k);
      if (has === action.unread) return state;
      return {
        ...state,
        unreadConvos: action.unread ? [...cur, k] : cur.filter((id) => id !== k),
      };
    }
    case 'HYDRATE_UNREAD': {
      if (!action.entries.length) return state;
      let done = state.doneConvos ?? [];
      let manual = state.unreadConvos ?? [];
      let changed = false;
      for (const e of action.entries) {
        if (!e.id) continue;
        if (e.kind === 'done') {
          if (!done.includes(e.id)) {
            done = [...done, e.id];
            changed = true;
          }
        } else if (!manual.includes(e.id)) {
          manual = [...manual, e.id];
          changed = true;
        }
      }
      return changed ? { ...state, doneConvos: done, unreadConvos: manual } : state;
    }
    case 'CLEAR_MESSAGES': {
      const nextOutcomes = state.convoOutcomes
        ? setOutcome(state.convoOutcomes, action.convoId, undefined)
        : undefined;
      return {
        ...state,
        messages: [],
        displayTruncated: undefined,
        hasEarlier: false,
        ...('convoId' in action ? { viewConvoId: action.convoId } : {}),
        doneConvos: action.convoId
          ? (state.doneConvos ?? []).filter((id) => id !== action.convoId)
          : (state.doneConvos ?? []),
        unreadConvos: action.convoId
          ? (state.unreadConvos ?? []).filter((id) => id !== action.convoId)
          : (state.unreadConvos ?? []),
        ...(nextOutcomes ? { convoOutcomes: nextOutcomes } : {}),
      };
    }
    default:
      return state;
  }
}
