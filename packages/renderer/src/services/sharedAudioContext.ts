/**
 * Shared idle-suspending AudioContext for mascot TTS lip-sync and SFX playback.
 * Avoids spinning up two separate WebAudio threads/sinks in the companion window.
 */
const IDLE_SUSPEND_MS = 15_000;

let sharedCtx: AudioContext | null = null;
let suspendTimer: ReturnType<typeof setTimeout> | undefined;

export function getSharedAudioContext(): AudioContext | null {
  try {
    if (!sharedCtx) {
      const AC =
        window.AudioContext ||
        (window as unknown as { webkitAudioContext: typeof AudioContext }).webkitAudioContext;
      if (!AC) return null;
      sharedCtx = new AC();
    }
    cancelSharedAudioSuspend();
    return sharedCtx;
  } catch {
    return null;
  }
}

export function cancelSharedAudioSuspend(): void {
  if (suspendTimer !== undefined) {
    clearTimeout(suspendTimer);
    suspendTimer = undefined;
  }
}

export function scheduleSharedAudioSuspend(delayMs = IDLE_SUSPEND_MS): void {
  cancelSharedAudioSuspend();
  suspendTimer = setTimeout(() => {
    suspendTimer = undefined;
    if (sharedCtx?.state === 'running') {
      void sharedCtx.suspend().catch(() => undefined);
    }
  }, delayMs);
}
