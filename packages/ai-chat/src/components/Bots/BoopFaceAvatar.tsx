import type { BoopFace as BoopFaceElement } from 'boopface';
import { BoopFace } from 'boopface/react';
import React, { useCallback, useEffect, useRef } from 'react';

import type { BotAvatarBadge } from './BotAvatar';
import styles from './BotAvatar.module.css';
import type { BoopAvatarConfig } from './botAvatarPresets';

interface BoopFaceAvatarProps {
  config: BoopAvatarConfig;
  sizePx: number;
  badge?: BotAvatarBadge;
  interactive?: boolean;
  className?: string;
}

function syncBadgeState(el: BoopFaceElement | null, badge: BotAvatarBadge): void {
  if (!el) return;
  try {
    if (badge === 'running') {
      void el.startWaiting?.({ variant: 'bloom' });
    } else if (badge === 'disabled') {
      el.stopWaiting?.();
      void el.sleep?.();
    } else {
      el.stopWaiting?.();
      void el.wake?.();
    }
  } catch {
    // Ignore transient custom-element readiness errors in headless/test hosts.
  }
}

function prefersReducedMotion(): boolean {
  if (typeof window === 'undefined' || !window.matchMedia) return false;
  return window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

export const BoopFaceAvatar: React.FC<BoopFaceAvatarProps> = ({
  config,
  sizePx,
  badge = 'none',
  interactive = false,
  className,
}) => {
  const ref = useRef<BoopFaceElement | null>(null);
  const readyRef = useRef(false);
  const badgeRef = useRef<BotAvatarBadge>(badge);
  const prevBadgeRef = useRef<BotAvatarBadge>('none');

  const handleReady = useCallback((el: BoopFaceElement) => {
    ref.current = el;
    readyRef.current = true;
    const current = badgeRef.current;
    if (current !== 'none') {
      syncBadgeState(el, current);
    }
    prevBadgeRef.current = current;
  }, []);

  useEffect(() => {
    badgeRef.current = badge;
    if (!readyRef.current) return;
    if (badge === 'none' && prevBadgeRef.current === 'none') return;
    syncBadgeState(ref.current, badge);
    prevBadgeRef.current = badge;
  }, [badge, config.headShape, config.skin, config.color]);

  const reduced = prefersReducedMotion();

  return (
    <span
      className={`${styles.boopHost} ${!interactive ? styles.boopStatic : ''} ${className ?? ''}`}
      data-boop-head={config.headShape}
      data-boop-skin={config.skin ?? ''}
    >
      <BoopFace
        ref={ref}
        size={sizePx}
        view="3d"
        headShape={config.headShape}
        skin={config.skin}
        color={config.skin ? undefined : config.color}
        autoSleep={0}
        pointerFollow={interactive && !reduced}
        petting={interactive}
        pressSqueeze={interactive}
        antennaDrag={interactive}
        idleGaze={interactive && !reduced}
        motion={reduced ? 'reduce' : 'auto'}
        onReady={handleReady}
      />
    </span>
  );
};
