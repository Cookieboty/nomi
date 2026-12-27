/**
 * Vite plugin: serve / emit the selected character pack (`CHARACTER_PACK`), or nothing
 * (Zero-Character Core) when `CHARACTER_PACK` is unset.
 *
 * When `dir === null` (default build):
 *   - `virtual:character-pack` exports `null`;
 *   - `virtual:character-static-art` exports `null`;
 *   - no `character/*` files are emitted;
 *   - `assets/models/model-list.json` is emitted as an empty list (`{ models: [], version: "4.0.0" }`).
 */
import { createReadStream, readFileSync } from 'node:fs';
import { extname, join } from 'node:path';

import { listPackFiles, loadPack, modelListFor, remoteFilesOf } from './pack.mjs';
import { selectedPackDir } from './paths.mjs';

export const VIRTUAL_ID = 'virtual:character-pack';
const RESOLVED_ID = `\0${VIRTUAL_ID}`;
export const STATIC_ART_ID = 'virtual:character-static-art';
const RESOLVED_STATIC_ART_ID = `\0${STATIC_ART_ID}`;
export const PACK_URL_PREFIX = 'character/';
const MODEL_LIST = 'assets/models/model-list.json';
const ONBOARDING = ['welcome.webp', 'profile.webp', 'provider.webp', 'privacy.webp'];

const MIME = {
  '.json': 'application/json',
  '.webp': 'image/webp',
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.svg': 'image/svg+xml',
  '.mp3': 'audio/mpeg',
  '.wav': 'audio/wav',
  '.md': 'text/markdown; charset=utf-8',
  '.txt': 'text/plain; charset=utf-8',
};

/** Data the renderer reads at runtime (no file system access in the view). */
export function packModuleData(pack) {
  const m = pack.manifest;
  return {
    id: m.id,
    mode: pack.mode,
    base: `./${PACK_URL_PREFIX}`,
    rive: m.rive ?? null,
    defaults: m.defaults ?? {},
    capabilities: m.capabilities ?? {},
    layout: pack.layout,
    persona: pack.persona,
    locales: pack.locales,
    mapping: pack.mapping,
    assets: pack.assets,
  };
}

/**
 * `virtual:character-static-art`: the static art URL for the built-in pack, or null when no pack
 * is bundled or the pack has no static art.
 */
export function staticArtModule(_dir, pack) {
  if (pack?.assets?.static) {
    return `export default ${JSON.stringify(`./${PACK_URL_PREFIX}${pack.assets.static}`)};\n`;
  }
  return 'export default null;\n';
}

/**
 * pack-relative path → published path (under `character/`). Remote assets (manifest
 * `assets.remote`) are not shipped.
 */
export function publishedFiles(dir, pack, scope) {
  if (!dir || !pack) return [];
  const all = listPackFiles(dir);
  if (scope === 'onboarding') {
    const fileSet = new Set(all);
    return ONBOARDING.map((f) => [`${pack.assets.onboardingDir}/${f}`, `onboarding/${f}`]).filter(
      ([src]) => fileSet.has(src),
    );
  }
  const remote = new Set(remoteFilesOf(pack).map((r) => r.rel));
  return all.filter((f) => !remote.has(f)).map((f) => [f, f]);
}

const EMPTY_MODEL_LIST = { models: [], version: '4.0.0' };

/** @param {{ scope?: 'all' | 'onboarding', packDir?: string | null }} [opts] */
export function characterPackPlugin(opts = {}) {
  const scope = opts.scope ?? 'all';
  const dir = opts.packDir !== undefined ? opts.packDir : selectedPackDir();
  let loaded = null;
  const load = () => (loaded ??= dir ? loadPack(dir) : Promise.resolve({ dir: null, pack: null }));

  return {
    name: 'nomi-character-pack',
    resolveId(id) {
      if (id === VIRTUAL_ID) return RESOLVED_ID;
      if (id === STATIC_ART_ID && scope === 'all') return RESOLVED_STATIC_ART_ID;
      return null;
    },
    async load(id) {
      if (id === RESOLVED_STATIC_ART_ID) {
        const { pack } = await load();
        if (dir) this.addWatchFile(join(dir, 'manifest.json'));
        return staticArtModule(dir, pack);
      }
      if (id !== RESOLVED_ID) return null;
      const { pack } = await load();
      if (!pack || !dir) return 'export default null;\n';
      for (const f of ['manifest.json', 'persona.json', 'mapping.json']) {
        this.addWatchFile(join(dir, f));
      }
      return `export default ${JSON.stringify(packModuleData(pack))};\n`;
    },
    configureServer(server) {
      const base = server.config.base || '/';
      server.middlewares.use(async (req, res, next) => {
        let url = decodeURIComponent((req.url ?? '').split('?')[0] ?? '');
        if (base !== '/' && url.startsWith(base)) url = `/${url.slice(base.length)}`;
        try {
          const { pack } = await load();
          if (scope === 'all' && url === `/${MODEL_LIST}`) {
            res.setHeader('Content-Type', 'application/json');
            res.end(JSON.stringify(pack ? modelListFor(pack) : EMPTY_MODEL_LIST));
            return;
          }
          if (!pack || !dir || !url.startsWith(`/${PACK_URL_PREFIX}`)) return next();
          const wanted = url.slice(PACK_URL_PREFIX.length + 1);
          const hit = publishedFiles(dir, pack, scope).find(([, out]) => out === wanted);
          if (!hit) return next();
          res.setHeader('Content-Type', MIME[extname(hit[1])] ?? 'application/octet-stream');
          createReadStream(join(dir, ...hit[0].split('/'))).pipe(res);
        } catch (err) {
          next(err);
        }
      });
    },
    async generateBundle() {
      const { pack } = await load();
      if (pack && dir) {
        for (const [src, out] of publishedFiles(dir, pack, scope)) {
          this.emitFile({
            type: 'asset',
            fileName: `${PACK_URL_PREFIX}${out}`,
            source: readFileSync(join(dir, ...src.split('/'))),
          });
        }
      }
      if (scope === 'all') {
        this.emitFile({
          type: 'asset',
          fileName: MODEL_LIST,
          source: `${JSON.stringify(pack ? modelListFor(pack) : EMPTY_MODEL_LIST, null, 2)}\n`,
        });
      }
    },
  };
}
