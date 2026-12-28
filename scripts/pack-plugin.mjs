#!/usr/bin/env node
import path from 'node:path';

import { packPluginDir } from '../packages/plugin-sdk/dist/index.js';

const [, , sourceDir, outFile] = process.argv;
if (!sourceDir) {
  process.stderr.write('Usage: node scripts/pack-plugin.mjs <plugin-dir> [out.nomiplugin]\n');
  process.exit(1);
}

try {
  const result = packPluginDir(
    path.resolve(sourceDir),
    outFile ? path.resolve(outFile) : undefined,
  );
  process.stdout.write(
    `Packed ${result.outPath} (${result.bytes} bytes, sha256=${result.sha256})\n`,
  );
} catch (err) {
  process.stderr.write(`${err instanceof Error ? err.message : String(err)}\n`);
  process.exit(1);
}
