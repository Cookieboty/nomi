import fs from 'node:fs';
import path from 'node:path';

import { repoPath } from '@nomi-ai/repo-paths';
import { describe, expect, it } from 'vitest';

const SCAN_ROOTS = [
  'packages/ui/src',
  'packages/ai-chat/src',
  'packages/voice/src',
  'packages/renderer/src',
] as const;

function collectSourceFiles(dir: string, out: string[] = []): string[] {
  if (!fs.existsSync(dir)) return out;
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, ent.name);
    if (ent.isDirectory()) {
      if (['node_modules', 'dist', 'tests', '__tests__'].includes(ent.name)) continue;
      collectSourceFiles(full, out);
    } else if (/\.(ts|tsx)$/.test(ent.name) && !/\.test\.tsx?$/.test(ent.name)) {
      out.push(full);
    }
  }
  return out;
}

describe('全仓 UI 图标风格一致性门禁', () => {
  const files = SCAN_ROOTS.flatMap((rel) => collectSourceFiles(repoPath(rel)));
  const rootDir = repoPath('.');
  const relOf = (f: string) => path.relative(rootDir, f).replace(/\\/g, '/');

  it('禁止混入 Tabler Icon*Filled 实心图标变体', () => {
    const violations: string[] = [];
    const importRe = /import\s*\{([^}]+)\}\s*from\s*['"]@tabler\/icons-react['"]/g;
    for (const file of files) {
      const src = fs.readFileSync(file, 'utf8');
      importRe.lastIndex = 0;
      let m: RegExpExecArray | null;
      while ((m = importRe.exec(src)) !== null) {
        for (const part of m[1].split(',')) {
          const clean = part.replace(/\/\*[\s\S]*?\*\/|\/\/.*/g, '').trim();
          if (!clean || clean.startsWith('type ')) continue;
          const orig = clean.split(/\s+as\s+/)[0].trim();
          if (orig.startsWith('Icon') && orig.includes('Filled')) {
            violations.push(`${relOf(file)}: ${orig}`);
          }
        }
      }
    }
    expect(violations).toEqual([]);
  });

  it('禁止在业务组件中裸渲染 @tabler/icons-react 图标（必须走 Icon / AppIcon 统一 1.75 线宽）', () => {
    const violations: string[] = [];
    const importRe = /import\s*\{([^}]+)\}\s*from\s*['"]@tabler\/icons-react['"]/g;
    for (const file of files) {
      const rel = relOf(file);
      if (rel === 'packages/ui/src/icons.tsx') continue;
      const src = fs.readFileSync(file, 'utf8');
      importRe.lastIndex = 0;
      const locals: { orig: string; local: string }[] = [];
      let m: RegExpExecArray | null;
      while ((m = importRe.exec(src)) !== null) {
        for (const part of m[1].split(',')) {
          const clean = part.replace(/\/\*[\s\S]*?\*\/|\/\/.*/g, '').trim();
          if (!clean || clean.startsWith('type ')) continue;
          const tokens = clean.split(/\s+as\s+/);
          const orig = tokens[0].trim();
          const local = (tokens[1] || tokens[0]).trim();
          if (orig.startsWith('Icon')) locals.push({ orig, local });
        }
      }
      if (!locals.length) continue;
      const lines = src.split('\n');
      for (const { orig, local } of locals) {
        const jsxRe = new RegExp(`<${local}(?=[\\s/>]|$)`);
        lines.forEach((line, idx) => {
          if (jsxRe.test(line)) {
            violations.push(`${rel}:${idx + 1} (${orig} as ${local})`);
          }
        });
      }
    }
    expect(violations).toEqual([]);
  });

  it('禁止使用 ✕ 字符图形充当 UI 关闭图标', () => {
    const violations: string[] = [];
    for (const file of files) {
      const rel = relOf(file);
      const lines = fs.readFileSync(file, 'utf8').split('\n');
      lines.forEach((line, idx) => {
        const trimmed = line.trim();
        if (trimmed.startsWith('//') || trimmed.startsWith('*') || trimmed.startsWith('/*')) return;
        if (trimmed.includes('✕')) {
          violations.push(`${rel}:${idx + 1}: ${trimmed}`);
        }
      });
    }
    expect(violations).toEqual([]);
  });
});
