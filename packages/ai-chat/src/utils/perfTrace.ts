/**
 * 「一次点击等好几秒」这类链路的耗时打点。
 *
 * - 开发版（Vite 开发服务器提供的视图）默认输出 `[perf] <链路> {...分段耗时}`；
 * - 打包版默认安静，但**一次超过 {@link SLOW_MS} 的链路会打一条 warn**，
 *   这样线上偶发的卡点在 `app.log` 里能直接看到分段（日志里是 `[view chat] warn [perf] ...`）；
 * - 排查时想全量输出：控制台执行 `localStorage.setItem('nomi.perf', '1')`，关掉用 `'0'`。
 */
import { createLogger, isVerboseLogging, perfMark } from '@nomi-ai/ui';

const log = createLogger('perf');

const PERF_KEY = 'nomi.perf';

/** 超过这个耗时就记一条 warn（打包版也记） */
const SLOW_MS = 400;

let enabledCache: boolean | undefined;

/** 开发版（wails:// 下 isVerboseLogging() 为假，这里显式打开）；测试里不打，免刷屏 */
const devBuild = Boolean(import.meta.env?.DEV && import.meta.env.MODE !== 'test');
const testBuild = import.meta.env?.MODE === 'test';

/** 是否输出每一段耗时 */
export function perfEnabled(): boolean {
  if (enabledCache !== undefined) return enabledCache;
  let explicit: string | null;
  try {
    explicit = typeof localStorage === 'undefined' ? null : localStorage.getItem(PERF_KEY);
  } catch {
    explicit = null;
  }
  enabledCache =
    explicit === '1'
      ? true
      : explicit === '0'
        ? false
        : !testBuild && (devBuild || isVerboseLogging());
  return enabledCache;
}

export interface PerfTrace {
  /** 记一段：name 到上一段之间的耗时 */
  mark: (name: string, detail?: Record<string, unknown>) => void;
  /** 收尾：输出一次汇总（总耗时 + 每段耗时），返回总毫秒数 */
  end: (detail?: Record<string, unknown>) => number;
}

const now = (): number => (typeof performance === 'undefined' ? Date.now() : performance.now());

const round = (ms: number): number => Math.round(ms * 10) / 10;

/** 已收尾的耗时链路（最近 20 条），排查时看 `window.__NOMI_PERF__` */
const recent: string[] = [];

/**
 * 开一条耗时链路。`label` 是链路名（如 `new-chat`），依次 `mark` 打点，
 * `end` 汇总成一行 `[perf] <label> {...}`（分段耗时用 ms，保留 1 位小数）。
 */
export function perfTrace(label: string): PerfTrace {
  const verbose = perfEnabled();
  const t0 = now();
  let last = t0;
  const segments: Record<string, number> = {};
  return {
    mark: (name) => {
      const t = now();
      segments[name] = round(t - last);
      last = t;
    },
    end: (detail) => {
      const total = round(now() - t0);
      const summary = JSON.stringify({ total, ...segments, ...detail });
      if (verbose) perfMark(label, summary);
      else if (total >= SLOW_MS) log.warn(`${label} 慢 ${total}ms`, summary);
      recent.push(`${label} ${summary}`);
      if (recent.length > 20) recent.shift();
      if (typeof window !== 'undefined') {
        (window as unknown as { __NOMI_PERF__?: string[] }).__NOMI_PERF__ = recent;
      }
      return total;
    },
  };
}
