/** 引导与设置共用的主题卡片：微缩工作台（紧凑胶囊 / 展示画廊）、指针微光和选中反馈。 */
import { Icon } from '@nomi-ai/ui';
import { IconCheck } from '@tabler/icons-react';
import React, { type CSSProperties } from 'react';

import styles from './index.module.css';

export type ThemeSwatch = readonly [string, string, string, string];

export const ThemeMiniature: React.FC<{
  swatch: ThemeSwatch;
  system?: boolean;
  split?: string | null;
  size?: 'compact' | 'tile' | 'showcase';
  style?: CSSProperties;
  testId?: string;
  layers?: React.ReactNode;
  placeholder?: React.ReactNode;
  translucent?: boolean;
}> = ({
  swatch,
  system,
  split,
  size = 'compact',
  style,
  testId,
  layers,
  placeholder,
  translucent,
}) => {
  const [bg, surface, text, accent] = swatch;
  const isShowcase = size === 'showcase';
  const paneBg = translucent ? `color-mix(in srgb, ${surface} 62%, transparent)` : surface;

  if (isShowcase) {
    return (
      <span
        className={`${styles.showcaseStage} ${system ? styles.showcaseSystem : ''}`}
        style={{
          backgroundColor: bg,
          ...(split ? { backgroundImage: `linear-gradient(125deg, ${bg} 50%, ${split} 50%)` } : {}),
          ...style,
        }}
        data-testid={testId}
        aria-hidden="true"
      >
        {layers && <span className={styles.imageLayers}>{layers}</span>}
        {placeholder ? (
          <span className={styles.showcasePlaceholder}>{placeholder}</span>
        ) : (
          <span
            className={`${styles.miniWindow} ${translucent ? styles.miniWindowGlass : ''}`}
            style={{ background: system ? 'transparent' : paneBg }}
          >
            {system ? (
              <span className={styles.miniSystemSplit}>
                <span className={styles.miniHalfLight}>
                  <span className={styles.miniDots}>
                    <i />
                    <i />
                    <i />
                  </span>
                  <span
                    className={styles.miniLine}
                    style={{ background: '#262420', opacity: 0.35 }}
                  />
                  <span
                    className={styles.miniLineShort}
                    style={{ background: '#262420', opacity: 0.2 }}
                  />
                </span>
                <span className={styles.miniHalfDark}>
                  <span className={styles.miniUserPill} style={{ background: accent }} />
                  <span
                    className={styles.miniLine}
                    style={{ background: '#e6e6eb', opacity: 0.45 }}
                  />
                  <span
                    className={styles.miniComposer}
                    style={{ background: 'rgba(255,255,255,0.08)' }}
                  >
                    <span className={styles.miniSendDot} style={{ background: accent }} />
                  </span>
                </span>
              </span>
            ) : (
              <>
                <span
                  className={styles.miniTitleBar}
                  style={{
                    background: `color-mix(in srgb, ${text} 6%, ${paneBg})`,
                    borderBottomColor: `color-mix(in srgb, ${text} 10%, transparent)`,
                  }}
                >
                  <span className={styles.miniDots}>
                    <i />
                    <i />
                    <i />
                  </span>
                </span>
                <span className={styles.miniBody}>
                  <span
                    className={styles.miniSidebar}
                    style={{
                      background: `color-mix(in srgb, ${text} 5%, transparent)`,
                      borderRightColor: `color-mix(in srgb, ${text} 10%, transparent)`,
                    }}
                  >
                    <span
                      className={styles.miniNavActive}
                      style={{ background: `color-mix(in srgb, ${accent} 28%, transparent)` }}
                    />
                    <span
                      className={styles.miniNavBar}
                      style={{ background: text, opacity: 0.22 }}
                    />
                    <span
                      className={styles.miniNavBar}
                      style={{ background: text, opacity: 0.14 }}
                    />
                  </span>
                  <span className={styles.miniChatPane}>
                    <span className={styles.miniMsgGroup}>
                      <span
                        className={styles.miniLine}
                        style={{ background: text, opacity: 0.42 }}
                      />
                      <span
                        className={styles.miniLineShort}
                        style={{ background: text, opacity: 0.24 }}
                      />
                      <span className={styles.miniUserPill} style={{ background: accent }} />
                    </span>
                    <span
                      className={styles.miniComposer}
                      style={{
                        background: `color-mix(in srgb, ${bg} 72%, ${surface})`,
                        borderColor: `color-mix(in srgb, ${text} 14%, transparent)`,
                      }}
                    >
                      <span className={styles.miniSendDot} style={{ background: accent }} />
                    </span>
                  </span>
                </span>
              </>
            )}
          </span>
        )}
      </span>
    );
  }

  return (
    <span
      className={`${styles.preview} ${size === 'tile' ? styles.previewTile : ''} ${system ? styles.system : ''}`}
      style={{
        backgroundColor: bg,
        ...(split ? { backgroundImage: `linear-gradient(110deg, ${bg} 50%, ${split} 50%)` } : {}),
        ...style,
      }}
      data-testid={testId}
      aria-hidden="true"
    >
      {layers && <span className={styles.imageLayers}>{layers}</span>}
      {placeholder ? (
        <span className={styles.placeholder}>{placeholder}</span>
      ) : system ? (
        <>
          <span className={styles.splitLight}>
            <span className={styles.bubbleAi} style={{ background: '#18181b', opacity: 0.55 }} />
          </span>
          <span className={styles.splitDark}>
            <span className={styles.bubbleUser} style={{ background: accent }} />
            <span className={styles.bubbleAi} style={{ background: '#f4f4f5', opacity: 0.65 }} />
          </span>
        </>
      ) : (
        <>
          <span className={styles.sidebar}>
            <span className={styles.navDot} style={{ background: text, opacity: 0.28 }} />
            <span className={styles.navDot} style={{ background: text, opacity: 0.16 }} />
          </span>
          <span
            className={styles.pane}
            style={{
              background: translucent ? `color-mix(in srgb, ${surface} 55%, transparent)` : surface,
            }}
          >
            <span className={styles.bubbleUser} style={{ background: accent }} />
            <span className={styles.bubbleAi} style={{ background: text, opacity: 0.52 }} />
          </span>
        </>
      )}
    </span>
  );
};

export const ThemeChoice: React.FC<{
  label: string;
  selected: boolean;
  preview: React.ReactNode;
  variant?: 'compact' | 'tile' | 'showcase';
  role?: 'radio' | 'button';
  subtitle?: string;
  badge?: React.ReactNode;
  swatchDots?: ThemeSwatch;
  labelIcon?: React.ReactNode;
  description?: string;
  testId: string;
  className?: string;
  style?: CSSProperties;
  disabled?: boolean;
  onPick: () => void;
}> = ({
  label,
  selected,
  preview,
  variant = 'compact',
  role = 'radio',
  subtitle,
  badge,
  swatchDots,
  labelIcon,
  description,
  testId,
  className = '',
  style,
  disabled,
  onPick,
}) => {
  const onPointerMove = (e: React.PointerEvent<HTMLButtonElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    e.currentTarget.style.setProperty('--mx', `${e.clientX - rect.left}px`);
    e.currentTarget.style.setProperty('--my', `${e.clientY - rect.top}px`);
  };

  if (variant === 'tile') {
    return (
      <button
        type="button"
        role={role}
        aria-checked={role === 'radio' ? selected : undefined}
        aria-description={description}
        disabled={disabled}
        className={`${styles.tileCard} ${selected ? styles.tileSelected : ''} ${className}`}
        style={style}
        data-testid={testId}
        onPointerMove={onPointerMove}
        onClick={onPick}
      >
        {preview}
        <span className={styles.tileContent}>
          <span className={styles.tileTitle}>
            {labelIcon}
            <span className={styles.labelText} title={label}>
              {label}
            </span>
          </span>
          <span className={styles.tileMeta}>
            {swatchDots ? (
              <span className={styles.swatchDots} aria-hidden="true">
                {swatchDots.map((hex, i) => (
                  <span
                    key={`${hex}-${i}`}
                    className={styles.swatchDotSm}
                    style={{ background: hex }}
                  />
                ))}
              </span>
            ) : null}
            {badge ? <span className={styles.tileTag}>{badge}</span> : null}
          </span>
        </span>
        <span className={styles.tileCheck} aria-hidden="true">
          <Icon icon={IconCheck} size={12} />
        </span>
      </button>
    );
  }

  if (variant === 'showcase') {
    return (
      <button
        type="button"
        role={role}
        aria-checked={role === 'radio' ? selected : undefined}
        aria-description={description}
        disabled={disabled}
        className={`${styles.showcaseCard} ${selected ? styles.showcaseSelected : ''} ${className}`}
        style={style}
        data-testid={testId}
        onPointerMove={onPointerMove}
        onClick={onPick}
      >
        <span className={styles.showcaseMedia}>
          {preview}
          {selected ? (
            <span className={styles.showcaseCheck} aria-hidden="true">
              <Icon icon={IconCheck} size={12} />
            </span>
          ) : badge ? (
            <span className={styles.showcaseBadge}>{badge}</span>
          ) : null}
        </span>
        <span className={styles.showcaseFooter}>
          <span className={styles.showcaseText}>
            <span className={styles.showcaseTitle}>
              {labelIcon}
              <span className={styles.labelText} title={label}>
                {label}
              </span>
            </span>
            {subtitle ? (
              <span className={styles.showcaseSubtitle} title={subtitle}>
                {subtitle}
              </span>
            ) : null}
          </span>
          {swatchDots ? (
            <span className={styles.swatchDots} aria-hidden="true">
              {swatchDots.map((hex, i) => (
                <span
                  key={`${hex}-${i}`}
                  className={styles.swatchDot}
                  style={{ background: hex }}
                />
              ))}
            </span>
          ) : null}
        </span>
      </button>
    );
  }

  return (
    <button
      type="button"
      role={role}
      aria-checked={role === 'radio' ? selected : undefined}
      aria-description={description}
      disabled={disabled}
      className={`${styles.choice} ${selected ? styles.selected : ''} ${className}`}
      style={style}
      data-testid={testId}
      onPointerMove={onPointerMove}
      onClick={onPick}
    >
      {preview}
      <span className={styles.label}>
        {labelIcon}
        <span className={styles.labelText} title={label}>
          {label}
        </span>
      </span>
      <span className={styles.check} aria-hidden="true">
        <Icon icon={IconCheck} size={13} />
      </span>
    </button>
  );
};
