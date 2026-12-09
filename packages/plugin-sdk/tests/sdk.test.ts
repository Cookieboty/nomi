import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

import { afterEach, describe, expect, it } from 'vitest';

import { initPluginTemplate, packPluginDir, validatePluginDir } from '../src/index';

const tmpDirs: string[] = [];

afterEach(() => {
  while (tmpDirs.length > 0) {
    const dir = tmpDirs.pop()!;
    fs.rmSync(dir, { recursive: true, force: true });
  }
});

describe('@nomi-ai/plugin-sdk', () => {
  it('initializes, validates, and packs a valid .nomiplugin archive', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nomi-sdk-test-'));
    tmpDirs.push(dir);

    initPluginTemplate(dir, 'acme.starter');
    const report = validatePluginDir(dir);
    expect(report.valid).toBe(true);
    expect(report.tier).toBe('sandboxed');

    const packed = packPluginDir(dir);
    expect(fs.existsSync(packed.outPath)).toBe(true);
    expect(packed.sha256).toHaveLength(64);
    const header = fs.readFileSync(packed.outPath).subarray(0, 4);
    // Standard ZIP local file header magic PK\x03\x04
    expect(Array.from(header)).toEqual([0x50, 0x4b, 0x03, 0x04]);
  });

  it('rejects missing files or path traversal in manifest', () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'nomi-sdk-bad-'));
    tmpDirs.push(dir);

    fs.writeFileSync(
      path.join(dir, 'manifest.json'),
      JSON.stringify({
        schemaVersion: 1,
        id: 'bad.plugin',
        version: '1.0.0',
        name: { en: 'Bad' },
        contributes: { styles: ['../escape.css'] },
      }),
    );

    const report = validatePluginDir(dir);
    expect(report.valid).toBe(false);
    expect(report.issues.some((i) => i.message.includes('unsafe relative path'))).toBe(true);
  });
});
