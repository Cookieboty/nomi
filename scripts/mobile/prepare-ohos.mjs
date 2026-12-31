#!/usr/bin/env node
/**
 * Reversible compatibility switcher between upstream Flutter 3.50 (package:material_ui)
 * and OpenHarmony Flutter SDK (openharmony-tpc/flutter_flutter 3.44+ohos / 3.47-dev).
 *
 * Usage:
 *   node scripts/mobile/prepare-ohos.mjs --apply    # switch imports & SDK floor for OHOS build
 *   node scripts/mobile/prepare-ohos.mjs --restore  # restore upstream Flutter 3.50 imports
 *   node scripts/mobile/prepare-ohos.mjs --check    # verify repo is in clean upstream state
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..');
const MOBILE_DIR = path.join(ROOT, 'apps/mobile');
const LIB_DIR = path.join(MOBILE_DIR, 'lib');
const TEST_DIR = path.join(MOBILE_DIR, 'test');
const PUBSPEC = path.join(MOBILE_DIR, 'pubspec.yaml');
const OVERRIDES = path.join(MOBILE_DIR, 'pubspec_overrides.yaml');

const MAT_UI = "import 'package:material_ui/material_ui.dart';";
const MAT_SDK = "import 'package:flutter/material.dart';";
const FLUTTER_L10N = "import 'package:flutter_localizations/flutter_localizations.dart';";

const mode = process.argv[2] || '--check';

function walkDart(dir, out = []) {
  if (!fs.existsSync(dir)) return out;
  for (const ent of fs.readdirSync(dir, { withFileTypes: true })) {
    const p = path.join(dir, ent.name);
    if (ent.isDirectory()) walkDart(p, out);
    else if (ent.name.endsWith('.dart')) out.push(p);
  }
  return out;
}

if (mode === '--apply') {
  let count = 0;
  for (const file of [...walkDart(LIB_DIR), ...walkDart(TEST_DIR)]) {
    const raw = fs.readFileSync(file, 'utf8');
    if (raw.includes(MAT_UI)) {
      const eol = raw.includes('\r\n') ? '\r\n' : '\n';
      const replacement =
        raw.includes('GlobalMaterialLocalizations') && !raw.includes(FLUTTER_L10N)
          ? `${MAT_SDK}${eol}${FLUTTER_L10N}`
          : MAT_SDK;
      fs.writeFileSync(file, raw.replaceAll(MAT_UI, replacement), 'utf8');
      count += 1;
    }
  }
  const pubRaw = fs.readFileSync(PUBSPEC, 'utf8');
  const pubNext = pubRaw
    .replace(/sdk:\s*\^3\.14\.0/, 'sdk: ^3.8.0')
    .replace(/^\s*material_ui:\s*[^\n]+\r?\n/m, '')
    .replace(/^(\s*test:\s*)\^1\.32\.0/m, '$1any');
  if (pubNext !== pubRaw) {
    fs.writeFileSync(PUBSPEC, pubNext, 'utf8');
  }
  const overrides = [
    '# Generated temporarily by scripts/mobile/prepare-ohos.mjs --apply',
    '# Point plugin overrides to OpenHarmony-adapted forks when building with flutter_ohos:',
    '# dependency_overrides:',
    '#   path_provider:',
    '#     git:',
    '#       url: https://gitcode.com/openharmony-tpc/flutter_packages.git',
    '#       path: packages/path_provider/path_provider_ohos',
    '#   url_launcher:',
    '#     git:',
    '#       url: https://gitcode.com/openharmony-tpc/flutter_packages.git',
    '#       path: packages/url_launcher/url_launcher_ohos',
    '',
  ].join('\n');
  fs.writeFileSync(OVERRIDES, overrides, 'utf8');
  console.log(`prepare-ohos: applied OHOS compat layer (${count} Dart file(s) switched)`);
} else if (mode === '--restore') {
  let count = 0;
  for (const file of [...walkDart(LIB_DIR), ...walkDart(TEST_DIR)]) {
    const raw = fs.readFileSync(file, 'utf8');
    if (raw.includes(MAT_SDK)) {
      const next = raw
        .replaceAll(`${MAT_SDK}\r\n${FLUTTER_L10N}`, MAT_UI)
        .replaceAll(`${MAT_SDK}\n${FLUTTER_L10N}`, MAT_UI)
        .replaceAll(MAT_SDK, MAT_UI);
      fs.writeFileSync(file, next, 'utf8');
      count += 1;
    }
  }
  const pubRaw = fs.readFileSync(PUBSPEC, 'utf8');
  let pubNext = pubRaw
    .replace(/sdk:\s*\^3\.8\.0/, 'sdk: ^3.14.0')
    .replace(/^(\s*test:\s*)any/m, '$1^1.32.0');
  if (!/^\s*material_ui:/m.test(pubNext)) {
    pubNext = pubNext.replace(/(flutter:\r?\n\s*sdk:\s*flutter\r?\n)/, '$1  material_ui: ^1.1.0\n');
  }
  if (pubNext !== pubRaw) {
    fs.writeFileSync(PUBSPEC, pubNext, 'utf8');
  }
  if (fs.existsSync(OVERRIDES)) {
    fs.unlinkSync(OVERRIDES);
  }
  console.log(
    `prepare-ohos: restored upstream Flutter 3.50 state (${count} Dart file(s) switched)`,
  );
} else if (mode === '--check') {
  const issues = [];
  for (const file of [...walkDart(LIB_DIR), ...walkDart(TEST_DIR)]) {
    const raw = fs.readFileSync(file, 'utf8');
    if (raw.includes(MAT_SDK)) {
      issues.push(`${path.relative(ROOT, file)} uses legacy flutter/material.dart import`);
    }
  }
  const pubRaw = fs.readFileSync(PUBSPEC, 'utf8');
  if (!/^\s*material_ui:/m.test(pubRaw)) {
    issues.push('apps/mobile/pubspec.yaml is missing material_ui dependency');
  }
  if (!/sdk:\s*\^3\.14\.0/.test(pubRaw)) {
    issues.push('apps/mobile/pubspec.yaml Dart SDK floor is not ^3.14.0');
  }
  if (!/^\s*test:\s*\^1\.32\.0/m.test(pubRaw)) {
    issues.push('apps/mobile/pubspec.yaml test constraint is not ^1.32.0');
  }
  if (fs.existsSync(OVERRIDES)) {
    issues.push('apps/mobile/pubspec_overrides.yaml should not be committed');
  }
  if (issues.length > 0) {
    for (const msg of issues) console.error(`prepare-ohos: ${msg}`);
    process.exit(1);
  }
  console.log('prepare-ohos: OK (upstream Flutter 3.50 state is clean)');
} else {
  console.error(`prepare-ohos: unknown mode "${mode}" (expected --apply | --restore | --check)`);
  process.exit(1);
}
