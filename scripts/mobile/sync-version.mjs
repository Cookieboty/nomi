#!/usr/bin/env node
/**
 * Syncs root package.json version into apps/mobile/pubspec.yaml and
 * apps/mobile/ohos/AppScope/app.json5.
 *
 * Usage:
 *   node scripts/mobile/sync-version.mjs          # apply sync
 *   node scripts/mobile/sync-version.mjs --check  # verify already in sync
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const checkOnly = process.argv.includes('--check');

const pkg = JSON.parse(fs.readFileSync(path.join(ROOT, 'package.json'), 'utf8'));
const version = String(pkg.version || '').trim();
const m = /^(\d+)\.(\d+)\.(\d+)/.exec(version);
if (!m) {
  console.error(`sync-version: invalid root package.json version "${version}"`);
  process.exit(1);
}
const major = Number(m[1]);
const minor = Number(m[2]);
const patch = Number(m[3]);
const buildCode = major * 10000 + minor * 100 + patch;
const pubspecVersion = `${version}+${buildCode}`;

const errors = [];

// 1. apps/mobile/pubspec.yaml
const pubspecPath = path.join(ROOT, 'apps/mobile/pubspec.yaml');
const pubspecRaw = fs.readFileSync(pubspecPath, 'utf8');
const pubspecNext = pubspecRaw.replace(/^version:\s*.+$/m, `version: ${pubspecVersion}`);
if (pubspecNext === pubspecRaw && !pubspecRaw.includes(`version: ${pubspecVersion}`)) {
  errors.push('apps/mobile/pubspec.yaml: missing version field');
} else if (pubspecNext !== pubspecRaw) {
  if (checkOnly) {
    errors.push(`apps/mobile/pubspec.yaml: expected version ${pubspecVersion}`);
  } else {
    fs.writeFileSync(pubspecPath, pubspecNext, 'utf8');
  }
}

// 2. apps/mobile/ohos/AppScope/app.json5
const appJsonPath = path.join(ROOT, 'apps/mobile/ohos/AppScope/app.json5');
if (fs.existsSync(appJsonPath)) {
  const appRaw = fs.readFileSync(appJsonPath, 'utf8');
  const appNext = appRaw
    .replace(/"versionCode":\s*\d+/, `"versionCode": ${buildCode}`)
    .replace(/"versionName":\s*"[^"]*"/, `"versionName": "${version}"`);
  if (appNext !== appRaw) {
    if (checkOnly) {
      errors.push(`apps/mobile/ohos/AppScope/app.json5: expected ${version} (${buildCode})`);
    } else {
      fs.writeFileSync(appJsonPath, appNext, 'utf8');
    }
  }
}

if (errors.length > 0) {
  for (const e of errors) console.error(`sync-version: ${e}`);
  process.exit(1);
}
console.log(`sync-version: OK (${version} / code ${buildCode})`);
