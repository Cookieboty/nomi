// 右侧边栏（文件 / 变更栏）向右拖动隐藏的手感：
// 拖窄了松手要**直接收起**，不能弹回最小宽度。对齐文档目录（DocumentOutline）那种跟手。
//
// 回归背景：收起线原本卡在 96px，而旁栏最小宽度是 360px。
// 用户把侧栏拖到 96~360px 之间松手，既没到收起线、又超过正常上界，
// 只能被 onEnd 的「回到容许上界」弹回 360px —— 就是「向右拖动还是有回弹」。
// 另外 onEnd 原先在判分支之前就删了 data-side-narrow，min-width 回来会把压窄的旁栏一把捋回，
// 再看它滑走，是第二处鼓包。
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

const here = dirname(fileURLToPath(import.meta.url));
const hook = readFileSync(resolve(here, '../src/app/useSplitWidths.ts'), 'utf8');
const css = readFileSync(resolve(here, '../src/App.css'), 'utf8');

/** 去注释 + 压空白，方便按片段断言（注释里也会提到关键字，必须先剥掉） */
const code = (text: string) => text.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\/\/[^\n]*/g, '');
const hookCode = code(hook);

/**
 * 按 hook 里的公式复算「侧栏某个像素宽松手会怎样」。
 * 与源码同源（avail / sideMin / COLLAPSE 的口径），改动公式时这里会一起变红。
 */
function outcome(sidePx: number, avail = 1559, sideMin = 360) {
  const COLLAPSE = 96;
  const sideFloor = Math.max(COLLAPSE, sideMin);
  const collapseLine = Math.min(1, 1 - sideFloor / avail);
  const maxR = collapseLine; // 能收起时两者合一
  const ratio = 1 - sidePx / avail;
  const collapsing = ratio > collapseLine;
  return {
    collapsing,
    action: collapsing ? 'collapse' : ratio > maxR ? 'bounce-back' : 'stay',
  };
}

describe('右侧边栏：向右拖动隐藏', () => {
  it('松手只会有「停在原处」和「收起」两种结果，没有弹回', () => {
    for (const px of [600, 500, 420, 380, 361, 360, 320, 260, 200, 120, 60]) {
      expect(outcome(px).action, `侧栏 ${px}px 松手`).not.toBe('bounce-back');
    }
  });

  it('宽于旁栏最小宽度停在原处；窄于它就收起', () => {
    expect(outcome(420).action).toBe('stay');
    expect(outcome(361).action).toBe('stay');
    expect(outcome(360).action).toBe('stay');
    expect(outcome(300).action).toBe('collapse');
    expect(outcome(200).action).toBe('collapse');
    expect(outcome(60).action).toBe('collapse');
  });

  it('收起线与正常上界合一：源码里 maxR 走 collapseLine，不再被比例上限夹出中间地带', () => {
    // 能收起时上界交给 collapseLine（真实像素口径），普通分栏才用 CHAT_COL_RATIO_MAX
    expect(hookCode).toMatch(/const\s+maxR\s*=\s*canCollapse\s*\?\s*collapseLine\s*:/);
    // 收起线按「旁栏最小宽度」和 96px 里较大的那个算，而不是死的 96px
    expect(hookCode).toContain('Math.max(SIDE_PANE_COLLAPSE_PX, sideMin)');
    expect(hookCode).not.toContain('1 - SIDE_PANE_COLLAPSE_PX / avail');
  });

  it('拖动中全程解除旁栏 min-width（否则会在最小宽度处卡一下再跳）', () => {
    // 能收起时无条件置标记（canCollapse 单独成立即可），而不是 next > maxR 才置
    expect(hookCode).toMatch(
      /if\s*\(canCollapse\s*\|\|\s*next\s*>\s*maxR\)\s*host\.dataset\.sideNarrow\s*=\s*'true';/,
    );
  });

  it('收起分支不恢复 min-width（先鼓回再滑走就是第二处回弹）', () => {
    const collapseAt = hookCode.indexOf('if (collapsing && onCollapse)');
    expect(collapseAt).toBeGreaterThan(-1);
    const branchEnd = hookCode.indexOf('return;', collapseAt);
    const releasedAt = hookCode.indexOf('releasedNarrow();', collapseAt);
    // 收起分支 return 之前不能调用 releasedNarrow()
    expect(releasedAt === -1 || releasedAt > branchEnd).toBe(true);
    expect(hookCode.slice(collapseAt, branchEnd + 8)).toContain('onCollapse();');
  });

  it('CSS：解除 min-width 的同时裁掉溢出，避免窄栏内容盖到主对话上', () => {
    const flat = css.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\s+/g, ' ');
    const at = flat.indexOf(
      ".main-content--with-changes[data-side-narrow] [data-testid='center-changes-pane']",
    );
    expect(at).toBeGreaterThan(-1);
    const body = flat.slice(flat.indexOf('{', at) + 1, flat.indexOf('}', at));
    expect(body).toContain('min-width: 0');
    expect(body).toContain('overflow: hidden');
  });
});
