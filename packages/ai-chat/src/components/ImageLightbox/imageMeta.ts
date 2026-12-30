/** 图片卡片与放大弹窗共用的元数据解析（文件名、格式、SVG 尺寸） */
import { IconFileTypeJpg, IconFileTypePng, IconFileTypeSvg, IconPhoto } from '@tabler/icons-react';
import type { TablerIcon } from '@tabler/icons-react';

import { basename } from '../../utils/resourceLinks';

export interface ImageDimensions {
  width: number;
  height: number;
}

export interface ParsedImageMeta {
  /** 用于显示的文件名，如 sunset.svg */
  fileName: string;
  /** 大写格式名，如 SVG / PNG / JPG / WEBP */
  format: string;
  /** 若能从 data URI 同步解析出 SVG 尺寸，则直接给出 */
  dimensions: ImageDimensions | null;
}

const EXT_RE = /\.([a-z0-9]{2,5})(?:[?#].*)?$/i;

function normalizeFormat(raw: string): string {
  const f = raw
    .trim()
    .toLowerCase()
    .replace(/^image\//, '');
  if (!f) return '';
  if (f === 'svg+xml' || f === 'svg') return 'SVG';
  if (f === 'jpeg' || f === 'jpg') return 'JPG';
  if (f === 'png') return 'PNG';
  if (f === 'webp') return 'WEBP';
  if (f === 'gif') return 'GIF';
  if (f === 'avif') return 'AVIF';
  if (f === 'bmp') return 'BMP';
  if (f === 'x-icon' || f === 'vnd.microsoft.icon' || f === 'ico') return 'ICO';
  return f.toUpperCase();
}

function formatFromDataUrl(src: string): string {
  const m = /^data:(image\/[a-z0-9.+-]+)/i.exec(src.trim());
  return m ? normalizeFormat(m[1]!) : '';
}

function formatFromName(name: string): string {
  const m = EXT_RE.exec(name.trim());
  return m ? normalizeFormat(m[1]!) : '';
}

function fileNameFromSource(raw: string): string {
  const trimmed = raw.trim();
  if (!trimmed || /^data:/i.test(trimmed) || /^blob:/i.test(trimmed)) return '';
  const withoutHash = trimmed.split(/[?#]/, 1)[0] ?? '';
  if (/^chat-asset:\/\/images\//i.test(withoutHash)) {
    return basename(withoutHash);
  }
  if (/^https?:\/\//i.test(withoutHash)) {
    try {
      const u = new URL(withoutHash);
      const base = basename(u.pathname);
      return base && base.includes('.') ? decodeURIComponent(base) : '';
    } catch {
      return '';
    }
  }
  const base = basename(withoutHash);
  return base && base !== '/' && base !== '.' ? base : '';
}

/** 从 SVG 源码文本提取尺寸（优先 width/height 正数，其次 viewBox 宽高） */
export function parseSvgDimensions(svgText: string): ImageDimensions | null {
  if (!svgText) return null;
  const openTag = /<svg\b[^>]*>/i.exec(svgText)?.[0];
  if (!openTag) return null;
  const parseNum = (attr: string): number | null => {
    const m = new RegExp(`\\b${attr}\\s*=\\s*["']([^"']+)["']`, 'i').exec(openTag);
    if (!m) return null;
    const raw = m[1]!.trim();
    if (raw.endsWith('%')) return null;
    const n = parseFloat(raw);
    return Number.isFinite(n) && n > 0 ? Math.round(n) : null;
  };
  const w = parseNum('width');
  const h = parseNum('height');
  if (w && h) return { width: w, height: h };
  const vb = /\bviewBox\s*=\s*["']([^"']+)["']/i.exec(openTag)?.[1];
  if (!vb) return null;
  const parts = vb
    .trim()
    .split(/[\s,]+/)
    .map(Number);
  if (
    parts.length === 4 &&
    Number.isFinite(parts[2]) &&
    Number.isFinite(parts[3]) &&
    parts[2]! > 0 &&
    parts[3]! > 0
  ) {
    return { width: Math.round(parts[2]!), height: Math.round(parts[3]!) };
  }
  return null;
}

function dimensionsFromDataSvg(src: string): ImageDimensions | null {
  const trimmed = src.trim();
  const m = /^data:image\/svg\+xml([^,]*),(.*)$/is.exec(trimmed);
  if (!m) return null;
  const meta = m[1] ?? '';
  const body = m[2] ?? '';
  try {
    const decoded = /;base64/i.test(meta) ? atob(body) : decodeURIComponent(body);
    return parseSvgDimensions(decoded);
  } catch {
    return null;
  }
}

export function parseImageMeta(src: string, alt?: string, title?: string): ParsedImageMeta {
  const fileName =
    title?.trim() || fileNameFromSource(src) || fileNameFromSource(alt ?? '') || alt?.trim() || '';
  const format =
    formatFromName(title ?? '') ||
    formatFromName(src) ||
    formatFromDataUrl(src) ||
    formatFromName(alt ?? '');
  const dimensions = dimensionsFromDataSvg(src);
  return { fileName, format, dimensions };
}

export function formatIconOf(format: string): TablerIcon {
  switch (format.toUpperCase()) {
    case 'SVG':
      return IconFileTypeSvg;
    case 'PNG':
      return IconFileTypePng;
    case 'JPG':
    case 'JPEG':
      return IconFileTypeJpg;
    default:
      return IconPhoto;
  }
}

export function formatDimensions(dim: ImageDimensions | null | undefined): string {
  if (!dim || dim.width <= 0 || dim.height <= 0) return '';
  return `${dim.width} × ${dim.height}`;
}

export function svgTextToDataUrl(svgText: string): string {
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svgText)}`;
}

export function isImageFilePath(path: string): boolean {
  return /\.(?:svg|png|jpe?g|webp|gif|avif|bmp)$/i.test(path.trim());
}
