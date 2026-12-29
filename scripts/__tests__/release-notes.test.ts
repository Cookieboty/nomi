import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';

const RELEASES_DIR = join(__dirname, '../../docs/releases');
const ENFORCE_FROM: [number, number, number] = [2, 6, 13];

const LIMITS = {
  zhSummaryMaxChars: 55,
  enSummaryMaxWords: 32,
  mainBulletsMin: 1,
  mainBulletsMax: 5,
  detailBulletsMax: 4,
  zhBulletMaxChars: 70,
  enBulletMaxWords: 38,
};

const ZH_CLICHE_PREFIX_RE = /^(这次|本次更新|本版本)/;
const EN_CLICHE_PREFIX_RE = /^This (release|update|version)\b/i;
const ENGLISH_SPLIT_RE = /^##\s+English\s*$/;

function parseVersion(name: string): [number, number, number] | null {
  const m = /^v(\d+)\.(\d+)\.(\d+)\.md$/.exec(name);
  if (!m) return null;
  return [Number(m[1]), Number(m[2]), Number(m[3])];
}

function compareVersion(a: [number, number, number], b: [number, number, number]): number {
  for (let i = 0; i < 3; i += 1) {
    if (a[i] !== b[i]) return a[i] - b[i];
  }
  return 0;
}

function countWords(text: string): number {
  return text.trim().split(/\s+/).filter(Boolean).length;
}

function parseHalf(
  lines: string[],
  detailHeading: string,
  label: string,
): { summary: string[]; mainBullets: string[]; detailBullets: string[]; errors: string[] } {
  const errors: string[] = [];
  const summary: string[] = [];
  const mainBullets: string[] = [];
  const detailBullets: string[] = [];
  let section: 'main' | 'details' = 'main';
  let seenBullet = false;

  for (const raw of lines) {
    const line = raw.trim();
    if (!line) continue;
    if (/^#{2,6}\s/.test(line)) {
      if (line === detailHeading && section === 'main') {
        section = 'details';
        continue;
      }
      errors.push(`${label}: unexpected heading "${line}"`);
      continue;
    }
    if (/^[-*+]\s+/.test(line)) {
      seenBullet = true;
      const body = line.replace(/^[-*+]\s+/, '').trim();
      if (section === 'details') detailBullets.push(body);
      else mainBullets.push(body);
      continue;
    }
    if (section === 'main' && !seenBullet) {
      summary.push(line);
    } else {
      errors.push(`${label}: unexpected paragraph line "${line}"`);
    }
  }

  return { summary, mainBullets, detailBullets, errors };
}

export function validateReleaseNotes(filename: string, markdown: string): string[] {
  const ver = parseVersion(filename);
  const expectedVer = ver ? `${ver[0]}.${ver[1]}.${ver[2]}` : null;
  const lines = markdown.replace(/\r\n/g, '\n').split('\n');
  const errors: string[] = [];

  const firstIdx = lines.findIndex((l) => l.trim().length > 0);
  const titleLine = firstIdx >= 0 ? lines[firstIdx].trim() : '';
  const titleMatch = /^# Nomi·诺米 (\d+\.\d+\.\d+)$/.exec(titleLine);
  if (!titleMatch) {
    errors.push(`title must match "# Nomi·诺米 X.Y.Z", got "${titleLine}"`);
  } else if (expectedVer && titleMatch[1] !== expectedVer) {
    errors.push(`title version ${titleMatch[1]} does not match filename ${expectedVer}`);
  }

  const splitAt = lines.findIndex((l) => ENGLISH_SPLIT_RE.test(l.trim()));
  if (splitAt < 0) {
    errors.push('missing standalone "## English" heading');
    return errors;
  }

  const zhLines = lines.slice(firstIdx + 1, splitAt);
  const enLines = lines.slice(splitAt + 1);

  const zh = parseHalf(zhLines, '## 细节', 'zh');
  const en = parseHalf(enLines, '## Details', 'en');
  errors.push(...zh.errors, ...en.errors);

  if (zh.summary.length !== 1) {
    errors.push(`zh summary must be a single line, got ${zh.summary.length}`);
  } else {
    const s = zh.summary[0];
    if (s.length > LIMITS.zhSummaryMaxChars) {
      errors.push(`zh summary length ${s.length} exceeds ${LIMITS.zhSummaryMaxChars}`);
    }
    if (ZH_CLICHE_PREFIX_RE.test(s)) {
      errors.push(`zh summary must not start with cliché prefix: "${s}"`);
    }
  }

  if (en.summary.length !== 1) {
    errors.push(`en summary must be a single line, got ${en.summary.length}`);
  } else {
    const s = en.summary[0];
    const words = countWords(s);
    if (words > LIMITS.enSummaryMaxWords) {
      errors.push(`en summary words ${words} exceeds ${LIMITS.enSummaryMaxWords}`);
    }
    if (EN_CLICHE_PREFIX_RE.test(s)) {
      errors.push(`en summary must not start with cliché prefix: "${s}"`);
    }
  }

  if (
    zh.mainBullets.length < LIMITS.mainBulletsMin ||
    zh.mainBullets.length > LIMITS.mainBulletsMax
  ) {
    errors.push(
      `zh main bullets count ${zh.mainBullets.length} must be in ${LIMITS.mainBulletsMin}..${LIMITS.mainBulletsMax}`,
    );
  }
  if (en.mainBullets.length !== zh.mainBullets.length) {
    errors.push(
      `en main bullets count ${en.mainBullets.length} must match zh ${zh.mainBullets.length}`,
    );
  }
  if (zh.detailBullets.length > LIMITS.detailBulletsMax) {
    errors.push(
      `zh detail bullets count ${zh.detailBullets.length} exceeds ${LIMITS.detailBulletsMax}`,
    );
  }
  if (en.detailBullets.length !== zh.detailBullets.length) {
    errors.push(
      `en detail bullets count ${en.detailBullets.length} must match zh ${zh.detailBullets.length}`,
    );
  }

  for (const [i, b] of zh.mainBullets.entries()) {
    if (b.length > LIMITS.zhBulletMaxChars) {
      errors.push(`zh main bullet #${i + 1} length ${b.length} exceeds ${LIMITS.zhBulletMaxChars}`);
    }
  }
  for (const [i, b] of zh.detailBullets.entries()) {
    if (b.length > LIMITS.zhBulletMaxChars) {
      errors.push(
        `zh detail bullet #${i + 1} length ${b.length} exceeds ${LIMITS.zhBulletMaxChars}`,
      );
    }
  }
  for (const [i, b] of en.mainBullets.entries()) {
    const words = countWords(b);
    if (words > LIMITS.enBulletMaxWords) {
      errors.push(`en main bullet #${i + 1} words ${words} exceeds ${LIMITS.enBulletMaxWords}`);
    }
  }
  for (const [i, b] of en.detailBullets.entries()) {
    const words = countWords(b);
    if (words > LIMITS.enBulletMaxWords) {
      errors.push(`en detail bullet #${i + 1} words ${words} exceeds ${LIMITS.enBulletMaxWords}`);
    }
  }

  return errors;
}

describe('release notes conciseness gate (>= 2.6.13)', () => {
  it('validates all release note files from 2.6.13 onward', () => {
    const files = readdirSync(RELEASES_DIR)
      .filter((f) => {
        const ver = parseVersion(f);
        return ver !== null && compareVersion(ver, ENFORCE_FROM) >= 0;
      })
      .sort();

    const failures: string[] = [];
    for (const file of files) {
      const content = readFileSync(join(RELEASES_DIR, file), 'utf8');
      const errs = validateReleaseNotes(file, content);
      if (errs.length > 0) failures.push(`${file}: ${errs.join('; ')}`);
    }
    expect(failures).toEqual([]);
  });

  it('accepts a concise bilingual release note', () => {
    const sample = `# Nomi·诺米 2.9.0

精简了订阅面板并支持快速查看会话产物。

- 个人中心改为紧凑磁贴并展示多窗口额度。
- 右侧面板可直接预览会话产物。

## 细节

- 修复切换标签后产物归属丢失的问题。

## English

Streamlined the subscription panel with built-in session artifact browsing.

- Rebuilt the user menu with compact tiles and multi-window quotas.
- Added direct session artifact preview in the side pane.

## Details

- Fixed artifact ownership dropping when switching tabs.
`;
    expect(validateReleaseNotes('v2.9.0.md', sample)).toEqual([]);
  });

  it('rejects cliché prefixes, oversized summaries, excess bullets, and mismatched counts', () => {
    const bad = `# Nomi·诺米 2.9.1

这次更新重做了非常多的东西并且顺便修了很多问题同时还优化了整体体验以及各种长复句拼在一起的内容让用户一眼看不过来。

- 一
- 二
- 三
- 四
- 五
- 六

## 额外标题

- 不允许

## English

This release adds way too many things in one sentence and repeats every single feature across the whole app without keeping it concise at all for readers to scan quickly and easily today.

- One.
`;
    const errs = validateReleaseNotes('v2.9.1.md', bad);
    expect(errs.some((e) => e.includes('zh summary length'))).toBe(true);
    expect(errs.some((e) => e.includes('cliché prefix'))).toBe(true);
    expect(errs.some((e) => e.includes('en summary words'))).toBe(true);
    expect(errs.some((e) => e.includes('main bullets count 7'))).toBe(true);
    expect(errs.some((e) => e.includes('unexpected heading'))).toBe(true);
    expect(errs.some((e) => e.includes('must match zh'))).toBe(true);
  });
});
