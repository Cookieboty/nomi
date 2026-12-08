// 对话浮窗（侧边铺满 / 文件区拖到最左 / 文档全屏）两处布局契约：
//   1) 极简态必须真的能看到那一行输入框（不是「只有抬头，得点展开才能发消息」）；
//   2) 侧边铺满时顶栏会话标题必须落在整条顶栏的中线上（不是贴到右边）。
// 两条都踩过坑，用 CSS 断言钉住，别再回归。
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { readCssWithImports } from './lib/appCss';

const here = dirname(fileURLToPath(import.meta.url));
// 对话浮窗那段样式已拆到 App.chatFloat.css（App.css 顶部 @import），一起读
const css = readCssWithImports(resolve(here, '../src/App.css'));
const hook = readFileSync(
  resolve(here, '../src/components/PreviewChat/usePreviewChatWindow.tsx'),
  'utf8',
);

/** 去掉注释、压掉换行，方便按选择器找规则体 */
function squash(text: string): string {
  return text
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/\s+/g, ' ')
    .trim();
}
const flat = squash(css);

/** 取一个选择器对应的规则体（只支持本项目里出现过的写法：选择器 + { ... }） */
function ruleBody(selector: string): string {
  const at = flat.indexOf(`${selector} {`);
  expect(at, `找不到规则：${selector}`).toBeGreaterThan(-1);
  const start = flat.indexOf('{', at);
  const end = flat.indexOf('}', start);
  return flat.slice(start + 1, end);
}

describe('对话浮窗：极简态（抬头 + 一行输入框）', () => {
  // 回归：`.session-panes .chat-column` 是 flex: 1 1 0（正常态靠它充满分栏）。
  // 浮窗外壳是 height: auto，flex-basis 0 会把列高算成 0，输入框溢出后被 overflow: hidden 裁掉，
  // 界面上就只剩抬头那一行 —— 必须点展开才能发消息。极简态要把列改回按内容撑开。
  it('未展开时对话列按内容撑开，不被 flex-basis 0 压成 0 高', () => {
    const selector = ':global-not-used';
    void selector;
    // 这条规则用后代选择器写（.session-panes 的直系子元素在不同分屏形态下层级不同）
    const at = flat.indexOf(
      '.main-content--with-changes[data-chat-covered] > .session-panes:not([data-preview-chat-open]) :is(.chat-column, .session-pane-column) {',
    );
    expect(at).toBeGreaterThan(-1);
    const body = flat.slice(flat.indexOf('{', at) + 1, flat.indexOf('}', at));
    expect(body).toContain('flex: 0 0 auto');
    expect(body).toContain('height: auto');
  });

  it('并排拆分时外面那层 session-pane 同样按内容撑开', () => {
    const at = flat.indexOf(
      ".main-content--with-changes[data-chat-covered] > .session-panes:not([data-preview-chat-open]) > [data-testid='session-pane'] {",
    );
    expect(at).toBeGreaterThan(-1);
    const body = flat.slice(flat.indexOf('{', at) + 1, flat.indexOf('}', at));
    expect(body).toContain('flex: 0 0 auto');
    expect(body).toContain('height: auto');
  });

  it('极简态仍然隐藏会话正文，只留抬头与输入框', () => {
    expect(flat).toContain(
      '.main-content--with-changes[data-chat-covered] > .session-panes:not([data-preview-chat-open]) .chat-column > .chat-container',
    );
    // 输入框在浮窗里保持自撑（不被压扁）
    expect(
      ruleBody(
        '.main-content--with-changes[data-chat-covered] > .session-panes .chat-column .input-container',
      ),
    ).toContain('flex: none');
  });

  it('展开态依然吃满浮窗高度（修复不能把展开态也改成按内容排）', () => {
    expect(
      ruleBody(
        '.main-content--with-changes[data-chat-covered] > .session-panes[data-preview-chat-open]',
      ),
    ).toContain('height: min(70%, 48rem)');
  });

  it('收起与否默认是「展开」，只有用户自己收起来过才从按钮开始', () => {
    // 默认 false：进侧边铺满 / 专注模式先给极简对话框
    expect(hook).toMatch(/getItem\(MINIMIZED_KEY\) === '1'/);
    // 初始值读记忆；每次进入重新读一次（进出多少次都沿用同一个选法）
    expect(hook).toContain('useState(readStoredMinimized)');
    expect(hook).toMatch(/setMinimizedState\(readStoredMinimized\(\)\)/);
    // 只有主动收起（Esc 到最后一档 / 点收起按钮）才写记忆
    expect(hook).toContain('setMinimized(true)');
  });

  it('极简态允许变更摘要 pill 悬浮在浮窗外壳正上方外部', () => {
    expect(
      ruleBody(
        '.main-content--with-changes[data-chat-covered] > .session-panes:not([data-preview-chat-open]):not([data-preview-chat-min])',
      ),
    ).toContain('overflow: visible');
    const pillRule = ruleBody(
      '.main-content--with-changes[data-chat-covered] > .session-panes > .preview-chat-changes-pill',
    );
    expect(pillRule).toContain('position: absolute');
    expect(pillRule).toContain('inset-block-end: calc(100% + var(--cd-space-2))');
  });
});

describe('顶栏会话标题：侧边铺满时全局居中', () => {
  // 回归：绝对定位元素的 left + right 一旦超过顶栏宽度就是 over-constrained，
  // 浏览器按 LTR 丢掉右边界、把标题贴到右边（lead 含小房子 / 用户菜单 / 模式切换 / 负载监控，
  // --cd-titlebar-safe-inset 在窄窗口很容易超过半宽）。所以居中不能靠把 left/right 都设成 safe-inset。
  it('居中态用 left:0/right:0 + padding-inline 让位，而不是把 left/right 设成 safe-inset', () => {
    const body = ruleBody('.app-titlebar[data-titlebar-center] .app-titlebar-title');
    expect(body).toContain('left: 0');
    expect(body).toContain('right: 0');
    expect(body).toContain('padding-inline: min(var(--cd-titlebar-safe-inset, 0px), 20%)');
    // 不能再出现把安全边距当定位边界的写法
    expect(body).not.toContain('left: var(--cd-titlebar-safe-inset');
    expect(body).not.toContain('right: var(--cd-titlebar-safe-inset');
  });

  it('两侧让位仍有 20% 上限：内容再挤，几何中心也在顶栏中线上', () => {
    // 基础规则负责「宽度收成内容宽 + margin 自动分剩余空间」
    const base = ruleBody('.app-titlebar-title');
    expect(base).toContain('margin-inline: auto');
    expect(base).toContain('width: fit-content');
    // 居中态只叠 padding 让位，左右对称 → 中心不偏
    const body = ruleBody('.app-titlebar[data-titlebar-center] .app-titlebar-title');
    expect(body).toContain('20%');
  });
});
