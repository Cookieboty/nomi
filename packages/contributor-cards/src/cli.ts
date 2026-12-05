/**
 * 生成贡献者卡的轻量 JSON 快照（不再预生成任何 SVG/PNG，全部卡面由前端按需动态渲染）。
 *
 *   pnpm --filter @nomi-ai/contributor-cards generate
 *   pnpm --filter @nomi-ai/contributor-cards generate -- --out path/to/edition.json
 *
 * 需要 GitHub token（GITHUB_TOKEN、GH_TOKEN，或已登录的 gh）。
 * 未登录或被限流时退出，不写半份快照。
 */
import { execFileSync } from 'node:child_process';
import { mkdirSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';

import { repoPath } from '@nomi-ai/repo-paths';

import { aggregateContributions } from './aggregate';
import { fetchContributions } from './github/client';
import { issueEdition } from './issue';
import type { CardEdition } from './types';

function token(): string | null {
  const fromEnv = process.env.GITHUB_TOKEN || process.env.GH_TOKEN;
  if (fromEnv) return fromEnv;
  try {
    const value = execFileSync('gh', ['auth', 'token'], { encoding: 'utf8' }).trim();
    return value || null;
  } catch {
    return null;
  }
}

function readArg(names: readonly string[]): string | null {
  for (const name of names) {
    const index = process.argv.indexOf(name);
    if (index >= 0) {
      const value = process.argv[index + 1];
      if (value) return value;
    }
  }
  return null;
}

async function main(): Promise<void> {
  const snapshotFile =
    readArg(['--snapshot', 'snapshot']) ?? repoPath('packages/contributor-cards/src/edition.json');
  const extraOutFile = readArg(['--out', '-o', 'out']);
  const yearArg = readArg(['--year', 'year']);
  const editionYear = yearArg ? Number(yearArg) : new Date().getUTCFullYear();
  if (!Number.isFinite(editionYear) || editionYear < 2020) {
    process.stderr.write(`Invalid edition year: ${String(yearArg)}\n`);
    process.exitCode = 1;
    return;
  }

  const fetched = await fetchContributions({ token: token() });
  if (!fetched.ok) {
    process.stderr.write(`${fetched.reason}: ${fetched.message}\n`);
    process.exitCode = 1;
    return;
  }

  const edition: CardEdition = issueEdition(
    aggregateContributions(fetched.events),
    fetched.signals,
    {
      editionYear,
      generatedAt: new Date().toISOString(),
      permissions: fetched.permissions,
    },
  );
  const json = `${JSON.stringify(edition, null, 2)}\n`;
  mkdirSync(dirname(snapshotFile), { recursive: true });
  writeFileSync(snapshotFile, json);
  process.stdout.write(`Wrote ${edition.cards.length} cards to ${snapshotFile}\n`);

  if (extraOutFile && extraOutFile !== snapshotFile) {
    mkdirSync(dirname(extraOutFile), { recursive: true });
    writeFileSync(extraOutFile, json);
    process.stdout.write(`Copied lightweight edition JSON to ${extraOutFile}\n`);
  }
}

void main();
