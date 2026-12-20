// @vitest-environment node
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  renameSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

import { repoPath } from '@nomi-ai/repo-paths';
import { afterEach, describe, expect, it } from 'vitest';

const { buildI18n } = (await import(
  pathToFileURL(repoPath('packages/i18n/scripts/build.mjs')).href
)) as {
  buildI18n: (opts?: {
    root?: string;
    renameFn?: (from: string, to: string) => void;
  }) => Promise<boolean>;
};

function setupFixture(dir: string) {
  mkdirSync(join(dir, 'src'), { recursive: true });
  writeFileSync(
    join(dir, 'tsconfig.json'),
    JSON.stringify({
      compilerOptions: {
        outDir: 'dist',
        rootDir: 'src',
        declaration: true,
        module: 'ESNext',
        moduleResolution: 'bundler',
        target: 'ES2022',
        strict: true,
        skipLibCheck: true,
      },
      include: ['src/**/*'],
    }),
  );
  writeFileSync(
    join(dir, 'tsconfig.cjs.json'),
    JSON.stringify({
      extends: './tsconfig.json',
      compilerOptions: {
        outDir: 'dist-cjs',
        declaration: false,
        module: 'CommonJS',
        moduleResolution: 'Node',
        verbatimModuleSyntax: false,
        ignoreDeprecations: '6.0',
      },
    }),
  );
  writeFileSync(join(dir, 'src', 'helper.ts'), 'export const greeting = "hello";\n');
  writeFileSync(
    join(dir, 'src', 'index.ts'),
    "import { greeting } from './helper';\nexport const version: number = 1;\nexport { greeting };\n",
  );
}

describe('@nomi-ai/i18n atomic build', () => {
  const dirs: string[] = [];

  afterEach(() => {
    for (const d of dirs.splice(0)) {
      rmSync(d, { recursive: true, force: true });
    }
  });

  it('builds ESM and CJS in staging dirs, preserves previous output on failure, and cleans .tmp', async () => {
    const root = mkdtempSync(join(tmpdir(), 'i18n-atomic-build-'));
    dirs.push(root);
    setupFixture(root);

    // Step 1: initial successful atomic build.
    expect(await buildI18n({ root })).toBe(true);
    const v1Esm = readFileSync(join(root, 'dist', 'index.js'), 'utf8');
    const v1Dts = readFileSync(join(root, 'dist', 'index.d.ts'), 'utf8');
    const v1Cjs = readFileSync(join(root, 'dist-cjs', 'index.js'), 'utf8');
    const v1CjsPkg = JSON.parse(readFileSync(join(root, 'dist-cjs', 'package.json'), 'utf8')) as {
      type: string;
    };
    expect(v1Esm).toContain("from './helper.js'");
    expect(v1Dts).toContain('export declare const version: number');
    expect(v1Cjs).toContain('exports.version = 1');
    expect(v1CjsPkg.type).toBe('commonjs');
    expect(readdirSync(join(root, '.tmp'))).toEqual([]);

    // Step 2: broken TS leaves previous dist and dist-cjs untouched.
    writeFileSync(join(root, 'src', 'index.ts'), 'export const version: number = "broken";\n');
    expect(await buildI18n({ root })).toBe(false);
    expect(readFileSync(join(root, 'dist', 'index.js'), 'utf8')).toBe(v1Esm);
    expect(readFileSync(join(root, 'dist-cjs', 'index.js'), 'utf8')).toBe(v1Cjs);
    expect(readdirSync(join(root, '.tmp'))).toEqual([]);

    // Step 3: fixing error atomically replaces both dist and dist-cjs.
    writeFileSync(
      join(root, 'src', 'index.ts'),
      "import { greeting } from './helper';\nexport const version: number = 2;\nexport { greeting };\n",
    );
    expect(await buildI18n({ root })).toBe(true);
    expect(readFileSync(join(root, 'dist', 'index.js'), 'utf8')).toContain('version = 2');
    expect(readFileSync(join(root, 'dist-cjs', 'index.js'), 'utf8')).toContain(
      'exports.version = 2',
    );
    expect(readdirSync(join(root, '.tmp'))).toEqual([]);
  }, 30000);

  it('rolls back dist if swapping dist-cjs fails', async () => {
    const root = mkdtempSync(join(tmpdir(), 'i18n-atomic-rollback-'));
    dirs.push(root);
    setupFixture(root);

    expect(await buildI18n({ root })).toBe(true);
    const v1Esm = readFileSync(join(root, 'dist', 'index.js'), 'utf8');
    const v1Cjs = readFileSync(join(root, 'dist-cjs', 'index.js'), 'utf8');

    writeFileSync(
      join(root, 'src', 'index.ts'),
      "import { greeting } from './helper';\nexport const version: number = 2;\nexport { greeting };\n",
    );

    let calls = 0;
    await expect(
      buildI18n({
        root,
        renameFn: (from, to) => {
          calls += 1;
          // 1: dist -> esmBackup, 2: esmStaging -> dist, 3: dist-cjs -> cjsBackup, 4: cjsStaging -> dist-cjs (fail!)
          if (calls === 4) {
            throw new Error('simulated cjs rename failure');
          }
          renameSync(from, to);
        },
      }),
    ).rejects.toThrow('simulated cjs rename failure');

    expect(existsSync(join(root, 'dist', 'index.js'))).toBe(true);
    expect(existsSync(join(root, 'dist-cjs', 'index.js'))).toBe(true);
    expect(readFileSync(join(root, 'dist', 'index.js'), 'utf8')).toBe(v1Esm);
    expect(readFileSync(join(root, 'dist-cjs', 'index.js'), 'utf8')).toBe(v1Cjs);
  }, 30000);
});
