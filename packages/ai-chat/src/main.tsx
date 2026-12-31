import { AIProvider } from '@nomi-ai/ai-sdk-client/react';
import {
  createLogger,
  LocaleRoot,
  initLocale,
  initTheme,
  installContextMenuGuard,
  installTitleTooltips,
} from '@nomi-ai/ui';
import React from 'react';
import ReactDOM from 'react-dom/client';

import '@nomi-ai/ui/styles.css';
import '@nomi-ai/voice/styles.css';
import { BootScreen, type BootScreenState } from './components/BootScreen';
import { onboardingClient } from './components/Onboarding/client';
import { preloadOnboarding } from './components/Onboarding/host';
import { api, hasTransport, installHostBackends, recoverHostTransport } from './services/api';
import { initChatBackground } from './services/chatBackground';
import { dropRetiredPrefs } from './services/chatPrefs';
import { prepareConversationStore, withTimeout } from './services/conversationBoot';
import { initCustomAgents } from './services/customAgents';
import { initExtAgents } from './services/extAgents';
import { initHooks } from './services/hooks';
import { useHostMountState } from './services/hostSwitch';
import { initPlugins } from './services/plugins';
import { initWorkbench } from './services/workbench';
import { parseDetachSpec } from './utils/detachedTabs';

const log = createLogger('main');

// 主题（默认 Sunset Orange；设置 → 通用 → 主题）、界面语言、聊天主面板背景
// 契约接到共享包（ui / voice）的注入点上：须早于 initTheme / initLocale
installHostBackends();
initTheme();
initLocale();
// 原生 title 悬停提示统一换成自绘提示；禁止空白区域原生右键菜单（避免误触刷新）
installTitleTooltips();
installContextMenuGuard();
initChatBackground();
initWorkbench();
dropRetiredPrefs();

const ONBOARDING_DONE_KEY = 'nomi:onboarding-done';
function readOnboardingDoneHint(): boolean {
  try {
    return window.localStorage.getItem(ONBOARDING_DONE_KEY) === '1';
  } catch {
    return false;
  }
}
function writeOnboardingDoneHint(done: boolean): void {
  try {
    if (done) window.localStorage.setItem(ONBOARDING_DONE_KEY, '1');
    else window.localStorage.removeItem(ONBOARDING_DONE_KEY);
  } catch {
    /* ignore storage errors */
  }
}

let deferredStarted = false;
function startDeferredInitializers(): void {
  if (deferredStarted) return;
  deferredStarted = true;
  const run = () => {
    initPlugins();
    initCustomAgents();
    initExtAgents();
    initHooks();
  };
  if (typeof requestIdleCallback === 'function') {
    requestIdleCallback(run, { timeout: 250 });
  } else {
    setTimeout(run, 0);
  }
}

function notifyFirstPaint(): void {
  try {
    const w = window as unknown as {
      webkit?: { messageHandlers?: { external?: { postMessage: (m: string) => void } } };
      chrome?: { webview?: { postMessage: (m: string) => void } };
    };
    const bridge = w.webkit?.messageHandlers?.external ?? w.chrome?.webview;
    if (!bridge) return;
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        try {
          bridge.postMessage('nomi:first-paint');
        } catch {
          /* ignore */
        }
      });
    });
  } catch {
    /* ignore */
  }
}

// 一体化标题栏：主进程用 hiddenInset（mac）/ titleBarOverlay（Win·Linux）创建窗口，
// 页面顶部留出可拖动的标题栏区域（见 App.css .app-titlebar）
// 平台由宿主经契约给出（异步）；先按 UA 猜一个，避免首帧标题栏布局跳动，拿到后以宿主为准
{
  const ua = typeof navigator === 'undefined' ? '' : navigator.userAgent;
  const guess = /Mac OS X|Macintosh/.test(ua)
    ? 'darwin'
    : /Windows/.test(ua)
      ? 'win32'
      : /Linux/.test(ua)
        ? 'linux'
        : '';
  if (hasTransport()) {
    if (guess) document.documentElement.dataset.platform = guess;
    void api.window.platform().then(
      (platform) => {
        if (platform) document.documentElement.dataset.platform = platform;
      },
      (error: unknown) => log.warn('读取平台失败', error),
    );
  }
}

const hasHost = hasTransport();

if (!hasHost) {
  log.warn('当前运行在开发模式：契约传输未就绪，将使用 Mock 数据');
}

const root = ReactDOM.createRoot(document.getElementById('root')!);

/**
 * 弹出窗口（?detached=<spec>，见 docs/design/side-tabs-workspace.md）：只画那一个子任务 / 文件。
 * 单独一个 chunk，主窗口不加载。
 */
const detachSpec = parseDetachSpec(window.location.search);
const App = React.lazy(() => import('./App'));
const DetachedApp = React.lazy(() =>
  import('./detached/DetachedApp').then((m) => ({ default: m.DetachedApp })),
);

/**
 * 会话存储在 Go 内核里：渲染 App 前取好索引（会话列表、预览、当前会话），首次运行时把本窗口
 * localStorage 里旧的会话导入内核（conversationBoot）。
 * 会话存储在 App 渲染时随 IPC 客户端构造，所以先准备再渲染 App；这期间先画启动画面（不白屏，导入时
 * 显示进度）。读不到对话记录时停在启动画面显示错误与「重试」，不渲染空列表。
 */
function renderRoot(content: React.ReactNode): void {
  root.render(
    <React.StrictMode>
      <LocaleRoot render={() => content} />
    </React.StrictMode>,
  );
}

function renderBoot(state: BootScreenState, onRetry?: () => void): void {
  renderRoot(<BootScreen state={state} {...(onRetry ? { onRetry } : {})} />);
}

const HostSwitchRoot: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const { mountKey } = useHostMountState();
  return <AIProvider key={mountKey}>{children}</AIProvider>;
};

function renderApp(): void {
  renderRoot(
    <HostSwitchRoot>
      <React.Suspense fallback={null}>
        {detachSpec ? <DetachedApp spec={detachSpec} /> : <App />}
      </React.Suspense>
    </HostSwitchRoot>,
  );
  notifyFirstPaint();
  startDeferredInitializers();
}

const ONBOARDING_BOOT_TIMEOUT_MS = 5000;

async function bootConversations(): Promise<void> {
  let storage: Storage | undefined;
  try {
    storage = window.localStorage;
  } catch {
    storage = undefined;
  }
  const onboardingHintDone = readOnboardingDoneHint();
  // 确保宿主 WebSocket 就绪或已自愈，避免首次握手失败/关闭后点击重试直接报错
  await recoverHostTransport(3000).catch(() => false);
  const onboardingPromise = withTimeout(
    onboardingClient.prepareInitial(),
    ONBOARDING_BOOT_TIMEOUT_MS,
  )
    .then((res) => {
      if (res) writeOnboardingDoneHint(Boolean(res.done));
      return res;
    })
    .catch((error: unknown) => {
      log.warn('读取引导状态失败或超时，跳过阻塞', error);
      return null;
    });
  const [r, onboarding] = await Promise.all([
    prepareConversationStore({
      api,
      ...(storage ? { storage } : {}),
      stateTries: 5,
      beforeRetry: async () => {
        await recoverHostTransport(3000);
      },
      onProgress: (p) => renderBoot({ kind: 'migrating', done: p.done, total: p.total }),
    }).catch((error: unknown) => ({ ok: false as const, error })),
    onboardingHintDone ? Promise.resolve(null) : onboardingPromise,
  ]);
  if (r.ok) {
    if (onboarding && !onboarding.done) {
      await withTimeout(preloadOnboarding(), ONBOARDING_BOOT_TIMEOUT_MS).catch(() => undefined);
    }
    renderApp();
    return;
  }
  const errObj = r.error as { code?: unknown; message?: unknown } | null;
  log.warn('准备会话存储失败', {
    code: typeof errObj?.code === 'string' ? errObj.code : undefined,
    message: r.error instanceof Error ? r.error.message : String(r.error),
    error: r.error,
  });
  const retry = () => {
    renderBoot({ kind: 'failed', retrying: true });
    void bootConversations();
  };
  renderBoot({ kind: 'failed' }, retry);
}

if (hasHost) {
  renderBoot({ kind: 'loading' });
  void bootConversations();
} else {
  // 开发/预览模式下不构造 ClientAIClient，避免其在契约传输缺失时抛错
  renderRoot(<App />);
}
