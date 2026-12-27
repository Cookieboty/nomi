import { execFileSync } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

import { describe, expect, it } from 'vitest';

import { loadPack, modelListFor } from '../character/pack.mjs';
import { selectedPackDir } from '../character/paths.mjs';
import { packModuleData, publishedFiles, staticArtModule } from '../character/vite-plugin.mjs';

const root = join(fileURLToPath(import.meta.url), '..', '..', '..');

function run(script: string, env: Record<string, string> = {}, args: string[] = []) {
  return execFileSync(process.execPath, [join(root, 'scripts/character', script), ...args], {
    cwd: root,
    env: { ...process.env, CHARACTER_PACK: '', ...env },
    encoding: 'utf8',
  });
}

describe('character pack scripts', () => {
  it('check defaults to characters/test-dummy and passes on static-demo', () => {
    expect(run('check.mjs')).toContain('mode=static');
    const out = run('check.mjs', {}, ['examples/static-demo.pack']);
    expect(out).toContain('mode=static');
    expect(out).toContain('OK');
  });

  it('apply reports zero-character build by default and validates CHARACTER_PACK when set', () => {
    expect(run('apply.mjs')).toContain('zero-character build');
    expect(run('apply.mjs', { CHARACTER_PACK: 'characters/test-dummy' })).toMatch(
      /id=test-dummy mode=static/,
    );
    expect(existsSync(join(root, 'packages/renderer/src/mascot/character.generated.json'))).toBe(
      false,
    );
  });

  it('init scaffolds a valid pack from the test-dummy template', () => {
    const dir = mkdtempSync(join(tmpdir(), 'character-init-'));
    const target = join(dir, 'my-pack');
    try {
      run('init.mjs', {}, [target, 'my-pack']);
      expect(JSON.parse(readFileSync(join(target, 'manifest.json'), 'utf8')).id).toBe('my-pack');
      expect(run('check.mjs', {}, [target])).toContain('OK');
    } finally {
      rmSync(dir, { recursive: true, force: true });
    }
  });
});

describe('pack selection and build data', () => {
  it('defaults to null (Zero-Character Core) and honours CHARACTER_PACK', () => {
    expect(selectedPackDir({})).toBeNull();
    expect(selectedPackDir({ CHARACTER_PACK: 'characters/test-dummy' })).toBe(
      join(root, 'characters/test-dummy'),
    );
    expect(() => selectedPackDir({ CHARACTER_PACK: 'characters/nope' })).toThrow(/not found/);
  });

  it('renderer data and model list come from the selected pack', async () => {
    const { pack } = await loadPack(join(root, 'characters/test-dummy'));
    const data = packModuleData(pack);
    expect(data).toMatchObject({ id: 'test-dummy', mode: 'static', base: './character/' });
    expect(data.assets.static).toBe('static/character.webp');
    const list = modelListFor(pack);
    expect(list.models).toHaveLength(1);
    expect(list.models[0]).toMatchObject({ name: 'test-dummy', displayName: 'Pip·小纸' });
    expect(JSON.stringify(list)).not.toMatch(/Nomi|诺米/);
  });

  it('staticArtModule emits the pack static art or null when none is bundled', async () => {
    const dummyDir = join(root, 'characters/test-dummy');
    const { pack: dummy } = await loadPack(dummyDir);
    expect(staticArtModule(dummyDir, dummy)).toBe(
      'export default "./character/static/character.webp";\n',
    );
    expect(staticArtModule(null, null)).toBe('export default null;\n');
    expect(publishedFiles(null, null, 'all')).toEqual([]);
  });
});
