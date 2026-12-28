/**
 * Active character pack state: combines the optional build-time pack (`virtual:character-pack`,
 * `null` in Zero-Character Core builds) with the runtime snapshot (`character.getActivePack`)
 * and live hot-swap notifications (`character.packChanged`).
 */
import type { PackMapping } from '@nomi-ai/character-contract';
import { useSyncExternalStore } from 'react';
import bundledPack from 'virtual:character-pack';

import { api, hasTransport, hostAssetUrl } from '../services/api';

export type CharacterPackMode = 'rive' | 'sprite' | 'static';

export interface HitboxRegion {
  top: number;
  bottom: number;
  left: number;
  right: number;
}

export interface PackHitboxes {
  regions: Record<string, HitboxRegion>;
  bubbleAnchor?: { x: number; y: number };
}

/** Character copy of one language (`locales/<lang>.json` of the pack). */
export interface CharacterLocaleLines {
  lines?: Record<string, string>;
}

export type CharacterPackSource = 'userData' | 'plugin' | 'resources' | 'builtin' | 'none';

export interface CharacterPackOverlay {
  source: CharacterPackSource;
  id: string | null;
  pluginId?: string | null;
  uid?: string | null;
  previewUrl?: string | null;
  mode: string | null;
  /** Character full name per UI language (persona.json / locales/en.json persona) */
  displayName?: { zh: string; en: string } | null;
  /** Character short name per UI language */
  shortName?: { zh: string; en: string } | null;
  riveUrl: string | null;
  staticUrl: string | null;
  voiceBaseUrl: string | null;
  /** Null unless the overlay ships sprite/manifest.json. */
  spriteManifestUrl: string | null;
  hitboxes: PackHitboxes | null;
  rive: { artboard: string; stateMachine: string } | null;
  /** Character copy per language */
  locales?: Partial<Record<string, CharacterLocaleLines>> | null;
  /** Semantic → resource mapping (mapping.json); null when the pack has none. */
  mapping?: PackMapping | null;
  /** Expressions the pack declares (manifest.capabilities.expressions). */
  expressions?: string[] | null;
}

/** Optional pack bundled at build time (`null` in Zero-Character Core builds). */
export const BUNDLED_PACK = bundledPack;

function bundledUrl(rel: string | null | undefined): string | null {
  return BUNDLED_PACK && rel ? `${BUNDLED_PACK.base}${rel}` : null;
}

function bundledHitboxes(): PackHitboxes | null {
  if (!BUNDLED_PACK) return null;
  const { hitboxes, bubbleAnchor } = BUNDLED_PACK.layout;
  if (!hitboxes) return null;
  return {
    regions: hitboxes as Record<string, HitboxRegion>,
    ...(bubbleAnchor ? { bubbleAnchor } : {}),
  };
}

let overlay: CharacterPackOverlay | null = null;
let lastSource: CharacterPackSource | null = null;
let overlayLoaded = false;
let overlayPromise: Promise<void> | null = null;
let unsubscribePackChanged: (() => void) | null = null;
let overlayEpoch = 0;
const overlayListeners = new Set<() => void>();

function notifyOverlayListeners(): void {
  overlayEpoch += 1;
  for (const fn of overlayListeners) fn();
}

function withHostUrls(snap: CharacterPackOverlay): CharacterPackOverlay {
  const u = (v: string | null | undefined): string | null => (v ? hostAssetUrl(v) : (v ?? null));
  return {
    ...snap,
    previewUrl: u(snap.previewUrl),
    riveUrl: u(snap.riveUrl),
    staticUrl: u(snap.staticUrl),
    voiceBaseUrl: u(snap.voiceBaseUrl),
    spriteManifestUrl: u(snap.spriteManifestUrl),
  };
}

function applySnapshot(snap: CharacterPackOverlay | null): void {
  if (!snap) {
    overlay = null;
    lastSource = null;
  } else {
    lastSource = snap.source;
    overlay = snap.source !== 'builtin' && snap.source !== 'none' ? withHostUrls(snap) : null;
  }
  overlayLoaded = true;
  notifyOverlayListeners();
}

function apiGetActive(): Promise<CharacterPackOverlay | null> {
  if (!hasTransport()) return Promise.resolve(null);
  return api.character.getActivePack().then(
    (snap): CharacterPackOverlay => snap,
    () => null,
  );
}

/** Fetch active character pack snapshot once and subscribe to hot-swap changes. */
export function ensureCharacterPackOverlay(): Promise<void> {
  if (hasTransport() && !unsubscribePackChanged) {
    unsubscribePackChanged = api.on('character.packChanged', (snap) => {
      applySnapshot(snap);
    });
  }
  if (overlayLoaded) return Promise.resolve();
  if (!overlayPromise) {
    overlayPromise = apiGetActive().then((snap) => {
      applySnapshot(snap);
    });
  }
  return overlayPromise;
}

/** Subscribe to overlay readiness / hot-swap changes. */
export function subscribeCharacterPackOverlay(listener: () => void): () => void {
  overlayListeners.add(listener);
  void ensureCharacterPackOverlay();
  return () => {
    overlayListeners.delete(listener);
  };
}

export function isCharacterPackOverlayReady(): boolean {
  return overlayLoaded;
}

export function getCharacterPackEpoch(): number {
  return overlayEpoch;
}

/** Test / HMR helper */
export function resetCharacterPackOverlayForTest(): void {
  unsubscribePackChanged?.();
  unsubscribePackChanged = null;
  overlay = null;
  lastSource = null;
  overlayLoaded = false;
  overlayPromise = null;
  notifyOverlayListeners();
}

/**
 * React: true once active pack IPC has settled (overlay, plugin, builtin, or none).
 */
export function useCharacterPackReady(): boolean {
  const epoch = useSyncExternalStore(
    subscribeCharacterPackOverlay,
    () => (overlayLoaded ? overlayEpoch : -1),
    () => 0,
  );
  return epoch >= 0;
}

export function getOverlay(): CharacterPackOverlay | null {
  return overlay;
}

/** True when a valid character pack is currently active (either plugin/overlay or build-time pack). */
export function hasActiveCharacter(): boolean {
  if (overlay && overlay.source !== 'none' && !!overlay.id) return true;
  if (lastSource === 'none') return false;
  return BUNDLED_PACK !== null;
}

export function getCharacterId(): string {
  return overlay?.id || BUNDLED_PACK?.id || '';
}

export function getCharacterMode(): CharacterPackMode {
  const m = (overlay?.mode || BUNDLED_PACK?.mode || 'static') as CharacterPackMode;
  return m === 'sprite' || m === 'static' || m === 'rive' ? m : 'static';
}

/** Prompt clips are zh only (contract: zh is the one required voice locale). */
export function getPromptClipBase(): string {
  if (overlay?.voiceBaseUrl) return overlay.voiceBaseUrl;
  if (BUNDLED_PACK) return `${BUNDLED_PACK.base}${BUNDLED_PACK.assets.voiceDir}/zh/`;
  return '';
}

/** Rive file + artboard / state machine; a pack that names neither gets the file's defaults. */
export function getRiveConfig(): { src: string; artboard?: string; stateMachine?: string } {
  const artboard = overlay?.rive?.artboard || BUNDLED_PACK?.rive?.artboard || undefined;
  const stateMachine = overlay?.rive?.stateMachine || BUNDLED_PACK?.rive?.stateMachine || undefined;
  return {
    src: overlay?.riveUrl || bundledUrl(BUNDLED_PACK?.assets.rive) || '',
    artboard,
    stateMachine,
  };
}

export function getStaticSrc(): string {
  return overlay?.staticUrl || bundledUrl(BUNDLED_PACK?.assets.static) || '';
}

/** Overlay sprite manifest when the pack ships one, otherwise the caller's built-in path. */
export function getSpriteManifestPath(fallback: string): string {
  return overlay?.spriteManifestUrl || fallback;
}

/** Active hitboxes: overlay → bundled pack → null (caller uses heuristic). */
export function getHitboxes(): PackHitboxes | null {
  return overlay ? overlay.hitboxes : bundledHitboxes();
}

/** Character copy of the active pack (overlay locales replace the bundled ones). */
export function getCharacterLocales(): Partial<Record<string, CharacterLocaleLines>> {
  return overlay ? (overlay.locales ?? {}) : (BUNDLED_PACK?.locales ?? {});
}

/**
 * True when prompt clips / character voice defaults apply to this model name.
 */
export function isActivePackModel(modelName: string | null | undefined): boolean {
  const name = (modelName ?? '').toLowerCase();
  if (!name) return false;
  const activeId = getCharacterId().toLowerCase();
  if (activeId && name === activeId) return true;
  return !!BUNDLED_PACK && name === BUNDLED_PACK.id.toLowerCase();
}
