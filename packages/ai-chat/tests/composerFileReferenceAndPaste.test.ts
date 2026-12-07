/**
 * 两件事的契约：
 *   1. 「添加到当前对话」→ 引用卡片（`[AGENTS.md](/abs/AGENTS.md)`），不是 `@路径` 文本；
 *   2. 粘贴超长文本 → 生成「黏贴文本」附件，不把正文塞进输入框。
 * 这里只测纯函数层（草稿解析 + 引用行生成 + 粘贴判定），UI 挂接在
 * fileContextMenu.test.tsx / composerReferences.test.tsx。
 */
import { describe, expect, it } from 'vitest';

import {
  parseReferenceDraft,
  serializeReferenceDraft,
  splitReferenceDraft,
} from '../src/components/MessageInput/useReferenceDraft';
import {
  PASTE_AS_FILE_MIN_CHARS,
  PASTE_AS_FILE_MIN_LINES,
  pasteTextAttachment,
  shouldPasteAsFile,
  splitFileAttachments,
} from '../src/services/fileAttachments';
import { fileReferenceMarkdown } from '../src/utils/fileReference';

describe('文件引用卡片', () => {
  it('生成整文件的引用行：`[文件名](/绝对路径)`，不带 @', () => {
    const md = fileReferenceMarkdown('/Users/tanx/proj/AGENTS.md');
    expect(md).toBe('[AGENTS.md](/Users/tanx/proj/AGENTS.md)');
    expect(md).not.toContain('@');
  });

  it('文件名里的方括号 / 路径里的圆括号不会把链接拆坏', () => {
    expect(fileReferenceMarkdown('/Users/tanx/proj/weird[1].ts')).toBe(
      '[weird\\[1\\].ts](/Users/tanx/proj/weird[1].ts)',
    );
    expect(fileReferenceMarkdown('/Users/tanx/proj/a(1).ts')).toBe(
      '[a(1).ts](/Users/tanx/proj/a%281%29.ts)',
    );
  });

  it('整文件引用能被草稿解析器认成引用块（标签就是文件名，没有 :1-1）', () => {
    const md = '[AGENTS.md](/Users/tanx/proj/AGENTS.md)';
    const parsed = parseReferenceDraft(md);
    expect(parsed.references).toHaveLength(1);
    expect(parsed.references[0]!.label).toBe('AGENTS.md');
    // 原样序列化回去：既没丢行号（本来就没有），也没变形
    expect(serializeReferenceDraft(parsed)).toBe(md);
  });

  it('带行号的引用仍按老格式解析（选中一段文字的「问助手」不变）', () => {
    const md = '[a.ts:3-8](/work/proj/a.ts:3-8)';
    const parsed = parseReferenceDraft(md);
    expect(parsed.references[0]!.label).toBe('a.ts:3-8');
  });

  it('相对路径 / 网页链接仍然只是普通 markdown，不变引用卡片', () => {
    const value = '[Relative](file.md)\n[Web](https://example.com)';
    expect(splitReferenceDraft(value)).toEqual({ text: value, references: [] });
  });
});

describe('粘贴长文本 → 黏贴文件', () => {
  it('短文本不动（还是直接进输入框）', () => {
    expect(shouldPasteAsFile('看一下这个报错：TypeError: x is undefined')).toBe(false);
  });

  it('按字符数触发', () => {
    expect(shouldPasteAsFile('x'.repeat(PASTE_AS_FILE_MIN_CHARS - 1))).toBe(false);
    expect(shouldPasteAsFile('x'.repeat(PASTE_AS_FILE_MIN_CHARS))).toBe(true);
  });

  it('按行数触发（末尾换行不算一行）', () => {
    const lines = Array.from({ length: PASTE_AS_FILE_MIN_LINES }, (_, i) => `line ${i}`).join('\n');
    expect(shouldPasteAsFile(lines)).toBe(true);
    // 少一行、且末尾多一个换行 → 不算超行
    const shorter = Array.from({ length: PASTE_AS_FILE_MIN_LINES - 1 }, (_, i) => `line ${i}`).join(
      '\n',
    );
    expect(shouldPasteAsFile(`${shorter}\n`)).toBe(false);
  });

  it('生成附件：名字像文件、带全文、故意不给 path', () => {
    const att = pasteTextAttachment('一大段日志\n'.repeat(200), new Date(2026, 11, 7, 15, 30, 12));
    expect(att.name).toBe('黏贴文本-20261207-153012.txt');
    expect(att.text).toContain('一大段日志');
    // 无 path：CLI 后端不能读它，所以内容必须随正文走（不能被 strip 掉）
    expect(att.path).toBe('');
    expect(att.size).toBeGreaterThan(1000);
  });

  it('无 path 的附件序列化时保留全文，发出去模型能读到', () => {
    const att = pasteTextAttachment('hello\nworld');
    const body = `<attached-file name="${att.name}" path="">\n${att.text}\n</attached-file>`;
    const split = splitFileAttachments(`看看这个\n\n${body}`);
    expect(split.text).toBe('看看这个');
    expect(split.files).toHaveLength(1);
    expect(split.files[0]!.text).toBe('hello\nworld');
  });
});
