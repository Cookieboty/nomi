/** 会话里的消息：用户气泡、助手消息（时间线 + 正文 + 元信息）、错误卡片、消息操作 */
import { Icon, t, Tooltip, useLocale } from '@nomi-ai/ui';
import {
  IconCheck as Check,
  IconAlertCircle as CircleAlert,
  IconCopy as Copy,
  IconLibraryPlus,
  IconArrowsVertical as FoldVertical,
  IconHistory as HistoryIcon,
  IconStack2 as Layers,
  IconXboxX as OctagonX,
  IconPencil as Pencil,
  IconRefresh as RefreshCw,
} from '@tabler/icons-react';
import type { TablerIcon as IconGlyph } from '@tabler/icons-react';
import React, { memo, useContext, useEffect, useMemo, useRef, useState } from 'react';

import { useLibrary } from '../../contexts/ArtifactLibrary';
import {
  DISPLAY_SETTLED_TRACE_EVENTS,
  slimTraceForDisplay,
} from '../../services/conversationStore/displayBounds';
import {
  appendDeliveryTargetInstruction,
  deliveryTargetLabelKey,
  stripDeliveryTargetInstruction,
} from '../../services/deliveryTarget';
import { joinFileAttachments, splitFileAttachments } from '../../services/fileAttachments';
import { refLabel, useGatewayState } from '../../services/nomiModel';
import type { ConvMessage, ConvRecalledMemory } from '../../types/conversation';
import { hasFixedThoughtSummary } from '../../utils/cliCaps';
import {
  layoutBody,
  planBody,
  planLength,
  sliceBody,
  type BodySegment,
} from '../../utils/convSegments';
import { formatClock, formatFullTime, turnSummary } from '../../utils/convTime';
import { ENDPOINT_NAME, type EndpointKey } from '../../utils/endpointBadge';
import { isImeComposing } from '../../utils/keyboard';
import {
  countActiveLiveSteps,
  minimalCopyText,
  splitMinimalTurnSections,
} from '../../utils/minimalTurn';
import { extractStudioQuoteRefs } from '../../utils/studioQuoteRef';
import {
  entriesFromLegacyTools,
  hasRunning,
  reduceTraceCached,
  settleTrace,
} from '../../utils/toolTrace';
import { FileChipRow } from '../FileAttachment';
import { PluginSlotHost } from '../PluginSlots';

import { AssistantIdentity } from './AssistantHeader';
import { ForkFromMessageContext } from './forkContext';
import { ForkRight } from './forkIcon';
import styles from './index.module.css';
import { Markdown } from './Markdown';
import { MemoryStepRow } from './MemoryStepRow';
import { MessageResourceBoundary } from './MessageResourceBoundary';
import { MinimalSteps, type MinimalLiveStatus } from './MinimalSteps';
import { StudioQuoteThumbs } from './StudioQuoteThumbs';
import {
  FixedThoughtContext,
  GeneratedImageBlock,
  GeneratedVideoBlock,
  ToolTimeline,
} from './ToolTimeline';
import { useTranscriptViewMode } from './transcriptViewContext';
import { UserMessageLinks } from './UserMessageLinks';

export interface ConvSlots {
  /** 正文之前（记忆标签 / 图片等来源特有内容） */
  before?: (m: ConvMessage) => React.ReactNode;
  /** 替换默认正文渲染（如知识库引用）；返回 null / undefined 则用默认 */
  body?: (m: ConvMessage) => React.ReactNode;
  /** 正文之后（来源列表等） */
  after?: (m: ConvMessage) => React.ReactNode;
  /** 错误卡片里额外的操作按钮（如「信任此文件夹」）；retry 只在这一轮可以重试时提供 */
  errorActions?: (m: ConvMessage, ctx: { retry?: () => void }) => React.ReactNode;
  /** 助手消息操作栏里额外的按钮（工作台的「执行轨迹」） */
  actions?: (m: ConvMessage, ctx?: { prompt?: string }) => React.ReactNode;
}

export const ActionButton: React.FC<{
  icon: IconGlyph;
  label: string;
  onClick: () => void;
  testId: string;
}> = ({ icon, label, onClick, testId }) => (
  <Tooltip content={label} placement="top-end">
    <button
      type="button"
      className={styles.action}
      onClick={onClick}
      aria-label={label}
      data-testid={testId}
    >
      <Icon icon={icon} size={13} />
    </button>
  </Tooltip>
);

/** 复制：成功后图标短暂变成对勾 */
const CopyAction: React.FC<{ text: string }> = ({ text }) => {
  const [done, setDone] = useState(false);
  const timer = useRef(0);
  useEffect(() => () => window.clearTimeout(timer.current), []);
  return (
    <ActionButton
      icon={done ? Check : Copy}
      label={done ? t('ui.usage-tools.copied') : t('ui.knowledge-local.copy')}
      testId="msg-copy"
      onClick={() => {
        void navigator.clipboard
          ?.writeText(text)
          .then(() => {
            setDone(true);
            window.clearTimeout(timer.current);
            timer.current = window.setTimeout(() => setDone(false), 1500);
          })
          .catch(() => undefined);
      }}
    />
  );
};

/** 一轮的耗时 / token / 费用摘要（有数据才显示） */
export const TurnSummary: React.FC<{ message: ConvMessage }> = ({ message }) => {
  const s = turnSummary(message) ?? {};
  const redacted = message.usage?.redacted ?? 0;
  if (!s.duration && !s.tokens && !s.cost && !redacted) return null;
  const hid = redacted ? t('ui.usage-tools.hid-n-keys', redacted) : '';
  const title = [
    s.duration && t('ui.usage-tools.took', s.duration),
    s.tokens,
    s.cost && t('ui.usage-tools.cost-named', s.cost),
    redacted && t('ui.usage-tools.outbound-protection-hid-n-keys-in-this-turn', redacted),
  ]
    .filter(Boolean)
    .join(' · ');
  return (
    <span className={styles.summary} data-testid="conv-turn-summary" title={title}>
      {s.duration && <span data-part="duration">{t('ui.usage-tools.took', s.duration)}</span>}
      {s.tokens && <span data-part="tokens">{s.tokens}</span>}
      {s.cost && <span data-part="cost">{s.cost}</span>}
      {hid && (
        <span
          data-part="redacted"
          data-testid="conv-redacted"
          title={t('ui.usage-tools.outbound-protection-hid-n-keys-in-this-turn', redacted)}
        >
          {hid}
        </span>
      )}
    </span>
  );
};

/** 错误卡片：失败原因 + 重试 */
export const ErrorCard: React.FC<{
  message: string;
  onRetry?: () => void;
  /** 排在「重试」前面的额外操作 */
  extra?: React.ReactNode;
}> = ({ message, onRetry, extra }) => (
  <div className={styles.errorCard} role="alert" data-testid="conv-error-card">
    <div className={styles.errorHead}>
      <Icon icon={CircleAlert} size={15} />
      <span className={styles.errorTitle}>{t('ui.usage-tools.this-turn-didn-t-finish')}</span>
    </div>
    <pre className={styles.errorText}>{message}</pre>
    <div className={styles.errorActions}>
      {extra}
      {onRetry && (
        <button
          type="button"
          className={styles.errorBtn}
          onClick={onRetry}
          data-testid="conv-error-retry"
        >
          <Icon icon={RefreshCw} size={13} />
          {t('ui.mascot-theme.retry')}
        </button>
      )}
      <CopyAction text={message} />
    </div>
  </div>
);

function renderMinimalRawSegments(
  segs: readonly BodySegment[],
  keyPrefix: string,
  isLiveSection: boolean,
  streaming?: boolean,
) {
  let lastText = -1;
  segs.forEach((s, j) => {
    if (s.type === 'text') lastText = j;
  });
  return segs.map((seg, j) =>
    seg.type === 'text' ? (
      <div key={`${keyPrefix}-t-${j}`} className={styles.segment} data-testid="conv-segment">
        <Markdown
          text={seg.text}
          settled={!isLiveSection || !streaming || j !== lastText}
          streaming={isLiveSection && !!streaming && j === lastText}
        />
      </div>
    ) : (
      <ToolTimeline key={`${keyPrefix}-a-${j}`} items={seg.items} rawOrder />
    ),
  );
}

/** 助手正文：文字段和工具按发生位置穿插，而不是把工具全部堆在最上面 */
export const AssistantBody: React.FC<{
  text: string;
  trace?: ConvMessage['trace'];
  legacyTools?: string[];
  breaks?: readonly number[];
  live?: boolean;
  streaming?: boolean;
  endedAt?: number;
  durationMs?: number;
  thinking?: boolean;
  liveStatus?: MinimalLiveStatus;
  minimalStateKey?: string;
  backend?: string;
  identity?: { backend: EndpointKey; label?: string };
  memories?: ReadonlyArray<ConvRecalledMemory>;
  extra?: React.ReactNode;
}> = ({
  text,
  trace,
  legacyTools,
  breaks,
  live,
  streaming,
  endedAt,
  durationMs,
  thinking,
  liveStatus,
  minimalStateKey,
  backend,
  identity,
  memories,
  extra,
}) => {
  const memoryStep = memories?.length ? 1 : 0;
  const transcriptView = useTranscriptViewMode();
  const fixedThought = hasFixedThoughtSummary(backend);
  const entries = useMemo(() => {
    // 已结束的一轮：旧消息里悬空的工具调用按已停止显示（不再一直转圈）
    // 已结束消息截断轨迹事件数与大字段，避免长会话里每条助手消息都重算巨型时间线
    const displayTrace = live
      ? slimTraceForDisplay(trace)
      : slimTraceForDisplay(trace, undefined, DISPLAY_SETTLED_TRACE_EVENTS);
    const all = displayTrace?.length
      ? reduceTraceCached(
          live ? displayTrace : settleTrace(displayTrace, t('ui.chat-settings.stopped')),
        )
      : legacyTools?.length
        ? entriesFromLegacyTools(legacyTools)
        : [];
    // 精简模式下思考不单独显示：由时间线收进活动摘要（utils/timelineShape.ts），这里不过滤
    return all;
  }, [trace, legacyTools, live]);
  // 时间线只随轨迹重建；流式文字帧只重新切文字，各组 items 保持同一引用
  const layout = useMemo(() => layoutBody(entries), [entries]);
  const len = planLength(layout, text.length, breaks);
  const plan = useMemo(
    () =>
      planBody(layout, len, !!live, endedAt, breaks, {
        // Verbose 与 Minimal：展开列表里每次工具调用单独成行，不再二次合并成组
        groupTools: transcriptView !== 'verbose' && transcriptView !== 'minimal',
      }),
    [layout, len, live, endedAt, breaks, transcriptView],
  );
  const segments = useMemo(() => sliceBody(text, plan), [text, plan]);
  const minimalSections = useMemo(() => {
    if (transcriptView !== 'minimal') return null;
    return splitMinimalTurnSections(
      segments,
      live
        ? {
            live: true,
            thinking,
            startedAt: liveStatus?.startedAt,
            fixedThoughtSummary: fixedThought,
            extraInitialSteps: memoryStep,
          }
        : { durationMs, fixedThoughtSummary: fixedThought, extraInitialSteps: memoryStep },
    );
  }, [
    transcriptView,
    segments,
    live,
    thinking,
    liveStatus?.startedAt,
    durationMs,
    fixedThought,
    memoryStep,
  ]);

  if (transcriptView === 'minimal' && minimalSections) {
    const activeLiveSteps = live ? countActiveLiveSteps(entries, thinking, memoryStep) : 0;
    const hasInterject = minimalSections.length > 1;
    const hasAnyMinimalSteps = live
      ? hasInterject || activeLiveSteps > 0
      : hasInterject
        ? minimalSections.some((s) => s.split.stepCount > 0)
        : minimalSections[0]!.split.stepCount > 0;
    if (hasAnyMinimalSteps) {
      let identityUsed = false;
      return (
        <FixedThoughtContext.Provider value={fixedThought}>
          {minimalSections.map((sec, idx) => {
            const secKey = minimalStateKey
              ? idx === 0
                ? minimalStateKey
                : `${minimalStateKey}:s${idx}`
              : undefined;
            const fragKey = sec.interject ? `ij-${sec.interject.id}-${idx}` : `sec-${idx}`;
            const showSteps = sec.live ? activeLiveSteps > 0 : sec.split.stepCount > 0;
            const sectionIdentity = identity && showSteps && !identityUsed ? identity : undefined;
            if (sectionIdentity) identityUsed = true;
            const fallbackIdentity =
              identity && idx === 0 && !showSteps && !identityUsed ? identity : undefined;
            if (fallbackIdentity) identityUsed = true;
            return (
              <React.Fragment key={fragKey}>
                {fallbackIdentity && (
                  <AssistantIdentity
                    backend={fallbackIdentity.backend}
                    label={fallbackIdentity.label}
                  />
                )}
                {sec.interject && <ToolTimeline items={[sec.interject]} rawOrder />}
                {showSteps ? (
                  <>
                    <MinimalSteps
                      segments={sec.split.collapsed}
                      stepCount={sec.live ? activeLiveSteps : sec.split.stepCount}
                      workedMs={sec.live ? undefined : sec.split.workedMs}
                      liveStatus={sec.live ? liveStatus : undefined}
                      focusTitle={sec.focusTitle}
                      stateKey={secKey}
                      identity={sectionIdentity}
                      memories={idx === 0 ? memories : undefined}
                    />
                    {sec.split.passthrough.length > 0 && (
                      <ToolTimeline items={sec.split.passthrough} rawOrder />
                    )}
                    {sec.split.generatedImages.map((c) =>
                      c.name === 'video_generate' ? (
                        <GeneratedVideoBlock key={c.id} call={c} />
                      ) : (
                        <GeneratedImageBlock key={c.id} call={c} />
                      ),
                    )}
                    {sec.split.summaryText && (
                      <div className={styles.segment} data-testid="conv-segment">
                        <Markdown
                          text={sec.split.summaryText}
                          settled={!sec.live || !streaming}
                          streaming={sec.live && !!streaming}
                        />
                      </div>
                    )}
                  </>
                ) : (
                  renderMinimalRawSegments(sec.rawSegments, fragKey, sec.live, streaming)
                )}
              </React.Fragment>
            );
          })}
          {extra}
        </FixedThoughtContext.Provider>
      );
    }
  }

  if (!segments.length && !extra && !identity && !memories?.length) return null;
  let lastText = -1;
  let runningAt = -1;
  segments.forEach((s, i) => {
    if (s.type === 'text') lastText = i;
    else if (hasRunning(s.items)) runningAt = i;
  });
  return (
    <FixedThoughtContext.Provider value={fixedThought}>
      {identity && <AssistantIdentity backend={identity.backend} label={identity.label} />}
      {memories && memories.length > 0 && <MemoryStepRow memories={memories} />}
      {segments.map((seg, i) =>
        seg.type === 'text' ? (
          <div key={`t-${i}`} className={styles.segment} data-testid="conv-segment">
            <Markdown
              text={seg.text}
              settled={!streaming || i !== lastText}
              streaming={!!streaming && i === lastText}
            />
          </div>
        ) : (
          <React.Fragment key={`a-${i}`}>
            <ToolTimeline items={seg.items} />
            {extra && i === runningAt ? extra : null}
          </React.Fragment>
        ),
      )}
      {extra && runningAt < 0 ? extra : null}
    </FixedThoughtContext.Provider>
  );
};

export const UserMessage = memo(function UserMessage({
  message,
  timeLabel,
  canEdit,
  onEdit,
  onRestoreCheckpoint,
  slots,
}: {
  message: ConvMessage;
  timeLabel?: string;
  canEdit: boolean;
  onEdit?: (id: string, text: string) => void;
  onRestoreCheckpoint?: (id: string) => void;
  slots?: ConvSlots;
}) {
  // 语言切换时重渲染：memo 挡住了根组件的更新，这里自己订阅（#140）
  useLocale();
  // 文件附件块从正文里拆出来画成卡片；编辑只改文字，重发时附件与交付目标原样带上
  const {
    text: bodyText,
    files,
    deliveryTarget,
  } = useMemo(() => {
    const withoutImages = message.text.replace(
      /\n*\[Original image attachments — use view_image with attachment_id: [^\]]*\]/g,
      '',
    );
    const stripped = stripDeliveryTargetInstruction(withoutImages);
    const split = splitFileAttachments(stripped.text);
    return { ...split, deliveryTarget: stripped.target };
  }, [message.text]);
  const studioQuoteRefs = useMemo(() => extractStudioQuoteRefs(bodyText), [bodyText]);
  const [editing, setEditing] = useState(false);
  const [draft, setDraft] = useState(bodyText);
  const full = formatFullTime(message.at);
  const submit = () => {
    const text = draft.trim();
    if (!text) return;
    setEditing(false);
    const next = appendDeliveryTargetInstruction(joinFileAttachments(text, files), deliveryTarget);
    onEdit?.(message.id, next);
  };
  return (
    <div
      className={styles.user}
      data-testid="msg-user"
      data-nomi-part="message-user"
      data-message-id={message.id}
    >
      {timeLabel && (
        <time className={styles.time} dateTime={new Date(message.at).toISOString()} title={full}>
          {timeLabel}
        </time>
      )}
      {editing ? (
        <>
          {slots?.before?.(message)}
          {files.length > 0 && <FileChipRow files={files} />}
          <div className={styles.editBox}>
            <textarea
              className={styles.editArea}
              value={draft}
              autoFocus
              rows={Math.min(8, Math.max(2, draft.split('\n').length))}
              aria-label={t('ui.usage-tools.edit-message')}
              data-testid="msg-edit-input"
              onChange={(e) => setDraft(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Escape') setEditing(false);
                else if (
                  e.key === 'Enter' &&
                  (e.ctrlKey || e.metaKey) &&
                  !isImeComposing(e.nativeEvent)
                ) {
                  e.preventDefault();
                  submit();
                }
              }}
            />
            <div className={styles.editActions}>
              <button type="button" className={styles.errorBtn} onClick={() => setEditing(false)}>
                {t('ui.foundation.cancel')}
              </button>
              <button
                type="button"
                className={`${styles.errorBtn} ${styles.primaryBtn}`}
                onClick={submit}
                disabled={!draft.trim()}
                data-testid="msg-edit-send"
              >
                {t('ui.usage-tools.resend')}
              </button>
            </div>
          </div>
        </>
      ) : (
        <>
          {slots?.before?.(message)}
          {files.length > 0 && <FileChipRow files={files} />}
          {studioQuoteRefs.length > 0 && <StudioQuoteThumbs refs={studioQuoteRefs} />}
          {deliveryTarget && (
            <span className={styles.permSource} data-testid={`msg-delivery-${deliveryTarget}`}>
              {t(deliveryTargetLabelKey(deliveryTarget))}
            </span>
          )}
          {bodyText && (
            <div className={styles.userBubble} data-nomi-part="user-bubble" title={full}>
              <UserMessageLinks text={bodyText} />
            </div>
          )}
          <div className={`${styles.actions} ${styles.actionsRight}`} role="toolbar">
            <span className={styles.fullTime}>{full}</span>
            <CopyAction text={bodyText} />
            {canEdit && onRestoreCheckpoint && (
              <ActionButton
                icon={HistoryIcon}
                label={t('ui.usage-tools.restore-checkpoint')}
                testId="msg-checkpoint-restore"
                onClick={() => onRestoreCheckpoint(message.id)}
              />
            )}
            {canEdit && onEdit && (
              <ActionButton
                icon={Pencil}
                label={t('ui.foundation.edit')}
                testId="msg-edit"
                onClick={() => {
                  setDraft(bodyText);
                  setEditing(true);
                }}
              />
            )}
          </div>
        </>
      )}
    </div>
  );
});

/** Nomi 对话的上下文压缩：一条分隔线，展开看摘要（压缩中 / 失败时显示状态） */
export const CompactionNote = memo(function CompactionNote({ message }: { message: ConvMessage }) {
  useLocale();
  const state = message.error ? 'failed' : message.text ? 'done' : 'running';
  return (
    <div className={styles.compaction} data-testid="compaction-note" data-state={state}>
      {state === 'done' ? (
        <details>
          <summary className={styles.compactionLine}>
            <Icon icon={FoldVertical} size={13} />
            {t('ui.chat-settings.earlier-messages-were-compacted-into-a-summary')}
          </summary>
          <Markdown className={styles.compactionBody} text={message.text} settled />
        </details>
      ) : (
        <div className={styles.compactionLine} role="status">
          <Icon icon={state === 'failed' ? CircleAlert : FoldVertical} size={13} />
          {state === 'failed'
            ? t('ui.chat-settings.couldn-t-compact-earlier-messages', message.error ?? '')
            : t('ui.chat-settings.compacting-earlier-messages')}
        </div>
      )}
    </div>
  );
});

export const AssistantMessage = memo(function AssistantMessage({
  artifactSession,
  message,
  userPrompt,
  timeLabel,
  canRetry,
  onRetry,
  slots,
  minimalStateKey,
}: {
  message: ConvMessage;
  userPrompt?: string;
  timeLabel?: string;
  canRetry: boolean;
  onRetry?: (id: string) => void;
  slots?: ConvSlots;
  minimalStateKey?: string;
  artifactSession?: string;
}) {
  // 语言切换时重渲染：memo 挡住了根组件的更新，这里自己订阅（#140）
  useLocale();
  const full = formatFullTime(message.at);
  const backend: EndpointKey = !message.label
    ? 'nomi'
    : ((Object.keys(ENDPOINT_NAME) as EndpointKey[]).find(
        (key) => ENDPOINT_NAME[key] === message.label,
      ) ?? 'other');
  const body = slots?.body?.(message);
  const library = useLibrary();
  const retry = canRetry && onRetry ? () => onRetry(message.id) : undefined;
  const forkFrom = useContext(ForkFromMessageContext);
  const transcriptView = useTranscriptViewMode();
  const copyText = useMemo(() => {
    const raw = message.text || message.error || '';
    if (transcriptView !== 'minimal' || body || !message.text) return raw;
    const capped = slimTraceForDisplay(message.trace, undefined, DISPLAY_SETTLED_TRACE_EVENTS);
    const entries = capped?.length
      ? reduceTraceCached(settleTrace(capped, t('ui.chat-settings.stopped')))
      : message.legacyTools?.length
        ? entriesFromLegacyTools(message.legacyTools)
        : [];
    return minimalCopyText(message.text, entries, message.textBreaks) || raw;
  }, [
    transcriptView,
    body,
    message.text,
    message.error,
    message.trace,
    message.legacyTools,
    message.textBreaks,
  ]);
  if (message.interrupted && !message.text && !message.trace?.length && !message.error) {
    return (
      <MessageResourceBoundary id={message.id} origin={message.origin}>
        <div
          className={styles.assistant}
          data-testid="msg-assistant"
          data-nomi-part="message-assistant"
          data-message-id={message.id}
        >
          <div className={styles.interrupted} data-testid="interrupted-note">
            {t('ui.chat-settings.reply-interrupted-by-restart')}
          </div>
        </div>
      </MessageResourceBoundary>
    );
  }
  return (
    <MessageResourceBoundary id={message.id} origin={message.origin}>
      <div
        className={styles.assistant}
        data-testid="msg-assistant"
        data-nomi-part="message-assistant"
        data-message-id={message.id}
      >
        {message.origin === 'background' && (
          <div className={styles.stopped} data-testid="background-followup-note">
            <Icon icon={Layers} size={13} />
            {t('ui.chat-settings.follow-up-after-a-background-task-finished')}
          </div>
        )}
        {slots?.before?.(message)}
        <AssistantBody
          text={body ? '' : message.text}
          trace={message.trace}
          legacyTools={message.legacyTools}
          breaks={body ? undefined : message.textBreaks}
          endedAt={message.at}
          durationMs={message.durationMs ?? message.usage?.durationMs}
          minimalStateKey={minimalStateKey ?? `msg:${message.id}`}
          backend={backend}
          identity={{ backend, label: message.label }}
          memories={message.memories}
        />
        {body}
        {message.error && (
          <ErrorCard
            message={message.error}
            onRetry={retry}
            extra={slots?.errorActions?.(message, { retry })}
          />
        )}
        {message.stopped && (
          <div className={styles.stopped} data-testid="stopped-note">
            <Icon icon={OctagonX} size={13} />
            {t('ui.usage-tools.generation-stopped')}
          </div>
        )}
        {slots?.after?.(message)}
        <div
          className={`${styles.meta} ${styles.metaHover}`}
          data-testid="conv-assistant-meta"
          data-no-selection-toolbar=""
        >
          {message.model && (
            <ModelTag model={message.model} responseModel={message.responseModel} />
          )}
          {timeLabel ? (
            <time dateTime={new Date(message.at).toISOString()} title={full}>
              {timeLabel}
            </time>
          ) : message.at > 0 ? (
            <span title={full} data-testid="conv-msg-clock">
              {formatClock(message.at)}
            </span>
          ) : null}
          <TurnSummary message={message} />
          <span className={styles.spacer} />
          <div className={styles.actions} role="toolbar">
            <CopyAction text={copyText} />
            {artifactSession &&
              library &&
              !message.error &&
              !message.interrupted &&
              copyText.trim() && (
                <ActionButton
                  icon={IconLibraryPlus}
                  label={t(
                    library.enabled ? 'ui.media.artifact-save' : 'ui.media.artifact-save-market',
                  )}
                  testId="message-save-artifact"
                  onClick={() =>
                    void library.save({
                      sessionId: artifactSession,
                      messageId: message.id,
                      markdown: copyText,
                    })
                  }
                />
              )}
            {retry && !message.error && (
              <ActionButton
                icon={RefreshCw}
                label={t('ui.usage-tools.regenerate')}
                testId="msg-retry"
                onClick={retry}
              />
            )}
            {forkFrom && (
              <ActionButton
                icon={ForkRight}
                label={t('ui.cli-monitor.fork-from-here')}
                testId="msg-fork"
                onClick={() => forkFrom(message.id)}
              />
            )}
            {slots?.actions?.(message, userPrompt ? { prompt: userPrompt } : undefined)}
            <PluginSlotHost slot="conversation.messageAction" variant="compact" />
          </div>
        </div>
      </div>
    </MessageResourceBoundary>
  );
});

/**
 * 消息用的模型：网关的 `供应商/模型` 显示成「供应商名 · 模型」（与 Nomi 的模型名同一个 refLabel）；
 * 别的（官方模型名、Nomi 记下的显示名）原样显示。上游返回了另一个模型时，在后面加上
 * 「→ 实际名称」，悬停说明里保留原始字符串。
 */
const ModelTag: React.FC<{ model: string; responseModel?: string }> = ({
  model,
  responseModel,
}) => {
  const gateway = useGatewayState();
  const label = refLabel(gateway, model);
  const actual = responseModel?.trim();
  return (
    <span
      className={styles.model}
      data-testid="conv-msg-model"
      aria-label={
        actual
          ? t('ui.cli-monitor.model-returned', label, actual)
          : t('ui.cli-monitor.model', label)
      }
    >
      <span className={styles.modelName}>{label}</span>
      {actual && (
        <Tooltip
          placement="top"
          content={t('ui.cli-monitor.provider-returned-a-different-model', actual)}
        >
          <span className={styles.actualModel} data-testid="conv-msg-actual-model">
            → {actual}
          </span>
        </Tooltip>
      )}
    </span>
  );
};
