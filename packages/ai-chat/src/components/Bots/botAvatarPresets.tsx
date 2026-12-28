import { t } from '@nomi-ai/ui';
import {
  HEAD_SHAPES,
  SKIN_NAMES,
  SKIN_SERIES,
  SKINS,
  type BoopFaceHeadShape,
  type BoopFaceSkin,
} from 'boopface';

export interface BoopAvatarConfig {
  headShape: BoopFaceHeadShape;
  skin?: BoopFaceSkin;
  color?: string;
}

export interface BoopAvatarPreset extends BoopAvatarConfig {
  id: string;
}

export const BOOPFACE_HEAD_SHAPES = HEAD_SHAPES;
export const BOOPFACE_SKIN_SERIES = SKIN_SERIES;
export const BOOPFACE_SKINS = SKINS;

const HEAD_SHAPE_SET = new Set<string>(HEAD_SHAPES);
const SKIN_SET = new Set<string>(SKIN_NAMES);
const HEX_COLOR_RE = /^#(?:[0-9a-f]{3}|[0-9a-f]{6})$/i;

export function encodeBoopAvatar(cfg: BoopAvatarConfig): string {
  const head = HEAD_SHAPE_SET.has(cfg.headShape) ? cfg.headShape : 'original';
  if (cfg.skin && SKIN_SET.has(cfg.skin)) {
    return `boop:${head}:${cfg.skin}`;
  }
  if (cfg.color && HEX_COLOR_RE.test(cfg.color)) {
    return `boop:${head}:${cfg.color.toLowerCase()}`;
  }
  return `boop:${head}`;
}

export function parseBoopAvatar(icon?: string): BoopAvatarConfig | null {
  if (!icon || !icon.startsWith('boop:')) return null;
  const parts = icon.split(':');
  const rawHead = parts[1] ?? '';
  const headShape: BoopFaceHeadShape = HEAD_SHAPE_SET.has(rawHead)
    ? (rawHead as BoopFaceHeadShape)
    : 'original';
  const rawStyle = parts[2];
  if (rawStyle && SKIN_SET.has(rawStyle)) {
    return { headShape, skin: rawStyle as BoopFaceSkin };
  }
  if (rawStyle && HEX_COLOR_RE.test(rawStyle)) {
    return { headShape, color: rawStyle.toLowerCase() };
  }
  return { headShape };
}

const CURATED_BOOP_PRESETS: readonly BoopAvatarConfig[] = [
  { headShape: 'original', skin: '301' }, // Gummy Blue
  { headShape: 'bot', skin: '911' }, // Metal Ice Blue
  { headShape: 'cat', skin: '2101' }, // Orange Cat
  { headShape: 'cloud', skin: '201' }, // Ice Glass Blue
  { headShape: 'retro-bot', skin: '1901' }, // Terminal Green CRT
  { headShape: 'flower', skin: '708' }, // Gradient Sakura
  { headShape: 'ghost', skin: '1301' }, // Clear Aurora
  { headShape: 'helmet', skin: '101' }, // Glaze Black
  { headShape: 'pillow', skin: '305' }, // Gummy Pink
  { headShape: 'alien', skin: '609' }, // Jelly Prism Lime
  { headShape: 'fire', skin: '906' }, // Metal Cosmic Orange
  { headShape: 'water', skin: '701' }, // Gradient Ocean
];

export const BOOPFACE_AVATAR_PRESETS: readonly BoopAvatarPreset[] = CURATED_BOOP_PRESETS.map(
  (cfg) => ({
    ...cfg,
    id: encodeBoopAvatar(cfg),
  }),
);

export function hashAvatarSeed(seed: string): number {
  let h = 2166136261;
  for (let i = 0; i < seed.length; i++) {
    h ^= seed.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

export function defaultBoopAvatarId(index: number): string {
  const len = BOOPFACE_AVATAR_PRESETS.length;
  const safe = ((Math.trunc(index) % len) + len) % len;
  return BOOPFACE_AVATAR_PRESETS[safe]!.id;
}

export function defaultBoopAvatarForSeed(seed: string): BoopAvatarPreset {
  const h = hashAvatarSeed(seed || 'bot');
  return BOOPFACE_AVATAR_PRESETS[h % BOOPFACE_AVATAR_PRESETS.length]!;
}

export function randomBoopAvatarId(): string {
  const head = HEAD_SHAPES[Math.floor(Math.random() * HEAD_SHAPES.length)] ?? 'original';
  const skin = SKIN_NAMES[Math.floor(Math.random() * SKIN_NAMES.length)];
  return encodeBoopAvatar({ headShape: head, skin });
}

// Atlas row order must stay stable even when the CLI catalog is reordered.
export const PET_AVATAR_PRESETS = [
  'claude',
  'codex',
  'dsh',
  'grok',
  'gemini',
  'kimi',
  'minimax',
  'antigravity',
  'cursor',
].map((cli, row) => ({ id: 'pet:' + cli, cli, row }));

const MAX_AVATAR_BYTES = 5 * 1024 * 1024;

export async function processAvatarFile(file: File): Promise<string> {
  if (!file.type.startsWith('image/')) {
    throw new Error(String(t('ui.bots.avatar-upload-invalid')));
  }
  if (file.size > MAX_AVATAR_BYTES) {
    throw new Error(String(t('ui.bots.avatar-upload-too-large')));
  }

  const rawDataUrl = await new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      if (typeof reader.result === 'string') resolve(reader.result);
      else reject(new Error(String(t('ui.bots.avatar-upload-invalid'))));
    };
    reader.onerror = () => reject(new Error(String(t('ui.bots.avatar-upload-invalid'))));
    reader.readAsDataURL(file);
  });

  if (typeof document === 'undefined' || typeof Image === 'undefined') {
    return rawDataUrl;
  }

  try {
    const cropped = await new Promise<string>((resolve) => {
      const img = new Image();
      img.onload = () => {
        const canvas = document.createElement('canvas');
        canvas.width = 128;
        canvas.height = 128;
        const ctx = canvas.getContext('2d');
        if (!ctx || img.width === 0 || img.height === 0) {
          resolve(rawDataUrl);
          return;
        }
        const side = Math.min(img.width, img.height);
        const sx = (img.width - side) / 2;
        const sy = (img.height - side) / 2;
        ctx.drawImage(img, sx, sy, side, side, 0, 0, 128, 128);
        try {
          const out = canvas.toDataURL('image/webp', 0.88);
          resolve(out.startsWith('data:image/') ? out : rawDataUrl);
        } catch {
          resolve(rawDataUrl);
        }
      };
      img.onerror = () => resolve(rawDataUrl);
      img.src = rawDataUrl;
    });
    return cropped;
  } catch {
    return rawDataUrl;
  }
}
