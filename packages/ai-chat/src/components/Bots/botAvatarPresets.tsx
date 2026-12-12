import { ENDPOINT_GLYPHS, t } from '@nomi-ai/ui';
import React from 'react';

export interface BrandAvatarPreset {
  id: string;
  tileTop: string;
  tileBottom: string;
  tileStroke?: string;
  mainStroke: string;
  accentStroke: string;
  starFill: string;
}

export const BRAND_AVATAR_PRESETS: readonly BrandAvatarPreset[] = [
  {
    id: 'nomi:0',
    tileTop: '#FFF7EE',
    tileBottom: '#F7DFC6',
    mainStroke: '#33291F',
    accentStroke: '#F7A67C',
    starFill: '#FB9466',
  },
  {
    id: 'nomi:1',
    tileTop: '#FFF1EA',
    tileBottom: '#FFD2BD',
    mainStroke: '#4A2518',
    accentStroke: '#FF7B54',
    starFill: '#FF5722',
  },
  {
    id: 'nomi:2',
    tileTop: '#2E3440',
    tileBottom: '#14171D',
    tileStroke: '#3B4252',
    mainStroke: '#F8FAFC',
    accentStroke: '#F59E0B',
    starFill: '#FBBF24',
  },
  {
    id: 'nomi:3',
    tileTop: '#EBFCF5',
    tileBottom: '#BCEFE0',
    mainStroke: '#134E4A',
    accentStroke: '#2DD4BF',
    starFill: '#14B8A6',
  },
  {
    id: 'nomi:4',
    tileTop: '#EFF5FF',
    tileBottom: '#C7DFFF',
    mainStroke: '#1E3A8A',
    accentStroke: '#60A5FA',
    starFill: '#3B82F6',
  },
  {
    id: 'nomi:5',
    tileTop: '#F6F1FF',
    tileBottom: '#DCD0FF',
    mainStroke: '#4C1D95',
    accentStroke: '#A78BFA',
    starFill: '#8B5CF6',
  },
];

// Atlas row order must stay stable even when the CLI catalog is reordered.
export const CARTOON_AVATAR_PRESETS = [
  'owl',
  'cat',
  'fox',
  'bear',
  'penguin',
  'shiba',
  'bot',
  'star',
].map((name, row) => ({ id: 'cartoon:' + name, row }));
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

export function renderBrandAvatarSvg(
  preset: BrandAvatarPreset,
  uid: string,
  className?: string,
  starTwinkleClass?: string,
  twinkleDelay = '0s',
): React.ReactNode {
  const glyph = ENDPOINT_GLYPHS.nomi;
  return (
    <svg viewBox="0 0 16 16" className={className} focusable="false">
      <defs>
        <linearGradient id={`${uid}-tile`} x1="0%" y1="0%" x2="100%" y2="100%">
          <stop offset="0%" stopColor={preset.tileTop} />
          <stop offset="100%" stopColor={preset.tileBottom} />
        </linearGradient>
      </defs>
      <rect
        width="16"
        height="16"
        rx="4"
        fill={`url(#${uid}-tile)`}
        {...(preset.tileStroke ? { stroke: preset.tileStroke, strokeWidth: 0.6 } : {})}
      />
      <path
        d="M2 2.4C4.8 1.2 11.2 1.2 14 2.4C14 4.2 11.5 5 8 5C4.5 5 2 4.2 2 2.4Z"
        fill="rgba(255,255,255,0.34)"
      />
      {glyph.paths.map((p, i) => {
        const stroke =
          p.stroke === '#33291F'
            ? preset.mainStroke
            : p.stroke === '#F7A67C'
              ? preset.accentStroke
              : p.stroke;
        const fill = p.fill === '#FB9466' ? preset.starFill : (p.fill ?? 'none');
        const isStar = p.fill === '#FB9466';
        return (
          <path
            key={i}
            d={p.d}
            transform={p.transform}
            fill={fill}
            stroke={stroke}
            strokeWidth={p.strokeWidth}
            strokeLinecap="round"
            strokeLinejoin="round"
            className={isStar ? starTwinkleClass : undefined}
            style={isStar ? { animationDelay: twinkleDelay } : undefined}
          />
        );
      })}
    </svg>
  );
}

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
