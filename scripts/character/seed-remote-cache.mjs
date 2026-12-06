#!/usr/bin/env node

/**
 * 测试 / 测量用：把角色包的远程素材（manifest assets.remote，如官方角色的 .riv）按内核缓存的格式放进
 * 某个 userData，等同于用户已经下载过（docs/character-pack/README.md）。内核启动即就绪，
 * 不必等它自己去 GitHub Release `characters` 下载。
 *
 *   node scripts/character/seed-remote-cache.mjs <userData> [packDir=characters/nomi]
 *
 * 写出 <userData>/character-assets/<packId>/<file> 与 current.json（文件名与格式与内核
 * internal/core/companion/characterassets 相同：`<id>-<kind>-<sha256 前 12 位><扩展名>`）。
 *
 * 素材来源：
 *   1. 本地优先：包里已经有真文件（不是 Git LFS 指针）就按内容哈希复制，不联网；
 *   2. Release 兜底：本地缺文件，或者只是 LFS 指针（日常 CI / 测量机的 checkout 没拉 LFS，
 *      docs/development/git-lfs.md），就从 Release `characters` 的 catalog.json 找到该包的素材，
 *      下载并校验 sha256 / 大小后写进缓存。网络或校验失败直接抛错，绝不把指针文本当成模型。
 */
import { createHash } from 'node:crypto';
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { extname, join, resolve } from 'node:path';
import { pathToFileURL } from 'node:url';

import { loadPack, remoteFilesOf } from './pack.mjs';
import { DEFAULT_PACK_DIR } from './paths.mjs';
import { DEFAULT_BASE_URL, isGitLfsPointer } from './remote-catalog.mjs';

const sha256 = (buf) => createHash('sha256').update(buf).digest('hex');

/**
 * 读本地远程素材；文件不存在或只是 Git LFS 指针时返回 null（需要走 Release）。
 * @returns {Buffer | null}
 */
function readLocalAsset(path) {
  if (!existsSync(path)) return null;
  const buf = readFileSync(path);
  return isGitLfsPointer(buf) ? null : buf;
}

/**
 * 从 Release `characters` 的目录取一个包的素材并下载（校验 size / sha256 / 文件类型）。
 * @returns {Promise<Buffer>}
 */
export async function downloadRemoteAsset(
  packId,
  kind,
  { baseUrl = DEFAULT_BASE_URL, fetchImpl = globalThis.fetch } = {},
) {
  if (typeof fetchImpl !== 'function') {
    throw new Error('seed-remote-cache: fetch is not available (Node ≥ 18 required)');
  }
  const catalogUrl = `${baseUrl}/catalog.json`;
  let catalog;
  try {
    const res = await fetchImpl(catalogUrl);
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    catalog = await res.json();
  } catch (e) {
    throw new Error(
      `seed-remote-cache: cannot read remote catalog ${catalogUrl} (${e instanceof Error ? e.message : e})`,
      { cause: e },
    );
  }
  if (catalog?.schemaVersion !== 1 || !Array.isArray(catalog.packs)) {
    throw new Error(`seed-remote-cache: unsupported catalog at ${catalogUrl} (schemaVersion 1)`);
  }
  const pack = catalog.packs.find((p) => p?.id === packId);
  const asset = pack?.assets?.[kind];
  if (!asset?.url || !asset.sha256) {
    throw new Error(
      `seed-remote-cache: catalog has no ${kind} asset for pack "${packId}" (${catalogUrl})`,
    );
  }
  let buf;
  try {
    const res = await fetchImpl(asset.url);
    if (!res.ok) throw new Error(`HTTP ${res.status}`);
    buf = Buffer.from(await res.arrayBuffer());
  } catch (e) {
    throw new Error(
      `seed-remote-cache: download failed for ${asset.url} (${e instanceof Error ? e.message : e})`,
      { cause: e },
    );
  }
  if (asset.size !== undefined && buf.length !== asset.size) {
    throw new Error(
      `seed-remote-cache: size mismatch for ${asset.url}: got ${buf.length}, expected ${asset.size}`,
    );
  }
  const got = sha256(buf);
  if (got !== asset.sha256) {
    throw new Error(
      `seed-remote-cache: sha256 mismatch for ${asset.url}: got ${got}, expected ${asset.sha256}`,
    );
  }
  // 下载内容本身也必须不是指针（比如目录被别人错传了指针）
  if (isGitLfsPointer(buf)) {
    throw new Error(`seed-remote-cache: ${asset.url} is a Git LFS pointer, not the asset`);
  }
  return buf;
}

/**
 * @param {string} userData
 * @param {string} [packDir]
 * @param {{ baseUrl?: string, fetchImpl?: typeof fetch }} [options] baseUrl 默认 DEFAULT_BASE_URL；测试注入 fetch
 */
export async function seedRemoteCache(userData, packDir = DEFAULT_PACK_DIR, options = {}) {
  const { pack } = await loadPack(packDir);
  const id = pack.manifest.id;
  const dir = join(userData, 'character-assets', id);
  const current = {};
  for (const { kind, rel } of remoteFilesOf(pack)) {
    const local = readLocalAsset(join(packDir, ...rel.split('/')));
    const buf = local ?? (await downloadRemoteAsset(id, kind, options));
    const hash = sha256(buf);
    const file = `${id}-${kind}-${hash.slice(0, 12)}${extname(rel)}`;
    mkdirSync(dir, { recursive: true });
    const dest = join(dir, file);
    const part = `${dest}.part`;
    try {
      writeFileSync(part, buf);
      renameSync(part, dest);
    } finally {
      rmSync(part, { force: true });
    }
    current[kind] = { file, sha256: hash, size: buf.length };
  }
  if (Object.keys(current).length) {
    writeFileSync(join(dir, 'current.json'), JSON.stringify(current));
  }
  return current;
}

// Windows 上 argv[1] 是 D:\\… 形式，要转成 file:///D:/… 再比
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  const [userData, packDir] = process.argv.slice(2);
  if (!userData) {
    console.error('usage: seed-remote-cache.mjs <userData> [packDir]');
    process.exit(2);
  }
  try {
    const seeded = await seedRemoteCache(resolve(userData), packDir ? resolve(packDir) : undefined);
    console.info(JSON.stringify(seeded));
  } catch (e) {
    // 测量脚本据此打 ::warning:: 并继续（联网检查失败时内核也继续用这份缓存）
    console.error(e instanceof Error ? e.message : e);
    process.exit(1);
  }
}
