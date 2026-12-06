import { CARD_SHARE_HEIGHT, CARD_SHARE_WIDTH } from '../types';

import { safeAvatarHref, sizedAvatarUrl } from './render';

const MAX_AVATAR_CACHE = 12;
const avatarDataCache = new Map<string, string>();

function setCachedAvatar(key: string, value: string): void {
  if (avatarDataCache.has(key)) {
    avatarDataCache.delete(key);
  } else if (avatarDataCache.size >= MAX_AVATAR_CACHE) {
    const oldest = avatarDataCache.keys().next().value;
    if (oldest !== undefined) avatarDataCache.delete(oldest);
  }
  avatarDataCache.set(key, value);
}

/**
 * 导出或复制时按需把当前这一张卡的头像转成压缩后的 PNG DataURL（带小容量缓存）。
 * 通过 <img crossOrigin="anonymous"> 走浏览器 img-src，不额外触发桌面端 connect-src 限制；
 * 任何网络/跨域/解码失败均返回 null，由卡面自然回退到首字母标记。
 */
export async function loadAvatarDataUrl(
  avatarUrl: string | null | undefined,
  size = 292,
): Promise<string | null> {
  if (!avatarUrl) return null;
  if (avatarUrl.startsWith('data:')) {
    return safeAvatarHref(avatarUrl);
  }
  const targetUrl = sizedAvatarUrl(avatarUrl, size);
  if (!targetUrl) return null;
  const cached = avatarDataCache.get(targetUrl);
  if (cached) {
    setCachedAvatar(targetUrl, cached);
    return cached;
  }
  if (typeof Image === 'undefined' || typeof document === 'undefined') return null;

  const clamped = Math.max(16, Math.min(512, Math.round(size)));
  const image = new Image();
  image.crossOrigin = 'anonymous';
  image.decoding = 'async';

  try {
    await new Promise<void>((resolve, reject) => {
      image.onload = () => resolve();
      image.onerror = () => reject(new Error('Avatar load failed'));
      image.src = targetUrl;
    });
  } catch {
    return null;
  }

  const canvas = document.createElement('canvas');
  canvas.width = clamped;
  canvas.height = clamped;
  try {
    const context = canvas.getContext('2d');
    if (!context) return null;
    const nw = image.naturalWidth || clamped;
    const nh = image.naturalHeight || clamped;
    const side = Math.min(nw, nh);
    const sx = Math.max(0, (nw - side) / 2);
    const sy = Math.max(0, (nh - side) / 2);
    context.drawImage(image, sx, sy, side, side, 0, 0, clamped, clamped);
    const dataUrl = canvas.toDataURL('image/png');
    const safe = safeAvatarHref(dataUrl);
    if (safe) setCachedAvatar(targetUrl, safe);
    return safe;
  } catch {
    return null;
  } finally {
    canvas.width = 0;
    canvas.height = 0;
  }
}

/**
 * 把卡面 SVG 画成分享用 PNG。仅在下载或复制瞬间调用，并在完成后释放离屏 canvas。
 */
export async function rasterizeSvgToPng(
  svg: string,
  width = CARD_SHARE_WIDTH,
  height = CARD_SHARE_HEIGHT,
): Promise<Blob> {
  const blob = new Blob([svg], { type: 'image/svg+xml;charset=utf-8' });
  const url = URL.createObjectURL(blob);
  const canvas = document.createElement('canvas');
  try {
    const image = new Image();
    image.decoding = 'sync';
    await new Promise<void>((resolve, reject) => {
      image.onload = () => resolve();
      image.onerror = () => reject(new Error('Could not draw the card.'));
      image.src = url;
    });
    canvas.width = width;
    canvas.height = height;
    const context = canvas.getContext('2d');
    if (!context) throw new Error('Could not draw the card.');
    context.drawImage(image, 0, 0, width, height);
    const png = await new Promise<Blob | null>((resolve) => {
      canvas.toBlob((result) => resolve(result), 'image/png');
    });
    if (!png) throw new Error('Could not draw the card.');
    return png;
  } finally {
    canvas.width = 0;
    canvas.height = 0;
    URL.revokeObjectURL(url);
  }
}

/**
 * 在用户点击手势的同步调用栈内立即发起剪贴板写入（兼容 Safari / WKWebView 对异步剪贴板的手势要求）：
 * 优先直接向 ClipboardItem 传入 PNG Promise；仅当宿主同步抛 TypeError 不支持 Promise 值时才回退为等待 Blob 后写入。
 */
export async function copyPngToClipboard(renderPng: () => Promise<Blob>): Promise<void> {
  const clipboard = typeof navigator !== 'undefined' ? navigator.clipboard : undefined;
  if (!clipboard || typeof clipboard.write !== 'function' || typeof ClipboardItem !== 'function') {
    throw new Error('Clipboard image write is unavailable.');
  }
  const pngPromise = Promise.resolve().then(renderPng);
  // 防止宿主忽略或回退路径抛错前触发 UnhandledRejection
  pngPromise.catch(() => undefined);

  let item: ClipboardItem;
  try {
    item = new ClipboardItem({ 'image/png': pngPromise });
  } catch (err) {
    if (err instanceof TypeError) {
      const blob = await pngPromise;
      await clipboard.write([new ClipboardItem({ 'image/png': blob })]);
      return;
    }
    throw err;
  }
  await clipboard.write([item]);
}

/** 触发浏览器文件下载，延迟回收 ObjectURL 以兼容 macOS WKWebView。 */
export function triggerBlobDownload(blob: Blob, name: string): void {
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = name;
  link.style.display = 'none';
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
