import { createHash } from 'node:crypto';
import {
  cpSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import { repoPath } from '@nomi-ai/repo-paths';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { seedRemoteCache } from '../character/seed-remote-cache.mjs';

const BASE_URL = 'https://x.test/c';

const dirs: string[] = [];
const tmp = () => {
  const d = mkdtempSync(join(tmpdir(), 'seed-remote-cache-'));
  dirs.push(d);
  return d;
};
afterEach(() => {
  vi.unstubAllGlobals();
  for (const d of dirs.splice(0)) rmSync(d, { recursive: true, force: true });
});

const sha = (buf: Buffer | string) => createHash('sha256').update(buf).digest('hex');

/** 按官方包的 manifest 改出一个 rive 包（id / remote 可调），内容来自 fixtures 里的文件 */
function writePack(
  root: string,
  id: string,
  opts: { remote: boolean; riv: Buffer | string | null },
): string {
  const dir = join(root, id);
  mkdirSync(join(dir, 'rive'), { recursive: true });
  cpSync(repoPath('characters/test-dummy'), dir, { recursive: true });
  const manifest = JSON.parse(readFileSync(join(dir, 'manifest.json'), 'utf8')) as Record<
    string,
    unknown
  >;
  manifest.id = id;
  manifest.assets = {
    mode: 'rive',
    rive: 'rive/character.riv',
    static: 'static/character.webp',
    ...(opts.remote ? { remote: ['rive'] } : {}),
  };
  writeFileSync(join(dir, 'manifest.json'), JSON.stringify(manifest));
  if (opts.riv !== null) writeFileSync(join(dir, 'rive/character.riv'), opts.riv);
  return dir;
}

const LFS_POINTER = [
  'version https://git-lfs.github.com/spec/v1',
  `oid sha256:${'a'.repeat(64)}`,
  'size 16000',
  '',
].join('\n');

/** 假的 Release `characters`：catalog.json + 素材文件；记录请求过的 URL */
function fakeRelease(binary: Buffer, catalog?: unknown) {
  const catalogBody =
    catalog ??
    ({
      schemaVersion: 1,
      generatedAt: '2026-01-01T00:00:00.000Z',
      packs: [
        {
          id: 'rive-test',
          version: '1.0.0',
          assets: {
            rive: {
              file: `rive-test-rive-${sha(binary).slice(0, 12)}.riv`,
              url: `${BASE_URL}/rive-test-rive-${sha(binary).slice(0, 12)}.riv`,
              size: binary.length,
              sha256: sha(binary),
            },
          },
        },
        // 同一个目录里错传成指针的素材：下载下来也必须拒绝
        {
          id: 'pointer-pack',
          version: '1.0.0',
          assets: {
            rive: {
              file: 'pointer-pack-rive-pointer.riv',
              url: `${BASE_URL}/pointer-pack-rive-pointer.riv`,
              size: Buffer.byteLength(LFS_POINTER),
              sha256: sha(LFS_POINTER),
            },
          },
        },
      ],
    } as const);
  const calls: string[] = [];
  const fetchImpl = vi.fn(async (url: string) => {
    calls.push(url);
    if (url === `${BASE_URL}/catalog.json`) return new Response(JSON.stringify(catalogBody));
    if (url === `${BASE_URL}/rive-test-rive-${sha(binary).slice(0, 12)}.riv`) {
      return new Response(new Uint8Array(binary));
    }
    if (url === `${BASE_URL}/pointer-pack-rive-pointer.riv`) return new Response(LFS_POINTER);
    return new Response('not found', { status: 404 });
  });
  return { fetchImpl, calls };
}

describe('seed remote cache (measure scripts)', () => {
  it('copies a real local file without touching the network', async () => {
    const root = tmp();
    const riv = Buffer.alloc(4096, 7);
    const pack = writePack(root, 'rive-test', { remote: true, riv });
    const fetchImpl = vi.fn(async () => {
      throw new Error('network must not be used');
    });
    const userData = join(root, 'userData');
    const seeded = await seedRemoteCache(userData, pack, { baseUrl: BASE_URL, fetchImpl });
    const name = `rive-test-rive-${sha(riv).slice(0, 12)}.riv`;
    expect(seeded).toEqual({ rive: { file: name, sha256: sha(riv), size: riv.length } });
    expect(readFileSync(join(userData, 'character-assets/rive-test', name))).toEqual(riv);
    expect(
      JSON.parse(readFileSync(join(userData, 'character-assets/rive-test/current.json'), 'utf8')),
    ).toEqual(seeded);
    expect(fetchImpl).not.toHaveBeenCalled();
  });

  it('downloads into the cache when the local file is only a Git LFS pointer', async () => {
    const root = tmp();
    const repoFile = readFileSync(repoPath('characters/test-dummy/manifest.json'));
    const pack = writePack(root, 'rive-test', { remote: true, riv: LFS_POINTER });
    const { fetchImpl, calls } = fakeRelease(repoFile);
    const userData = join(root, 'userData');
    const seeded = await seedRemoteCache(userData, pack, { baseUrl: BASE_URL, fetchImpl });
    const name = `rive-test-rive-${sha(repoFile).slice(0, 12)}.riv`;
    expect(seeded).toEqual({ rive: { file: name, sha256: sha(repoFile), size: repoFile.length } });
    expect(readFileSync(join(userData, 'character-assets/rive-test', name))).toEqual(repoFile);
    expect(calls).toEqual([
      `${BASE_URL}/catalog.json`,
      `${BASE_URL}/rive-test-rive-${sha(repoFile).slice(0, 12)}.riv`,
    ]);
  });

  it('downloads into the cache when the local file is missing', async () => {
    const root = tmp();
    const binary = Buffer.alloc(2048, 3);
    const pack = writePack(root, 'rive-test', { remote: true, riv: null });
    const { fetchImpl } = fakeRelease(binary);
    const userData = join(root, 'userData');
    const seeded = await seedRemoteCache(userData, pack, { baseUrl: BASE_URL, fetchImpl });
    const file = (seeded as { rive: { file: string } }).rive.file;
    expect(readFileSync(join(userData, 'character-assets/rive-test', file))).toEqual(binary);
  });

  it('fails instead of copying the pointer when the download checksum does not match', async () => {
    const root = tmp();
    const binary = Buffer.alloc(2048, 3);
    const pack = writePack(root, 'rive-test', { remote: true, riv: LFS_POINTER });
    const bad = fakeRelease(binary, {
      schemaVersion: 1,
      packs: [
        {
          id: 'rive-test',
          assets: {
            rive: {
              file: 'x.riv',
              url: `${BASE_URL}/rive-test-rive-${sha(binary).slice(0, 12)}.riv`,
              size: binary.length,
              sha256: 'f'.repeat(64),
            },
          },
        },
      ],
    });
    const userData = join(root, 'userData');
    await expect(
      seedRemoteCache(userData, pack, { baseUrl: BASE_URL, fetchImpl: bad.fetchImpl }),
    ).rejects.toThrow(/sha256 mismatch/);
    expect(existsSync(join(userData, 'character-assets/rive-test/current.json'))).toBe(false);
  });

  it('fails clearly when the catalog is unreachable or lacks the pack', async () => {
    const root = tmp();
    const pack = writePack(root, 'rive-test', { remote: true, riv: LFS_POINTER });
    const userData = join(root, 'userData');
    vi.stubGlobal('fetch', async () => new Response('nope', { status: 500 }));
    await expect(seedRemoteCache(userData, pack, { baseUrl: BASE_URL })).rejects.toThrow(
      /cannot read remote catalog/,
    );
    const empty = fakeRelease(Buffer.alloc(8), { schemaVersion: 1, packs: [] });
    await expect(
      seedRemoteCache(userData, pack, { baseUrl: BASE_URL, fetchImpl: empty.fetchImpl }),
    ).rejects.toThrow(/no rive asset for pack "rive-test"/);
  });

  it('refuses a Release asset that is itself a Git LFS pointer', async () => {
    const root = tmp();
    const pack = writePack(root, 'pointer-pack', { remote: true, riv: null });
    const { fetchImpl } = fakeRelease(Buffer.alloc(8));
    await expect(
      seedRemoteCache(join(root, 'userData'), pack, { baseUrl: BASE_URL, fetchImpl }),
    ).rejects.toThrow(/Git LFS pointer/);
  });
});
