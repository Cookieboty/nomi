import { Icon, t } from '@nomi-ai/ui';
import { IconFolder as Folder, IconQuote as Quote, IconX as X } from '@tabler/icons-react';
import React, { useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react';

import { useResourceContext } from '../../contexts/ResourceContext';
import { isImeComposing, moveTextareaToLineBoundary } from '../../utils/keyboard';

import styles from './ComposerReferenceLinks.module.css';
import { useAutoHeight } from './useAutoHeight';
import { useComposing } from './useComposing';
import type {
  DraftInsertCursor,
  ParsedComposerReference,
  useReferenceDraft,
} from './useReferenceDraft';
import { useUncontrolledValue } from './useUncontrolledValue';

export interface ComposerReferenceLinksProps {
  draft: ReturnType<typeof useReferenceDraft>;
  disabled?: boolean;
  busy?: boolean;
  queue?: { onFlush?: () => void; pending?: number };
  onSend?: (mode?: 'steer' | 'queue') => void | Promise<void>;
  /** 粘贴：先给附件（文件优先），没文件再给纯文本；返回 true = 已处理，调用方 preventDefault */
  onPaste?: (payload: { files: File[]; text: string }) => boolean;
  segmentRefs?: React.MutableRefObject<Map<number, HTMLTextAreaElement>>;
  onSegmentCursor?: (cursor: DraftInsertCursor) => void;
}

interface StreamSegmentInputProps {
  segmentIndex: number;
  value: string;
  placeholder?: string;
  disabled?: boolean;
  busy?: boolean;
  queue?: { onFlush?: () => void; pending?: number };
  onChange: (next: string) => void;
  onSend?: (mode?: 'steer' | 'queue') => void | Promise<void>;
  /** 粘贴：先给附件（文件优先），没文件再给纯文本；返回 true = 已处理，调用方 preventDefault */
  onPaste?: (payload: { files: File[]; text: string }) => boolean;
  segmentRefs?: React.MutableRefObject<Map<number, HTMLTextAreaElement>>;
  onSegmentCursor?: (cursor: DraftInsertCursor) => void;
  onFocusChange?: (focused: boolean) => void;
  testId: string;
  ariaLabel: string;
}

const SEGMENT_MIN_HEIGHT_PX = 22;
const SEGMENT_MAX_HEIGHT_PX = 120;

const StreamSegmentInput: React.FC<StreamSegmentInputProps> = ({
  segmentIndex,
  value,
  placeholder,
  disabled = false,
  busy: _busy = false,
  queue: _queue,
  onChange,
  onSend,
  onPaste,
  segmentRefs,
  onSegmentCursor,
  onFocusChange,
  testId,
  ariaLabel,
}) => {
  const ref = useRef<HTMLTextAreaElement>(null);
  const newlineCaret = useRef<number | null>(null);

  const reportCursor = (el: HTMLTextAreaElement) => {
    onSegmentCursor?.({
      segmentIndex,
      start: el.selectionStart ?? el.value.length,
      end: el.selectionEnd ?? el.value.length,
    });
  };

  const {
    composingRef,
    clearComposing,
    markComposing,
    onCompositionStart,
    onCompositionEnd,
    isCompositionEvent,
    isComposing,
  } = useComposing(ref, (el) => {
    onChange(el.value);
    reportCursor(el);
  });

  useUncontrolledValue(ref, value, isComposing, clearComposing);
  useAutoHeight(ref, value, SEGMENT_MIN_HEIGHT_PX, SEGMENT_MAX_HEIGHT_PX);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || newlineCaret.current === null) return;
    const caret = newlineCaret.current;
    newlineCaret.current = null;
    el.setSelectionRange(caret, caret);
    reportCursor(el);
  });

  useLayoutEffect(() => {
    const map = segmentRefs?.current;
    const el = ref.current;
    if (!map || !el) return;
    map.set(segmentIndex, el);
    return () => {
      if (map.get(segmentIndex) === el) map.delete(segmentIndex);
    };
  }, [segmentRefs, segmentIndex]);

  const handleKeyDown = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (composingRef.current || isImeComposing(e.nativeEvent)) return;

    if (e.key === 'Enter' && e.altKey) {
      e.preventDefault();
      const el = e.currentTarget;
      const start = el.selectionStart;
      const end = el.selectionEnd;
      newlineCaret.current = start + 1;
      onChange(`${el.value.slice(0, start)}\n${el.value.slice(end)}`);
      return;
    }

    if (e.key === 'Enter' && e.shiftKey) return;

    if ((e.key === 'Home' || e.key === 'End') && !e.altKey) {
      e.preventDefault();
      moveTextareaToLineBoundary(e.currentTarget, e.key, e.shiftKey, e.ctrlKey || e.metaKey);
      reportCursor(e.currentTarget);
      return;
    }

    if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') {
      e.preventDefault();
      void onSend?.('queue');
      return;
    }

    // Esc 不打断这一轮（见 keyboardHandlers）：停下并马上发只在 PendingDock 的显式按钮上。

    if (e.key === 'Enter' && !e.shiftKey) {
      e.preventDefault();
      void onSend?.();
    }
  };

  return (
    <textarea
      ref={ref}
      className={styles.commentInput}
      defaultValue={value}
      disabled={disabled}
      placeholder={placeholder}
      aria-label={ariaLabel}
      data-testid={testId}
      data-segment-index={segmentIndex}
      rows={1}
      onChange={(e) => {
        if (isCompositionEvent(e.nativeEvent as InputEvent)) {
          if (!composingRef.current) markComposing(e.target);
          return;
        }
        clearComposing(e.target);
        onChange(e.target.value);
        reportCursor(e.target);
      }}
      onKeyDown={handleKeyDown}
      onSelect={(e) => reportCursor(e.currentTarget)}
      onFocus={(e) => {
        onFocusChange?.(true);
        reportCursor(e.currentTarget);
      }}
      onKeyUp={(e) => reportCursor(e.currentTarget)}
      onClick={(e) => reportCursor(e.currentTarget)}
      onCompositionStart={onCompositionStart}
      onCompositionEnd={onCompositionEnd}
      onBlur={(e) => {
        clearComposing(e.currentTarget);
        onFocusChange?.(false);
      }}
      onPaste={(e) => {
        const files = Array.from(e.clipboardData.files);
        const text = e.clipboardData.getData('text/plain');
        if (onPaste?.({ files, text })) e.preventDefault();
      }}
    />
  );
};

function ReferencePill({
  reference,
  disabled,
  onOpen,
  onRemove,
}: {
  reference: ParsedComposerReference;
  disabled?: boolean;
  onOpen: (href: string) => void;
  onRemove: (id: string) => void;
}) {
  const directory = !reference.quote && reference.href.endsWith('/');
  return (
    <span className={styles.reference} data-directory={directory || undefined}>
      {reference.quote ? (
        <span
          className={styles.quote}
          data-testid="composer-quote-chip"
          title={
            reference.quote.source
              ? `${reference.quote.source}\n${reference.quote.text}`
              : reference.quote.text
          }
        >
          <Icon icon={Quote} size={12} />
          <span className={styles.quoteLabel}>{reference.label}</span>
        </span>
      ) : (
        <a
          href={reference.href}
          onClick={(event) => {
            event.preventDefault();
            onOpen(reference.href);
          }}
        >
          {directory && <Icon icon={Folder} size={16} />}
          <span>{reference.label}</span>
        </a>
      )}
      <button
        type="button"
        disabled={disabled}
        aria-label={t('ui.session-workspace.preview-remove-reference', reference.label)}
        onClick={() => onRemove(reference.id)}
      >
        <Icon icon={X} size={12} />
      </button>
    </span>
  );
}

export function ComposerReferenceLinks({
  draft,
  disabled = false,
  busy = false,
  queue,
  onSend,
  onPaste,
  segmentRefs,
  onSegmentCursor,
}: ComposerReferenceLinksProps) {
  const context = useResourceContext();
  const [editingHead, setEditingHead] = useState(false);

  if (!draft.references.length) return null;

  const openHref = (href: string) => context?.open(href, context.scope);

  // 仅包含文件链接且前面/中间没有任何文字段时保持紧凑行内胶囊排布
  const inlineOnly =
    draft.references.every((ref) => !ref.quote) && draft.segments.slice(0, -1).every((seg) => !seg);

  if (inlineOnly) {
    return (
      <div className={styles.references} data-composer-references data-layout="inline">
        {draft.references.map((reference) => (
          <ReferencePill
            key={reference.id}
            reference={reference}
            disabled={disabled}
            onOpen={openHref}
            onRemove={draft.remove}
          />
        ))}
      </div>
    );
  }

  const headText = draft.segments[0] ?? '';
  const showHeadInput = headText.length > 0 || editingHead;
  const commentPlaceholder = t('ui.session-workspace.composer-quote-comment-placeholder');

  return (
    <div
      className={`${styles.references} ${styles.stream}`}
      data-composer-references
      data-layout="stream"
    >
      {showHeadInput && (
        <div className={styles.commentWrap}>
          <StreamSegmentInput
            segmentIndex={0}
            value={headText}
            placeholder={commentPlaceholder}
            disabled={disabled}
            busy={busy}
            queue={queue}
            onChange={(next) => draft.setSegmentText(0, next)}
            onSend={onSend}
            onPaste={onPaste}
            segmentRefs={segmentRefs}
            onSegmentCursor={onSegmentCursor}
            onFocusChange={setEditingHead}
            testId="composer-segment-input-0"
            ariaLabel={commentPlaceholder}
          />
        </div>
      )}
      {draft.references.map((reference, idx) => {
        const isLastRef = idx === draft.references.length - 1;
        const nextSegment = draft.segments[idx + 1] ?? '';
        const showComment = !isLastRef && (Boolean(reference.quote) || nextSegment.length > 0);
        return (
          <div className={styles.block} key={reference.id} data-reference-block={idx}>
            <div className={styles.referenceRow}>
              <ReferencePill
                reference={reference}
                disabled={disabled}
                onOpen={openHref}
                onRemove={draft.remove}
              />
            </div>
            {showComment && (
              <div className={styles.commentWrap}>
                <StreamSegmentInput
                  segmentIndex={idx + 1}
                  value={nextSegment}
                  placeholder={commentPlaceholder}
                  disabled={disabled}
                  busy={busy}
                  queue={queue}
                  onChange={(next) => draft.setSegmentText(idx + 1, next)}
                  onSend={onSend}
                  onPaste={onPaste}
                  segmentRefs={segmentRefs}
                  onSegmentCursor={onSegmentCursor}
                  testId="composer-quote-comment"
                  ariaLabel={`${reference.label} — ${commentPlaceholder}`}
                />
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
