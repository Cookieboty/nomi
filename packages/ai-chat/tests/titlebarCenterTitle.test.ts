// 回归：侧边铺满（sideMax）/ 对话被文档覆盖（data-chat-covered）时，主对话列不再是「一列」，
// 按列边界算出来的标题中心会偏到窗口右边（截图里「会话标题跑右边去了」）。
// happy-dom 没有布局，这里对 CSS / 源码做契约断言；真实效果在应用里用测宽验证过。
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';

import { describe, expect, it } from 'vitest';

import { readCssWithImports } from './lib/appCss';

const read = (rel: string) => readFileSync(resolve(__dirname, '..', rel), 'utf8');
/** prettier 会把长式子折行：断言前把空白归一 */
const squash = (css: string) => css.replace(/\s+/g, ' ');
// 对话浮窗那段样式已拆到 App.chatFloat.css（App.css 顶部 @import），一起读
const app = squash(readCssWithImports(resolve(__dirname, '..', 'src/App.css')));

function ruleBody(css: string, selector: string): string {
  const esc = selector.replace(/[.*+?^${}()|[\]\\>]/g, '\\$&');
  const re = new RegExp(`(?:^|[}/])\\s*${esc}\\s*\\{([^}]*)\\}`, 'g');
  const all = [...css.matchAll(re)].map((m) => m[1] ?? '');
  expect(all.length, `找不到规则 ${selector}`).toBeGreaterThan(0);
  return all.join('\n');
}

describe('顶栏会话标题：侧边铺满 / 对话被覆盖时整条顶栏居中', () => {
  it('默认仍按主会话列居中：左右边界取列边界与工具组宽度的较大者', () => {
    const title = ruleBody(app, '.app-titlebar-title');
    expect(title).toContain('left: max(var(--titlebar-main-left, 0px)');
    expect(title).toContain('var(--cd-titlebar-lead-right, 0px)');
    expect(title).toContain('var(--cd-titlebar-actions-w, 0px)');
    expect(title).toContain('margin-inline: auto');
  });

  it('居中模式按整条顶栏定位：left/right 都归 0，两侧让位改用 padding', () => {
    const centered = ruleBody(app, '.app-titlebar[data-titlebar-center] .app-titlebar-title');
    // left:0 + right:0 + margin-inline:auto（基础规则里）= 几何中心落在顶栏中线上
    expect(centered).toContain('left: 0');
    expect(centered).toContain('right: 0');
    // 让位用 padding：把 left/right 设成 safe-inset 时，两者之和超过顶栏宽度就是
    // over-constrained，浏览器按 LTR 丢右边界，标题会被贴到右边（窄窗口必现）。
    expect(centered).toContain('padding-inline: min(var(--cd-titlebar-safe-inset, 0px), 20%)');
    expect(centered).not.toContain('left: var(--cd-titlebar-safe-inset');
    expect(centered).not.toContain('right: var(--cd-titlebar-safe-inset');
  });

  it('安全边距由实际工具组宽度算出来，并随布局重算', () => {
    const hook = read('src/components/TitleBar/usePanelColumns.ts');
    expect(hook).toContain("setVar('--cd-titlebar-safe-inset'");
    // 左侧取左边工具组右边缘，右侧取「窗口宽 - 操作区左边缘」，再取较大者
    expect(hook).toContain('leadRect.right');
    expect(hook).toContain('window.innerWidth - actionsRect.left');
    // prettier 会把长式子折行：断言前把空白归一
    expect(hook.replace(/\s+/g, ' ')).toContain(
      'Math.max( leadRect ? leadRect.right : 0, actionsRect ? window.innerWidth - actionsRect.left : 0, )',
    );
  });

  it('侧边铺满或对话被文档覆盖时打开居中模式，layoutKey 跟着变以触发重算', () => {
    const src = read('src/App.tsx');
    expect(src).toContain('centerTitle={sideMax || centerCovered}');
    expect(src).toMatch(/layoutKey=\{`[^`]*\$\{centerCovered\}/);
  });

  it('TitleBar 把它渲染成 data-titlebar-center，空值时不写属性', () => {
    const bar = read('src/components/TitleBar/index.tsx');
    expect(bar).toContain('centerTitle = false');
    expect(bar).toContain('data-titlebar-center={centerTitle || undefined}');
  });
});
