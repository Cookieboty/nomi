import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

import { afterEach, describe, expect, it } from 'vitest';

import { defaultPluginIdForDir, parseCliArgs } from '../src/cli';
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

describe('nomi-plugin CLI arguments', () => {
  it('parses --id in both forms and keeps positionals', () => {
    expect(parseCliArgs(['init', 'demo.pack', '--id', 'acme.demo'])).toMatchObject({
      positionals: ['init', 'demo.pack'],
      id: 'acme.demo',
      idFlagSeen: true,
    });
    expect(parseCliArgs(['init', '--id=acme.demo', 'demo.pack'])).toMatchObject({
      positionals: ['init', 'demo.pack'],
      id: 'acme.demo',
      idFlagSeen: true,
    });
    expect(parseCliArgs(['init', 'demo.pack', '--id'])).toMatchObject({
      id: undefined,
      idFlagSeen: true,
    });
    expect(parseCliArgs(['pack', 'demo.pack', '--wat']).unknownFlags).toEqual(['--wat']);
  });

  it('derives the default plugin id from the directory name when valid', () => {
    expect(defaultPluginIdForDir('demo.safe.pack')).toBe('demo.safe.pack');
    expect(defaultPluginIdForDir('/tmp/My-Plugin')).toBe('my-plugin');
    expect(defaultPluginIdForDir('/tmp/a')).toBe('studio.starter');
    expect(defaultPluginIdForDir('/tmp/插件')).toBe('studio.starter');
  });
});
