import type { KeyboardEvent } from 'react';

import { splitRecalledMessage } from '../../services/fileAttachments';
import type { AgentOption } from '../../slash/agentComplete';
import type { AtPathOption } from '../../slash/atPathComplete';
import type { ModelArgOption, SlashCommand } from '../../slash/types';
import { isImeComposing, moveTextareaToLineBoundary } from '../../utils/keyboard';
import { CYCLE_PERMISSION_EVENT, type CyclePermissionDetail } from '../../utils/permissionModes';

/** 找回上一条提问时要读的字段（消息里的图片附件也一起还给输入框） */
export interface RecallableChatMessage {
  role: string;
  content: string;
  images?: ReadonlyArray<{
    thumb: string;
    width: number;
    height: number;
    source?: string;
    url?: string;
  }>;
}

interface KeyboardHandlerContext {
  /** Legacy test/caller compatibility. New callers use event-time DOM state. */
  composingRef?: React.RefObject<boolean>;
  isComposing?: () => boolean;
  agentOpen: boolean;
  agentOptions: AgentOption[];
  agentIdx: number;
  agentQuery: string | null;
  setAgentIdx: (idx: number | ((prev: number) => number)) => void;
  setAgentClosed: (msg: string) => void;
  pickAgent: (o: AgentOption) => void;
  modelOpen: boolean;
  modelOptions: ModelArgOption[];
  modelIdx: number;
  modelQuery: string | null;
  setModelIdx: (idx: number | ((prev: number) => number)) => void;
  setModelClosed: (msg: string) => void;
  pickModelArg: (o: ModelArgOption) => void;
  slashOpen: boolean;
  slashFlat: Array<{ command: SlashCommand }>;
  slashIdx: number;
  setSlashIdx: (idx: number | ((prev: number) => number)) => void;
  setSlashClosed?: (msg: string) => void;
  pickCommand: (c: SlashCommand, mode: 'run' | 'complete') => void;
  setMessage: (msg: string) => void;
  newlineCaret?: React.MutableRefObject<number | null>;
  setNewlineCaret?: (value: number) => void;
  atOpen: boolean;
  atOptions: AtPathOption[];
  atIdx: number;
  setAtIdx: (idx: number | ((prev: number) => number)) => void;
  setAtClosed: (msg: string) => void;
  pickAtPath: (o: AtPathOption) => void;
  message: string;
  hasReferences?: boolean;
  busy: boolean;
  handleSend: (mode?: 'steer' | 'queue') => void | Promise<void>;
  /** 按键时再读最新的消息（渲染期的快照可能还没有刚发出的那条） */
  getChatMessages: () => ReadonlyArray<RecallableChatMessage>;
  /** ↑ 找回上一条用户提问：由输入框把正文与附件拆开（附件回到附件列表，正文不含内部标记） */
  recallLastMessage?: (message: RecallableChatMessage) => void;
  ghostCompletion?: { fullText: string } | null;
  acceptGhostCompletion?: () => void;
  dismissGhostCompletion?: () => void;
}

export function createKeyDownHandler(ctx: KeyboardHandlerContext) {
  return (e: KeyboardEvent<HTMLTextAreaElement>) => {
    const currentTarget = e.currentTarget;
    if (
      ctx.isComposing?.() ||
      ctx.composingRef?.current ||
      currentTarget?.dataset.composing === '1' ||
      isImeComposing(e.nativeEvent)
    )
      return;

    // Alt+Enter: 换行
    if (e.key === 'Enter' && e.altKey) {
      e.preventDefault();
      const el = e.currentTarget;
      const start = el.selectionStart;
      const end = el.selectionEnd;
      if (ctx.setNewlineCaret) ctx.setNewlineCaret(start + 1);
      else if (ctx.newlineCaret) ctx.newlineCaret.current = start + 1;
      else el.dataset.newlineCaret = String(start + 1);
      ctx.setMessage(`${el.value.slice(0, start)}\n${el.value.slice(end)}`);
      return;
    }

    // Shift+Enter: 原生换行
    if (e.key === 'Enter' && e.shiftKey) return;

    // Home/End: 行边界
    if ((e.key === 'Home' || e.key === 'End') && !e.altKey) {
      e.preventDefault();
      moveTextareaToLineBoundary(e.currentTarget, e.key, e.shiftKey, e.ctrlKey || e.metaKey);
      return;
    }

    // Agent 补全
    if (ctx.agentOpen) {
      const n = ctx.agentOptions.length;
      if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && n) {
        e.preventDefault();
        const d = e.key === 'ArrowDown' ? 1 : -1;
        ctx.setAgentIdx((i) => (i + d + n) % n);
        return;
      }
      const o = ctx.agentOptions[Math.min(ctx.agentIdx, n - 1)];
      const typed = (ctx.agentQuery ?? '').toLowerCase();
      const exact = !!typed && ctx.agentOptions.some((x) => x.id === typed);
      if ((e.key === 'Enter' && !e.shiftKey && !exact) || (e.key === 'Tab' && !e.shiftKey)) {
        if (o?.installed) {
          e.preventDefault();
          ctx.pickAgent(o);
          return;
        }
        if (e.key === 'Tab') {
          e.preventDefault();
          return;
        }
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        ctx.setAgentClosed(ctx.message);
        return;
      }
    }

    // Model 补全
    if (ctx.modelOpen) {
      const n = ctx.modelOptions.length;
      if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && n) {
        e.preventDefault();
        const d = e.key === 'ArrowDown' ? 1 : -1;
        ctx.setModelIdx((i) => (i + d + n) % n);
        return;
      }
      const o = ctx.modelOptions[Math.min(ctx.modelIdx, n - 1)];
      const typed = (ctx.modelQuery ?? '').toLowerCase();
      const exact = !!typed && ctx.modelOptions.some((x) => x.value.toLowerCase() === typed);
      if (o && ((e.key === 'Enter' && !e.shiftKey && !exact) || (e.key === 'Tab' && !e.shiftKey))) {
        e.preventDefault();
        ctx.pickModelArg(o);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        ctx.setModelClosed(ctx.message);
        return;
      }
    }

    // 斜杠命令补全
    if (ctx.slashOpen) {
      const n = ctx.slashFlat.length;
      if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && n) {
        e.preventDefault();
        const d = e.key === 'ArrowDown' ? 1 : -1;
        ctx.setSlashIdx((i) => (i + d + n) % n);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        const c = ctx.slashFlat[Math.min(ctx.slashIdx, n - 1)]?.command;
        if (c) ctx.pickCommand(c, e.key === 'Tab' ? 'complete' : 'run');
        else if (e.key === 'Enter') void ctx.handleSend();
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        if (ctx.setSlashClosed) ctx.setSlashClosed(ctx.message);
        else ctx.setMessage('');
        return;
      }
    }

    // @ 路径补全
    if (ctx.atOpen) {
      const n = ctx.atOptions.length;
      if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && n) {
        e.preventDefault();
        const d = e.key === 'ArrowDown' ? 1 : -1;
        ctx.setAtIdx((i) => (i + d + n) % n);
        return;
      }
      const o = n ? ctx.atOptions[Math.min(ctx.atIdx, n - 1)] : undefined;
      if (o && ((e.key === 'Enter' && !e.shiftKey) || (e.key === 'Tab' && !e.shiftKey))) {
        e.preventDefault();
        ctx.pickAtPath(o);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        ctx.setAtClosed(ctx.message);
        return;
      }
    }

    // CLI 基于之前任务的灰字续聊补全（Tab 接受 / Esc 收起）
    if (
      e.key === 'Tab' &&
      !e.shiftKey &&
      !e.altKey &&
      !e.ctrlKey &&
      !e.metaKey &&
      e.currentTarget.value === ctx.message &&
      e.currentTarget.selectionStart === ctx.message.length &&
      ctx.ghostCompletion &&
      ctx.acceptGhostCompletion
    ) {
      e.preventDefault();
      ctx.acceptGhostCompletion();
      return;
    }
    if (
      e.key === 'Escape' &&
      !ctx.agentOpen &&
      !ctx.modelOpen &&
      !ctx.slashOpen &&
      !ctx.atOpen &&
      ctx.ghostCompletion &&
      ctx.dismissGhostCompletion
    ) {
      e.preventDefault();
      ctx.dismissGhostCompletion();
      return;
    }

    // Shift+Tab: 切换权限模式
    if (e.key === 'Tab' && e.shiftKey && !e.altKey && !e.ctrlKey && !e.metaKey) {
      const detail: CyclePermissionDetail = { handled: false };
      window.dispatchEvent(new CustomEvent(CYCLE_PERMISSION_EVENT, { detail }));
      if (detail.handled) e.preventDefault();
      return;
    }

    // ↑ 空输入框找回上一条
    if (e.key === 'ArrowUp' && !ctx.message && !ctx.hasReferences) {
      const last = [...ctx.getChatMessages()].reverse().find((m) => m.role === 'user');
      if (last) {
        e.preventDefault();
        // 附件（<attached-file> 块 / 原图说明）拆出来还给输入框的附件列表：正文里不能出现内部标记，
        // 重发时原图说明按实际附件（可能是换过图的新编号）重新生成（#571）
        if (ctx.recallLastMessage) {
          ctx.recallLastMessage(last);
        } else {
          ctx.setMessage(splitRecalledMessage(last.content).text);
        }
      }
      return;
    }

    // Ctrl/⌘+Enter 发送
    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
      e.preventDefault();
      void ctx.handleSend('queue');
      return;
    }

    // Esc 不再「停止并立即发送」：焦点在输入框、待发列表非空时单按 Esc 打断长任务代价太大，
    // 也容易和「Esc 退焦点 / 关浮层」冲突。停下并马上发只在 PendingDock 的显式按钮上。

    // Enter 发送
    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      ctx.handleSend();
      return;
    }
  };
}
