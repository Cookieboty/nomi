import { t, useLocale } from '@nomi-ai/ui';
import React, { useMemo, useState } from 'react';

import { useStudioQuoteListPreviews } from '../../services/studioQuoteThumbnails';
import type { ParsedStudioQuoteRef } from '../../utils/studioQuoteRef';
import { ImageLightbox } from '../ImageLightbox/ImageLightbox';

import styles from './StudioQuoteThumbs.module.css';

export const StudioQuoteThumbs: React.FC<{ refs: readonly ParsedStudioQuoteRef[] }> = ({
  refs,
}) => {
  useLocale();
  const previews = useStudioQuoteListPreviews(refs);
  const [failedKeys, setFailedKeys] = useState<Set<string>>(() => new Set());
  const [lightboxIndex, setLightboxIndex] = useState<number | null>(null);

  const visible = useMemo(
    () => previews.filter((item) => !failedKeys.has(`${item.id}\0${item.src}`)),
    [previews, failedKeys],
  );

  if (visible.length === 0) return null;

  const active =
    lightboxIndex !== null && lightboxIndex < visible.length ? visible[lightboxIndex] : null;

  return (
    <>
      <div className={styles.row} data-testid="msg-quote-thumbs">
        {visible.map((item, idx) => (
          <div key={`${item.id}-${idx}`} className={styles.card}>
            <button
              type="button"
              className={styles.thumbBtn}
              aria-label={`${t('ui.usage-tools.view-full-image')} · ${item.title}`}
              data-testid="msg-quote-thumb"
              onClick={() => setLightboxIndex(idx)}
            >
              <img
                src={item.src}
                alt={item.title}
                className={styles.thumb}
                loading="lazy"
                decoding="async"
                onError={() => {
                  const k = `${item.id}\0${item.src}`;
                  setFailedKeys((prev) => {
                    if (prev.has(k)) return prev;
                    const next = new Set(prev);
                    next.add(k);
                    return next;
                  });
                }}
              />
            </button>
            <span className={styles.caption} title={item.title}>
              {item.title}
            </span>
          </div>
        ))}
      </div>
      {active && (
        <ImageLightbox
          src={active.src}
          alt={active.title}
          index={lightboxIndex ?? 0}
          count={visible.length}
          onIndex={(next) => setLightboxIndex(next)}
          onClose={() => setLightboxIndex(null)}
          data-testid="msg-quote-lightbox"
        />
      )}
    </>
  );
};
