#!/usr/bin/env node
/* eslint-disable no-console -- CLI validator */
import fs from 'node:fs';
import path from 'node:path';
import { pathToFileURL } from 'node:url';
import { parseArgs } from 'node:util';

import { repoPath } from '@nomi-ai/repo-paths';

import { buildSeedCatalog, readCatalogEntries } from './build-catalog.mjs';
import { sha256Hex, validateCatalogEntry, validateManifest } from './lib.mjs';

const SEED_OUTPUT = repoPath(
  'apps/desktop-go/internal/core/intelligence/extensions/plugins/seed_catalog.json',
);

export function checkLocalPluginDir(dirPath) {
  const absDir = path.resolve(dirPath);
  const manifestPath = path.join(absDir, 'nomi-plugin.json');
  if (!fs.existsSync(manifestPath)) {
    throw new Error(`${manifestPath}: nomi-plugin.json not found`);
  }
  const manifestBuf = fs.readFileSync(manifestPath);
  const manifest = JSON.parse(manifestBuf.toString('utf8'));
  const sha256 = {
    'nomi-plugin.json': sha256Hex(manifestBuf),
  };

  let svgText;
  if (manifest.icon?.file) {
    const iconFile = manifest.icon.file;
    const iconPath = path.resolve(absDir, iconFile);
    if (!iconPath.startsWith(absDir + path.sep) || !fs.existsSync(iconPath)) {
      throw new Error(`icon file not found or outside plugin directory: ${iconFile}`);
    }
    const iconBuf = fs.readFileSync(iconPath);
    svgText = iconBuf.toString('utf8');
    sha256[iconFile] = sha256Hex(iconBuf);
  }

  const errs = validateManifest(manifest, { svgText });
  if (errs.length) {
    throw new Error(errs.join('\n'));
  }

  return {
    manifest,
    catalogTemplate: {
      schemaVersion: 1,
      id: manifest.id,
      kind: manifest.kind,
      tier: 'community',
      repo: '<your-github-owner>/<your-plugin-repo>',
      commit: '<40-char-git-commit-sha>',
      path: '.',
      version: manifest.version,
      name: manifest.name,
      description: manifest.description,
      locales: manifest.locales ?? {},
      author: manifest.author,
      license: manifest.license,
      ...(manifest.homepage ? { homepage: manifest.homepage } : {}),
      sha256,
    },
  };
}

export async function checkCatalogRepo() {
  const rows = readCatalogEntries();
  if (rows.length === 0) {
    throw new Error('plugin-catalog/: at least one catalog entry is required');
  }
  const seenIds = new Set();
  for (const row of rows) {
    const expectedId = row.file.slice(0, -5);
    const entry = row.data;
    const errs = validateCatalogEntry(entry);
    if (entry.id !== expectedId) {
      errs.push(`filename ${row.file} must match id ${JSON.stringify(entry.id)}`);
    }
    if (seenIds.has(entry.id)) {
      errs.push(`duplicate catalog id ${JSON.stringify(entry.id)}`);
    }
    seenIds.add(entry.id);
    if (errs.length) {
      throw new Error(`plugin-catalog/${row.file}: ${errs.join('; ')}`);
    }
  }

  const expectedSeed = `${JSON.stringify(await buildSeedCatalog(), null, 2)}\n`;
  const actualSeed = fs.existsSync(SEED_OUTPUT) ? fs.readFileSync(SEED_OUTPUT, 'utf8') : '';
  if (actualSeed !== expectedSeed) {
    throw new Error(`seed_catalog.json is out of date; run \`pnpm plugins:seed\` to regenerate`);
  }

  return { count: rows.length };
}

async function main() {
  const { values } = parseArgs({
    options: {
      dir: { type: 'string' },
    },
  });

  if (values.dir) {
    const res = checkLocalPluginDir(values.dir);
    console.log(`Plugin "${res.manifest.id}" (${res.manifest.version}) passed validation.`);
    console.log('\nCatalog PR entry template (plugin-catalog/' + res.manifest.id + '.json):');
    console.log(JSON.stringify(res.catalogTemplate, null, 2));
    return;
  }

  const { count } = await checkCatalogRepo();
  console.log(`plugin-catalog: ${count} entries verified and seed_catalog.json is up to date.`);
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  await main();
}
