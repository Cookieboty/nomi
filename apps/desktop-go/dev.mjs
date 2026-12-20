#!/usr/bin/env node
// 开发态（视图热更新）：pnpm dev / pnpm dev:prod
//
// 1. 构建视图依赖的工作区包（= turbo dev 的 ^build；ui 包已由本脚本监听重建，其余共享包如 contract 仍要另开终端 pnpm dev:libs）；
// 2. 用 Vite 开发服务器跑 packages/renderer（/mascot/）与 packages/ai-chat（/chat/）（视图运行时识别 Go 宿主）；
// 3. 编译并启动 Go 程序，NOMI_DEV_VIEWS 让资产服务器把 /mascot/*、/chat/* 代理到这两个开发服务器
//    （internal/shell/devviews）。WebView 里仍是 wails:// 同源页面，HMR 由 Vite 客户端直连 ws://127.0.0.1:<端口>。
//
// 改视图源码：热更新；改 packages/ui/src：自动重建 ui 包并让视图整页重载（见下方 rebuildUi）；
// 改 Go 代码（含内嵌的 locales / json 等）：自动重新编译并重启 Go 程序，视图服务器不动；
// 编译失败时旧进程照常跑，修好再存一次即可。关掉应用（退出）= 结束开发态。
// 参数原样传给 Go 程序；--skip-deps 跳过第 1 步；--prod（pnpm dev:prod）不使用 nomi_dev 隔离标签，
// 复用正式版 Nomi 数据目录与钥匙串配置（不可与正式版同时运行）。端口见 dev-ports.json（可用 CD_*_PORT 覆盖）。
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import {
  existsSync,
  mkdirSync,
  readFileSync,
  realpathSync,
  renameSync,
  watch,
  writeFileSync,
} from 'node:fs';
import path from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

import { repoRoot } from '@nomi-ai/repo-paths';
import { createServer } from 'vite';

const here = path.dirname(fileURLToPath(import.meta.url));
const root = repoRoot();
const runBin = path.join(root, 'scripts/run-bin.mjs');

export function parseDevArgs(argv) {
  let skipDeps = false;
  let prod = false;
  const appArgs = [];
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--') {
      appArgs.push(...argv.slice(i + 1));
      break;
    }
    if (arg === '--skip-deps') {
      skipDeps = true;
    } else if (arg === '--prod') {
      prod = true;
    } else {
      appArgs.push(arg);
    }
  }
  return { skipDeps, prod, appArgs };
}

export function resolveGoBuildConfig({ platform = process.platform, prod = false } = {}) {
  const tags = [
    ...(prod ? [] : ['nomi_dev']),
    { darwin: 'private_mac_apis', linux: 'gtk3' }[platform],
  ]
    .filter(Boolean)
    .join(',');
  const exe = platform === 'win32' ? '.exe' : '';
  const name = prod ? 'nomi' : 'nomi-dev';
  return {
    tags,
    binName: `${name}${exe}`,
    nextBinName: `${name}.next${exe}`,
  };
}

function isEntrypoint() {
  if (!process.argv[1]) return false;
  try {
    return realpathSync(process.argv[1]) === realpathSync(fileURLToPath(import.meta.url));
  } catch {
    return path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
  }
}

function toPosixPath(p) {
  return p.replaceAll('\\', '/');
}

function collectRuntimeExportPaths(value, out) {
  if (typeof value === 'string') {
    if (value.startsWith('./') && !value.includes('*') && !/\.d\.[cm]?ts$/.test(value)) {
      out.add(value);
    }
    return;
  }
  if (!value || typeof value !== 'object') return;
  if (Array.isArray(value)) {
    for (const item of value) collectRuntimeExportPaths(item, out);
    return;
  }
  for (const [key, entry] of Object.entries(value)) {
    if (key === 'types') continue;
    collectRuntimeExportPaths(entry, out);
  }
}

export function collectPackageRuntimeEntries(pkgDir, readFileFn = readFileSync) {
  let pkg;
  try {
    pkg = JSON.parse(readFileFn(path.join(pkgDir, 'package.json'), 'utf8'));
  } catch {
    return [];
  }
  const relPaths = new Set();
  collectRuntimeExportPaths(pkg?.main, relPaths);
  collectRuntimeExportPaths(pkg?.module, relPaths);
  collectRuntimeExportPaths(pkg?.exports, relPaths);
  return [...relPaths].map((rel) => path.resolve(pkgDir, rel));
}

function invalidateDirModules(mg, normPkgDir) {
  const map = mg?.fileToModulesMap;
  if (!(map instanceof Map)) return;
  const prefix = `${normPkgDir}/`;
  for (const [modFile, mods] of map.entries()) {
    const normFile = toPosixPath(modFile);
    if (normFile !== normPkgDir && !normFile.startsWith(prefix)) continue;
    for (const mod of mods) {
      mg.invalidateModule(mod);
    }
  }
}

function invalidateServerDirModules(server, pkgDir) {
  const normPkgDir = toPosixPath(path.resolve(pkgDir));
  invalidateDirModules(server?.environments?.client?.moduleGraph, normPkgDir);
  invalidateDirModules(server?.moduleGraph, normPkgDir);
}

const SKIP_DIST_FILE_RE = /\.(d\.[cm]?ts|map|tsbuildinfo)$/;
const IGNORED_VIEW_PKGS = new Set(['ai-chat', 'renderer']);

/**
 * 拦截非视图工作区包 dist / dist-cjs 的构建中间态 HMR 风暴：
 * 等目标包的运行时入口全部就绪后，统一清理 moduleGraph 缓存并发送一次 full-reload。
 */
export function createWorkspaceDistReloadPlugin({
  root: repoDir = root,
  debounceMs = 250,
  retryMs = 150,
  maxWaitMs = 15_000,
  existsFn = existsSync,
  readFileFn = readFileSync,
  nowFn = Date.now,
  setTimerFn = setTimeout,
  clearTimerFn = clearTimeout,
} = {}) {
  const normPackagesDir = toPosixPath(path.resolve(repoDir, 'packages'));
  const packagesPrefix = `${normPackagesDir}/`;
  const pendingPkgDirs = new Set();
  let firstEventAt = 0;
  let timer = null;
  let activeServer = null;

  const clearTimer = () => {
    if (timer !== null) {
      clearTimerFn(timer);
      timer = null;
    }
  };

  const matchWorkspaceDist = (file) => {
    if (!file) return null;
    const normFile = toPosixPath(path.resolve(file));
    if (!normFile.startsWith(packagesPrefix)) return null;
    const rest = normFile.slice(packagesPrefix.length);
    const match = rest.match(/^([^/]+)\/(dist|dist-cjs)\/(.+)$/);
    if (!match) return null;
    const [, pkgName, , relFile] = match;
    if (IGNORED_VIEW_PKGS.has(pkgName)) return null;
    return {
      pkgDir: path.join(repoDir, 'packages', pkgName),
      relFile,
    };
  };

  const flush = () => {
    timer = null;
    if (pendingPkgDirs.size === 0 || !activeServer) {
      firstEventAt = 0;
      return;
    }
    const allReady = [...pendingPkgDirs].every((pkgDir) =>
      collectPackageRuntimeEntries(pkgDir, readFileFn).every((entry) => existsFn(entry)),
    );
    if (!allReady && nowFn() - firstEventAt < maxWaitMs) {
      timer = setTimerFn(flush, retryMs);
      return;
    }
    const snapshot = [...pendingPkgDirs];
    pendingPkgDirs.clear();
    firstEventAt = 0;
    for (const pkgDir of snapshot) {
      invalidateServerDirModules(activeServer, pkgDir);
    }
    activeServer.ws?.send({ type: 'full-reload' });
  };

  const schedule = (delay) => {
    clearTimer();
    timer = setTimerFn(flush, delay);
  };

  const cancelPkg = (pkgDir) => {
    const resolved = path.resolve(pkgDir);
    pendingPkgDirs.delete(resolved);
    if (pendingPkgDirs.size === 0) {
      firstEventAt = 0;
      clearTimer();
    }
  };

  return {
    name: 'nomi-workspace-dist-reload',
    cancelPkg,
    configureServer(server) {
      activeServer = server;
      server.httpServer?.once('close', () => {
        clearTimer();
        pendingPkgDirs.clear();
        firstEventAt = 0;
      });
    },
    hotUpdate({ file, server }) {
      const matched = matchWorkspaceDist(file);
      if (!matched) return undefined;
      if (SKIP_DIST_FILE_RE.test(matched.relFile)) return [];
      activeServer = server;
      pendingPkgDirs.add(path.resolve(matched.pkgDir));
      if (!firstEventAt) firstEventAt = nowFn();
      schedule(debounceMs);
      return [];
    },
  };
}

// 两次构建都不需要交互。Windows 上即使指定 stream，pnpm 下的 Turbo 启动器
// 仍会在 stdin 是 TTY 时接管控制台并转发 Ctrl+C，所以同时断开子进程的输入。
export function devBuildCommand(filters, platform = process.platform) {
  const windows = platform === 'win32';
  const args = [
    runBin,
    'turbo',
    'run',
    'build',
    ...filters.map((pkg) => `--filter=${pkg}`),
    '--output-logs=errors-only',
    ...(windows ? ['--ui=stream'] : []),
  ];
  const options = { cwd: root, stdio: windows ? ['ignore', 'inherit', 'inherit'] : 'inherit' };
  return { args, options };
}

async function main() {
  const { skipDeps, prod, appArgs } = parseDevArgs(process.argv.slice(2));
  if (prod) {
    console.info(
      '== 使用生产环境配置与数据目录（Nomi，未启用 nomi_dev 隔离；请先退出已运行的正式版）',
    );
  }

  const { DEV_HOST, PORTS } = await import(
    pathToFileURL(path.join(root, 'scripts/ports.mjs')).href
  );

  if (!skipDeps) {
    const { args, options } = devBuildCommand(['@nomi-ai/renderer^...', '@nomi-ai/ai-chat^...']);
    console.info(`== ${[process.execPath, ...args].join(' ')}`);
    const build = spawn(process.execPath, args, options);
    const waiting = setTimeout(() => {
      console.info(`== 已等待 30 秒，视图依赖构建进程仍未退出（run-bin PID ${build.pid}）`);
    }, 30_000);
    const [code] = await once(build, 'exit').finally(() => clearTimeout(waiting));
    if (code !== 0) process.exit(code ?? 1);
    console.info('== 视图依赖构建完成，Turbo 已退出');
  }

  // main.go 的 //go:embed all:frontend/dist 要求目录存在；开发态页面走代理，这里只放占位页
  const dist = path.join(here, 'frontend/dist');
  if (!existsSync(path.join(dist, 'index.html'))) {
    mkdirSync(dist, { recursive: true });
    writeFileSync(path.join(dist, 'index.html'), '<!doctype html>\n<meta charset="utf-8" />\n');
  }

  // 视图开发服务器：用各包自己的 vite 配置，只覆盖 base 与 HMR 地址（页面在 wails:// 源下，HMR 不能连页面所在的主机）
  const views = [
    { pkg: 'renderer', name: 'mascot', port: PORTS.renderer },
    { pkg: 'ai-chat', name: 'chat', port: PORTS.chat },
  ];
  const servers = [];
  const distReloadPlugins = [];
  for (const v of views) {
    const pkgDir = path.join(root, 'packages', v.pkg);
    const configFile = ['vite.config.mts', 'vite.config.ts']
      .map((f) => path.join(pkgDir, f))
      .find(existsSync);
    console.info(`== 正在启动 ${v.pkg} Vite 服务（${DEV_HOST}:${v.port}）`);
    const distReloadPlugin = createWorkspaceDistReloadPlugin({ root });
    distReloadPlugins.push(distReloadPlugin);
    const server = await createServer({
      configFile,
      root: pkgDir,
      base: `/${v.name}/`,
      plugins: [distReloadPlugin],
      server: {
        host: DEV_HOST,
        port: v.port,
        strictPort: true,
        ws: { protocol: 'ws', host: DEV_HOST, clientPort: v.port },
        watch: {
          ignored: ['**/.nomi-dev-delegate/**', '**/.nomi-delegate/**', '**/.tmp/**'],
        },
      },
    });
    await server.listen();
    servers.push(server);
    console.info(`== ${v.pkg} → http://${DEV_HOST}:${v.port}/${v.name}/`);
  }

  // Go 程序（与 run-dev.sh 相同的平台标签；--prod 省略 nomi_dev 以使用正式版配置）
  const { tags, binName, nextBinName } = resolveGoBuildConfig({ platform: process.platform, prod });
  const goEnv = { CGO_ENABLED: '1' };
  if (process.platform === 'darwin') {
    Object.assign(goEnv, {
      MACOSX_DEPLOYMENT_TARGET: '11.0',
      CGO_CFLAGS: '-mmacosx-version-min=11.0',
      CGO_LDFLAGS: '-mmacosx-version-min=11.0',
    });
  }
  const bin = path.join(here, 'build/bin', binName);
  const nextBin = path.join(here, 'build/bin', nextBinName);

  /** 异步编译（编译期间视图服务器照常响应）；返回是否成功 */
  function goBuild(out) {
    console.info(`== go build${tags ? ` -tags ${tags}` : ''}`);
    return new Promise((resolve) => {
      const p = spawn('go', ['build', ...(tags ? ['-tags', tags] : []), '-o', out, '.'], {
        cwd: here,
        stdio: 'inherit',
        env: { ...process.env, ...goEnv },
      });
      p.on('error', () => resolve(false));
      p.on('exit', (code) => resolve(code === 0));
    });
  }

  if (!(await goBuild(bin))) {
    await Promise.allSettled(servers.map((s) => s.close()));
    process.exit(1);
  }

  let app = null;
  let closing = false;
  let uiWatcher = null;
  let uiChild = null;
  async function shutdown(code) {
    if (closing) return;
    closing = true;
    watcher?.close();
    uiWatcher?.close();
    if (uiChild && uiChild.exitCode === null) uiChild.kill();
    if (app && app.exitCode === null) app.kill();
    await Promise.allSettled(servers.map((s) => s.close()));
    process.exit(code);
  }

  function startApp() {
    const child = spawn(bin, appArgs, {
      cwd: here,
      stdio: 'inherit',
      env: {
        ...process.env,
        NODE_ENV: 'development',
        NOMI_DEV_VIEWS: views.map((v) => `${v.name}=http://${DEV_HOST}:${v.port}`).join(','),
      },
    });
    // 用户退出应用 = 结束开发态；重启时换下来的旧进程退出不算
    child.on('exit', (code) => {
      if (child === app) void shutdown(code ?? 0);
    });
    app = child;
  }

  /** 让旧进程正常退出（SIGTERM → Wails 的 app.Quit，保存窗口位置等）；5 秒没退再强杀 */
  function stopApp() {
    const child = app;
    app = null;
    if (!child || child.exitCode !== null) return Promise.resolve();
    return new Promise((resolve) => {
      const force = setTimeout(() => child.kill('SIGKILL'), 5000);
      child.once('exit', () => {
        clearTimeout(force);
        resolve();
      });
      child.kill('SIGTERM');
    });
  }

  // 改了 Go 代码：先编译到 nomi.next，成功了才停旧进程、换上新的（单实例锁要求先退旧的）
  let building = false;
  let again = false;
  async function rebuild() {
    if (building) {
      again = true;
      return;
    }
    building = true;
    do {
      again = false;
      console.info('== Go 代码有改动，重新编译');
      if (!(await goBuild(nextBin))) {
        console.warn('== 编译失败，旧版本继续运行');
        continue;
      }
      if (closing) break;
      await stopApp();
      renameSync(nextBin, bin);
      console.info('== 重启 Go 程序');
      startApp();
    } while (again && !closing);
    building = false;
  }

  // 编译输入：Go 源码（不含测试）、go.mod / go.sum，以及 //go:embed 进程序的文件（locales、json、cjs、png）
  const IGNORED_DIRS =
    /^(build|frontend|packaging|ci|node_modules|\.tmp)([\\/]|$)|[\\/]testdata[\\/]/;
  const isInput = (file) =>
    !IGNORED_DIRS.test(file) &&
    (file === 'go.mod' ||
      file === 'go.sum' ||
      (file.endsWith('.go') && !file.endsWith('_test.go')) ||
      (/^internal[\\/]/.test(file) && /\.(json|cjs|png)$/.test(file)));
  let timer = null;
  const watcher = watch(here, { recursive: true }, (_event, file) => {
    if (!file || !isInput(file)) return;
    clearTimeout(timer);
    timer = setTimeout(() => void rebuild(), 300); // 编辑器一次保存会触发好几次事件
  });

  // 视图加载的是 @nomi-ai/ui 的构建产物（dist/styles.css 等），改它的源码不会热更新到页面，
  // 这里自动重建：省掉改完手动 pnpm --filter @nomi-ai/ui build（turbo 会跳过没变的子任务）。
  let uiTimer = null;
  let uiBuilding = false;
  let uiAgain = false;
  async function rebuildUi() {
    if (uiBuilding) {
      uiAgain = true;
      return;
    }
    uiBuilding = true;
    do {
      uiAgain = false;
      console.info('== @nomi-ai/ui 有改动，重新构建');
      await new Promise((resolve) => {
        const { args, options } = devBuildCommand(['@nomi-ai/ui']);
        const p = spawn(process.execPath, args, options);
        uiChild = p;
        p.on('error', (err) => {
          if (uiChild === p) uiChild = null;
          console.warn('== @nomi-ai/ui 构建启动失败，沿用上一次产物:', err);
          resolve();
        });
        p.on('exit', (code) => {
          if (uiChild === p) uiChild = null;
          if (code === 0) {
            console.info('== @nomi-ai/ui 构建完成，让页面自动刷新');
            const uiPkgDir = path.join(root, 'packages', 'ui');
            for (const plugin of distReloadPlugins) plugin.cancelPkg(uiPkgDir);
            // dist 变了不是 HMR 能感知的（不在 Vite 模块图里），清理缓存后让视图整页重载
            for (const s of servers) {
              invalidateServerDirModules(s, uiPkgDir);
              s.ws?.send({ type: 'full-reload' });
            }
          } else {
            console.info('== @nomi-ai/ui 构建失败，沿用上一次产物');
          }
          resolve();
        });
      });
    } while (uiAgain && !closing);
    uiBuilding = false;
  }
  const uiSrc = path.join(root, 'packages', 'ui', 'src');
  if (existsSync(uiSrc)) {
    uiWatcher = watch(uiSrc, { recursive: true }, (_event, file) => {
      if (!file || !/\.(css|ts|tsx|json)$/.test(file)) return;
      clearTimeout(uiTimer);
      uiTimer = setTimeout(() => void rebuildUi(), 300);
    });
  } else {
    console.warn('== 找不到 packages/ui/src，@nomi-ai/ui 自动构建未启用');
  }

  startApp();
  for (const sig of ['SIGINT', 'SIGTERM']) process.on(sig, () => void shutdown(0));
}

if (isEntrypoint()) {
  await main();
}
