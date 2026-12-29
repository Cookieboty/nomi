/**
 * Bot 顶栏头像（BoopFace）的情绪状态与消息表意推导工具。
 *
 * - `deriveBotAvatarMood` 负责实时持续状态（休眠、审批、思考、工具调用、流式输出、输入中、空闲）；
 * - `inferBotMessageExpression` 负责单条最新消息/运行结果落地时的一次性表情语义。
 */
import type { BoopFaceAction } from 'boopface';

export type BotAvatarMood =
  'idle' | 'typing' | 'thinking' | 'tool' | 'speaking' | 'approval' | 'sleeping';

export interface BotAvatarExpression {
  action: BoopFaceAction;
  /** 唯一标识某条消息/运行状态，避免重复播放同一表情 */
  key: string;
}

export interface BotAvatarMoodInput {
  enabled: boolean;
  hasApproval: boolean;
  isSending: boolean;
  isRunning: boolean;
  hasLiveText: boolean;
  hasActiveTool: boolean;
  hasDraft: boolean;
}

export type BotMessageStatus =
  'completed' | 'failed' | 'timed_out' | 'cancelled' | 'waiting_approval' | 'running' | 'queued';

export interface BotMessageExpressionInput {
  botId: string;
  itemId: string;
  status: string;
  userText?: string;
  replyText?: string;
  triggerOnly?: boolean;
}

const REFUSE_RE =
  /拒绝|无权|权限不足|没有权限|禁止|被拦截|不允许|受限|refus|denied|forbidden|unauthorized|blocked|permission|not allowed/i;

const GRATITUDE_USER_RE =
  /谢谢|感谢|多谢|辛苦|太棒|真棒|真厉害|厉害了|爱你|喜欢你|笔芯|thanks|thank you|appreciate|awesome|great job|love you|❤|❤️|🙏/i;

const POLITE_REPLY_RE =
  /不客气|不用谢|荣幸|随时|乐意|很高兴能帮到|you'?re welcome|happy to help|glad to help|my pleasure/i;

const APOLOGY_RE =
  /抱歉|对不起|不好意思|很遗憾|可惜|无法完成|暂时不能|没法|sorry|apologiz|unfortunately|can'?t help/i;

const WARNING_RE =
  /警告|注意风险|危险|高危|谨慎|切勿|风险较高|安全隐患|warning|caution|danger|risky|be careful|⚠️/i;

const GREETING_RE =
  /^(你好|您好|嗨|哈喽|早上好|下午好|晚上好|早安|晚安|hi\b|hello\b|hey\b|good morning|good afternoon|good evening)/i;

const PONDER_TAIL_RE =
  /(要不要|是否|需要我|选择|选项|方案|哪种|哪一个|可以告诉我|请告诉我|would you like|which option|should i|do you want)/i;

const INSPECT_RE =
  /审阅|审查|分析|评估|建议|修改|问题在于|优化|优先级|重构|review|analy[sz]|audit|suggest|recommend|refactor|issue/i;

const DONE_RE =
  /已完成|已修复|搞定|已处理|已生成|已创建|已更新|全部通过|✅|🎉|\bdone\b|\bfixed\b|\bcompleted\b|\ball set\b/i;

export interface BotTraceLike {
  type: string;
  id?: string;
  status?: string;
}

export interface BotRunLike {
  id: string;
  status: string;
  triggerPayload?: unknown;
}

export interface BotChatAvatarParams {
  botId: string;
  enabled: boolean;
  runs: readonly BotRunLike[];
  liveStreams: Record<string, { text?: string; trace?: readonly BotTraceLike[] } | undefined>;
  detailsByRunId: Record<string, { checkpoints: readonly unknown[] } | undefined>;
  isSending: boolean;
  hasDraft: boolean;
  latest: BotMessageExpressionInput | null;
}

export function hasActiveToolTrace(trace: readonly BotTraceLike[] | undefined): boolean {
  if (!trace?.length) return false;
  const closed = new Set<string>();
  for (const ev of trace) {
    if (ev.type === 'tool' && ev.status !== 'start' && ev.id) closed.add(ev.id);
  }
  return trace.some(
    (ev) => ev.type === 'tool' && ev.status === 'start' && (!ev.id || !closed.has(ev.id)),
  );
}

export function deriveBotChatAvatarState(params: BotChatAvatarParams): {
  mood: BotAvatarMood;
  expression: BotAvatarExpression | null;
} {
  const activeRuns = params.runs.filter((r) => r.status === 'running' || r.status === 'queued');
  const hasApproval = params.runs.some((r) => r.status === 'waiting_approval');
  const hasLiveText = activeRuns.some((r) => Boolean(params.liveStreams[r.id]?.text?.trim()));
  const hasActiveTool = activeRuns.some((r) => {
    if (hasActiveToolTrace(params.liveStreams[r.id]?.trace)) return true;
    return (params.detailsByRunId[r.id]?.checkpoints.length ?? 0) > 1;
  });
  const mood = deriveBotAvatarMood({
    enabled: params.enabled,
    hasApproval,
    isSending: params.isSending,
    isRunning: activeRuns.length > 0,
    hasLiveText,
    hasActiveTool,
    hasDraft: params.hasDraft,
  });
  const expression = inferBotMessageExpression(params.latest);
  return { mood, expression };
}

export interface BotDetailLike {
  checkpoints: readonly { nodeId: string; output?: unknown }[];
}

export interface BotNodeLike {
  id: string;
  type: string;
}

export function isTriggerOnlyDetail(
  detail: BotDetailLike | undefined,
  nodes: readonly BotNodeLike[],
  isRawTriggerOutput: (output: unknown) => boolean,
): boolean {
  return Boolean(
    detail?.checkpoints.length &&
    detail.checkpoints.every(
      (cp) =>
        cp.nodeId === 'n_trigger' ||
        isRawTriggerOutput(cp.output) ||
        nodes.find((n) => n.id === cp.nodeId)?.type === 'trigger',
    ),
  );
}

export function deriveTimelineAvatarState<
  TRun extends BotRunLike,
  TDetail extends BotDetailLike,
>(params: {
  botId: string;
  enabled: boolean;
  runs: readonly TRun[];
  last: { turn?: { id: string; message: string; reply: string }; run?: TRun } | undefined;
  liveStreams: Record<string, { text?: string; trace?: readonly BotTraceLike[] } | undefined>;
  detailsByRunId: Record<string, TDetail | undefined>;
  nodes: readonly BotNodeLike[];
  isSending: boolean;
  hasDraft: boolean;
  extractReply: (run: TRun, detail?: TDetail) => string;
  extractTrigger: (payload: unknown) => string;
  isRawTriggerOutput: (output: unknown) => boolean;
}): { mood: BotAvatarMood; expression: BotAvatarExpression | null } {
  const { last, detailsByRunId, botId } = params;
  const latest: BotMessageExpressionInput | null = !last
    ? null
    : last.turn
      ? {
          botId,
          itemId: last.turn.id,
          status: 'completed',
          userText: last.turn.message,
          replyText: last.turn.reply,
        }
      : last.run
        ? (() => {
            const detail = detailsByRunId[last.run.id];
            const replyText = params.extractReply(last.run, detail);
            return {
              botId,
              itemId: last.run.id,
              status: last.run.status,
              userText: params.extractTrigger(last.run.triggerPayload),
              replyText,
              triggerOnly:
                !replyText && isTriggerOnlyDetail(detail, params.nodes, params.isRawTriggerOutput),
            };
          })()
        : null;
  return deriveBotChatAvatarState({
    botId,
    enabled: params.enabled,
    runs: params.runs,
    liveStreams: params.liveStreams,
    detailsByRunId,
    isSending: params.isSending,
    hasDraft: params.hasDraft,
    latest,
  });
}

export function deriveBotAvatarMood(input: BotAvatarMoodInput): BotAvatarMood {
  if (!input.enabled) return 'sleeping';
  if (input.hasApproval) return 'approval';
  if (input.isSending || input.isRunning) {
    if (input.hasLiveText) return 'speaking';
    if (input.hasActiveTool) return 'tool';
    return 'thinking';
  }
  if (input.hasDraft) return 'typing';
  return 'idle';
}

export function inferBotMessageExpression(
  latest: BotMessageExpressionInput | null,
): BotAvatarExpression | null {
  if (!latest) return null;
  const { botId, itemId, status, triggerOnly } = latest;
  const userText = (latest.userText ?? '').trim();
  const replyText = (latest.replyText ?? '').trim();

  if (status === 'running' || status === 'queued' || status === 'waiting_approval') {
    return null;
  }

  let action: BoopFaceAction;
  if (status === 'cancelled') {
    action = 'shake';
  } else if (status === 'failed' || status === 'timed_out') {
    action = REFUSE_RE.test(replyText) ? 'refuse' : 'failure';
  } else if (triggerOnly) {
    action = 'dizzy';
  } else if (GRATITUDE_USER_RE.test(userText) || GRATITUDE_USER_RE.test(replyText)) {
    action = POLITE_REPLY_RE.test(replyText) ? 'bow' : 'love';
  } else if (APOLOGY_RE.test(replyText.slice(0, 120))) {
    action = 'puppy-eyes';
  } else if (WARNING_RE.test(replyText)) {
    action = 'wary';
  } else if (replyText.length > 0 && replyText.length < 120 && GREETING_RE.test(replyText)) {
    action = 'wink';
  } else {
    const tail = replyText.slice(-180);
    if (/[?？]/.test(tail) && PONDER_TAIL_RE.test(tail)) {
      action = 'ponder';
    } else if (INSPECT_RE.test(replyText)) {
      action = 'inspect';
    } else if (DONE_RE.test(replyText)) {
      action = 'bounce';
    } else {
      action = 'success';
    }
  }

  return {
    action,
    key: `${botId}:${itemId}:${status}`,
  };
}

export interface SidebarRunStreamState {
  botId: string;
  hasText: boolean;
  openToolIds: ReadonlySet<string>;
  anonToolActive: boolean;
}

export interface RawSidebarStreamEvent {
  runId?: string;
  botId?: string;
  kind?: string;
  text?: string;
  event?: Record<string, unknown>;
  trace?: readonly Record<string, unknown>[];
}

export interface SidebarTerminalRun {
  runId: string;
  status: string;
  error?: string;
  at: number;
}

export function reduceSidebarRunStream(
  prev: SidebarRunStreamState | undefined,
  ev: RawSidebarStreamEvent,
): SidebarRunStreamState | null {
  if (!ev.runId || !ev.botId) return prev ?? null;
  if (ev.kind === 'reset') {
    return {
      botId: ev.botId,
      hasText: false,
      openToolIds: new Set<string>(),
      anonToolActive: false,
    };
  }
  const base: SidebarRunStreamState = prev ?? {
    botId: ev.botId,
    hasText: false,
    openToolIds: new Set<string>(),
    anonToolActive: false,
  };
  if (ev.kind === 'delta') {
    if (typeof ev.text === 'string' && ev.text.trim().length > 0 && !base.hasText) {
      return { ...base, hasText: true };
    }
    return base;
  }
  if (ev.kind === 'trace') {
    const events: Record<string, unknown>[] = [];
    if (Array.isArray(ev.trace)) events.push(...ev.trace);
    if (ev.event && typeof ev.event === 'object') events.push(ev.event);
    let nextIds: Set<string> | null = null;
    let nextAnon = base.anonToolActive;
    for (const raw of events) {
      if (!raw || raw.type !== 'tool') continue;
      const status = raw.status;
      const id = typeof raw.id === 'string' && raw.id.length > 0 ? raw.id : '';
      if (status === 'start') {
        if (id) {
          if (!(nextIds ?? base.openToolIds).has(id)) {
            if (!nextIds) nextIds = new Set(base.openToolIds);
            nextIds.add(id);
          }
        } else {
          nextAnon = true;
        }
      } else if (status === 'done' || status === 'error') {
        if (id) {
          if ((nextIds ?? base.openToolIds).has(id)) {
            if (!nextIds) nextIds = new Set(base.openToolIds);
            nextIds.delete(id);
          }
        } else {
          nextAnon = false;
        }
      }
    }
    if (!nextIds && nextAnon === base.anonToolActive) return base;
    return {
      ...base,
      openToolIds: nextIds ?? base.openToolIds,
      anonToolActive: nextAnon,
    };
  }
  return base;
}

export function deriveSidebarBotAvatarState(params: {
  botId: string;
  enabled: boolean;
  pendingCount: number;
  running: boolean;
  hasLiveText?: boolean;
  hasActiveTool?: boolean;
  preview?: string;
  terminal?: SidebarTerminalRun;
  chatMemory?: { expression: BotAvatarExpression | null; at: number };
  activeHeader?: { mood?: BotAvatarMood; expression?: BotAvatarExpression | null } | null;
}): { mood: BotAvatarMood; expression: BotAvatarExpression | null } {
  const mood: BotAvatarMood =
    params.activeHeader?.mood ??
    deriveBotAvatarMood({
      enabled: params.enabled,
      hasApproval: params.pendingCount > 0,
      isSending: false,
      isRunning: params.running,
      hasLiveText: Boolean(params.hasLiveText),
      hasActiveTool: Boolean(params.hasActiveTool),
      hasDraft: false,
    });

  let expression: BotAvatarExpression | null = null;
  if (params.activeHeader?.expression) {
    expression = params.activeHeader.expression;
  } else if (
    params.chatMemory?.expression &&
    (!params.terminal || params.chatMemory.at >= params.terminal.at)
  ) {
    expression = params.chatMemory.expression;
  } else if (params.terminal) {
    expression = inferBotMessageExpression({
      botId: params.botId,
      itemId: params.terminal.runId,
      status: params.terminal.status,
      replyText: params.terminal.error || params.preview,
    });
  } else if (!params.running && params.pendingCount <= 0 && params.preview?.trim()) {
    const trimmed = params.preview.trim();
    expression = inferBotMessageExpression({
      botId: params.botId,
      itemId: `preview:${trimmed}`,
      status: 'completed',
      replyText: trimmed,
    });
  }

  return { mood, expression };
}
