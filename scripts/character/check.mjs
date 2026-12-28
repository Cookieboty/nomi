#!/usr/bin/env node
/**
 * character:check — validate a character pack with validatePackDir (@nomi-ai/character-contract).
 *
 * Usage:
 *   pnpm character:check                       # characters/test-dummy (in-repo contract fixture)
 *   pnpm character:check -- ../my-character
 *   node scripts/character/check.mjs examples/static-demo.pack
 */
import { loadContract } from './contract.mjs';
import { formatIssues } from './pack.mjs';
import { TEST_DUMMY_PACK_DIR, rel, resolvePackDir } from './paths.mjs';

const args = process.argv.slice(2).filter((a) => a !== '--');

try {
  const packDir = args[0] ? resolvePackDir(args[0]) : TEST_DUMMY_PACK_DIR;
  const { validatePackDir } = await loadContract();
  const result = await validatePackDir(packDir, { requireCompleteVoice: false });
  const m = result.pack?.manifest;
  console.info(
    `character:check ${rel(packDir)} mode=${result.pack?.mode ?? '?'} id=${m?.id ?? '?'}`,
  );
  const issues = formatIssues(result);
  if (issues) console.warn(issues);
  if (!result.ok) {
    console.error(`FAILED (${result.errors.length} errors, ${result.warnings.length} warnings)`);
    process.exit(1);
  }
  console.info(`OK (${result.warnings.length} warnings)`);
} catch (e) {
  console.error(e instanceof Error ? e.message : e);
  process.exit(1);
}
