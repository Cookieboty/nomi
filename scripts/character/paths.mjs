#!/usr/bin/env node
/**
 * Shared paths for character-pack tooling.
 *
 * The main repository ships NO built-in character (Zero-Character Core).
 * Builds only embed a character pack when `CHARACTER_PACK=<dir>` is explicitly provided
 * (e.g. `pnpm build:stand-in` or OEM builds).
 */
import { existsSync, statSync } from 'node:fs';
import { dirname, join, relative, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = dirname(fileURLToPath(import.meta.url));
export const ROOT = resolve(__dirname, '../..');

/** Top-level directory holding the in-repo contract fixture packs (not workspace packages). */
export const CHARACTERS_DIR = join(ROOT, 'characters');
export const TEST_DUMMY_PACK_DIR = join(CHARACTERS_DIR, 'test-dummy');
export const EXAMPLES_STATIC = join(ROOT, 'examples/static-demo.pack');

/** Contract data: @nomi-ai/character-contract is the only source. */
export const CONTRACT_JSON = join(ROOT, 'packages/character-contract/contract.json');
export const VOICE_IDS_JSON = join(ROOT, 'packages/character-contract/voice-ids.json');

/** Resolve a pack directory argument (relative to the repo root); throws when it is not a dir. */
export function resolvePackDir(input) {
  const p = resolve(ROOT, input);
  if (!existsSync(p)) throw new Error(`character pack not found: ${p}`);
  if (!statSync(p).isDirectory()) throw new Error(`character pack must be a directory: ${p}`);
  return p;
}

/**
 * The pack a build ships: `CHARACTER_PACK` when explicitly set, otherwise `null`
 * (Zero-Character build: no built-in character assets are embedded).
 */
export function selectedPackDir(env = process.env) {
  const fromEnv = env.CHARACTER_PACK?.trim();
  return fromEnv ? resolvePackDir(fromEnv) : null;
}

export function rel(path) {
  return relative(ROOT, path).split('\\').join('/') || '.';
}
