#!/usr/bin/env node
/**
 * character:apply — preflight for the pack a build will ship.
 *
 *   CHARACTER_PACK=/path/to/pack pnpm character:apply
 *   pnpm character:apply   # reports zero-character build (no built-in pack)
 */
import { loadPack } from './pack.mjs';
import { rel, selectedPackDir } from './paths.mjs';

try {
  const dir = selectedPackDir();
  if (!dir) {
    console.info('character:apply zero-character build (no built-in pack)');
    process.exit(0);
  }
  const { pack, result } = await loadPack(dir);
  const name = pack.persona?.displayName ?? pack.manifest.id;
  console.info(`character:apply ${rel(dir)} id=${pack.manifest.id} mode=${pack.mode} name=${name}`);
  for (const w of result.warnings) console.warn(`  warn: ${w.file}: ${w.message}`);
  console.info('OK — the next build ships this pack (set the same CHARACTER_PACK for pnpm build)');
} catch (e) {
  console.error(e instanceof Error ? e.message : e);
  process.exit(1);
}
