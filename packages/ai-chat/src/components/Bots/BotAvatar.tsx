import React, { useId, useState } from 'react';

import styles from './BotAvatar.module.css';
import {
  BRAND_AVATAR_PRESETS,
  CARTOON_AVATAR_PRESETS,
  renderBrandAvatarSvg,
} from './botAvatarPresets';

export type BotAvatarSize = 'xs' | 'sm' | 'md' | 'lg' | 'xl';
export type BotAvatarBadge = 'none' | 'pending' | 'running' | 'disabled';

interface PaletteEntry {
  bg: string;
  eye: string;
}

export const BOT_AVATAR_PALETTE: readonly PaletteEntry[] = [
  { bg: '#14B89B', eye: '#FFFFFF' },
  { bg: '#FF6200', eye: '#FFFFFF' },
  { bg: '#18181B', eye: '#FFFFFF' },
  { bg: '#FF3347', eye: '#FFFFFF' },
  { bg: '#1677FF', eye: '#FFFFFF' },
  { bg: '#7C4DFF', eye: '#FFFFFF' },
];

export const BOT_AVATAR_SHAPES: readonly string[] = [
  'M18 3C24.8 3 31.5 9.2 32.6 16.5C33.8 24.4 27.6 32.8 18 33C8.4 33.2 2.4 25.4 3.4 17.4C4.4 9.6 11.2 3 18 3Z',
  'M18 3.2C20.3 3.2 28.4 7.7 29.8 9.8C31.2 11.9 31.2 24.1 29.8 26.2C28.4 28.3 20.3 32.8 18 32.8C15.7 32.8 7.6 28.3 6.2 26.2C4.8 24.1 4.8 11.9 6.2 9.8C7.6 7.7 15.7 3.2 18 3.2Z',
  'M18.2 3.5C26.5 3.5 32.6 9.5 32.6 18C32.6 26.5 26.5 32.5 18 32.5C9.5 32.5 3.4 26.5 3.4 18C3.4 9.5 9.9 3.5 18.2 3.5Z',
  'M18 3.2C20.5 3.2 21.8 6.4 24.2 7.2C26.6 8 29.6 6.2 31.2 8.2C32.8 10.2 30.8 13.4 31.4 15.8C32 18.2 33.8 20.2 32.8 22.8C31.8 25.4 28.5 25.6 26.8 27.6C25.1 29.6 25.4 32.8 22.4 33.2C19.4 33.6 18 31.4 15.4 31.8C12.8 32.2 10.6 33.2 8.2 31.4C5.8 29.6 7.4 26.2 5.6 24C3.8 21.8 2.6 20 3.4 17.2C4.2 14.4 6.6 13.6 7.4 11C8.2 8.4 7 5.8 9.8 4.4C12.6 3 15.5 3.2 18 3.2Z',
  'M18 4.4C24.2 2.4 31.2 6.8 32.4 14.4C33.6 22 27.8 32.2 18 32.6C8.2 33 3.2 23.4 3.8 15.2C4.4 7 11.8 6.4 18 4.4Z',
  'M14.2 3.6C22.4 2.4 29.8 6.8 32 14.8C34.2 22.8 29.8 30.2 21.8 32.4C13.8 34.6 6.2 30.2 4 22.2C1.8 14.2 6 4.8 14.2 3.6Z',
];

export function encodeSpriteIcon(colorIdx: number, shapeIdx: number): string {
  const c =
    ((colorIdx % BOT_AVATAR_PALETTE.length) + BOT_AVATAR_PALETTE.length) %
    BOT_AVATAR_PALETTE.length;
  const s =
    ((shapeIdx % BOT_AVATAR_SHAPES.length) + BOT_AVATAR_SHAPES.length) % BOT_AVATAR_SHAPES.length;
  return `sprite:${c}:${s}`;
}

export function parseSpriteIcon(icon?: string): { colorIdx: number; shapeIdx: number } | null {
  if (!icon || !icon.startsWith('sprite:')) return null;
  const parts = icon.split(':');
  if (parts.length !== 3) return null;
  const c = Number(parts[1]);
  const s = Number(parts[2]);
  if (!Number.isInteger(c) || !Number.isInteger(s)) return null;
  return {
    colorIdx:
      ((c % BOT_AVATAR_PALETTE.length) + BOT_AVATAR_PALETTE.length) % BOT_AVATAR_PALETTE.length,
    shapeIdx:
      ((s % BOT_AVATAR_SHAPES.length) + BOT_AVATAR_SHAPES.length) % BOT_AVATAR_SHAPES.length,
  };
}

function hashSeed(seed: string): number {
  let h = 2166136261;
  for (let i = 0; i < seed.length; i++) {
    h ^= seed.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

const SIZE_CLASS: Record<BotAvatarSize, string> = {
  xs: styles.sizeXs,
  sm: styles.sizeSm,
  md: styles.sizeMd,
  lg: styles.sizeLg,
  xl: styles.sizeXl,
};

export const BotAvatar: React.FC<{
  seed: string;
  icon?: string;
  size?: BotAvatarSize;
  badge?: BotAvatarBadge;
  interactive?: boolean;
  className?: string;
}> = ({ seed, icon, size = 'sm', badge = 'none', interactive, className }) => {
  const uid = useId().replace(/:/g, '');
  const [tilt, setTilt] = useState<{ rx: number; ry: number } | null>(null);
  const h = hashSeed(seed || 'bot');
  const animDelay = `${((h % 36) * 0.1).toFixed(1)}s`;
  const isInteractive = interactive ?? (size === 'md' || size === 'lg' || size === 'xl');
  const shouldFloat = size === 'lg' || size === 'xl';

  const animClasses = {
    eyeBlink: styles.eyeBlink,
    starTwinkle: styles.starTwinkle,
    beaconPulse: styles.beaconPulse,
  };

  let content: React.ReactNode;
  if (icon && icon.startsWith('data:image/')) {
    content = <img src={icon} alt="" className={styles.img} />;
  } else if (icon && CARTOON_AVATAR_PRESETS.some((p) => p.id === icon)) {
    const preset = CARTOON_AVATAR_PRESETS.find((p) => p.id === icon)!;
    content = (
      <svg viewBox="0 0 36 36" className={styles.svg} focusable="false">
        <defs>
          <radialGradient id={`${uid}-bg`} cx="30%" cy="22%" r="85%">
            <stop offset="0%" stopColor={preset.bgTop} />
            <stop offset="100%" stopColor={preset.bgBottom} />
          </radialGradient>
        </defs>
        <rect width="36" height="36" rx="10" fill={`url(#${uid}-bg)`} />
        <path
          d="M4 5.5C9.5 2.5 26.5 2.5 32 5.5C32 9 26.5 11 18 11C9.5 11 4 9 4 5.5Z"
          fill="rgba(255,255,255,0.42)"
        />
        {preset.render(uid, animClasses, animDelay)}
      </svg>
    );
  } else if (icon && parseSpriteIcon(icon)) {
    const parsed = parseSpriteIcon(icon)!;
    const palette = BOT_AVATAR_PALETTE[parsed.colorIdx]!;
    const path = BOT_AVATAR_SHAPES[parsed.shapeIdx]!;
    content = (
      <svg viewBox="0 0 36 36" className={styles.svg} focusable="false">
        <path d={path} fill={palette.bg} />
        <g
          transform="rotate(-10 18 18)"
          className={styles.eyeBlink}
          style={{ animationDelay: animDelay }}
        >
          <rect x="12.2" y="14.2" width="3.3" height="7.6" rx="1.65" fill={palette.eye} />
          <rect x="19.8" y="14.2" width="3.3" height="7.6" rx="1.65" fill={palette.eye} />
        </g>
      </svg>
    );
  } else {
    const brandPreset =
      (icon ? BRAND_AVATAR_PRESETS.find((p) => p.id === icon) : undefined) ??
      BRAND_AVATAR_PRESETS[h % BRAND_AVATAR_PRESETS.length]!;
    content = renderBrandAvatarSvg(brandPreset, uid, styles.svg, styles.starTwinkle, animDelay);
  }

  const handleMouseMove = (e: React.MouseEvent<HTMLSpanElement>) => {
    if (!isInteractive) return;
    if (
      typeof window !== 'undefined' &&
      window.matchMedia?.('(prefers-reduced-motion: reduce)').matches
    ) {
      return;
    }
    const rect = e.currentTarget.getBoundingClientRect();
    if (!rect.width || !rect.height) return;
    const dx = (e.clientX - rect.left) / rect.width - 0.5;
    const dy = (e.clientY - rect.top) / rect.height - 0.5;
    setTilt({
      rx: Number((-dy * 24).toFixed(2)),
      ry: Number((dx * 24).toFixed(2)),
    });
  };

  const inlineStyle: React.CSSProperties | undefined = tilt
    ? {
        transform: `perspective(240px) rotateX(${tilt.rx}deg) rotateY(${tilt.ry}deg) scale(1.06)`,
      }
    : undefined;

  return (
    <span
      className={`${styles.avatar} ${SIZE_CLASS[size]} ${
        isInteractive ? styles.avatarInteractive : ''
      } ${badge === 'running' ? styles.runningAnim : shouldFloat && !tilt ? styles.floatAnim : ''} ${
        className ?? ''
      }`}
      style={inlineStyle}
      onMouseMove={handleMouseMove}
      onMouseLeave={() => {
        if (tilt) setTilt(null);
      }}
      aria-hidden="true"
    >
      {content}
      <span className={styles.sheen} aria-hidden="true" />
      {badge !== 'none' && (
        <span
          className={`${styles.badge} ${
            badge === 'pending'
              ? styles.badgePending
              : badge === 'running'
                ? styles.badgeRunning
                : styles.badgeDisabled
          }`}
        />
      )}
    </span>
  );
};
