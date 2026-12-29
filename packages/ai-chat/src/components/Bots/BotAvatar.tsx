import React, { useState } from 'react';

import { BoopFaceAvatar } from './BoopFaceAvatar';
import styles from './BotAvatar.module.css';
import type { BotAvatarExpression, BotAvatarMood } from './botAvatarExpression';
import {
  defaultBoopAvatarForSeed,
  hashAvatarSeed,
  parseBoopAvatar,
  PET_AVATAR_PRESETS,
} from './botAvatarPresets';

export type BotAvatarSize = 'xs' | 'sm' | 'md' | 'lg' | 'xl';
export type BotAvatarBadge = 'none' | 'pending' | 'running' | 'disabled';

const SIZE_CLASS: Record<BotAvatarSize, string> = {
  xs: styles.sizeXs,
  sm: styles.sizeSm,
  md: styles.sizeMd,
  lg: styles.sizeLg,
  xl: styles.sizeXl,
};

const SIZE_PX: Record<BotAvatarSize, number> = {
  xs: 24,
  sm: 30,
  md: 38,
  lg: 48,
  xl: 56,
};

export const BotAvatar: React.FC<{
  seed: string;
  icon?: string;
  size?: BotAvatarSize;
  badge?: BotAvatarBadge;
  interactive?: boolean;
  pointerFollow?: boolean;
  pointerRangePx?: number;
  mood?: BotAvatarMood;
  expression?: BotAvatarExpression | null;
  className?: string;
}> = ({
  seed,
  icon,
  size = 'sm',
  badge = 'none',
  interactive,
  pointerFollow,
  pointerRangePx,
  mood,
  expression,
  className,
}) => {
  const [tilt, setTilt] = useState<{ rx: number; ry: number } | null>(null);
  const h = hashAvatarSeed(seed || 'bot');
  const animDelay = `${((h % 36) * 0.1).toFixed(1)}s`;
  const isInteractive = interactive ?? (size === 'md' || size === 'lg' || size === 'xl');
  const shouldFloat = size === 'lg' || size === 'xl';

  const isDataUrl = Boolean(icon && icon.startsWith('data:image/'));
  const pet = !isDataUrl ? PET_AVATAR_PRESETS.find((p) => p.id === icon) : undefined;
  const boop =
    !isDataUrl && !pet ? (parseBoopAvatar(icon) ?? defaultBoopAvatarForSeed(seed)) : null;
  const frameless = Boolean(pet || boop);

  const isBusyMood = mood === 'thinking' || mood === 'tool' || mood === 'speaking';
  const motion = !isDataUrl
    ? ''
    : badge === 'running' || isBusyMood
      ? styles.runningAnim
      : shouldFloat && !tilt
        ? styles.floatAnim
        : '';

  const petState = mood === 'sleeping' ? 'disabled' : isBusyMood ? 'running' : badge;
  let content: React.ReactNode;
  if (isDataUrl) {
    content = <img src={icon} alt="" className={styles.img} />;
  } else if (pet) {
    content = (
      <span
        className={styles.pet}
        data-state={petState}
        style={{ backgroundPositionY: (pet.row * 100) / 8 + '%', animationDelay: '-' + animDelay }}
      />
    );
  } else {
    content = (
      <BoopFaceAvatar
        config={boop!}
        sizePx={SIZE_PX[size]}
        badge={badge}
        interactive={isInteractive}
        pointerFollow={pointerFollow}
        pointerRangePx={pointerRangePx}
        mood={mood}
        expression={expression}
      />
    );
  }

  const handleMouseMove = (e: React.MouseEvent<HTMLSpanElement>) => {
    if (!isInteractive || !isDataUrl) return;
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
      } ${motion} ${className ?? ''}`}
      style={inlineStyle}
      data-frameless={frameless || undefined}
      onMouseMove={handleMouseMove}
      onMouseLeave={() => {
        if (tilt) setTilt(null);
      }}
      aria-hidden="true"
    >
      {content}
      {!frameless && <span className={styles.sheen} aria-hidden="true" />}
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
