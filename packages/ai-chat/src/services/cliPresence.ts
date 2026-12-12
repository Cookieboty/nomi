/**
 * 本机装没装 agent（任一内置 CLI）：装了才能切到 CLI 模式（用户菜单里的模式开关只在装了时出现）。
 * 结果写进 chatPrefs（setCliPresent），并记住上次结果，启动时不闪；用户选的模式不在这里改。
 * 装 / 更新完、窗口重新聚焦（可能在终端里装了）时再查一次。
 */
import { isBuiltinCliId } from '@nomi-ai/cli-catalog';

import { setCliPresent } from './chatPrefs';
import { cliUpdateClient, isInspectUpdated, type CliInstallInfo } from './cliUpdateClient';
import { harnessClient } from './harnessClient';

/** 窗口重新聚焦时最多这么久查一次（未检测到 CLI 时 1 分钟，已检测到时 10 分钟） */
const FOCUS_RECHECK_MS = 60_000;
const FOCUS_RECHECK_PRESENT_MS = 10 * 60_000;

export const anyCliInstalled = (rows: readonly CliInstallInfo[]): boolean =>
  rows.some((r) => isBuiltinCliId(r.kind) && !!r.path);

export const anyHarnessBinPresent = (
  bins: Record<string, string | null> | undefined | null,
): boolean => !!bins && Object.entries(bins).some(([k, v]) => isBuiltinCliId(k) && !!v);

async function check(): Promise<boolean | null> {
  try {
    const rows = cliUpdateClient.cached() ?? (await cliUpdateClient.inspect(false));
    if (anyCliInstalled(rows)) {
      setCliPresent(true);
      return true;
    }
    if (harnessClient.available()) {
      const st = await harnessClient.state().catch(() => null);
      if (anyHarnessBinPresent(st?.bins)) {
        setCliPresent(true);
        return true;
      }
    }
    setCliPresent(false);
    return false;
  } catch {
    /* 查不到就保持上次的结果 */
    return null;
  }
}

/** App 启动时调用一次；返回停止监听的函数 */
export function watchCliPresence(): () => void {
  if (!cliUpdateClient.available()) return () => undefined;
  let lastPresent = false;
  const runCheck = () => {
    void check().then((present) => {
      if (present !== null) lastPresent = present;
    });
  };
  runCheck();
  let last = Date.now();
  const offEvent = cliUpdateClient.onEvent((e) => {
    if (isInspectUpdated(e)) {
      runCheck();
      return;
    }
    if (e.phase !== 'done') return;
    cliUpdateClient.resetCache();
    runCheck();
  });
  const offHarness = harnessClient.available()
    ? harnessClient.onChanged((s) => {
        if (anyHarnessBinPresent(s?.bins)) {
          lastPresent = true;
          setCliPresent(true);
        } else {
          runCheck();
        }
      })
    : () => undefined;
  const onFocus = () => {
    const interval = lastPresent ? FOCUS_RECHECK_PRESENT_MS : FOCUS_RECHECK_MS;
    if (Date.now() - last < interval) return;
    last = Date.now();
    if (!lastPresent) cliUpdateClient.resetCache();
    runCheck();
  };
  window.addEventListener('focus', onFocus);
  return () => {
    offEvent();
    offHarness();
    window.removeEventListener('focus', onFocus);
  };
}
