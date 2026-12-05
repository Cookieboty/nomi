import {
  CARD_HEIGHT,
  CARD_REPO,
  CARD_SLOGAN,
  CARD_THEME_META,
  CARD_WIDTH,
  DEFAULT_CARD_THEME,
  type CardTheme,
  type PublishedCard,
  type Rarity,
} from '../types';

import { WORDMARK_VIEWBOX, resolveWordmarkPaths, type WordmarkPath } from './wordmark';

export const CARD_PALETTE = {
  ink: '#33291F',
  cream: '#FCEFE1',
  warm: '#6E5F4E',
  orange: '#FB9466',
  orangeDeep: '#F17F4E',
  peach: '#F7A67C',
  peachSoft: '#FDBA94',
  sans: "'PingFang SC', 'Microsoft YaHei', 'Noto Sans SC', 'Noto Sans CJK SC', 'Source Han Sans SC', 'Noto Sans', 'WenQuanYi Micro Hei', sans-serif",
  mono: "ui-monospace, 'SFMono-Regular', 'Cascadia Mono', 'Segoe UI Mono', 'DejaVu Sans Mono', 'Noto Sans Mono', monospace",
} as const;

export const RARITY_ACCENT: Record<Rarity, string> = {
  core: CARD_PALETTE.orangeDeep,
  starlight: CARD_PALETTE.orange,
  board: CARD_PALETTE.peach,
  build: CARD_PALETTE.warm,
  ink: CARD_PALETTE.ink,
};

const SAFE_DATA_IMAGE_RE = /^data:image\/(png|jpeg|jpg|webp|gif);base64,[A-Za-z0-9+/=]+$/;
const STAT_BOX_XS = [73, 227, 381, 535] as const;
const STAT_BOX_W = 142;
const STAT_BOX_H = 104;
const STAT_BOX_Y = 564;

export interface RenderCardOptions {
  /** data:image/(png|jpeg|jpg|webp|gif);base64,… 或 https://avatars.githubusercontent.com/… ；其它地址忽略 */
  avatarHref?: string | null;
  /** 栅格化时改成机器上有的字体；默认留给系统字体栈 */
  fontFamily?: string | null;
  /** 单独保存的 SVG 带 title；嵌在页面里时关掉，避免和外面的无障碍名重复 */
  standalone?: boolean;
  /** 同页渲染多张卡片时的 <defs> id 前缀，避免 SVG id 冲突 */
  idPrefix?: string;
  /** 卡面视觉风格，默认 cyber（曜黑星轨） */
  theme?: CardTheme;
}

export interface CardStatItem {
  boxX: number;
  centerX: number;
  label: string;
  value: number;
  active: boolean;
}

export interface CardBadgePill {
  x: number;
  width: number;
  textX: number;
  text: string;
}

export interface CardBarcodeBar {
  x: number;
  y: number;
  width: number;
  height: number;
  opacity: number;
}

export interface CardFrameRect {
  x: number;
  y: number;
  width: number;
  height: number;
  rx: number;
  strokeWidth: number;
  stroke: 'foil' | string;
  strokeOpacity?: string;
}

export interface CardThemePalette {
  dark: boolean;
  pattern: 'grid' | 'prism' | 'terminal' | 'dots';
  patternStroke: string;
  patternOpacity: number;
  bgStops: readonly [string, string, string];
  glowPrimary: string;
  glowPrimaryOpacity: number;
  glowSecondary: string;
  glowSecondaryOpacity: number;
  foilStops: readonly [string, string, string];
  textPrimary: string;
  textMuted: string;
  textSubtle: string;
  panelBg: string;
  panelOpacity: number;
  panelBorder: string;
  panelBorderOpacity: number;
  accentPrimary: string;
  accentSecondary: string;
  accentSoft: string;
  roleBg: string;
  roleText: string;
  roleBorder: string;
  hudCornerColor: string;
  hudCornerOpacity: number;
}

export interface CardLayout {
  baseId: string;
  theme: CardTheme;
  themeLabel: string;
  dark: boolean;
  palette: CardThemePalette;
  editionYear: string;
  name: string;
  nameSize: number;
  handle: string;
  handleSize: number;
  badges: readonly CardBadgePill[];
  raritySize: number;
  rarityWidth: number;
  rarityTextX: number;
  rarityPill: {
    x: number;
    y: number;
    width: number;
    height: number;
    rx: number;
    stroke: string;
    fill: string;
  };
  roleLabel: string;
  roleSize: number;
  roleWidth: number;
  numberSize: number;
  stats: readonly CardStatItem[];
  statBoxWidth: number;
  statBoxHeight: number;
  statBoxY: number;
  barcodeBars: readonly CardBarcodeBar[];
  fingerprint: string;
  mark: string;
  markSize: number;
  foil: boolean;
  cx: number;
  avatarR: number;
  avatarCy: number;
  frames: readonly CardFrameRect[];
  hudCorners: readonly string[];
}

export function escapeXml(value: string): string {
  return value
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&apos;');
}

export function safeAvatarHref(href: string | null | undefined): string | null {
  if (!href) return null;
  if (SAFE_DATA_IMAGE_RE.test(href)) return href;
  try {
    const url = new URL(href);
    if (url.protocol === 'https:' && url.hostname === 'avatars.githubusercontent.com') return href;
  } catch {
    return null;
  }
  return null;
}

/** 对 GitHub 头像 URL 附带合适尺寸参数，避免加载超大原图。 */
export function sizedAvatarUrl(href: string | null | undefined, size = 292): string | null {
  if (!href) return null;
  try {
    const url = new URL(href);
    if (url.protocol !== 'https:' || url.hostname !== 'avatars.githubusercontent.com') return null;
    const clamped = Math.max(16, Math.min(512, Math.round(size)));
    url.searchParams.set('s', String(clamped));
    return url.toString();
  } catch {
    return null;
  }
}

export function cardFileName(
  card: Pick<PublishedCard, 'serial' | 'login'>,
  ext: 'svg' | 'png',
): string {
  const serial = card.serial.replace('#', '');
  const safeLogin = card.login.replace(/[^a-zA-Z0-9._-]/g, '_');
  return `${serial}-${safeLogin}.${ext}`;
}

export function initials(displayName: string, login: string): string {
  const source = displayName.trim() || login.trim() || '?';
  const parts = source
    .split(/[\s._-]+/)
    .map((part) => part.replace(/^[^\p{L}\p{N}]+|[^\p{L}\p{N}]+$/gu, ''))
    .filter(Boolean);
  if (parts.length >= 2) {
    const first = [...(parts[0] ?? '')][0] ?? '';
    const second = [...(parts[1] ?? '')][0] ?? '';
    if (first && second && first.charCodeAt(0) < 128 && second.charCodeAt(0) < 128) {
      return (first + second).toUpperCase();
    }
  }
  const chars = [...source.replace(/\s/g, '')];
  const first = chars[0] ?? '?';
  if (first.charCodeAt(0) < 128) return first.toUpperCase();
  return first;
}

/** 基于真实贡献数据推导最多 2 个角色/行为定位标签（不暴露分数与排名）。 */
export function deriveContributorBadges(card: PublishedCard): string[] {
  const list: string[] = [];
  if (card.role === 'Maintainer') list.push('PROJECT ARCHITECT');
  if (card.mergedPrs >= 5 || card.commits >= 50) list.push('CORE BUILDER');
  else if (card.mergedPrs >= 1 || card.commits >= 1) list.push('CODE CONTRIBUTOR');
  if (card.prReviews >= 1) list.push('CODE REVIEWER');
  if ((card.closedIssues ?? 0) >= 3) list.push('ISSUE HUNTER');
  else if ((card.closedIssues ?? 0) >= 1) list.push('SIGNAL FINDER');
  if (list.length === 0) list.push('OPEN SOURCE');
  return list.slice(0, 2);
}

function fnv1a32(input: string): number {
  let hash = 0x811c9dc5;
  for (let i = 0; i < input.length; i += 1) {
    hash ^= input.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return hash >>> 0;
}

/** 根据 id + login + serial 确定性生成矢量基因条码竖条。 */
export function generateBarcodeBars(
  card: Pick<PublishedCard, 'id' | 'login' | 'serial'>,
): readonly CardBarcodeBar[] {
  let seed = fnv1a32(`${card.id}:${card.login}:${card.serial}`) || 0x9e3779b9;
  const bars: CardBarcodeBar[] = [];
  let cursorX = 482;
  const maxRight = 652;
  while (cursorX < maxRight - 4) {
    seed ^= seed << 13;
    seed ^= seed >>> 17;
    seed ^= seed << 5;
    const u = seed >>> 0;
    const width = 2 + (u % 3); // 2 | 3 | 4
    if (cursorX + width > maxRight) break;
    const height = 26 + ((u >>> 4) % 19); // 26..44
    const y = 736 + Math.round((46 - height) / 2);
    const opacity = Number((0.48 + ((u >>> 10) % 45) / 100).toFixed(2));
    bars.push({ x: cursorX, y, width, height, opacity });
    cursorX += width + 2 + ((u >>> 16) % 2);
  }
  return bars;
}

function fingerprintHex(card: Pick<PublishedCard, 'id' | 'login' | 'serial'>): string {
  return fnv1a32(`${card.serial}:${card.id}:${card.login}`)
    .toString(16)
    .toUpperCase()
    .padStart(8, '0')
    .slice(0, 6);
}

function estimatedWidth(text: string, size: number): number {
  let width = 0;
  for (const ch of text) {
    if (ch === ' ') width += size * 0.34;
    else if (ch.charCodeAt(0) > 255) width += size;
    else width += size * 0.56;
  }
  return width;
}

function fittedSize(text: string, preferred: number, maxWidth: number, minimum: number): number {
  const width = estimatedWidth(text, preferred);
  if (width <= maxWidth) return preferred;
  return Math.max(minimum, Math.floor((preferred * maxWidth) / width));
}

function resolveThemePalette(
  theme: CardTheme,
  rarity: Rarity,
  role: PublishedCard['role'],
): CardThemePalette {
  const highTier = rarity === 'core' || rarity === 'starlight';
  if (theme === 'holo') {
    const accent = rarity === 'core' ? '#38BDF8' : rarity === 'starlight' ? '#A78BFA' : '#7DD3FC';
    const secondary = rarity === 'core' ? '#F472B6' : '#38BDF8';
    return {
      dark: true,
      pattern: 'prism',
      patternStroke: '#93C5FD',
      patternOpacity: 0.08,
      bgStops: ['#0D1024', '#161B38', '#0F152B'],
      glowPrimary: accent,
      glowPrimaryOpacity: highTier ? 0.28 : 0.18,
      glowSecondary: secondary,
      glowSecondaryOpacity: 0.16,
      foilStops: ['#67E8F9', '#A78BFA', '#F472B6'],
      textPrimary: '#F8FAFC',
      textMuted: '#CBD5E1',
      textSubtle: '#94A3B8',
      panelBg: '#1E2547',
      panelOpacity: 0.72,
      panelBorder: '#818CF8',
      panelBorderOpacity: 0.32,
      accentPrimary: accent,
      accentSecondary: secondary,
      accentSoft: 'rgba(129, 140, 248, 0.16)',
      roleBg: role === 'Maintainer' ? '#38BDF8' : '#1E2547',
      roleText: role === 'Maintainer' ? '#091022' : '#E2E8F0',
      roleBorder: role === 'Maintainer' ? '#7DD3FC' : accent,
      hudCornerColor: '#7DD3FC',
      hudCornerOpacity: highTier ? 0.8 : 0.5,
    };
  }
  if (theme === 'terminal') {
    const accent = rarity === 'core' ? '#34D399' : rarity === 'starlight' ? '#2DD4BF' : '#6EE7B7';
    const secondary = '#10B981';
    return {
      dark: true,
      pattern: 'terminal',
      patternStroke: '#34D399',
      patternOpacity: 0.08,
      bgStops: ['#06100F', '#0B1B18', '#071211'],
      glowPrimary: accent,
      glowPrimaryOpacity: highTier ? 0.24 : 0.15,
      glowSecondary: '#059669',
      glowSecondaryOpacity: 0.16,
      foilStops: ['#A7F3D0', '#34D399', '#0EA5E9'],
      textPrimary: '#ECFDF5',
      textMuted: '#A7F3D0',
      textSubtle: '#6EE7B7',
      panelBg: '#0E2420',
      panelOpacity: 0.78,
      panelBorder: '#34D399',
      panelBorderOpacity: 0.28,
      accentPrimary: accent,
      accentSecondary: secondary,
      accentSoft: 'rgba(52, 211, 153, 0.14)',
      roleBg: role === 'Maintainer' ? '#34D399' : '#0E2420',
      roleText: role === 'Maintainer' ? '#051411' : '#ECFDF5',
      roleBorder: accent,
      hudCornerColor: '#34D399',
      hudCornerOpacity: highTier ? 0.85 : 0.55,
    };
  }
  if (theme === 'atelier') {
    const accent =
      rarity === 'core' || rarity === 'starlight'
        ? CARD_PALETTE.orangeDeep
        : rarity === 'board'
          ? CARD_PALETTE.orange
          : CARD_PALETTE.warm;
    return {
      dark: false,
      pattern: 'dots',
      patternStroke: CARD_PALETTE.ink,
      patternOpacity: 0.07,
      bgStops: ['#FDF5EC', CARD_PALETTE.cream, '#F7E7D5'],
      glowPrimary: CARD_PALETTE.peachSoft,
      glowPrimaryOpacity: highTier ? 0.48 : 0.28,
      glowSecondary: CARD_PALETTE.peach,
      glowSecondaryOpacity: 0.22,
      foilStops: [CARD_PALETTE.peachSoft, CARD_PALETTE.orange, CARD_PALETTE.orangeDeep],
      textPrimary: CARD_PALETTE.ink,
      textMuted: CARD_PALETTE.warm,
      textSubtle: '#8C7A66',
      panelBg: '#FFFFFF',
      panelOpacity: 0.62,
      panelBorder: CARD_PALETTE.ink,
      panelBorderOpacity: 0.16,
      accentPrimary: accent,
      accentSecondary: CARD_PALETTE.orange,
      accentSoft: 'rgba(241, 127, 78, 0.12)',
      roleBg: role === 'Maintainer' ? CARD_PALETTE.ink : '#FFFFFF',
      roleText: role === 'Maintainer' ? CARD_PALETTE.cream : CARD_PALETTE.ink,
      roleBorder: role === 'Maintainer' ? CARD_PALETTE.ink : accent,
      hudCornerColor: highTier ? CARD_PALETTE.orangeDeep : CARD_PALETTE.ink,
      hudCornerOpacity: highTier ? 0.68 : 0.35,
    };
  }
  // cyber (default: 曜黑星轨 Obsidian Cyber)
  const accent =
    rarity === 'core'
      ? CARD_PALETTE.orange
      : rarity === 'starlight'
        ? CARD_PALETTE.peachSoft
        : rarity === 'board'
          ? '#FDBA74'
          : '#D6C7B8';
  return {
    dark: true,
    pattern: 'grid',
    patternStroke: '#FB9466',
    patternOpacity: 0.065,
    bgStops: ['#0B0C11', '#141723', '#0D0E14'],
    glowPrimary: CARD_PALETTE.orange,
    glowPrimaryOpacity: highTier ? 0.26 : 0.15,
    glowSecondary: CARD_PALETTE.orangeDeep,
    glowSecondaryOpacity: 0.15,
    foilStops: ['#FDE68A', CARD_PALETTE.orange, CARD_PALETTE.orangeDeep],
    textPrimary: '#FCF5EE',
    textMuted: '#D6C7B8',
    textSubtle: '#9A8C7E',
    panelBg: '#191C2A',
    panelOpacity: 0.78,
    panelBorder: '#FB9466',
    panelBorderOpacity: highTier ? 0.34 : 0.22,
    accentPrimary: accent,
    accentSecondary: CARD_PALETTE.orangeDeep,
    accentSoft: 'rgba(251, 148, 102, 0.15)',
    roleBg: role === 'Maintainer' ? CARD_PALETTE.orange : '#191C2A',
    roleText: role === 'Maintainer' ? '#1C140E' : '#FCF5EE',
    roleBorder: role === 'Maintainer' ? CARD_PALETTE.peachSoft : accent,
    hudCornerColor: CARD_PALETTE.orange,
    hudCornerOpacity: highTier ? 0.82 : 0.48,
  };
}

function frameRects(rarity: Rarity, palette: CardThemePalette): CardFrameRect[] {
  if (rarity === 'core') {
    return [
      { x: 12, y: 12, width: 726, height: 1026, rx: 24, stroke: 'foil', strokeWidth: 3.5 },
      {
        x: 22,
        y: 22,
        width: 706,
        height: 1006,
        rx: 18,
        stroke: palette.accentSecondary,
        strokeWidth: 1,
        strokeOpacity: '0.55',
      },
    ];
  }
  if (rarity === 'starlight') {
    return [{ x: 16, y: 16, width: 718, height: 1018, rx: 22, stroke: 'foil', strokeWidth: 2.2 }];
  }
  if (rarity === 'board') {
    return [
      {
        x: 16,
        y: 16,
        width: 718,
        height: 1018,
        rx: 22,
        stroke: palette.accentPrimary,
        strokeWidth: 1.75,
        strokeOpacity: '0.72',
      },
    ];
  }
  if (rarity === 'build') {
    return [
      {
        x: 16,
        y: 16,
        width: 718,
        height: 1018,
        rx: 22,
        stroke: palette.panelBorder,
        strokeWidth: 1.5,
        strokeOpacity: '0.55',
      },
    ];
  }
  return [
    {
      x: 18,
      y: 18,
      width: 714,
      height: 1014,
      rx: 22,
      stroke: palette.panelBorder,
      strokeWidth: 1,
      strokeOpacity: '0.35',
    },
  ];
}

function buildHudCorners(): readonly string[] {
  return [
    'M 34 54 L 34 34 L 54 34',
    'M 696 34 L 716 34 L 716 54',
    'M 34 996 L 34 1016 L 54 1016',
    'M 696 1016 L 716 1016 L 716 996',
  ];
}

/** 计算卡面全部几何与多风格视觉参数，供 React 动态组件与导出 SVG 字符串共用同一套版式。 */
export function computeCardLayout(
  card: PublishedCard,
  theme: CardTheme = DEFAULT_CARD_THEME,
): CardLayout {
  const safeTheme = CARD_THEME_META[theme] ? theme : DEFAULT_CARD_THEME;
  const themeMeta = CARD_THEME_META[safeTheme];
  const palette = resolveThemePalette(safeTheme, card.rarity, card.role);
  const baseId = `c${card.serial.replace(/[^a-zA-Z0-9]/g, '')}${card.login.replace(/[^a-zA-Z0-9]/g, '')}`;
  const editionYear = card.serial.match(/^NOMI-(\d{4})-/)?.[1] ?? '2026';

  const name = card.displayName.trim() || card.login;
  const nameSize = fittedSize(name, 46, 610, 26);
  const handle = `@${card.login}`;
  const handleSize = fittedSize(handle, 19, 610, 14);

  const badgeTexts = deriveContributorBadges(card);
  const badgeWidths = badgeTexts.map((text) =>
    Math.max(120, Math.round(estimatedWidth(text, 11) + 28)),
  );
  const badgeGap = 10;
  const totalBadgesW =
    badgeWidths.reduce((sum, w) => sum + w, 0) + Math.max(0, badgeWidths.length - 1) * badgeGap;
  let badgeCursorX = (CARD_WIDTH - totalBadgesW) / 2;
  const badges: CardBadgePill[] = badgeTexts.map((text, idx) => {
    const width = badgeWidths[idx] ?? 130;
    const pill: CardBadgePill = {
      x: badgeCursorX,
      width,
      textX: badgeCursorX + width / 2,
      text,
    };
    badgeCursorX += width + badgeGap;
    return pill;
  });

  const raritySize = 15;
  const rarityWidth = Math.round(estimatedWidth(card.rarityLabel, raritySize) + 32);
  const roleLabel = card.role.toUpperCase();
  const roleSize = 14;
  const roleWidth = Math.max(154, Math.round(estimatedWidth(roleLabel, roleSize) + 42));

  const closedIssues = card.closedIssues ?? 0;
  const rawStats = [
    { label: 'PR', value: card.mergedPrs },
    { label: 'COMMITS', value: card.commits },
    { label: 'REVIEWS', value: card.prReviews },
    { label: 'ISSUES', value: closedIssues },
  ];
  const stats: CardStatItem[] = rawStats.map((item, idx) => {
    const boxX = STAT_BOX_XS[idx] ?? 73;
    return {
      boxX,
      centerX: boxX + STAT_BOX_W / 2,
      label: item.label,
      value: item.value,
      active: item.value > 0,
    };
  });
  const numberSize = stats.some((item) => item.value > 9999) ? 26 : 34;

  const mark = initials(name, card.login);
  const markSize = [...mark].length > 1 ? 68 : 92;
  const foil = card.rarity === 'core' || card.rarity === 'starlight';

  return {
    baseId,
    theme: safeTheme,
    themeLabel: themeMeta.enLabel.toUpperCase(),
    dark: themeMeta.dark,
    palette,
    editionYear,
    name,
    nameSize,
    handle,
    handleSize,
    badges,
    raritySize,
    rarityWidth,
    rarityTextX: CARD_WIDTH - 46 - rarityWidth / 2,
    rarityPill: {
      x: CARD_WIDTH - 46 - rarityWidth,
      y: 38,
      width: rarityWidth,
      height: 32,
      rx: 16,
      stroke: foil ? palette.accentPrimary : palette.panelBorder,
      fill: palette.accentSoft,
    },
    roleLabel,
    roleSize,
    roleWidth,
    numberSize,
    stats,
    statBoxWidth: STAT_BOX_W,
    statBoxHeight: STAT_BOX_H,
    statBoxY: STAT_BOX_Y,
    barcodeBars: generateBarcodeBars(card),
    fingerprint: fingerprintHex(card),
    mark,
    markSize,
    foil,
    cx: CARD_WIDTH / 2,
    avatarR: 122,
    avatarCy: 252,
    frames: frameRects(card.rarity, palette),
    hudCorners: buildHudCorners(),
  };
}

function patternDefsMarkup(id: string, palette: CardThemePalette): string {
  if (palette.pattern === 'prism') {
    return `<pattern id="${id}-pat" width="44" height="44" patternUnits="userSpaceOnUse">
      <path d="M 0 44 L 44 0 M -11 11 L 11 -11 M 33 55 L 55 33" stroke="${palette.patternStroke}" stroke-opacity="${palette.patternOpacity}" stroke-width="1"/>
    </pattern>`;
  }
  if (palette.pattern === 'terminal') {
    return `<pattern id="${id}-pat" width="24" height="24" patternUnits="userSpaceOnUse">
      <path d="M 24 0 L 0 0 0 24" fill="none" stroke="${palette.patternStroke}" stroke-opacity="${palette.patternOpacity}" stroke-width="0.8"/>
      <circle cx="0" cy="0" r="1.2" fill="${palette.patternStroke}" fill-opacity="${palette.patternOpacity * 1.8}"/>
    </pattern>`;
  }
  if (palette.pattern === 'dots') {
    return `<pattern id="${id}-pat" width="24" height="24" patternUnits="userSpaceOnUse">
      <circle cx="12" cy="12" r="1.15" fill="${palette.patternStroke}" fill-opacity="${palette.patternOpacity}"/>
    </pattern>`;
  }
  return `<pattern id="${id}-pat" width="32" height="32" patternUnits="userSpaceOnUse">
    <path d="M 32 0 L 0 0 0 32" fill="none" stroke="${palette.patternStroke}" stroke-opacity="${palette.patternOpacity}" stroke-width="0.8"/>
  </pattern>`;
}

function wordmark(x: number, y: number, height: number, dark: boolean): string {
  const scale = height / WORDMARK_VIEWBOX.height;
  const paths = resolveWordmarkPaths(dark)
    .map((path) => pathMarkup(path))
    .join('');
  return `<g transform="translate(${x} ${y}) scale(${scale})">${paths}</g>`;
}

function pathMarkup(path: WordmarkPath): string {
  const attrs = [
    `d="${path.d}"`,
    path.fill ? `fill="${path.fill}"` : '',
    path.stroke ? `stroke="${path.stroke}"` : '',
    path['stroke-width'] ? `stroke-width="${path['stroke-width']}"` : '',
    path['stroke-linecap'] ? `stroke-linecap="${path['stroke-linecap']}"` : '',
    path['stroke-linejoin'] ? `stroke-linejoin="${path['stroke-linejoin']}"` : '',
  ]
    .filter(Boolean)
    .join(' ');
  return `<path ${attrs}/>`;
}

function framesMarkup(frames: readonly CardFrameRect[], id: string): string {
  return frames
    .map((item) => {
      const stroke = item.stroke === 'foil' ? `url(#${id}-foil)` : item.stroke;
      const opacity = item.strokeOpacity ? ` stroke-opacity="${item.strokeOpacity}"` : '';
      return `<rect x="${item.x}" y="${item.y}" width="${item.width}" height="${item.height}" rx="${item.rx}" fill="none" stroke="${stroke}" stroke-width="${item.strokeWidth}"${opacity}/>`;
    })
    .join('');
}

/**
 * 竖版 5:7 科技纪念卡面，支持 4 套视觉风格（曜黑星轨 / 棱镜全息 / 极客终端 / 暖墨箔金）。
 * 同一布局函数给应用 React 组件、官网和导出共用，确保所见即所得。
 */
export function renderCardSvg(card: PublishedCard, options: RenderCardOptions = {}): string {
  const layout = computeCardLayout(card, options.theme ?? DEFAULT_CARD_THEME);
  const { palette } = layout;
  const safePrefix = options.idPrefix ? options.idPrefix.replace(/[^a-zA-Z0-9_-]/g, '') : '';
  const id = safePrefix ? `${safePrefix}-${layout.baseId}` : layout.baseId;
  const sans = options.fontFamily ? escapeXml(options.fontFamily) : CARD_PALETTE.sans;
  const avatar = safeAvatarHref(options.avatarHref ?? null);
  const title = options.standalone
    ? `<title>${escapeXml(`${layout.name} (@${card.login}) ${card.rarityLabel}`)}</title>`
    : '';

  const avatarBody = avatar
    ? `<image href="${escapeXml(avatar)}" x="${layout.cx - layout.avatarR}" y="${layout.avatarCy - layout.avatarR}" width="${layout.avatarR * 2}" height="${layout.avatarR * 2}" clip-path="url(#${id}-avatar)" preserveAspectRatio="xMidYMid slice"/>`
    : `<text x="${layout.cx}" y="${layout.avatarCy + layout.markSize * 0.34}" text-anchor="middle" font-family="${sans}" font-size="${layout.markSize}" font-weight="700" fill="${palette.textPrimary}">${escapeXml(layout.mark)}</text>`;

  const svgAttrs = [
    'xmlns="http://www.w3.org/2000/svg"',
    `width="${CARD_WIDTH}"`,
    `height="${CARD_HEIGHT}"`,
    `viewBox="0 0 ${CARD_WIDTH} ${CARD_HEIGHT}"`,
    'role="img"',
    options.standalone ? '' : 'aria-hidden="true" focusable="false"',
    'xml:lang="zh-Hans"',
  ]
    .filter(Boolean)
    .join(' ');

  const badgesMarkup = layout.badges
    .map(
      (b) =>
        `<rect x="${b.x}" y="506" width="${b.width}" height="24" rx="12" fill="${palette.accentSoft}" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-width="1"/><text x="${b.textX}" y="522" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="10.5" font-weight="600" letter-spacing="0.08em" fill="${palette.textMuted}">${escapeXml(b.text)}</text>`,
    )
    .join('');

  const statsMarkup = layout.stats
    .map((item) => {
      const barColor = item.active ? palette.accentPrimary : palette.panelBorder;
      const barOpacity = item.active ? '0.95' : '0.35';
      const valColor = item.active ? palette.textPrimary : palette.textSubtle;
      const labelColor = item.active ? palette.accentPrimary : palette.textSubtle;
      return `<rect x="${item.boxX}" y="${layout.statBoxY}" width="${layout.statBoxWidth}" height="${layout.statBoxHeight}" rx="14" fill="${palette.panelBg}" fill-opacity="${palette.panelOpacity}" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-width="1"/>
  <rect x="${item.centerX - 14}" y="${layout.statBoxY + 11}" width="28" height="3" rx="1.5" fill="${barColor}" fill-opacity="${barOpacity}"/>
  <text x="${item.centerX}" y="${layout.statBoxY + 41}" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="11" font-weight="600" letter-spacing="0.14em" fill="${labelColor}">${escapeXml(item.label)}</text>
  <text x="${item.centerX}" y="${layout.statBoxY + 84}" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="${layout.numberSize}" font-weight="700" fill="${valColor}">${item.value}</text>`;
    })
    .join('');

  const barcodeMarkup = layout.barcodeBars
    .map(
      (bar) =>
        `<rect x="${bar.x}" y="${bar.y}" width="${bar.width}" height="${bar.height}" rx="1" fill="${palette.textPrimary}" fill-opacity="${bar.opacity}"/>`,
    )
    .join('');

  const hudMarkup = layout.hudCorners
    .map(
      (d) =>
        `<path d="${d}" fill="none" stroke="${palette.hudCornerColor}" stroke-opacity="${palette.hudCornerOpacity}" stroke-width="2" stroke-linecap="square"/>`,
    )
    .join('');

  return `<?xml version="1.0" encoding="UTF-8"?>
<svg ${svgAttrs}>
${title}
<defs>
  <clipPath id="${id}-card"><rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" rx="30"/></clipPath>
  <clipPath id="${id}-avatar"><circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR}"/></clipPath>
  <linearGradient id="${id}-bg" x1="0" y1="0" x2="1" y2="1">
    <stop offset="0" stop-color="${palette.bgStops[0]}"/>
    <stop offset="0.52" stop-color="${palette.bgStops[1]}"/>
    <stop offset="1" stop-color="${palette.bgStops[2]}"/>
  </linearGradient>
  <radialGradient id="${id}-glow" cx="0.5" cy="0.24" r="0.48">
    <stop offset="0" stop-color="${palette.glowPrimary}" stop-opacity="${palette.glowPrimaryOpacity}"/>
    <stop offset="1" stop-color="${palette.glowPrimary}" stop-opacity="0"/>
  </radialGradient>
  <radialGradient id="${id}-glow2" cx="0.82" cy="0.82" r="0.42">
    <stop offset="0" stop-color="${palette.glowSecondary}" stop-opacity="${palette.glowSecondaryOpacity}"/>
    <stop offset="1" stop-color="${palette.glowSecondary}" stop-opacity="0"/>
  </radialGradient>
  <linearGradient id="${id}-foil" x1="0" y1="0" x2="1" y2="1">
    <stop offset="0" stop-color="${palette.foilStops[0]}"/>
    <stop offset="0.5" stop-color="${palette.foilStops[1]}"/>
    <stop offset="1" stop-color="${palette.foilStops[2]}"/>
  </linearGradient>
  ${patternDefsMarkup(id, palette)}
</defs>
<g clip-path="url(#${id}-card)">
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-bg)"/>
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-pat)"/>
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-glow)"/>
  <rect width="${CARD_WIDTH}" height="${CARD_HEIGHT}" fill="url(#${id}-glow2)"/>
  ${framesMarkup(layout.frames, id)}
  ${hudMarkup}
  ${wordmark(46, 36, 32, layout.dark)}
  <rect x="${layout.rarityPill.x}" y="${layout.rarityPill.y}" width="${layout.rarityPill.width}" height="${layout.rarityPill.height}" rx="${layout.rarityPill.rx}" fill="${layout.rarityPill.fill}" stroke="${layout.rarityPill.stroke}" stroke-width="1.25"/>
  <text x="${layout.rarityTextX}" y="59" text-anchor="middle" font-family="${sans}" font-size="${layout.raritySize}" font-weight="600" fill="${palette.accentPrimary}">${escapeXml(card.rarityLabel)}</text>
  <text x="702" y="88" text-anchor="end" font-family="${CARD_PALETTE.mono}" font-size="10" letter-spacing="0.18em" fill="${palette.textSubtle}">EDITION ${escapeXml(layout.editionYear)}</text>
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR + 22}" fill="none" stroke="${palette.accentPrimary}" stroke-opacity="0.38" stroke-width="1.25" stroke-dasharray="3 7"/>
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR + 12}" fill="none" stroke="${layout.foil ? `url(#${id}-foil)` : palette.panelBorder}" stroke-opacity="${layout.foil ? '0.85' : '0.42'}" stroke-width="1.5"/>
  <circle cx="${layout.cx - layout.avatarR - 22}" cy="${layout.avatarCy}" r="3" fill="${palette.accentPrimary}"/>
  <circle cx="${layout.cx + layout.avatarR + 22}" cy="${layout.avatarCy}" r="3" fill="${palette.accentPrimary}"/>
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR}" fill="${palette.panelBg}" fill-opacity="0.85"/>
  ${avatarBody}
  <circle cx="${layout.cx}" cy="${layout.avatarCy}" r="${layout.avatarR - 0.75}" fill="none" stroke="${palette.roleBorder}" stroke-width="1.75"/>
  <rect x="${layout.cx - layout.roleWidth / 2}" y="359" width="${layout.roleWidth}" height="32" rx="16" fill="${palette.roleBg}" stroke="${palette.roleBorder}" stroke-width="1.25"/>
  <text x="${layout.cx}" y="380" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="${layout.roleSize}" font-weight="700" letter-spacing="0.12em" fill="${palette.roleText}">${escapeXml(layout.roleLabel)}</text>
  <text x="${layout.cx}" y="446" text-anchor="middle" font-family="${sans}" font-size="${layout.nameSize}" font-weight="700" fill="${palette.textPrimary}">${escapeXml(layout.name)}</text>
  <text x="${layout.cx}" y="482" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="${layout.handleSize}" fill="${palette.textMuted}">${escapeXml(layout.handle)}</text>
  ${badgesMarkup}
  ${statsMarkup}
  <rect x="73" y="708" width="604" height="148" rx="16" fill="${palette.panelBg}" fill-opacity="${palette.panelOpacity}" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-width="1"/>
  <line x1="456" y1="726" x2="456" y2="838" stroke="${palette.panelBorder}" stroke-opacity="${palette.panelBorderOpacity}" stroke-dasharray="3 4"/>
  <text x="98" y="740" font-family="${CARD_PALETTE.mono}" font-size="10" letter-spacing="0.16em" fill="${palette.textSubtle}">REPOSITORY // VERIFIED PASS</text>
  <text x="98" y="768" font-family="${CARD_PALETTE.mono}" font-size="17" font-weight="650" fill="${palette.textPrimary}">${escapeXml(CARD_REPO)}</text>
  <text x="98" y="798" font-family="${CARD_PALETTE.mono}" font-size="13" letter-spacing="0.1em" fill="${palette.textMuted}">${escapeXml(card.sinceLabel.toUpperCase())}</text>
  <text x="98" y="832" font-family="${CARD_PALETTE.mono}" font-size="18" font-weight="700" letter-spacing="0.08em" fill="${palette.accentPrimary}">${escapeXml(card.serial)}</text>
  ${barcodeMarkup}
  <text x="567" y="814" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="11" letter-spacing="0.12em" fill="${palette.textMuted}">SIG // ${layout.fingerprint}</text>
  <text x="567" y="834" text-anchor="middle" font-family="${CARD_PALETTE.mono}" font-size="9.5" letter-spacing="0.14em" fill="${palette.textSubtle}">5:7 VECTOR</text>
  <line x1="176" y1="918" x2="348" y2="918" stroke="${palette.panelBorder}" stroke-opacity="0.32"/>
  <path d="M375 906 C377 914 379 916 387 918 C379 920 377 922 375 930 C373 922 371 920 363 918 C371 916 373 914 375 906 Z" fill="${CARD_PALETTE.orange}"/>
  <line x1="402" y1="918" x2="574" y2="918" stroke="${palette.panelBorder}" stroke-opacity="0.32"/>
  <text x="${layout.cx}" y="964" text-anchor="middle" font-family="${sans}" font-size="16" fill="${palette.textMuted}">${escapeXml(CARD_SLOGAN)}</text>
  <text x="48" y="1004" font-family="${CARD_PALETTE.mono}" font-size="9.5" letter-spacing="0.14em" fill="${palette.textSubtle}">OPEN SOURCE COMMEMORATIVE</text>
  <text x="702" y="1004" text-anchor="end" font-family="${CARD_PALETTE.mono}" font-size="9.5" letter-spacing="0.14em" fill="${palette.textSubtle}">${escapeXml(layout.themeLabel)}</text>
</g>
</svg>
`;
}
