// 侧边文件树的选中态：用**描边**标记，不铺背景色。
//
// 回归：之前选中行是 16% 红色的背景块（外层行壳再叠 12%），
// 在图片主题 / 玻璃底栏上整行颜色被子掀起来，跟周围卡片抢眼。
// 现在只画一圈轮廓，文字与图标保持原色。
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

const here = dirname(fileURLToPath(import.meta.url));
const css = readFileSync(
  resolve(here, '../src/components/SessionWorkspace/ChangeFileTree.module.css'),
  'utf8',
);

const flat = css.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\s+/g, ' ');

function body(selector: string): string {
  // 必须从选择器开头匹配：`.wbTreeFileRow[data-ignored] .wbTreeFile {` 里也含 `.wbTreeFile {`
  const needle = `${selector} {`;
  let at = -1;
  for (let i = flat.indexOf(needle); i !== -1; i = flat.indexOf(needle, i + 1)) {
    const before = flat.slice(0, i).trimEnd();
    if (before === '' || before.endsWith('}') || before.endsWith(',')) {
      at = i;
      break;
    }
  }
  expect(at, `找不到规则：${selector}`).toBeGreaterThan(-1);
  return flat.slice(flat.indexOf('{', at) + 1, flat.indexOf('}', at));
}

describe('侧边文件树选中态', () => {
  it('选中时只改描边颜色，不铺背景', () => {
    const active = body('.wbTreeFile[data-active]');
    expect(active).toContain('background: none');
    expect(active).toContain('border-color:');
    // 不再把文字染成危险色：选中是定位，不是报错
    expect(active).toContain('color: var(--cd-color-text)');
    expect(active).not.toContain('--cd-color-danger');
  });

  it('基础态就带 1px 透明边，选中时加边不会跳行高', () => {
    const base = body('.wbTreeFile');
    expect(base).toContain('border: 1px solid transparent');
    expect(base).toContain('border-radius: var(--cd-radius-sm)');
  });

  it('外层行壳不再叠一层背景', () => {
    expect(body('.wbTreeFileRow[data-active]')).toContain('background: none');
  });
});
