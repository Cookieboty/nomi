// 主会话 markdown 表格：单元格里有很长的文件路径时不能把表格撑变形。
//
// 回归：`.md` 上写了 `overflow-wrap: anywhere`（段落里长 URL 需要），它会继承进 th/td。
// `anywhere` 的语义是「连 min-content 都算 1 个字符」，WebKit 真会把只放路径的那列
// 压成 1ch —— 屏幕上就是一个字母一行竖排、别的列被挤到右边。
// 所以单元格必须显式改成 `break-word`（min-content = 最长单词，列宽保留）。
//
// 注：这条只能在规范层断言。Chromium 不会缩到 1ch，用 playwright 复现不出来，
// 而应用跑在 WKWebView 上 —— 靠浏览器实测会把这个问题放过去。
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

const here = dirname(fileURLToPath(import.meta.url));
const css = readFileSync(
  resolve(here, '../src/components/Conversation/Markdown.module.css'),
  'utf8',
);

const flat = css.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\s+/g, ' ');

function body(selector: string): string {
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

describe('markdown 表格里的长路径', () => {
  it('单元格不用 anywhere（那会把列压成一字宽），改成 break-word + 宽度下限', () => {
    const cell = body('.md th, .md td');
    expect(cell).toContain('overflow-wrap: break-word');
    expect(cell).not.toContain('overflow-wrap: anywhere');
    expect(cell).toContain('min-width: 4ch');
    expect(cell).toContain('word-break: normal');
  });

  it('格内代码 / 链接允许断行，不被自身的 nowrap 撑破单元格', () => {
    const leaf = body('.md th code, .md td code, .md th a, .md td a');
    expect(leaf).toContain('white-space: normal');
    expect(leaf).toContain('overflow-wrap: break-word');
  });

  it('段落仍然保留 anywhere（长 URL 不能撑破对话列）', () => {
    expect(body('.md')).toContain('overflow-wrap: anywhere');
  });

  it('表格容器保留横向滚动：路径确实超宽时滚动，而不是挤压列', () => {
    expect(body('.tableWrap')).toContain('overflow-x: auto');
  });
});
