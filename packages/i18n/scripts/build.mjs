import { spawnSync } from 'node:child_process';
import { randomUUID } from 'node:crypto';
import { existsSync, mkdirSync, realpathSync, renameSync, rmSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { fixEsmExtensions } from './fix-esm-extensions.mjs';
import { writeCjsPackage } from './write-cjs-package.mjs';

const pkgRoot = join(dirname(fileURLToPath(import.meta.url)), '..');
const requireFromPkg = createRequire(import.meta.url);
const RETRYABLE_RENAME_CODES = new Set(['EPERM', 'EBUSY', 'EACCES']);

async function sleep(ms) {
  await new Promise((r) => setTimeout(r, ms));
}

async function renameWithRetry(from, to, renameFn, retries = 10) {
  let attempt = 0;
  while (true) {
    try {
      renameFn(from, to);
      return;
    } catch (err) {
      const code = err && typeof err === 'object' ? err.code : undefined;
      if (!RETRYABLE_RENAME_CODES.has(code) || attempt >= retries) {
        throw err;
      }
      attempt += 1;
      await sleep(Math.min(50 * attempt, 250));
    }
  }
}

/**
 * 将同文件系统下的 stagingDir 原子替换为 targetDir。
 * 返回用于回滚或清理的 backupInfo（若原目录存在则保留在 backupDir，由调用方在所有目录替换完成后统一清理）。
 */
export async function replaceDirAtomically({
  stagingDir,
  targetDir,
  backupDir,
  renameFn = renameSync,
  rmFn = rmSync,
  existsFn = existsSync,
  cleanupBackup = true,
}) {
  const hadExisting = existsFn(targetDir);
  if (!hadExisting) {
    await renameWithRetry(stagingDir, targetDir, renameFn);
    return { hadExisting: false, targetDir, backupDir };
  }

  if (existsFn(backupDir)) {
    rmFn(backupDir, { recursive: true, force: true });
  }
  await renameWithRetry(targetDir, backupDir, renameFn);
  try {
    await renameWithRetry(stagingDir, targetDir, renameFn);
  } catch (err) {
    try {
      await renameWithRetry(backupDir, targetDir, renameFn);
    } catch (rollbackErr) {
      console.error('== 回滚旧目录失败:', targetDir, rollbackErr);
    }
    throw err;
  }

  if (cleanupBackup) {
    try {
      rmFn(backupDir, { recursive: true, force: true });
    } catch {
      // 清理旧备份失败不影响新产物可用性
    }
  }
  return { hadExisting: true, targetDir, backupDir };
}

function defaultTscRunner({ root, configFile, outDir }) {
  const tscBin = requireFromPkg.resolve('typescript/bin/tsc');
  const result = spawnSync(
    process.execPath,
    [tscBin, '-p', configFile, '--outDir', outDir, '--noEmitOnError'],
    {
      cwd: root,
      stdio: 'inherit',
      windowsHide: true,
    },
  );
  if (result.error) {
    throw result.error;
  }
  return result.status === 0 && !result.signal;
}

/**
 * 先在同磁盘 .tmp 临时目录完成 ESM 与 CJS 编译、扩展名修正和 package.json 写入，
 * 全部成功后原子替换 dist 与 dist-cjs；若第二步失败则回滚 dist。
 */
export async function buildI18n(opts = {}) {
  const isDefaultRoot = opts.root === undefined;
  const {
    root = pkgRoot,
    tscRunner = defaultTscRunner,
    fixEsmExtensionsFn = fixEsmExtensions,
    writeCjsPackageFn = writeCjsPackage,
    renameFn = renameSync,
    rmFn = rmSync,
    existsFn = existsSync,
  } = opts;
  const tmpBase = join(root, '.tmp');
  mkdirSync(tmpBase, { recursive: true });
  const suffix = `${process.pid}-${Date.now()}-${randomUUID().slice(0, 8)}`;
  const esmStaging = join(tmpBase, `dist-staging-${suffix}`);
  const esmBackup = join(tmpBase, `dist-backup-${suffix}`);
  const cjsStaging = join(tmpBase, `dist-cjs-staging-${suffix}`);
  const cjsBackup = join(tmpBase, `dist-cjs-backup-${suffix}`);
  const esmDist = join(root, 'dist');
  const cjsDist = join(root, 'dist-cjs');

  mkdirSync(esmStaging, { recursive: true });
  mkdirSync(cjsStaging, { recursive: true });

  const safeRm = (dir) => {
    try {
      if (existsFn(dir)) {
        rmFn(dir, { recursive: true, force: true });
      }
    } catch {
      // 忽略清理异常
    }
  };

  let abortedSignal = null;
  const onSignal = (sig) => {
    abortedSignal = sig;
    safeRm(esmStaging);
    safeRm(cjsStaging);
  };
  process.once('SIGINT', onSignal);
  process.once('SIGTERM', onSignal);

  try {
    const esmOk = await tscRunner({ root, configFile: 'tsconfig.json', outDir: esmStaging });
    if (!esmOk || abortedSignal) return false;

    const cjsOk = await tscRunner({ root, configFile: 'tsconfig.cjs.json', outDir: cjsStaging });
    if (!cjsOk || abortedSignal) return false;

    await writeCjsPackageFn(cjsStaging);
    await fixEsmExtensionsFn(esmStaging);
    if (abortedSignal) return false;

    const esmSwap = await replaceDirAtomically({
      stagingDir: esmStaging,
      targetDir: esmDist,
      backupDir: esmBackup,
      renameFn,
      rmFn,
      existsFn,
      cleanupBackup: false,
    });

    try {
      await replaceDirAtomically({
        stagingDir: cjsStaging,
        targetDir: cjsDist,
        backupDir: cjsBackup,
        renameFn,
        rmFn,
        existsFn,
        cleanupBackup: true,
      });
    } catch (err) {
      // dist-cjs 替换失败时同步回滚 dist，避免 ESM / CJS 版本错位
      try {
        if (esmSwap.hadExisting) {
          const rollbackStaging = join(tmpBase, `dist-rollback-${suffix}`);
          await renameWithRetry(esmDist, rollbackStaging, renameFn);
          await renameWithRetry(esmSwap.backupDir, esmDist, renameFn);
          safeRm(rollbackStaging);
        } else {
          safeRm(esmDist);
        }
      } catch (rollbackErr) {
        console.error('== 回滚旧 dist 目录失败:', rollbackErr);
      }
      throw err;
    }

    if (esmSwap.hadExisting) {
      safeRm(esmSwap.backupDir);
    }
    if (isDefaultRoot) {
      const repoRoot = dirname(dirname(pkgRoot));
      const syncScript = resolve(repoRoot, 'scripts', 'i18n', 'sync-go.mjs');
      if (existsFn(syncScript)) {
        const res = spawnSync(process.execPath, [syncScript], {
          cwd: repoRoot,
          stdio: 'inherit',
          windowsHide: true,
        });
        if (res.status !== 0) return false;
      }
    }
    return true;
  } finally {
    process.removeListener('SIGINT', onSignal);
    process.removeListener('SIGTERM', onSignal);
    safeRm(esmStaging);
    safeRm(cjsStaging);
  }
}

function isEntrypoint() {
  if (!process.argv[1]) return false;
  try {
    return realpathSync(process.argv[1]) === realpathSync(fileURLToPath(import.meta.url));
  } catch {
    return resolve(process.argv[1]) === fileURLToPath(import.meta.url);
  }
}

if (isEntrypoint()) {
  const ok = await buildI18n();
  if (!ok) process.exit(1);
}
