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
import { mkdirSync, realpathSync, writeFileSync } from 'node:fs';
import { dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

import { repoPath } from '@nomi-ai/repo-paths';

import { aggregateContributions } from './aggregate';
import { fetchContributions } from './github/client';
import { issueEdition } from './issue';
import type { CardEdition } from './types';

function resolveToken(): string | null {
  const fromEnv = process.env.GITHUB_TOKEN || process.env.GH_TOKEN;
  if (fromEnv) return fromEnv;
  try {
    const value = execFileSync('gh', ['auth', 'token'], { encoding: 'utf8' }).trim();
    return value || null;
  } catch {
    return null;
  }
}

function readArg(argv: readonly string[], names: readonly string[]): string | null {
  for (const name of names) {
    const index = argv.indexOf(name);
    if (index >= 0) {
      const value = argv[index + 1];
      if (value) return value;
    }
  }
  return null;
}

export interface RunCliOptions {
  argv?: readonly string[];
  token?: string | null;
  fetchImpl?: typeof fetch;
  stdout?: (chunk: string) => void;
  stderr?: (chunk: string) => void;
}

export async function runCli(options: RunCliOptions = {}): Promise<number> {
  const argv = options.argv ?? process.argv;
  const stdout = options.stdout ?? ((chunk: string) => process.stdout.write(chunk));
  const stderr = options.stderr ?? ((chunk: string) => process.stderr.write(chunk));

  const snapshotFile =
    readArg(argv, ['--snapshot', 'snapshot']) ??
    repoPath('packages/contributor-cards/src/edition.json');
  const extraOutFile = readArg(argv, ['--out', '-o', 'out']);
  const yearArg = readArg(argv, ['--year', 'year']);
  const editionYear = yearArg ? Number(yearArg) : new Date().getUTCFullYear();
  if (!Number.isFinite(editionYear) || editionYear < 2020) {
    stderr(`Invalid edition year: ${String(yearArg)}\n`);
    return 1;
  }

  const token = options.token !== undefined ? options.token : resolveToken();
  const fetched = await fetchContributions({
    token,
    fetchImpl: options.fetchImpl,
  });
  if (!fetched.ok) {
    stderr(`${fetched.reason}: ${fetched.message}\n`);
    return 1;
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
  stdout(`Wrote ${edition.cards.length} cards to ${snapshotFile}\n`);

  if (extraOutFile && extraOutFile !== snapshotFile) {
    mkdirSync(dirname(extraOutFile), { recursive: true });
    writeFileSync(extraOutFile, json);
    stdout(`Copied lightweight edition JSON to ${extraOutFile}\n`);
  }
  return 0;
}

function isDirectExecution(): boolean {
  const entry = process.argv[1];
  if (!entry) return false;
  try {
    return realpathSync(entry) === realpathSync(fileURLToPath(import.meta.url));
  } catch {
    return false;
  }
}

if (isDirectExecution()) {
  void runCli().then((code) => {
    process.exitCode = code;
  });
}
