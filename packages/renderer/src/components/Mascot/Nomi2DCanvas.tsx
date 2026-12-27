import { AvatarStage, type AvatarWindowHost } from '@nomi-ai/avatar-runtime';
import { perfMark } from '@nomi-ai/ui';
import riveWasmUrl from '@rive-app/canvas-lite/rive.wasm?url';
import React, { useEffect, useMemo, useState } from 'react';

import { currentAvatarCharacter, resolveBundledAsset } from '../../avatar/character';
import { avatarEvents } from '../../avatar/events';
import { handleAvatarInteraction, reportAvatarEvent } from '../../avatar/interaction';
import { createMascotWindowHost } from '../../avatar/windowHost';
import {
  getCharacterPackEpoch,
  getOverlay,
  hasActiveCharacter,
  subscribeCharacterPackOverlay,
  useCharacterPackReady,
} from '../../mascot/characterConfig';
import {
  bundledRiveIsRemote,
  loadStaticArtUrl,
  useMascotRenderer,
  useRemoteRiveUrl,
} from '../../mascot/rendererChoice';
import { hasWindowHost } from '../../services/api';

export interface Nomi2DCanvasProps {
  /** URL of the sprite manifest used by the fallback renderer. */
  manifestPath: string;
}

const DEV = process.env.NODE_ENV === 'development';

/**
 * Mascot window → avatar-runtime adapter: waits for the active character pack snapshot
 * (plugin / userData overlay / optional OEM bundled pack), mounts `AvatarStage`, and
 * live-swaps whenever `character.packChanged` fires.
 */
export const Nomi2DCanvas: React.FC<Nomi2DCanvasProps> = ({ manifestPath }) => {
  const overlayReady = useCharacterPackReady();
  const [packEpoch, setPackEpoch] = useState(getCharacterPackEpoch);
  useEffect(() => subscribeCharacterPackOverlay(() => setPackEpoch(getCharacterPackEpoch())), []);
  const renderer = useMascotRenderer();
  const active = overlayReady && hasActiveCharacter();
  const overlay = getOverlay();
  const remoteRive = active && !overlay && bundledRiveIsRemote();
  const riveUrl = useRemoteRiveUrl(remoteRive && renderer === 'rive');
  const wantStatic = renderer === 'svg' || (renderer === 'rive' && remoteRive && !riveUrl);
  const staticArt = useStaticArt(active && !overlay);
  const character = useMemo(() => {
    void packEpoch;
    if (!overlayReady || !renderer || !hasActiveCharacter()) return null;
    const base = currentAvatarCharacter(manifestPath);
    if (overlay) {
      // Self-contained Rive plugin packs also carry static/character.svg: use it in default svg mode!
      if (renderer === 'svg' && overlay.mode === 'rive' && overlay.staticUrl) {
        return {
          ...base,
          mode: 'static' as const,
          assets: { ...base.assets, static: overlay.staticUrl },
        };
      }
      return base;
    }
    const art = staticArt === 'failed' || staticArt === 'none' ? null : staticArt;
    if (art === null && staticArt !== 'failed' && staticArt !== 'none') return null;
    if (wantStatic && art) {
      return { ...base, mode: 'static' as const, assets: { ...base.assets, static: art } };
    }
    return {
      ...base,
      assets: {
        ...base.assets,
        ...(riveUrl ? { rive: riveUrl } : {}),
        ...(art ? { static: art } : {}),
      },
    };
  }, [overlayReady, packEpoch, overlay, renderer, wantStatic, riveUrl, staticArt, manifestPath]);
  const windowHost = useMemo<AvatarWindowHost | null>(
    () => (hasWindowHost() ? createMascotWindowHost() : null),
    [],
  );

  if (!character) return null;
  return (
    <AvatarStage
      character={character}
      resolveAsset={resolveBundledAsset}
      events={avatarEvents}
      onInteraction={handleAvatarInteraction}
      onAvatarEvent={reportAvatarEvent}
      windowHost={windowHost}
      riveWasmUrl={riveWasmUrl}
      onMark={perfMark}
      debugHandles={DEV}
    />
  );
};

function useStaticArt(wanted: boolean): string | 'none' | 'failed' | null {
  const [url, setUrl] = useState<string | 'none' | 'failed' | null>(null);
  useEffect(() => {
    if (!wanted || url) return;
    let alive = true;
    loadStaticArtUrl()
      .then((u) => alive && setUrl(u ?? 'none'))
      .catch(() => alive && setUrl('failed'));
    return () => {
      alive = false;
    };
  }, [wanted, url]);
  return url;
}

export default Nomi2DCanvas;
