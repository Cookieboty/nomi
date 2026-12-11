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

export interface AvatarSvgAnimClasses {
  eyeBlink?: string;
  starTwinkle?: string;
  beaconPulse?: string;
}

export interface CartoonAvatarPreset {
  id: string;
  bgTop: string;
  bgBottom: string;
  render: (uid: string, anim: AvatarSvgAnimClasses, blinkDelay: string) => React.ReactNode;
}

export const CARTOON_AVATAR_PRESETS: readonly CartoonAvatarPreset[] = [
  {
    id: 'cartoon:owl',
    bgTop: '#EAF5FF',
    bgBottom: '#C2E0FF',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <radialGradient id={`${uid}-body`} cx="38%" cy="30%" r="70%">
            <stop offset="0%" stopColor="#948BFF" />
            <stop offset="65%" stopColor="#6D62E4" />
            <stop offset="100%" stopColor="#4B3FB8" />
          </radialGradient>
        </defs>
        <ellipse cx="18" cy="30.2" rx="8.5" ry="2.2" fill="rgba(30,41,59,0.16)" />
        <path
          d="M9 12L13 8L16 11H20L23 8L27 12V24.5C27 27.8 23 30 18 30C13 30 9 27.8 9 24.5V12Z"
          fill={`url(#${uid}-body)`}
        />
        <ellipse cx="18" cy="24.8" rx="5.2" ry="3.6" fill="rgba(255,255,255,0.22)" />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="14" cy="17.5" r="4.2" fill="#FFFFFF" />
          <circle cx="22" cy="17.5" r="4.2" fill="#FFFFFF" />
          <circle cx="14.5" cy="17.5" r="1.9" fill="#1F2937" />
          <circle cx="21.5" cy="17.5" r="1.9" fill="#1F2937" />
          <circle cx="15.2" cy="16.7" r="0.7" fill="#FFFFFF" />
          <circle cx="22.2" cy="16.7" r="0.7" fill="#FFFFFF" />
        </g>
        <path d="M16.2 21L18 24.2L19.8 21H16.2Z" fill="#FBBF24" />
      </>
    ),
  },
  {
    id: 'cartoon:cat',
    bgTop: '#FFF0F2',
    bgBottom: '#FFD0D8',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <radialGradient id={`${uid}-body`} cx="35%" cy="28%" r="72%">
            <stop offset="0%" stopColor="#FFB48A" />
            <stop offset="65%" stopColor="#FF8F5E" />
            <stop offset="100%" stopColor="#E56835" />
          </radialGradient>
        </defs>
        <ellipse cx="18" cy="29.8" rx="8.5" ry="2.2" fill="rgba(124,45,18,0.16)" />
        <path
          d="M8 14L10 7L15 11H21L26 7L28 14C29 21 25 29 18 29C11 29 7 21 8 14Z"
          fill={`url(#${uid}-body)`}
        />
        <ellipse cx="11.5" cy="20.5" rx="2.1" ry="1.2" fill="rgba(244,63,94,0.35)" />
        <ellipse cx="24.5" cy="20.5" rx="2.1" ry="1.2" fill="rgba(244,63,94,0.35)" />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="14" cy="17.8" r="1.9" fill="#292524" />
          <circle cx="22" cy="17.8" r="1.9" fill="#292524" />
          <circle cx="14.6" cy="17.1" r="0.65" fill="#FFFFFF" />
          <circle cx="22.6" cy="17.1" r="0.65" fill="#FFFFFF" />
        </g>
        <ellipse cx="18" cy="21.4" rx="2.5" ry="1.6" fill="#FFF1F2" />
        <path d="M17 20.6H19L18 22.1Z" fill="#F43F5E" />
      </>
    ),
  },
  {
    id: 'cartoon:fox',
    bgTop: '#FFF6EA',
    bgBottom: '#FFE0B8',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <radialGradient id={`${uid}-body`} cx="35%" cy="28%" r="72%">
            <stop offset="0%" stopColor="#FF9770" />
            <stop offset="65%" stopColor="#FF6A3D" />
            <stop offset="100%" stopColor="#D9451E" />
          </radialGradient>
        </defs>
        <ellipse cx="18" cy="29.8" rx="8.5" ry="2.2" fill="rgba(124,45,18,0.16)" />
        <path
          d="M7.5 13L10.5 7L15.5 12H20.5L25.5 7L28.5 13C28.5 22 23.5 29 18 29C12.5 29 7.5 22 7.5 13Z"
          fill={`url(#${uid}-body)`}
        />
        <path
          d="M9.5 19C12 19 15 22 18 28C21 22 24 19 26.5 19C25.5 24 22 28.5 18 29C14 28.5 10.5 24 9.5 19Z"
          fill="#FFF9F2"
        />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="14" cy="17.5" r="1.8" fill="#1C1917" />
          <circle cx="22" cy="17.5" r="1.8" fill="#1C1917" />
          <circle cx="14.6" cy="16.8" r="0.6" fill="#FFFFFF" />
          <circle cx="22.6" cy="16.8" r="0.6" fill="#FFFFFF" />
        </g>
        <circle cx="18" cy="23.5" r="1.6" fill="#1C1917" />
      </>
    ),
  },
  {
    id: 'cartoon:bear',
    bgTop: '#EBFCF5',
    bgBottom: '#BEEFD9',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <radialGradient id={`${uid}-body`} cx="36%" cy="28%" r="72%">
            <stop offset="0%" stopColor="#CFA07E" />
            <stop offset="65%" stopColor="#B67F5B" />
            <stop offset="100%" stopColor="#855638" />
          </radialGradient>
        </defs>
        <ellipse cx="18" cy="29.8" rx="8.8" ry="2.2" fill="rgba(68,40,20,0.16)" />
        <circle cx="11" cy="11.5" r="4.2" fill="#9E6B4B" />
        <circle cx="25" cy="11.5" r="4.2" fill="#9E6B4B" />
        <circle cx="18" cy="19" r="10.2" fill={`url(#${uid}-body)`} />
        <ellipse cx="18" cy="21.5" rx="4.6" ry="3.6" fill="#FDE6C4" />
        <ellipse cx="12.2" cy="20" rx="1.8" ry="1.1" fill="rgba(244,114,182,0.35)" />
        <ellipse cx="23.8" cy="20" rx="1.8" ry="1.1" fill="rgba(244,114,182,0.35)" />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="14" cy="17" r="1.7" fill="#271B12" />
          <circle cx="22" cy="17" r="1.7" fill="#271B12" />
          <circle cx="14.5" cy="16.4" r="0.6" fill="#FFFFFF" />
          <circle cx="22.5" cy="16.4" r="0.6" fill="#FFFFFF" />
        </g>
        <ellipse cx="18" cy="20.6" rx="1.8" ry="1.2" fill="#271B12" />
      </>
    ),
  },
  {
    id: 'cartoon:penguin',
    bgTop: '#EDF7FF',
    bgBottom: '#C2E5FF',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <radialGradient id={`${uid}-body`} cx="35%" cy="28%" r="72%">
            <stop offset="0%" stopColor="#4B6A7E" />
            <stop offset="65%" stopColor="#2F4858" />
            <stop offset="100%" stopColor="#1A2B36" />
          </radialGradient>
        </defs>
        <ellipse cx="18" cy="29.8" rx="8.8" ry="2.2" fill="rgba(15,23,42,0.18)" />
        <circle cx="18" cy="19" r="10.5" fill={`url(#${uid}-body)`} />
        <path
          d="M10.5 19.5C10.5 15 13.5 12.5 18 12.5C22.5 12.5 25.5 15 25.5 19.5C25.5 25 22.5 28.8 18 28.8C13.5 28.8 10.5 25 10.5 19.5Z"
          fill="#FFFFFF"
        />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="14.3" cy="18" r="1.7" fill="#1E293B" />
          <circle cx="21.7" cy="18" r="1.7" fill="#1E293B" />
          <circle cx="14.9" cy="17.3" r="0.6" fill="#FFFFFF" />
          <circle cx="22.3" cy="17.3" r="0.6" fill="#FFFFFF" />
        </g>
        <path d="M16 20.5H20L18 23.4Z" fill="#F59E0B" />
      </>
    ),
  },
  {
    id: 'cartoon:shiba',
    bgTop: '#FFF9E5',
    bgBottom: '#FFEAA8',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <radialGradient id={`${uid}-body`} cx="35%" cy="28%" r="72%">
            <stop offset="0%" stopColor="#F5B06B" />
            <stop offset="65%" stopColor="#E08E45" />
            <stop offset="100%" stopColor="#B86925" />
          </radialGradient>
        </defs>
        <ellipse cx="18" cy="29.8" rx="8.5" ry="2.2" fill="rgba(120,53,15,0.16)" />
        <path
          d="M8.5 14L11 7.5L15.5 11.5H20.5L25 7.5L27.5 14C28.5 21.5 24 29 18 29C12 29 7.5 21.5 8.5 14Z"
          fill={`url(#${uid}-body)`}
        />
        <path
          d="M10.5 20.5C12.5 17.5 23.5 17.5 25.5 20.5C25.5 25.5 22 29 18 29C14 29 10.5 25.5 10.5 20.5Z"
          fill="#FFFBEB"
        />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="14" cy="17.5" r="1.7" fill="#292524" />
          <circle cx="22" cy="17.5" r="1.7" fill="#292524" />
          <circle cx="14.5" cy="16.9" r="0.6" fill="#FFFFFF" />
          <circle cx="22.5" cy="16.9" r="0.6" fill="#FFFFFF" />
        </g>
        <circle cx="18" cy="21" r="1.7" fill="#292524" />
      </>
    ),
  },
  {
    id: 'cartoon:bot',
    bgTop: '#F4F0FF',
    bgBottom: '#DDD2FF',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <linearGradient id={`${uid}-body`} x1="0%" y1="0%" x2="100%" y2="100%">
            <stop offset="0%" stopColor="#8A84FF" />
            <stop offset="60%" stopColor="#635BFF" />
            <stop offset="100%" stopColor="#4338CA" />
          </linearGradient>
        </defs>
        <ellipse cx="18" cy="29.8" rx="8.8" ry="2.2" fill="rgba(49,46,129,0.18)" />
        <line
          x1="18"
          y1="6.5"
          x2="18"
          y2="10.5"
          stroke="#635BFF"
          strokeWidth="2.2"
          strokeLinecap="round"
        />
        <circle cx="18" cy="6" r="2.2" fill="#FF6200" className={anim.beaconPulse} />
        <rect x="8.5" y="10.5" width="19" height="17" rx="5.5" fill={`url(#${uid}-body)`} />
        <rect x="11.5" y="14.5" width="13" height="7" rx="3.5" fill="#1E1B4B" />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="15" cy="18" r="1.7" fill="#38BDF8" />
          <circle cx="21" cy="18" r="1.7" fill="#38BDF8" />
          <circle cx="15.5" cy="17.4" r="0.55" fill="#E0F2FE" />
          <circle cx="21.5" cy="17.4" r="0.55" fill="#E0F2FE" />
        </g>
      </>
    ),
  },
  {
    id: 'cartoon:star',
    bgTop: '#FFF9DB',
    bgBottom: '#FFE68A',
    render: (uid, anim, blinkDelay) => (
      <>
        <defs>
          <radialGradient id={`${uid}-body`} cx="36%" cy="30%" r="72%">
            <stop offset="0%" stopColor="#FFD166" />
            <stop offset="65%" stopColor="#FF9F1C" />
            <stop offset="100%" stopColor="#D97706" />
          </radialGradient>
        </defs>
        <ellipse cx="18" cy="29.8" rx="8.2" ry="2" fill="rgba(146,64,14,0.16)" />
        <path
          d="M18 6.5L21.3 13.2L28.7 14.3L23.3 19.5L24.6 26.8L18 23.4L11.4 26.8L12.7 19.5L7.3 14.3L14.7 13.2Z"
          fill={`url(#${uid}-body)`}
          stroke="#F59E0B"
          strokeWidth="1.5"
          strokeLinejoin="round"
        />
        <g className={anim.eyeBlink} style={{ animationDelay: blinkDelay }}>
          <circle cx="15.4" cy="17.5" r="1.5" fill="#FFFFFF" />
          <circle cx="20.6" cy="17.5" r="1.5" fill="#FFFFFF" />
          <circle cx="15.6" cy="17.6" r="0.7" fill="#78350F" />
          <circle cx="20.8" cy="17.6" r="0.7" fill="#78350F" />
        </g>
      </>
    ),
  },
];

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
