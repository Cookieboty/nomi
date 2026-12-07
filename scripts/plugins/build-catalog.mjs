#!/usr/bin/env node
/* eslint-disable no-console -- CLI catalog builder */
import { execFileSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';

import { repoPath } from '@nomi-ai/repo-paths';

import {
  buildBundlePayload,
  COMMIT_SHA_RE,
  DEFAULT_CATALOG_BASE_URL,
  sha256Hex,
  validateCatalogEntry,
  validateManifest,
} from './lib.mjs';

const CATALOG_DIR = repoPath('plugin-catalog');
const SEED_OUTPUT = repoPath(
  'apps/desktop-go/internal/core/intelligence/extensions/plugins/seed_catalog.json',
);

function currentRepoCommit() {
  if (process.env.GITHUB_SHA && COMMIT_SHA_RE.test(process.env.GITHUB_SHA)) {
    return process.env.GITHUB_SHA;
  }
  try {
    const out = execFileSync('git', ['rev-parse', 'HEAD'], {
      cwd: repoPath('.'),
      encoding: 'utf8',
    }).trim();
    if (COMMIT_SHA_RE.test(out)) return out;
  } catch {
    // ignore outside git checkout
  }
  return '';
}

export function readCatalogEntries(catalogDir = CATALOG_DIR) {
  if (!fs.existsSync(catalogDir)) return [];
  const files = fs
    .readdirSync(catalogDir)
    .filter((name) => name.endsWith('.json'))
    .sort();
  return files.map((file) => {
    const full = path.join(catalogDir, file);
    const data = JSON.parse(fs.readFileSync(full, 'utf8'));
    return { file, full, data };
  });
}

function resolveExampleFile(entry, relFile) {
  const dir = repoPath(entry.builtinExamplePath);
  const full = path.resolve(dir, relFile);
  if (!full.startsWith(dir + path.sep)) {
    throw new Error(`${entry.id}: unsafe relative path ${relFile}`);
  }
  return fs.readFileSync(full);
}

async function fetchPinnedFile(entry, relFile) {
  const sub = entry.path && entry.path !== '.' ? `${entry.path.replace(/^\/+|\/+$/g, '')}/` : '';
  const url = `https://raw.githubusercontent.com/${entry.repo}/${entry.commit}/${sub}${relFile}`;
  const res = await fetch(url);
  if (!res.ok) {
    throw new Error(`${entry.id}: failed to fetch ${url} (HTTP ${res.status})`);
  }
  return Buffer.from(await res.arrayBuffer());
}

async function loadAndVerifyEntry(entry, { allowNetwork = true, repoCommit = '' } = {}) {
  const entryErrors = validateCatalogEntry(entry);
  if (entryErrors.length) {
    throw new Error(`${entry.id ?? 'unknown'}: ${entryErrors.join('; ')}`);
  }
  const isLocalExample =
    entry.repo === 'Cookieboty/nomi' &&
    typeof entry.builtinExamplePath === 'string' &&
    entry.builtinExamplePath.startsWith('examples/plugins/');

  const readFileBytes = async (relFile) => {
    if (isLocalExample) return resolveExampleFile(entry, relFile);
    if (!allowNetwork) {
      throw new Error(`${entry.id}: network fetch disabled for external plugin`);
    }
    return fetchPinnedFile(entry, relFile);
  };

  const manifestBuf = await readFileBytes('nomi-plugin.json');
  if (sha256Hex(manifestBuf) !== entry.sha256['nomi-plugin.json']) {
    throw new Error(`${entry.id}: nomi-plugin.json sha256 mismatch`);
  }
  const manifest = JSON.parse(manifestBuf.toString('utf8'));
  if (manifest.id !== entry.id) {
    throw new Error(`${entry.id}: manifest id ${manifest.id} does not match catalog id`);
  }

  let svgText = '';
  if (manifest.icon?.file) {
    const iconFile = manifest.icon.file;
    if (!entry.sha256[iconFile]) {
      throw new Error(`${entry.id}: sha256[${JSON.stringify(iconFile)}] missing in catalog entry`);
    }
    const iconBuf = await readFileBytes(iconFile);
    if (sha256Hex(iconBuf) !== entry.sha256[iconFile]) {
      throw new Error(`${entry.id}: ${iconFile} sha256 mismatch`);
    }
    svgText = iconBuf.toString('utf8');
  }

  const manifestErrors = validateManifest(manifest, {
    svgText: manifest.icon?.file ? svgText : undefined,
  });
  if (manifestErrors.length) {
    throw new Error(`${entry.id}: ${manifestErrors.join('; ')}`);
  }

  const commit = isLocalExample ? entry.commit || repoCommit : entry.commit;
  const bundle = buildBundlePayload(entry, manifest, svgText, commit);
  const bundleText = `${JSON.stringify(bundle, null, 2)}\n`;
  const bundleBuf = Buffer.from(bundleText, 'utf8');
  const bundleSha256 = sha256Hex(bundleBuf);

  return {
    entry,
    manifest,
    svgText,
    commit,
    bundle,
    bundleText,
    bundleSha256,
    bundleSize: bundleBuf.length,
    isLocalExample,
  };
}

export async function buildSeedCatalog({ catalogDir = CATALOG_DIR } = {}) {
  const rows = readCatalogEntries(catalogDir);
  const plugins = [];
  for (const row of rows) {
    if (!row.data.builtinExamplePath) continue;
    const loaded = await loadAndVerifyEntry(row.data, { allowNetwork: false });
    plugins.push({
      id: loaded.entry.id,
      kind: loaded.entry.kind,
      tier: loaded.entry.tier,
      repo: loaded.entry.repo,
      commit: loaded.entry.commit || '',
      path: loaded.entry.path || '.',
      version: loaded.manifest.version,
      name: loaded.manifest.name,
      description: loaded.manifest.description,
      locales: loaded.manifest.locales ?? loaded.entry.locales ?? {},
      author: loaded.manifest.author,
      license: loaded.manifest.license,
      homepage: loaded.manifest.homepage ?? loaded.entry.homepage ?? '',
      iconSvg: loaded.svgText,
      iconMono: Boolean(loaded.manifest.icon?.mono ?? true),
      bundleSha256: loaded.bundleSha256,
      manifest: loaded.manifest,
    });
  }
  return { schemaVersion: 1, plugins };
}

export async function buildRemoteCatalog({
  baseUrl = DEFAULT_CATALOG_BASE_URL,
  catalogDir = CATALOG_DIR,
} = {}) {
  const rows = readCatalogEntries(catalogDir);
  const repoCommit = currentRepoCommit();
  const cleanBase = baseUrl.replace(/\/+$/, '');
  const plugins = [];
  const files = [];

  for (const row of rows) {
    const loaded = await loadAndVerifyEntry(row.data, { allowNetwork: true, repoCommit });
    const fileName = `${loaded.entry.id}-${loaded.bundleSha256.slice(0, 12)}.json`;
    files.push({ name: fileName, content: loaded.bundleText });
    plugins.push({
      id: loaded.entry.id,
      kind: loaded.entry.kind,
      tier: loaded.entry.tier,
      repo: loaded.entry.repo,
      commit: loaded.commit,
      path: loaded.entry.path || '.',
      version: loaded.manifest.version,
      name: loaded.manifest.name,
      description: loaded.manifest.description,
      locales: loaded.manifest.locales ?? loaded.entry.locales ?? {},
      author: loaded.manifest.author,
      license: loaded.manifest.license,
      homepage: loaded.manifest.homepage ?? loaded.entry.homepage ?? '',
      iconSvg: loaded.svgText,
      iconMono: Boolean(loaded.manifest.icon?.mono ?? true),
      bundleFile: fileName,
      bundleUrl: `${cleanBase}/${fileName}`,
      bundleSize: loaded.bundleSize,
      bundleSha256: loaded.bundleSha256,
    });
  }

  return {
    catalog: {
      schemaVersion: 1,
      generatedAt: new Date().toISOString(),
      plugins,
    },
    files,
  };
}

async function main() {
  const { values } = parseArgs({
    options: {
      seed: { type: 'boolean', default: false },
      out: { type: 'string' },
      'base-url': { type: 'string' },
    },
  });

  if (values.seed) {
    const seed = await buildSeedCatalog();
    fs.mkdirSync(path.dirname(SEED_OUTPUT), { recursive: true });
    fs.writeFileSync(SEED_OUTPUT, `${JSON.stringify(seed, null, 2)}\n`);
    console.log(`Generated seed catalog with ${seed.plugins.length} plugin(s): ${SEED_OUTPUT}`);
    return;
  }

  if (!values.out) {
    console.error('usage: build-catalog.mjs --seed | --out <dir> [--base-url <url>]');
    process.exit(2);
  }

  const { catalog, files } = await buildRemoteCatalog({
    baseUrl: values['base-url'] ?? DEFAULT_CATALOG_BASE_URL,
  });
  fs.mkdirSync(values.out, { recursive: true });
  for (const f of files) {
    fs.writeFileSync(path.join(values.out, f.name), f.content);
  }
  fs.writeFileSync(path.join(values.out, 'catalog.json'), `${JSON.stringify(catalog, null, 2)}\n`);
  console.log(`Built plugin catalog with ${catalog.plugins.length} plugin(s) into ${values.out}`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await main();
}
