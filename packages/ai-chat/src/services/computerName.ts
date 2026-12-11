/**
 * 电脑名：侧栏底部的用户入口显示它，代替原来写死的「本地」。
 *
 * - 来源是内核 `mobileCp.state.hostname`：macOS 上是系统「电脑名称」（设置 › 通用 › 关于 › 名称），
 *   其它平台是 hostname；界面不为了这行字再要一个过程；
 * - 只取一次：电脑名运行中不会变，菜单反复打开不该每次问内核（模块级缓存 + 并发共用同一个请求）；
 * - 取不到（旧内核没有这个字段、内核还没起来、测试里的替身没有 mobileCp）时是空串：
 *   调用方回退到原来的文案，不报错、也不反复重试。
 */
import { mobileCpClient } from './mobileCpClient';

/** null = 还没问过内核；空串 = 问过了但没有 */
let cached: string | null = null;
let pending: Promise<string> | null = null;
const subs = new Set<() => void>();

/**
 * macOS / 网卡可能给出的主机名带局域网后缀（`MacBook-cookie.local`）：
 * 显示时去掉 `.local` / `.localdomain`（Windows 的电脑名原样保留）。
 * 注：macOS 上的 -2 / -3 / -4 这类后缀是 Bonjour 撞名加上去的，内核那边已经优先给系统「电脑名称」，
 * 这里只管后缀，不再猜别的。
 */
export function cleanComputerName(raw: string | undefined | null): string {
  const name = (raw ?? '').trim();
  if (!name) return '';
  const trimmed = name.replace(/\.(local|localdomain)$/i, '');
  return trimmed || name;
}

/** 已经取到的电脑名（空串 = 还没取到，或者这台机器没有） */
export function getComputerName(): string {
  return cached ?? '';
}

/** 取到之后通知一次（组件订阅用） */
export function subscribeComputerName(fn: () => void): () => void {
  subs.add(fn);
  return () => void subs.delete(fn);
}

/** 取一次电脑名；并发调用共用同一个请求，失败也记成「没有」，不反复重试 */
export function loadComputerName(): Promise<string> {
  if (cached !== null) return Promise.resolve(cached);
  if (pending) return pending;
  pending = (async () => {
    let name = '';
    try {
      const state = await mobileCpClient.state();
      name = cleanComputerName(state?.hostname);
    } catch {
      // 旧内核 / 内核没起来 / 测试替身：这一行字回退到原来的文案就够了（name 保持空串）
    }
    cached = name;
    pending = null;
    for (const fn of subs) fn();
    return name;
  })();
  return pending;
}

/** 只给测试用：清掉缓存，让下一次重新问内核 */
export function resetComputerNameCache(): void {
  cached = null;
  pending = null;
}
