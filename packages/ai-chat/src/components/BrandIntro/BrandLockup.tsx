import { brand } from '@nomi-ai/types';
import { ENDPOINT_GLYPHS } from '@nomi-ai/ui';
import React from 'react';

import styles from './index.module.css';
import { WORDMARK_LETTERS } from './wordmark';

/** 引导页顶部栏使用的品牌图形与字标。 */
export const BrandLockup: React.FC = () => {
  const glyph = ENDPOINT_GLYPHS.nomi;
  return (
    <span className={styles.lockup} aria-label={brand.appName}>
      <svg
        width={20}
        height={20}
        viewBox="0 0 16 16"
        aria-hidden
        data-testid="endpoint-icon-nomi"
        data-endpoint="nomi"
        className={styles.mark}
      >
        <rect width="16" height="16" rx="4" fill={glyph.tile} />
        {glyph.paths.map((p, i) => (
          <path
            key={i}
            d={p.d}
            transform={p.transform}
            fill={p.fill ?? 'none'}
            stroke={p.stroke}
            strokeWidth={p.strokeWidth}
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        ))}
      </svg>
      <svg width={34} height={20} viewBox="276 38 310 182" aria-hidden className={styles.word}>
        {WORDMARK_LETTERS.map((letter, i) => (
          <path
            key={i}
            d={letter.d}
            fill="currentColor"
            stroke="currentColor"
            strokeWidth="4"
            strokeLinejoin="round"
            paintOrder="stroke fill"
          />
        ))}
      </svg>
    </span>
  );
};
