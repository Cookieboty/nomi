import { Icon, t } from '@nomi-ai/ui';
import { IconFolder as Folder, IconQuote as Quote, IconX as X } from '@tabler/icons-react';
import React, { useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react';

import { useResourceContext } from '../../contexts/ResourceContext';
import {
  useStudioQuotePreviews,
  type StudioQuotePreviewItem,
} from '../../services/studioQuoteThumbnails';
import { isImeComposing, moveTextareaToLineBoundary } from '../../utils/keyboard';
import { formatStudioQuoteLabel, parseStudioQuoteRef } from '../../utils/studioQuoteRef';
import { ImageLightbox } from '../ImageLightbox/ImageLightbox';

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

const MAX_VISIBLE_THUMBS = 6;

function StudioQuoteChip({
  reference,
  studioRef,
  disabled,
  onRemove,
  onPreviewImage,
}: {
  reference: ParsedComposerReference;
  studioRef: NonNullable<ReturnType<typeof parseStudioQuoteRef>>;
  disabled?: boolean;
  onRemove: (id: string) => void;
  onPreviewImage: (items: StudioQuotePreviewItem[], index: number) => void;
}) {
  const quote = reference.quote!;
  const previews = useStudioQuotePreviews(studioRef);
  const [failedKeys, setFailedKeys] = useState<Set<string>>(() => new Set());
  const visiblePreviews = useMemo(
    () => previews.filter((item) => !failedKeys.has(`${item.id}\0${item.src}`)),
    [previews, failedKeys],
  );
  const markFailed = (item: StudioQuotePreviewItem) => {
    const k = `${item.id}\0${item.src}`;
    setFailedKeys((prev) => {
      if (prev.has(k)) return prev;
      const next = new Set(prev);
      next.add(k);
      return next;
    });
  };
  const fullTooltip = quote.source ? `${quote.source}\n${quote.text}` : quote.text;
  const commentSuffix =
    studioRef.commentCount > 0
      ? ` · ${t('ui.session-workspace.artifacts-comments-count', studioRef.commentCount)}`
      : '';
  const removeBtn = (
    <button
      type="button"
      className={styles.removeBtn}
      disabled={disabled}
      aria-label={t('ui.session-workspace.preview-remove-reference', reference.label)}
      onClick={() => onRemove(reference.id)}
    >
      <Icon icon={X} size={12} />
    </button>
  );

  if (visiblePreviews.length === 1) {
    const img = visiblePreviews[0]!;
    const metaText = `${studioRef.docTitle || studioRef.docId}${commentSuffix}`;
    return (
      <span className={`${styles.reference} ${styles.quoteCardWrap}`}>
        <span
          className={`${styles.quoteCard} ${styles.quoteCardSingle}`}
          data-testid="composer-quote-chip"
          data-has-thumbs="true"
        >
          <button
            type="button"
            className={styles.quoteThumbBtn}
            aria-label={`${t('ui.knowledge-local.view-image')} · ${img.title}`}
            data-testid="composer-quote-thumb"
            onClick={() => onPreviewImage(visiblePreviews, 0)}
          >
            <img
              src={img.src}
              alt={img.title}
              className={styles.quoteThumbImg}
              loading="lazy"
              decoding="async"
              onError={() => markFailed(img)}
            />
          </button>
          <span className={styles.quoteCardInfo}>
            <span className={styles.quoteTitle} title={img.title}>
              {img.title}
            </span>
            <span className={styles.quoteMeta} title={fullTooltip}>
              {metaText}
            </span>
          </span>
          {removeBtn}
        </span>
      </span>
    );
  }

  if (visiblePreviews.length > 1) {
    const totalCount = studioRef.items.length || visiblePreviews.length;
    const shown = visiblePreviews.slice(0, MAX_VISIBLE_THUMBS);
    const remaining = visiblePreviews.length - shown.length;
    const headTitle = studioRef.docTitle || formatStudioQuoteLabel(studioRef);
    const headMeta = `${t('ui.session-workspace.artifacts-items-count', totalCount)}${commentSuffix}`;
    return (
      <span className={`${styles.reference} ${styles.quoteCardWrap}`}>
        <span
          className={`${styles.quoteCard} ${styles.quoteCardMulti}`}
          data-testid="composer-quote-chip"
          data-has-thumbs="true"
        >
          <span className={styles.quoteCardHead}>
            <Icon icon={Quote} size={12} />
            <span className={styles.quoteTitle} title={fullTooltip}>
              {headTitle}
            </span>
            <span className={styles.quoteMeta} title={fullTooltip}>
              {headMeta}
            </span>
            {removeBtn}
          </span>
          <span className={styles.quoteThumbs} data-testid="composer-quote-thumbs">
            {shown.map((img, idx) => (
              <span key={`${img.id}-${idx}`} className={styles.quoteThumbItem}>
                <button
                  type="button"
                  className={styles.quoteThumbBtn}
                  aria-label={`${t('ui.knowledge-local.view-image')} · ${img.title}`}
                  data-testid="composer-quote-thumb"
                  onClick={() => onPreviewImage(visiblePreviews, idx)}
                >
                  <img
                    src={img.src}
                    alt={img.title}
                    className={styles.quoteThumbImgMulti}
                    loading="lazy"
                    decoding="async"
                    onError={() => markFailed(img)}
                  />
                </button>
                <span className={styles.quoteThumbCaption} title={img.title}>
                  {img.title}
                </span>
              </span>
            ))}
            {remaining > 0 && (
              <button
                type="button"
                className={styles.quoteThumbMore}
                aria-label={`${t('ui.usage-tools.view-full-image')} (+${remaining})`}
                data-testid="composer-quote-thumb-more"
                onClick={() => onPreviewImage(visiblePreviews, MAX_VISIBLE_THUMBS)}
              >
                +{remaining}
              </button>
            )}
          </span>
        </span>
      </span>
    );
  }

  const label = `${formatStudioQuoteLabel(studioRef)}${commentSuffix}`;
  return (
    <span className={styles.reference}>
      <span className={styles.quote} data-testid="composer-quote-chip" title={fullTooltip}>
        <Icon icon={Quote} size={12} />
        <span className={styles.quoteLabel}>{label}</span>
      </span>
      {removeBtn}
    </span>
  );
}

function ReferencePill({
  reference,
  disabled,
  onOpen,
  onRemove,
  onPreviewImage,
}: {
  reference: ParsedComposerReference;
  disabled?: boolean;
  onOpen: (href: string) => void;
  onRemove: (id: string) => void;
  onPreviewImage: (items: StudioQuotePreviewItem[], index: number) => void;
}) {
  const studioRef = useMemo(
    () => (reference.quote ? parseStudioQuoteRef(reference.quote) : null),
    [reference.quote],
  );
  if (reference.quote && studioRef) {
    return (
      <StudioQuoteChip
        reference={reference}
        studioRef={studioRef}
        disabled={disabled}
        onRemove={onRemove}
        onPreviewImage={onPreviewImage}
      />
    );
  }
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
  const [lightbox, setLightbox] = useState<{
    items: StudioQuotePreviewItem[];
    index: number;
  } | null>(null);

  if (!draft.references.length) return null;

  const openHref = (href: string) => context?.open(href, context.scope);
  const openPreview = (items: StudioQuotePreviewItem[], index: number) => {
    if (items.length === 0) return;
    setLightbox({ items, index: Math.max(0, Math.min(index, items.length - 1)) });
  };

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
            onPreviewImage={openPreview}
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
                onPreviewImage={openPreview}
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
      {lightbox && lightbox.items[lightbox.index] && (
        <ImageLightbox
          src={lightbox.items[lightbox.index]!.src}
          alt={lightbox.items[lightbox.index]!.title}
          quoteTarget={null}
          index={lightbox.index}
          count={lightbox.items.length}
          onIndex={(next) => setLightbox((cur) => (cur ? { ...cur, index: next } : null))}
          onClose={() => setLightbox(null)}
          data-testid="composer-quote-lightbox"
        />
      )}
    </div>
  );
}
