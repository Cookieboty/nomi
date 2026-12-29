import type { BoopFace as BoopFaceElement } from 'boopface';
import { BoopFace } from 'boopface/react';
import React, { useCallback, useEffect, useRef } from 'react';

import type { BotAvatarBadge } from './BotAvatar';
import styles from './BotAvatar.module.css';
import type { BotAvatarExpression, BotAvatarMood } from './botAvatarExpression';
import type { BoopAvatarConfig } from './botAvatarPresets';

const DEFAULT_POINTER_RANGE_PX = 220;
const RANGE_OVERRIDE_MAX_SIZE_PX = 84;

interface BoopFacePointerState {
  x: number;
  y: number;
  active: boolean;
  influence: number;
  lastMove: number;
}

interface BoopFaceInternal extends BoopFaceElement {
  _pointer?: BoopFacePointerState;
  _sleeping?: boolean;
  _resumeFrames?: () => void;
}

interface BoopFaceAvatarProps {
  config: BoopAvatarConfig;
  sizePx: number;
  badge?: BotAvatarBadge;
  interactive?: boolean;
  pointerFollow?: boolean;
  pointerRangePx?: number;
  mood?: BotAvatarMood;
  expression?: BotAvatarExpression | null;
  className?: string;
}

function moodFromBadge(badge: BotAvatarBadge): BotAvatarMood {
  if (badge === 'running') return 'thinking';
  if (badge === 'pending') return 'approval';
  if (badge === 'disabled') return 'sleeping';
  return 'idle';
}

function syncMoodState(el: BoopFaceElement | null, mood: BotAvatarMood, resetIdle: boolean): void {
  if (!el) return;
  try {
    if (mood === 'sleeping') {
      el.stopWaiting?.();
      el.input?.(false);
      void el.sleep?.();
    } else if (mood === 'approval') {
      el.stopWaiting?.();
      el.input?.(false);
      void el.wake?.();
      void el.play?.('wary');
    } else if (mood === 'speaking') {
      el.stopWaiting?.();
      el.input?.(false);
      void el.wake?.();
      void el.startSpeaking?.();
    } else if (mood === 'tool') {
      el.input?.(false);
      void el.wake?.();
      void el.startWaiting?.({ variant: 'wave' });
    } else if (mood === 'thinking') {
      el.input?.(false);
      void el.wake?.();
      void el.startWaiting?.({ variant: 'bloom' });
    } else if (mood === 'typing') {
      el.stopWaiting?.();
      void el.wake?.();
      void el.input?.(true);
    } else {
      el.stopWaiting?.();
      el.input?.(false);
      void el.wake?.();
      if (resetIdle) void el.reset?.();
    }
  } catch {
    // Ignore transient custom-element readiness errors in headless/test hosts.
  }
}

function playExpressionOnce(
  el: BoopFaceElement | null,
  expression: BotAvatarExpression | null | undefined,
): void {
  if (!el || !expression) return;
  try {
    void el.play?.(expression.action);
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
  pointerFollow,
  pointerRangePx = DEFAULT_POINTER_RANGE_PX,
  mood,
  expression = null,
  className,
}) => {
  const ref = useRef<BoopFaceElement | null>(null);
  const readyRef = useRef(false);
  const effectiveMood: BotAvatarMood = mood ?? moodFromBadge(badge);
  const moodRef = useRef<BotAvatarMood>(effectiveMood);
  const expressionRef = useRef<BotAvatarExpression | null>(expression);
  const prevMoodRef = useRef<BotAvatarMood>('idle');
  const lastPlayedKeyRef = useRef<string | null>(null);
  const reduced = prefersReducedMotion();
  const follow = (pointerFollow ?? interactive) && !reduced;

  const handleReady = useCallback((el: BoopFaceElement) => {
    ref.current = el;
    readyRef.current = true;
    const currentMood = moodRef.current;
    const currentExpr = expressionRef.current;
    if (currentMood !== 'idle') {
      syncMoodState(el, currentMood, false);
    } else if (currentExpr) {
      lastPlayedKeyRef.current = `${currentExpr.key}:${currentExpr.action}`;
      playExpressionOnce(el, currentExpr);
    }
    prevMoodRef.current = currentMood;
  }, []);

  useEffect(() => {
    moodRef.current = effectiveMood;
    expressionRef.current = expression;
    if (!readyRef.current) return;
    const el = ref.current;
    const prevMood = prevMoodRef.current;
    const exprSig = expression ? `${expression.key}:${expression.action}` : null;
    const shouldPlayExpr =
      effectiveMood === 'idle' && Boolean(exprSig) && exprSig !== lastPlayedKeyRef.current;

    if (effectiveMood !== prevMood) {
      syncMoodState(el, effectiveMood, effectiveMood === 'idle' && !shouldPlayExpr);
      prevMoodRef.current = effectiveMood;
    }

    if (shouldPlayExpr && expression && exprSig) {
      lastPlayedKeyRef.current = exprSig;
      playExpressionOnce(el, expression);
    }
  }, [effectiveMood, expression, config.headShape, config.skin, config.color]);

  // boopface 内部按 max(width, height) * 2.55 计算注视半径，小尺寸（如 24px 顶栏头像）
  // 只有 ~61px；这里在 window pointermove 后按 pointerRangePx 覆盖 _pointer 状态实现舒适范围跟随。
  useEffect(() => {
    if (!follow || pointerRangePx <= 0 || sizePx >= RANGE_OVERRIDE_MAX_SIZE_PX) return;
    if (typeof window === 'undefined') return;

    const resetPointer = () => {
      try {
        const internal = ref.current as BoopFaceInternal | null;
        if (!internal?._pointer) return;
        const wasActive = Boolean(
          internal._pointer.active || (internal._pointer.influence ?? 0) > 0,
        );
        internal._pointer.active = false;
        internal._pointer.influence = 0;
        if (wasActive && !internal._sleeping) {
          internal._resumeFrames?.();
        }
      } catch {
        // Ignore if boopface internals differ.
      }
    };

    const onPointerMove = (e: PointerEvent) => {
      try {
        const internal = ref.current as BoopFaceInternal | null;
        if (!internal?._pointer || typeof internal._pointer !== 'object') return;
        const rect = internal.getBoundingClientRect();
        if (!rect.width || !rect.height) return;
        const cx = rect.left + rect.width / 2;
        const cy = rect.top + rect.height / 2;
        const dx = e.clientX - cx;
        const dy = e.clientY - cy;
        const dist = Math.hypot(dx, dy);
        if (dist <= pointerRangePx) {
          const influence = Math.max(0, Math.min(1, 1 - dist / pointerRangePx));
          internal._pointer.x = Math.max(-48, Math.min(48, (dx / pointerRangePx) * 64));
          internal._pointer.y = Math.max(-34, Math.min(34, (dy / pointerRangePx) * 46));
          internal._pointer.influence = influence;
          internal._pointer.active = influence > 0.001;
          internal._pointer.lastMove = performance.now();
          if (!internal._sleeping) {
            internal._resumeFrames?.();
          }
        } else {
          const wasActive = Boolean(
            internal._pointer.active || (internal._pointer.influence ?? 0) > 0,
          );
          internal._pointer.active = false;
          internal._pointer.influence = 0;
          if (wasActive && !internal._sleeping) {
            internal._resumeFrames?.();
          }
        }
      } catch {
        // Ignore if boopface internals differ and fall back to native pointerFollow.
      }
    };

    window.addEventListener('pointermove', onPointerMove, { passive: true });
    window.addEventListener('pointerleave', resetPointer);
    window.addEventListener('blur', resetPointer);
    return () => {
      window.removeEventListener('pointermove', onPointerMove);
      window.removeEventListener('pointerleave', resetPointer);
      window.removeEventListener('blur', resetPointer);
    };
  }, [follow, pointerRangePx, sizePx]);

  return (
    <span
      className={`${styles.boopHost} ${!interactive ? styles.boopStatic : ''} ${className ?? ''}`}
      data-boop-head={config.headShape}
      data-boop-skin={config.skin ?? ''}
      data-boop-mood={effectiveMood}
    >
      <BoopFace
        ref={ref}
        size={sizePx}
        view="3d"
        headShape={config.headShape}
        skin={config.skin}
        color={config.skin ? undefined : config.color}
        autoSleep={0}
        pointerFollow={follow}
        petting={interactive}
        pressSqueeze={interactive}
        antennaDrag={interactive}
        idleGaze={(interactive || follow) && !reduced}
        motion={reduced ? 'reduce' : 'auto'}
        onReady={handleReady}
      />
    </span>
  );
};
