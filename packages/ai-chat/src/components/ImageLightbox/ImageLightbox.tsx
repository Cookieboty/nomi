import { Icon, ModalHostContext, t, useFocusTrap } from '@nomi-ai/ui';
import {
  IconAt,
  IconChevronLeft as ChevronLeft,
  IconChevronRight as ChevronRight,
  IconInfoCircle as Info,
  IconX as X,
} from '@tabler/icons-react';
import React, { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { dispatchFileReference } from '../../utils/fileReference';
import { isEditableTarget } from '../../utils/keyboard';
import { useChangesUi } from '../SessionWorkspace/ChangesUiContext';

import styles from './ImageLightbox.module.css';
import { formatDimensions, parseImageMeta, type ImageDimensions } from './imageMeta';
import { useImageViewport } from './useImageViewport';

export type ImageQuoteTarget =
  { kind: 'file'; cwd: string; path: string } | { kind: 'url'; url: string };

export interface ImageLightboxProps {
  src: string;
  alt?: string;
  /** 显式标题（如文件名 sunset.svg） */
  title?: string;
  /** 显式格式（如 SVG / PNG） */
  format?: string;
  /** 显式像素尺寸；未传时从图片 onLoad 或 SVG viewBox 获取 */
  dimensions?: ImageDimensions | null;
  /** 「引用到对话」目标；若同时提供 onQuote，优先调用 onQuote */
  quoteTarget?: ImageQuoteTarget | null;
  /** 自定义「引用到对话」动作 */
  onQuote?: () => void;
  /** 是否禁用引用按钮 */
  quoteDisabled?: boolean;
  onClose: () => void;
  onLoad?: React.ReactEventHandler<HTMLImageElement>;
  onError?: React.ReactEventHandler<HTMLImageElement>;
  actions?: React.ReactNode;
  details?: React.ReactNode;
  download?: React.ReactNode;
  index?: number;
  count?: number;
  onIndex?: (index: number) => void;
  pending?: boolean;
  error?: string;
  'data-testid'?: string;
}

/** Centered single-panel card overlay for inspecting images without resizing the workspace. */
export function ImageLightbox({
  src,
  alt = '',
  title,
  format,
  dimensions,
  quoteTarget,
  onQuote,
  quoteDisabled = false,
  onClose,
  onLoad,
  onError,
  actions,
  details,
  download,
  index = 0,
  count = 1,
  onIndex,
  pending,
  error,
  'data-testid': testId = 'image-lightbox',
}: ImageLightboxProps) {
  const root = useRef<HTMLDivElement>(null);
  const close = useRef(onClose);
  useLayoutEffect(() => {
    close.current = onClose;
  }, [onClose]);
  useFocusTrap(root, true, () => close.current());

  const { fillComposer } = useChangesUi();
  const [info, setInfo] = useState(false);
  const [failed, setFailed] = useState(false);
  const [natural, setNatural] = useState<{ src: string; dim: ImageDimensions } | null>(null);
  const { stage, zoom, offset, reset, imageEvents } = useImageViewport(
    !pending && !error && !failed,
  );

  const parsed = useMemo(() => parseImageMeta(src, alt, title), [src, alt, title]);
  const displayTitle = title?.trim() || parsed.fileName || t('ui.providers-schedule.image');
  const displayFormat = (format?.trim() || parsed.format).toUpperCase();
  const displayDim =
    dimensions && dimensions.width > 0 && dimensions.height > 0
      ? dimensions
      : (parsed.dimensions ?? (natural?.src === src ? natural.dim : null));
  const metaText = [
    displayFormat,
    formatDimensions(displayDim),
    count > 1 ? `${index + 1} / ${count}` : '',
  ]
    .filter(Boolean)
    .join(' · ');

  const resolvedQuoteTarget: ImageQuoteTarget | null = useMemo(() => {
    if (quoteTarget !== undefined) return quoteTarget;
    if (/^chat-asset:\/\/|^https:\/\//i.test(src.trim())) {
      return { kind: 'url', url: src.trim() };
    }
    return null;
  }, [quoteTarget, src]);

  const canQuote = Boolean(!quoteDisabled && (onQuote || resolvedQuoteTarget));

  const handleQuote = () => {
    if (!canQuote) return;
    if (onQuote) {
      onQuote();
    } else if (resolvedQuoteTarget?.kind === 'file') {
      dispatchFileReference(resolvedQuoteTarget.cwd, resolvedQuoteTarget.path, 'file');
    } else if (resolvedQuoteTarget?.kind === 'url') {
      fillComposer(t('ui.media.compose-reference', resolvedQuoteTarget.url));
    }
    onClose();
  };

  const pick = (next: number) => {
    if (next < 0 || next >= count || !onIndex) return;
    reset();
    setFailed(false);
    onIndex(next);
  };

  return createPortal(
    <ModalHostContext.Provider value={null}>
      <div
        ref={root}
        className={styles.overlay}
        role="dialog"
        aria-modal="true"
        aria-label={displayTitle || t('ui.usage-tools.view-full-image')}
        data-testid={testId}
        onClick={(event) => {
          if (event.target === event.currentTarget) onClose();
        }}
        onKeyDown={(event) => {
          if (
            event.defaultPrevented ||
            event.nativeEvent.isComposing ||
            isEditableTarget(event.target)
          )
            return;
          if (event.key === 'ArrowLeft') {
            event.preventDefault();
            pick(index - 1);
          }
          if (event.key === 'ArrowRight') {
            event.preventDefault();
            pick(index + 1);
          }
        }}
      >
        <div className={styles.card}>
          <header className={styles.header}>
            <h2 className={styles.title} data-testid="image-lightbox-title" title={displayTitle}>
              {displayTitle}
            </h2>
            <div className={styles.toolbar}>
              {actions}
              {details && (
                <button
                  type="button"
                  className={styles.iconBtn}
                  aria-expanded={info}
                  aria-label={t('ui.media.details')}
                  onClick={() => setInfo((v) => !v)}
                  data-testid="image-lightbox-info"
                >
                  <Icon icon={Info} size={16} />
                </button>
              )}
              {download}
              <button
                type="button"
                className={styles.iconBtn}
                onClick={onClose}
                data-autofocus
                aria-label={t('ui.providers-schedule.close')}
                data-testid="image-lightbox-close"
              >
                <Icon icon={X} size={18} />
              </button>
            </div>
          </header>

          <div
            ref={stage}
            className={styles.stage}
            data-testid="image-lightbox-stage"
            onClick={(event) => {
              if (event.target === event.currentTarget) onClose();
            }}
          >
            {pending ? (
              <p className={styles.statusText} role="status">
                {t('ui.session-workspace.preview-loading')}
              </p>
            ) : error || failed ? (
              <p className={styles.statusText} role="alert">
                {error || t('ui.usage-tools.image-failed-to-load')}
              </p>
            ) : (
              <img
                key={src}
                src={src}
                alt={alt || displayTitle}
                draggable={false}
                referrerPolicy="no-referrer"
                className={styles.image}
                data-zoomed={zoom > 1 || offset.x !== 0 || offset.y !== 0 || undefined}
                style={{ transform: `translate(${offset.x}px, ${offset.y}px) scale(${zoom})` }}
                onLoad={(event) => {
                  const { naturalWidth, naturalHeight } = event.currentTarget;
                  if (naturalWidth > 0 && naturalHeight > 0) {
                    setNatural({ src, dim: { width: naturalWidth, height: naturalHeight } });
                  }
                  onLoad?.(event);
                }}
                onError={(event) => {
                  setFailed(true);
                  onError?.(event);
                }}
                {...imageEvents}
              />
            )}

            {count > 1 && (
              <>
                <button
                  className={styles.previous}
                  type="button"
                  disabled={index === 0}
                  onClick={() => pick(index - 1)}
                  aria-label={t('ui.session-workspace.previous')}
                  data-testid="image-lightbox-previous"
                >
                  <Icon icon={ChevronLeft} size={18} />
                </button>
                <button
                  className={styles.next}
                  type="button"
                  disabled={index === count - 1}
                  onClick={() => pick(index + 1)}
                  aria-label={t('ui.session-workspace.next')}
                  data-testid="image-lightbox-next"
                >
                  <Icon icon={ChevronRight} size={18} />
                </button>
              </>
            )}

            {(zoom !== 1 || offset.x !== 0 || offset.y !== 0) && !pending && !error && !failed && (
              <button
                type="button"
                className={styles.zoomReset}
                onClick={reset}
                aria-label={t('ui.usage-tools.view-full-image')}
                data-testid="image-lightbox-reset"
              >
                {Math.round(zoom * 100)}%
              </button>
            )}
          </div>

          {details && (
            <aside className={styles.details} hidden={!info} data-testid="image-lightbox-details">
              {details}
            </aside>
          )}

          {(metaText || canQuote) && (
            <footer className={styles.footer}>
              <span className={styles.meta} data-testid="image-lightbox-meta">
                {metaText}
              </span>
              {canQuote && (
                <div className={styles.footerActions}>
                  <button
                    type="button"
                    className={styles.quoteBtn}
                    onClick={handleQuote}
                    data-testid="image-lightbox-quote"
                  >
                    <Icon icon={IconAt} size={16} />
                    <span>{t('ui.media.quote-to-chat')}</span>
                  </button>
                </div>
              )}
            </footer>
          )}
        </div>
      </div>
    </ModalHostContext.Provider>,
    document.body,
  );
}
