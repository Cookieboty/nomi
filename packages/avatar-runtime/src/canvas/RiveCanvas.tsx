import { Alignment, Fit, Layout, Rive, RuntimeLoader } from '@rive-app/canvas-lite';
import React, { useEffect, useMemo, useRef, useState } from 'react';

import { createRiveBackend } from '../backends/rive';
import { useAvatarContext } from '../host';
import { characterBox } from '../spriteLayout';

import MascotInteractionLayerLite, { type SpriteGeometry } from './InteractionLite';

export interface RiveCanvasProps {
  /** URL of the high-fidelity .riv (the character's `assets.rive`, resolved). */
  src: string;
  /** Artboard / state machine of the scene (manifest `rive`); Rive's defaults when absent. */
  artboard?: string;
  stateMachine?: string;
  style?: React.CSSProperties;
  /**
   * Called once when Rive cannot start (wasm compile / fetch failure, .riv load error, constructor
   * throw, or no load within RIVE_LOAD_TIMEOUT_MS). The host swaps in the layered 2D renderer.
   */
  onFailure?: (reason: string) => void;
}

/** Rive normally loads in a few seconds even on software rendering; beyond this we fall back. */
export const RIVE_LOAD_TIMEOUT_MS = 20_000;

/**
 * Window-space geometry of the character, measured from the live layout every time it is read.
 * Interaction reports the body box to the main process, which uses it as the feet anchor while
 * the window is being resized (wheel zoom). A cached copy that is only refreshed by a
 * ResizeObserver lags one resize behind the window and makes the anchor drift.
 */
function measureGeometry(wrap: HTMLElement | null): SpriteGeometry {
  if (!wrap) return { head: null, body: null, box: null };
  const b = characterBox(wrap.clientWidth, wrap.clientHeight);
  if (b.w <= 0 || b.h <= 0) return { head: null, body: null, box: null };
  const r = wrap.getBoundingClientRect();
  const left = r.left + b.x;
  const top = r.top + b.y;
  const right = left + b.w;
  const bottom = top + b.h;
  const box = { left, right, top, bottom };
  return {
    head: {
      left: left + b.w * 0.16,
      right: right - b.w * 0.16,
      top: top + b.h * 0.04,
      bottom: top + b.h * 0.42,
    },
    body: box,
    box,
  };
}

/**
 * Rive renderer. The host passes the wasm URL it bundles (`riveWasmUrl`) — the runtime's default
 * CDN URL would be blocked by the app CSP (connect-src 'self') — and the page CSP needs
 * 'wasm-unsafe-eval' for it to compile (see docs/brand/rive-complete.md).
 */
export const RiveCanvas: React.FC<RiveCanvasProps> = ({
  src: resolvedSrc,
  artboard,
  stateMachine,
  style,
  onFailure,
}) => {
  const onFailureRef = useRef(onFailure);
  useEffect(() => {
    onFailureRef.current = onFailure;
  });
  const { riveWasmUrl, mark, debugHandles, runtime } = useAvatarContext();
  const wrapRef = useRef<HTMLDivElement>(null);
  const canvasRef = useRef<HTMLCanvasElement>(null);
  const geomCacheRef = useRef<{ value: SpriteGeometry; at: number; dirty: boolean }>({
    value: { head: null, body: null, box: null },
    at: 0,
    dirty: true,
  });
  const geometry = useMemo(
    () => ({
      get current(): SpriteGeometry {
        const cache = geomCacheRef.current;
        if (cache.dirty || !cache.value.head) {
          cache.value = measureGeometry(wrapRef.current);
          cache.dirty = false;
        }
        return cache.value;
      },
    }),
    [],
  );
  const sceneKey = `${resolvedSrc}\0${stateMachine}\0${artboard}\0${riveWasmUrl ?? ''}`;
  const [errorState, setErrorState] = useState<{ key: string; message: string } | null>(null);
  const error = errorState?.key === sceneKey ? errorState.message : null;

  useEffect(() => {
    const wrap = wrapRef.current;
    const canvas = canvasRef.current;
    if (!wrap || !canvas) return undefined;
    if (riveWasmUrl) RuntimeLoader.setWasmUrl(riveWasmUrl);
    let rive: Rive | null = null;
    let detach: (() => void) | null = null;
    let settled = false;
    let laidOutWidth = -1;
    let laidOutHeight = -1;
    let laidOutDpr = -1;
    let laidOutCanvas = '';
    let loadTimer: ReturnType<typeof setTimeout> | undefined;
    const fail = (reason: string) => {
      if (settled) return;
      settled = true;
      clearTimeout(loadTimer);
      setErrorState({ key: sceneKey, message: reason });
      onFailureRef.current?.(reason);
    };
    const place = (forceSurface = false) => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const b = characterBox(wrap.clientWidth, wrap.clientHeight);
      const canvasKey = `${b.x},${b.y},${b.w},${b.h}`;
      const changed =
        wrap.clientWidth !== laidOutWidth ||
        wrap.clientHeight !== laidOutHeight ||
        dpr !== laidOutDpr ||
        canvasKey !== laidOutCanvas;
      if (!forceSurface && !changed) return;
      Object.assign(canvas.style, {
        left: `${b.x}px`,
        top: `${b.y}px`,
        width: `${b.w}px`,
        height: `${b.h}px`,
      });
      laidOutWidth = wrap.clientWidth;
      laidOutHeight = wrap.clientHeight;
      laidOutDpr = dpr;
      laidOutCanvas = canvasKey;
      // Windows may dispatch resize while a transparent window is only moving.
      // Rebuilding Rive's surface for an unchanged viewport is expensive and
      // accumulates enough work to delay animation and voice playback.
      if (rive && (forceSurface || changed)) {
        rive.resizeDrawingSurfaceToCanvas(dpr);
      }
      geomCacheRef.current.dirty = true;
    };
    place();
    let idleTimer: ReturnType<typeof setTimeout> | undefined;
    let paused = false;
    let lastActivityAt = performance.now();
    const IDLE_PAUSE_MS = 15_000;
    const scheduleIdleCheck = (delay = IDLE_PAUSE_MS) => {
      clearTimeout(idleTimer);
      idleTimer = setTimeout(
        () => {
          const elapsed = performance.now() - lastActivityAt;
          if (elapsed >= IDLE_PAUSE_MS) {
            pauseRive();
          } else {
            scheduleIdleCheck(IDLE_PAUSE_MS - elapsed);
          }
        },
        Math.max(50, delay),
      );
    };
    const pauseRive = () => {
      if (!rive || paused) return;
      paused = true;
      rive.pause();
    };
    const wakeRive = () => {
      if (!rive || document.hidden) return;
      lastActivityAt = performance.now();
      if (paused) {
        paused = false;
        rive.play();
        scheduleIdleCheck(IDLE_PAUSE_MS);
      }
    };
    try {
      rive = new Rive({
        src: resolvedSrc,
        artboard,
        canvas,
        autoplay: true,
        autoBind: true,
        stateMachines: stateMachine,
        layout: new Layout({ fit: Fit.Contain, alignment: Alignment.BottomCenter }),
        onLoad: () => {
          if (settled) return;
          settled = true;
          clearTimeout(loadTimer);
          setErrorState(null);
          // The first load must initialize the drawing surface even though the
          // CSS viewport was measured before Rive existed.
          place(true);
          const backend = createRiveBackend(() => rive?.viewModelInstance, { onWake: wakeRive });
          detach = runtime.registry.attach(backend);
          if (debugHandles) {
            (globalThis as { __nomiMascot?: unknown }).__nomiMascot = backend;
          }
          // same readiness signals the sprite / VRM renderers emit (dev-smoke, startup measurement)
          mark('mascot-model-loaded');
          mark('rive-model-loaded');
        },
        // e2e / diagnostics probe, same contract as the layered rig: <html data-mascot-action="wave">
        // while a named clip plays, empty at rest. The state machine reports `full.<clip>` / `rest`.
        onStateChange: (e) => {
          const names = Array.isArray(e.data) ? (e.data as unknown[]) : [];
          const clip = names.find(
            (n): n is string => typeof n === 'string' && n.startsWith('full.') && n !== 'full.idle',
          );
          runtime.flag('mascotAction', clip ? clip.slice('full.'.length) : '');
        },
        onLoadError: () => fail('Rive load failed'),
      });
      loadTimer = setTimeout(() => fail('Rive did not load in time'), RIVE_LOAD_TIMEOUT_MS);
    } catch (e) {
      fail(`Rive init failed: ${e instanceof Error ? e.message : String(e)}`);
    }
    const onVisibilityChange = () => {
      if (document.hidden) {
        clearTimeout(idleTimer);
        pauseRive();
      } else {
        wakeRive();
      }
    };
    const onWindowResize = () => {
      place();
      wakeRive();
    };
    const onObservedResize = () => place();
    const ro = new ResizeObserver(onObservedResize);
    ro.observe(wrap);
    // window resize events fire before the next frame's rAF callbacks (ResizeObserver runs after
    // them), so the canvas is already placed when the interaction loop reads the geometry
    let dprMql: MediaQueryList | null = null;
    const watchDpr = () => {
      dprMql?.removeEventListener('change', onDprChange);
      if (typeof window.matchMedia !== 'function') return;
      dprMql = window.matchMedia(`(resolution: ${window.devicePixelRatio || 1}dppx)`);
      dprMql.addEventListener('change', onDprChange);
    };
    const onDprChange = () => {
      place();
      wakeRive();
      watchDpr();
    };
    watchDpr();
    window.addEventListener('resize', onWindowResize);
    window.addEventListener('pointermove', wakeRive, { passive: true });
    window.addEventListener('pointerdown', wakeRive, { passive: true });
    window.addEventListener('wheel', wakeRive, { passive: true });
    document.addEventListener('visibilitychange', onVisibilityChange);
    scheduleIdleCheck(IDLE_PAUSE_MS);
    return () => {
      settled = true;
      clearTimeout(loadTimer);
      clearTimeout(idleTimer);
      dprMql?.removeEventListener('change', onDprChange);
      window.removeEventListener('resize', onWindowResize);
      window.removeEventListener('pointermove', wakeRive);
      window.removeEventListener('pointerdown', wakeRive);
      window.removeEventListener('wheel', wakeRive);
      document.removeEventListener('visibilitychange', onVisibilityChange);
      ro.disconnect();
      detach?.();
      rive?.cleanup();
    };
    // mark / debugHandles are stable per stage; the scene only reloads when its source changes
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resolvedSrc, stateMachine, artboard, riveWasmUrl]);

  return (
    <div
      ref={wrapRef}
      data-testid="rive-canvas"
      data-rive-src={resolvedSrc}
      style={{
        width: '100%',
        height: '100%',
        position: 'relative',
        background: 'transparent',
        ...style,
      }}
    >
      <canvas
        ref={canvasRef}
        // Keep the canvas the sole pointer target for both the Rive runtime and
        // InteractionLite.  Explicit pointer-events avoids transparent-window
        // CSS resets in host pages disabling pointerdown/capture on Chromium.
        style={{
          position: 'absolute',
          display: 'block',
          pointerEvents: 'auto',
          touchAction: 'none',
          userSelect: 'none',
        }}
      />
      <MascotInteractionLayerLite
        canvasRef={canvasRef}
        geometry={geometry}
        registry={runtime.registry}
      />
      {error && (
        <div
          style={{
            position: 'absolute',
            inset: 0,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'center',
            color: '#f88',
            fontSize: 13,
          }}
        >
          Rive error: {error}
        </div>
      )}
    </div>
  );
};

export default RiveCanvas;
