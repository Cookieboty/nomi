import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { repoRoot } from '@nomi-ai/repo-paths';
import { describe, expect, it, vi } from 'vitest';

import {
  collectPackageRuntimeEntries,
  createWorkspaceDistReloadPlugin,
  devBuildCommand,
  parseDevArgs,
  resolveGoBuildConfig,
} from '../../apps/desktop-go/dev.mjs';

describe('dev script configuration', () => {
  it('parses dev flags and forwards remaining args', () => {
    expect(parseDevArgs([])).toEqual({ skipDeps: false, prod: false, appArgs: [] });
    expect(parseDevArgs(['--prod'])).toEqual({ skipDeps: false, prod: true, appArgs: [] });
    expect(parseDevArgs(['--prod', '--skip-deps', '--foo', 'bar'])).toEqual({
      skipDeps: true,
      prod: true,
      appArgs: ['--foo', 'bar'],
    });
    expect(parseDevArgs(['--prod', '--', '--skip-deps', '--prod'])).toEqual({
      skipDeps: false,
      prod: true,
      appArgs: ['--skip-deps', '--prod'],
    });
  });

  it('keeps Windows dev builds non-interactive without disabling the cache or hiding errors', () => {
    for (const filters of [['@nomi-ai/renderer^...', '@nomi-ai/ai-chat^...'], ['@nomi-ai/ui']]) {
      const { args, options } = devBuildCommand(filters, 'win32');
      expect(args.slice(1)).toEqual([
        'turbo',
        'run',
        'build',
        ...filters.map((pkg) => `--filter=${pkg}`),
        '--output-logs=errors-only',
        '--ui=stream',
      ]);
      expect(options.stdio).toEqual(['ignore', 'inherit', 'inherit']);
    }
  });

  it.each(['darwin', 'linux'])('keeps the default terminal behavior on %s', (platform) => {
    const { args, options } = devBuildCommand(['@nomi-ai/ui'], platform);
    expect(args).not.toContain('--ui=stream');
    expect(options.stdio).toBe('inherit');
  });

  it('resolves Go build tags and output names for dev vs prod profiles', () => {
    expect(resolveGoBuildConfig({ platform: 'darwin', prod: false })).toEqual({
      tags: 'nomi_dev,private_mac_apis',
      binName: 'nomi-dev',
      nextBinName: 'nomi-dev.next',
    });
    expect(resolveGoBuildConfig({ platform: 'darwin', prod: true })).toEqual({
      tags: 'private_mac_apis',
      binName: 'nomi',
      nextBinName: 'nomi.next',
    });

    expect(resolveGoBuildConfig({ platform: 'linux', prod: false })).toEqual({
      tags: 'nomi_dev,gtk3',
      binName: 'nomi-dev',
      nextBinName: 'nomi-dev.next',
    });
    expect(resolveGoBuildConfig({ platform: 'linux', prod: true })).toEqual({
      tags: 'gtk3',
      binName: 'nomi',
      nextBinName: 'nomi.next',
    });

    expect(resolveGoBuildConfig({ platform: 'win32', prod: false })).toEqual({
      tags: 'nomi_dev',
      binName: 'nomi-dev.exe',
      nextBinName: 'nomi-dev.next.exe',
    });
    expect(resolveGoBuildConfig({ platform: 'win32', prod: true })).toEqual({
      tags: '',
      binName: 'nomi.exe',
      nextBinName: 'nomi.next.exe',
    });
  });

  it('defines pnpm dev:prod in root package.json', () => {
    const pkg = JSON.parse(readFileSync(join(repoRoot(), 'package.json'), 'utf8')) as {
      scripts: Record<string, string>;
    };
    expect(pkg.scripts.dev).toContain('apps/desktop-go/dev.mjs');
    expect(pkg.scripts.dev).not.toContain('--prod');
    expect(pkg.scripts['dev:prod']).toContain('scripts/doctor.mjs --quick');
    expect(pkg.scripts['dev:prod']).toContain('apps/desktop-go/dev.mjs --prod');
  });

  it('collects runtime entry paths from package.json and skips types branches', () => {
    const pkgDir = join(repoRoot(), 'packages', 'contract');
    const entries = collectPackageRuntimeEntries(pkgDir, () =>
      JSON.stringify({
        main: './dist/index.cjs',
        module: './dist/index.js',
        types: './dist/index.d.ts',
        exports: {
          '.': {
            types: './dist/index.d.ts',
            import: './dist/index.js',
            require: './dist/index.cjs',
          },
          './app': {
            types: './dist/app/index.d.ts',
            import: './dist/app/index.js',
          },
          './glob/*': './dist/*.js',
        },
      }),
    );
    expect(entries).toEqual([
      join(pkgDir, 'dist', 'index.cjs'),
      join(pkgDir, 'dist', 'index.js'),
      join(pkgDir, 'dist', 'app', 'index.js'),
    ]);
  });

  it('suppresses mid-build workspace dist HMR updates until runtime entries exist', () => {
    const fakeRoot = join(repoRoot(), '.fake-repo-root');
    const contractDir = join(fakeRoot, 'packages', 'contract');
    const entryMain = join(contractDir, 'dist', 'index.js');
    const entryApp = join(contractDir, 'dist', 'app', 'index.js');
    const existing = new Set<string>();
    let now = 0;
    const timers: Array<{ id: number; fn: () => void; ms: number }> = [];
    let nextId = 1;

    const invalidated: unknown[] = [];
    const sent: unknown[] = [];
    const modNode = { id: entryMain };
    const moduleGraph = {
      fileToModulesMap: new Map([[entryMain, new Set([modNode])]]),
      invalidateModule: (m: unknown) => invalidated.push(m),
    };
    const server = {
      environments: { client: { moduleGraph } },
      ws: { send: (msg: unknown) => sent.push(msg) },
      httpServer: { once: vi.fn() },
    };

    const plugin = createWorkspaceDistReloadPlugin({
      root: fakeRoot,
      debounceMs: 250,
      retryMs: 150,
      maxWaitMs: 5000,
      existsFn: (p) => existing.has(p),
      readFileFn: () =>
        JSON.stringify({
          module: './dist/index.js',
          exports: { './app': { import: './dist/app/index.js' } },
        }),
      nowFn: () => now,
      setTimerFn: (fn, ms) => {
        const id = nextId++;
        timers.push({ id, fn, ms });
        return id;
      },
      clearTimerFn: (id) => {
        const idx = timers.findIndex((t) => t.id === id);
        if (idx >= 0) timers.splice(idx, 1);
      },
    });

    // View source files pass through to normal Vite HMR.
    expect(
      plugin.hotUpdate({
        type: 'update',
        file: join(fakeRoot, 'packages', 'ai-chat', 'src', 'App.tsx'),
        server,
      }),
    ).toBeUndefined();

    // Declaration and source map emits are swallowed without scheduling reload.
    expect(
      plugin.hotUpdate({
        type: 'update',
        file: join(contractDir, 'dist', 'index.d.ts'),
        server,
      }),
    ).toEqual([]);
    expect(
      plugin.hotUpdate({
        type: 'update',
        file: join(contractDir, 'dist', 'index.js.map'),
        server,
      }),
    ).toEqual([]);
    expect(timers).toHaveLength(0);

    // Deleting dist/index.js suppresses HMR and waits while entries are missing.
    expect(plugin.hotUpdate({ type: 'delete', file: entryMain, server })).toEqual([]);
    expect(timers).toHaveLength(1);
    expect(timers[0]!.ms).toBe(250);

    now = 300;
    const first = timers.shift()!;
    first.fn();
    expect(sent).toHaveLength(0);
    expect(timers).toHaveLength(1);
    expect(timers[0]!.ms).toBe(150);

    // Even if only one entry is back, keep waiting.
    existing.add(entryMain);
    now = 450;
    const second = timers.shift()!;
    second.fn();
    expect(sent).toHaveLength(0);
    expect(timers).toHaveLength(1);

    // Once all runtime entries exist, invalidate moduleGraph and send one full-reload.
    existing.add(entryApp);
    now = 600;
    const third = timers.shift()!;
    third.fn();
    expect(invalidated).toEqual([modNode]);
    expect(sent).toEqual([{ type: 'full-reload' }]);
    expect(timers).toHaveLength(0);
  });
});
