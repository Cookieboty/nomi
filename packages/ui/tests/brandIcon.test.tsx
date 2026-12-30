import { IconDots as Ellipsis } from '@tabler/icons-react';
import { cleanup, render } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';

import { BrandIcon } from '../src/BrandIcon';

afterEach(cleanup);

const glyph = (c: HTMLElement) => c.querySelector<HTMLElement>('.cd-brand__glyph')!;

describe('BrandIcon inline：和文字排在一行的小图标', () => {
  it('不画方块底，图形占满容器边长（默认方块里只占 6 成）', () => {
    const { container: tile } = render(<BrandIcon brand="openai" name="OpenAI" size={14} />);
    expect(glyph(tile).style.width).toBe('9px');
    cleanup();
    const { container } = render(<BrandIcon brand="openai" name="OpenAI" size={14} inline />);
    expect(container.querySelector('.cd-brand--inline')).toBeTruthy();
    expect(glyph(container).style.width).toBe('14px');
    cleanup();
    const { container: c16 } = render(<BrandIcon brand="openai" name="OpenAI" size={16} inline />);
    expect(c16.querySelector('.cd-brand--inline')).toBeTruthy();
    expect(glyph(c16).style.width).toBe('16px');
  });

  it('Kimi 的 K 跟随主题文字色，蓝色圆点保留原色', () => {
    const { container: tile } = render(<BrandIcon brand="kimi" name="Kimi" size={14} />);
    expect(glyph(tile).style.maskImage).toContain('data:image/svg+xml');
    cleanup();
    const { container } = render(<BrandIcon brand="kimi" name="Kimi" size={14} inline />);
    expect(glyph(container).style.backgroundImage).toBe('');
    expect(glyph(container).style.maskImage || glyph(container).style.webkitMaskImage).toContain(
      'data:image/svg+xml',
    );
    const accent = container.querySelectorAll<HTMLElement>('.cd-brand__glyph')[1]!;
    expect(decodeURIComponent(accent.style.backgroundImage)).toContain('#1783FF');
    expect(decodeURIComponent(accent.style.backgroundImage)).toContain('fill="transparent"');
  });

  it('没有品牌图标时：行内的备用 Tabler 图标与尺寸同大，不缩进方块里', () => {
    const { container } = render(
      <BrandIcon name="其他" size={16} inline fallbackIcon={Ellipsis} />,
    );
    expect(container.querySelector('.cd-brand--inline')).toBeTruthy();
    expect(container.querySelector('svg')!.getAttribute('width')).toBe('16');
  });

  it('支持通过 customSvg 与运行时注册渲染安全插件 SVG，并拦截危险脚本', async () => {
    const { isSafeBrandSvg, hasBrandIcon, syncRuntimeBrandIcons } =
      await import('../src/BrandIcon');
    expect(
      isSafeBrandSvg(
        '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><circle cx="12" cy="12" r="8"/></svg>',
      ),
    ).toBe(true);
    expect(isSafeBrandSvg('<svg><image href="https://evil.example.com/x.png"/></svg>')).toBe(false);
    expect(isSafeBrandSvg('<svg><script>alert(1)</script></svg>')).toBe(false);
    expect(isSafeBrandSvg('<svg onload="alert(1)"><path d="M0 0"/></svg>')).toBe(false);

    const { container } = render(
      <BrandIcon
        brand="my-plugin"
        name="My Plugin"
        customSvg='<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><rect width="24" height="24"/></svg>'
      />,
    );
    expect(container.querySelector('.cd-brand__glyph')).toBeTruthy();

    const { container: amuxTile } = render(<BrandIcon brand="amux" name="Amux AI" />);
    expect(amuxTile.querySelector('.cd-brand__glyph')).toBeTruthy();
    const { container: routeroneTile } = render(<BrandIcon brand="routerone" name="RouterOne" />);
    expect(routeroneTile.querySelector('.cd-brand__glyph')).toBeTruthy();

    syncRuntimeBrandIcons([
      {
        brand: 'custom-runtime-plug',
        svg: '<svg viewBox="0 0 24 24"><path d="M4 12h16"/></svg>',
        mono: true,
      },
    ]);
    expect(hasBrandIcon('custom-runtime-plug')).toBe(true);
    const { container: c2 } = render(<BrandIcon brand="custom-runtime-plug" name="Custom Plug" />);
    expect(c2.querySelector('.cd-brand__glyph')).toBeTruthy();
    syncRuntimeBrandIcons([]);
    expect(hasBrandIcon('custom-runtime-plug')).toBe(false);
  });
});
