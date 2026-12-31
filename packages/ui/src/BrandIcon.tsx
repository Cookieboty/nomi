import type { TablerIcon as IconGlyph } from '@tabler/icons-react';
import React from 'react';

import { BRAND_ICONS } from './brand/icons';
import { cx } from './cx';
import { Icon } from './icons';

export interface BrandIconProps {
  /** 品牌 id（见 brand/icons.ts）；未知时回退为首字母 */
  brand?: string;
  /** 回退首字母的来源 */
  name: string;
  size?: number;
  className?: string;
  /** 没有品牌图标时用 Tabler 图标代替首字母（如「自定义」） */
  fallbackIcon?: IconGlyph;
  /**
   * 跟文字 / Tabler 图标排在一起的小图标（按钮里的「图标 + 模型名」、厂商栏）：不画白底方块，图形与同尺寸的
   * Tabler 图标一样大；默认（方块头像）在小尺寸下图形只剩 6 成，看着偏小、和文字对不齐。
   * 单色图形跟随文字颜色，混色品牌保留原色细节。
   */
  inline?: boolean;
  /** 由已安装插件传入的安全 SVG 源码，用于渲染未内置的品牌图标。 */
  customSvg?: string;
  /** 自定义 SVG 是否作为单色蒙版跟随 currentColor（默认 true）。 */
  customMono?: boolean;
}

const RUNTIME_BRAND_ICONS = new Map<string, { svg: string; mono: boolean }>();
const svgUriCache = new Map<string, string>();
function cachedSvgUri(svg: string): string {
  let uri = svgUriCache.get(svg);
  if (!uri) {
    uri = `url("data:image/svg+xml;utf8,${encodeURIComponent(svg)}")`;
    svgUriCache.set(svg, uri);
  }
  return uri;
}

const SAFE_SVG_FORBIDDEN_RE =
  /<\s*(script|foreignObject|iframe|object|embed|style|link|meta|base|animate|animateTransform|set)\b|\bon[a-z]+\s*=|javascript:|data:|https?:\/\/(?!www\.w3\.org\/2000\/svg\b)/i;

/** 校验动态插件 SVG 是否为纯矢量且不含脚本、事件或外链。 */
export function isSafeBrandSvg(svg: string): boolean {
  const trimmed = svg.trim();
  if (!trimmed || trimmed.length > 65536) return false;
  if (!/^<svg\b[^>]*>[\s\S]*<\/svg>$/i.test(trimmed)) return false;
  if (SAFE_SVG_FORBIDDEN_RE.test(trimmed)) return false;
  return true;
}

/** 注册单个运行时插件品牌图标（需通过纯矢量白名单校验）。 */
export function registerRuntimeBrandIcon(brand: string, svg: string, mono = true): void {
  const key = brand.trim().toLowerCase();
  if (!key || !isSafeBrandSvg(svg)) return;
  RUNTIME_BRAND_ICONS.set(key, { svg: svg.trim(), mono });
}

/** 用当前已启用的插件图标全量替换运行时图标表。 */
export function syncRuntimeBrandIcons(
  entries: ReadonlyArray<{ brand: string; svg?: string; mono?: boolean }>,
): void {
  RUNTIME_BRAND_ICONS.clear();
  for (const e of entries) {
    if (e.svg) {
      registerRuntimeBrandIcon(e.brand, e.svg, e.mono ?? true);
    }
  }
}

function initials(name: string): string {
  const t = name.trim();
  if (!t) return '?';
  const cjk = t.match(/[\u4e00-\u9fff]/);
  if (cjk && t.indexOf(cjk[0]) === 0) return cjk[0];
  const words = t.split(/[\s\-_/]+/).filter(Boolean);
  return (words.length > 1 ? words[0][0] + words[1][0] : t.slice(0, 2)).toUpperCase();
}

export function hasBrandIcon(brand?: string): boolean {
  if (!brand) return false;
  return brand in BRAND_ICONS || RUNTIME_BRAND_ICONS.has(brand.toLowerCase());
}

/**
 * 供应商品牌图标。内置 SVG 来自 @lobehub/icons-static-svg（MIT），以 data URI 渲染（不使用 innerHTML）；
 * 也支持通过已安装插件安全注册的运行时 SVG。单色图标用 CSS mask 跟随 currentColor，没有图标时显示首字母头像。
 */
export function BrandIcon({
  brand,
  name,
  size = 28,
  className,
  fallbackIcon,
  inline,
  customSvg,
  customMono = true,
}: BrandIconProps) {
  const safeCustom = customSvg && isSafeBrandSvg(customSvg) ? customSvg.trim() : undefined;
  const icon = safeCustom
    ? { svg: safeCustom, mono: customMono, colorSvg: undefined }
    : brand
      ? (BRAND_ICONS[brand] ?? RUNTIME_BRAND_ICONS.get(brand.toLowerCase()))
      : undefined;
  const box: React.CSSProperties = { width: size, height: size };
  if (!icon && fallbackIcon) {
    return (
      <span
        className={cx('cd-brand', inline ? 'cd-brand--inline' : 'cd-brand--initials', className)}
        style={box}
        aria-hidden
        data-brand="fallback-icon"
      >
        <Icon icon={fallbackIcon} size={inline ? size : Math.round(size * 0.55)} />
      </span>
    );
  }
  if (!icon) {
    return (
      <span
        className={cx('cd-brand cd-brand--initials', className)}
        style={{ ...box, fontSize: Math.round(size * (inline ? 0.56 : 0.42)) }}
        aria-hidden
        data-brand="initials"
      >
        {initials(name)}
      </span>
    );
  }
  const uri = cachedSvgUri(icon.svg);
  // 行内：与文字同高满幅渲染，避免偶数容器内缩成奇数像素产生半像素偏移
  const inner = inline ? size : Math.round(size * 0.62);
  const mono = icon.mono;
  return (
    <span
      className={cx('cd-brand', inline && 'cd-brand--inline', className)}
      style={box}
      aria-hidden
      data-brand={brand}
    >
      <span
        className="cd-brand__glyph"
        style={
          mono
            ? { width: inner, height: inner, maskImage: uri, WebkitMaskImage: uri }
            : { width: inner, height: inner, backgroundImage: uri, backgroundColor: 'transparent' }
        }
      />
      {icon.colorSvg && (
        <span
          className="cd-brand__glyph"
          style={{
            width: inner,
            height: inner,
            zIndex: 1,
            backgroundImage: cachedSvgUri(icon.colorSvg),
            backgroundColor: 'transparent',
          }}
        />
      )}
    </span>
  );
}
