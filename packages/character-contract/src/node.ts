/**
 * Node 专用入口：从目录读取角色包并校验。核心入口（`.`）不依赖 fs，浏览器也能用。
 */
import {
  closeSync,
  existsSync,
  openSync,
  readdirSync,
  readFileSync,
  readSync,
  statSync,
} from 'node:fs';
import { open, readFile, readdir, stat } from 'node:fs/promises';
import { join, sep } from 'node:path';

import { PACK_FILES } from './contract';
import { normalizePackPath } from './paths';
import {
  isLfsPointerText,
  MIN_RIVE_BYTES,
  validatePack,
  type PackSource,
  type ValidatePackOptions,
  type ValidatePackResult,
} from './validate';

/** 预读这些文件的内容；其余文件只记录存在与大小（很小的文件再看一眼是不是 Git LFS 指针）。 */
function shouldPreload(rel: string): boolean {
  return rel.endsWith('.json') || rel === PACK_FILES.legacySystemPrompt;
}

/** 判断 Git LFS 指针要看的开头字节数（指针只有一两百字节）。 */
const LFS_PEEK_BYTES = 64;

/**
 * 小文件（≤ MIN_RIVE_BYTES）才值得看一眼：没有 `git lfs pull` 的 checkout 里 `.riv` 等只是指针文本。
 * 大的真二进制直接认为不是指针，不用读。
 */
function mayBeLfsPointer(size: number): boolean {
  return size <= MIN_RIVE_BYTES;
}

function readHeadSync(abs: string, size: number): string {
  const fd = openSync(abs, 'r');
  try {
    const buf = Buffer.alloc(Math.min(size, LFS_PEEK_BYTES));
    const n = readSync(fd, buf, 0, buf.length, 0);
    return buf.subarray(0, n).toString('utf8');
  } finally {
    closeSync(fd);
  }
}

async function readHead(abs: string, size: number): Promise<string> {
  const fh = await open(abs, 'r');
  try {
    const buf = Buffer.alloc(Math.min(size, LFS_PEEK_BYTES));
    const { bytesRead } = await fh.read(buf, 0, buf.length, 0);
    return buf.subarray(0, bytesRead).toString('utf8');
  } finally {
    await fh.close();
  }
}

async function walk(root: string): Promise<string[]> {
  const out: string[] = [];
  const visit = async (dir: string, base: string): Promise<void> => {
    const entries = await readdir(dir, { withFileTypes: true });
    for (const e of entries) {
      if (e.name === '.DS_Store') continue;
      const rel = base ? `${base}/${e.name}` : e.name;
      if (e.isDirectory()) await visit(join(dir, e.name), rel);
      else if (e.isFile()) out.push(rel);
    }
  };
  await visit(root, '');
  return out.sort();
}

function walkSync(root: string): string[] {
  const out: string[] = [];
  const visit = (dir: string, base: string): void => {
    for (const e of readdirSync(dir, { withFileTypes: true })) {
      if (e.name === '.DS_Store') continue;
      const rel = base ? `${base}/${e.name}` : e.name;
      if (e.isDirectory()) visit(join(dir, e.name), rel);
      else if (e.isFile()) out.push(rel);
    }
  };
  visit(root, '');
  return out.sort();
}

function sourceFrom(
  files: string[],
  texts: Map<string, string>,
  sizes: Map<string, number>,
): PackSource {
  const key = (p: string): string | null => normalizePackPath(p.split(sep).join('/'));
  return {
    files,
    readJson(path) {
      const k = key(path);
      const text = k ? texts.get(k) : undefined;
      if (text === undefined) return undefined;
      try {
        return JSON.parse(text) as unknown;
      } catch (err) {
        throw new Error(`${k}: ${err instanceof Error ? err.message : String(err)}`, {
          cause: err,
        });
      }
    },
    readText(path) {
      const k = key(path);
      return k ? texts.get(k) : undefined;
    },
    sizeOf(path) {
      const k = key(path);
      return k ? sizes.get(k) : undefined;
    },
  };
}

function missingDirResult(err: unknown): ValidatePackResult {
  return {
    ok: false,
    errors: [
      {
        severity: 'error',
        code: 'manifest-missing',
        file: PACK_FILES.manifest,
        path: [],
        message: err instanceof Error ? err.message : String(err),
      },
    ],
    warnings: [],
    pack: null,
  };
}

/**
 * `readPackDir` 的同步版本（主进程启动时的包解析用）。目录不存在时抛错。
 */
export function readPackDirSync(dir: string): PackSource {
  if (!existsSync(dir) || !statSync(dir).isDirectory()) {
    throw new Error(`character pack directory not found: ${dir}`);
  }
  const files = walkSync(dir);
  const texts = new Map<string, string>();
  const sizes = new Map<string, number>();
  for (const rel of files) {
    const abs = join(dir, ...rel.split('/'));
    const size = statSync(abs).size;
    sizes.set(rel, size);
    if (shouldPreload(rel)) texts.set(rel, readFileSync(abs, 'utf8'));
    else if (mayBeLfsPointer(size) && isLfsPointerText(readHeadSync(abs, size))) {
      texts.set(rel, readFileSync(abs, 'utf8'));
    }
  }
  return sourceFrom(files, texts, sizes);
}

/** `validatePackDir` 的同步版本。 */
export function validatePackDirSync(
  dir: string,
  opts: ValidatePackOptions = {},
): ValidatePackResult {
  let source: PackSource;
  try {
    source = readPackDirSync(dir);
  } catch (err) {
    return missingDirResult(err);
  }
  return validatePack(source, opts);
}

/**
 * 读取目录形式的角色包，返回可交给 `validatePack()` 的 PackSource。
 * JSON 与人设文本预读进内存（读 JSON 失败时在 `readJson` 调用处抛错），二进制资源只记录大小；
 * 小文件若是 Git LFS 指针（没做 `git lfs pull` 的 checkout）也预读文本，校验时当作缺文件处理。
 */
export async function readPackDir(dir: string): Promise<PackSource> {
  if (!existsSync(dir) || !(await stat(dir)).isDirectory()) {
    throw new Error(`character pack directory not found: ${dir}`);
  }
  const files = await walk(dir);
  const texts = new Map<string, string>();
  const sizes = new Map<string, number>();
  await Promise.all(
    files.map(async (rel) => {
      const abs = join(dir, ...rel.split('/'));
      const size = (await stat(abs)).size;
      sizes.set(rel, size);
      if (shouldPreload(rel)) texts.set(rel, await readFile(abs, 'utf8'));
      else if (mayBeLfsPointer(size) && isLfsPointerText(await readHead(abs, size))) {
        texts.set(rel, await readFile(abs, 'utf8'));
      }
    }),
  );
  return sourceFrom(files, texts, sizes);
}

/** 读取并校验目录形式的角色包。目录不存在时返回带 `manifest-missing` 错误的结果。 */
export async function validatePackDir(
  dir: string,
  opts: ValidatePackOptions = {},
): Promise<ValidatePackResult> {
  let source: PackSource;
  try {
    source = await readPackDir(dir);
  } catch (err) {
    return missingDirResult(err);
  }
  return validatePack(source, opts);
}

export * from './index';
