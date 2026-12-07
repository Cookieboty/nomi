import type { PreviewEntry } from '../components/ResourcePreview/ResourcePreview';
import { formatAtPathInsert } from '../slash/atPathComplete';

import { basename, resourceTarget, resolveDocumentPath } from './resourceLinks';
import { workspaceKey } from './workspacePath';

export const FILE_PATH_DRAG_MIME = 'application/x-nomi-file-path';
export const CHAT_DROP_FILE_PATH_EVENT = 'nomi:chat-drop-file-path';

export interface FilePathDragPayload {
  path: string;
  kind: 'file' | 'dir';
}

/**
 * 拖到系统磁盘时的预取缓存：path → 真实字节组成的 File。
 *
 * 必须在 dragstart 之前就拿到字节：dragstart 是同步的，没法在那里 await 一次 IPC。
 * 所以在文件行 pointerdown 时就开始预取（手指离开到真正拖动一般有几十毫秒以上的余量），
 * dragstart 时同步取出。
 */
const dragFileCache = new Map<
  string,
  { task: Promise<DragSource | null>; value: DragSource | null; settled: boolean }
>();

/** 拖到系统磁盘需要的东西：一条 WebKit 能 fetch 的地址 + 文件名 / MIME */
export interface DragSource {
  url: string;
  name: string;
  mime: string;
}

/**
 * 宿主是否支持原生文件拖出（process 级能力）：
 * null = 尚未探测（首次按指针或拖出时由内核下发）；false = 不支持，dragstart 必须同步走网页拖拽。
 */
let knownNativeDrag: boolean | null = null;

export function isNativeFileDragSupported(): boolean | null {
  return knownNativeDrag;
}

export function setNativeFileDragSupported(supported: boolean | null): void {
  knownNativeDrag = supported;
}

/**
 * 预取一个文件的拖拽源（不读内容，只拿一条能力地址）。
 *
 * 为什么走地址而不是字节：WebKit 只支持 `DownloadURL` 这一条「拖出真文件」的通道，
 * 格式是 `mime:filename:url`，拖放落下时由 WebKit 自己去 fetch 这条地址。
 * 好处：大文件不经过 IPC、没有 16MB 上限，拿到的也是源文件本身。
 */
export function prefetchDragFile(
  read: (path: string) => Promise<{
    ok?: boolean;
    name?: string;
    mime?: string;
    url?: string;
    nativeDrag?: boolean;
  } | null>,
  path: string,
): Promise<DragSource | null> {
  const hit = dragFileCache.get(path);
  if (hit) return hit.task;
  const entry: { task: Promise<DragSource | null>; value: DragSource | null; settled: boolean } = {
    task: Promise.resolve(null),
    value: null,
    settled: false,
  };
  entry.task = (async () => {
    try {
      const res = await read(path);
      if (typeof res?.nativeDrag === 'boolean') {
        setNativeFileDragSupported(res.nativeDrag);
      }
      if (!res?.ok || !res.url) return null;
      // DownloadURL 要绝对地址：能力 URL 是同源相对路径，拼一下
      const abs = new URL(res.url, window.location.href).href;
      return {
        url: abs,
        name: res.name || basename(path),
        mime: res.mime || 'application/octet-stream',
      };
    } catch {
      return null;
    }
  })().then((value) => {
    entry.value = value;
    entry.settled = true;
    return value;
  });
  dragFileCache.set(path, entry);
  return entry.task;
}

/**
 * dragstart 取值：dragstart 是同步事件，只能拿已经预取完的结果。
 * 还在路上的返回 null（这次拖拽退回「只给路径」），下次按下会重新发。
 */
export function takeDragFile(path: string): DragSource | null {
  const entry = dragFileCache.get(path);
  return entry && entry.settled ? entry.value : null;
}

/**
 * 这个绝对路径是否在当前工作区（含子目录）里。
 * 用于判断一次外部文件投放是「从本应用拖回来的》还是「从访达拖进来的」：
 * 前者转成引用胶囊（与「添加到当前对话」一致），后者当普通附件。
 */
export function isInsideWorkspace(absPath: string, cwd?: string | null): boolean {
  const root = resolveDragPath(cwd ?? '', null);
  if (!root) return false;
  const key = workspaceKey(root);
  const target = workspaceKey(normalizeFsPath(absPath));
  if (!target) return false;
  if (target === key) return true;
  const prefix = key === '/' ? '/' : `${key}/`;
  return target.startsWith(prefix);
}

/** 拖拽结束 / 取消：把缓存清掉，下次按下重新读（文件可能已被改过） */
export function clearDragFileCache(path?: string): void {
  if (path) dragFileCache.delete(path);
  else dragFileCache.clear();
}

/**
 * 本机路径 → file:// URL（供 text/uri-list）。
 *
 * 为什么要带这一项：把它拖到系统位置（访达 / 桌面 / 邮件）时，WebKit 会按
 * text/uri-list 往系统粘贴板写 `public.url` 项；file: 协议的那几项就是文件 URL，
 * 访达接受这种拖入并**复制**一份（配合 effectAllowed='copy'）。
 * 只靠 text/plain 时系统只会拿到一段路径文本，不是文件。
 *
 * 逐段 encodeURIComponent：空格、中文、`#`、`?` 都必须转义，否则 URL 会被截断。
 */
export function toFileUrl(path: string): string {
  const norm = path.replace(/\\/g, '/');
  // Windows 盘符路径 → file:///C:/...
  if (/^[A-Za-z]:\//.test(norm)) {
    return `file:///${norm
      .split('/')
      .map((seg, i) => (i === 0 ? seg : encodeURIComponent(seg)))
      .join('/')}`;
  }
  const body = norm
    .split('/')
    .map((seg) => encodeURIComponent(seg))
    .join('/');
  // norm 以 / 开头，body 自然也以 / 开头：file:// + /Users/... = file:///Users/...
  return `file://${body}`;
}

let activeDrag: FilePathDragPayload | null = null;
let dragEndListener: (() => void) | null = null;

export function isAbsoluteFsPath(p: string): boolean {
  return /^(?:\/|~[\\/]|[A-Za-z]:[\\/])/.test(p);
}

function normalizeFsPath(p: string): string {
  const norm = p.replace(/\\/g, '/');
  if (norm === '/' || /^[A-Za-z]:\/$/.test(norm)) return norm;
  return norm.replace(/\/+$/, '');
}

export function resolveDragPath(rawPath: string, baseCwd?: string | null): string | null {
  const trimmed = rawPath.trim();
  if (!trimmed) return null;
  if (/^(?:https?:|chat-asset:|data:|blob:)/i.test(trimmed)) return null;

  let path = trimmed;
  if (/^file:\/\//i.test(trimmed)) {
    const target = resourceTarget(trimmed);
    if (!target?.path) return null;
    path = target.path;
  }

  if (!isAbsoluteFsPath(path)) {
    if (!baseCwd || !baseCwd.trim()) return null;
    path = resolveDocumentPath(baseCwd, path);
  }

  const normalized = normalizeFsPath(path);
  return normalized || null;
}

export function previewEntryFilePath(
  entry: PreviewEntry | undefined,
  resolvedPath?: string,
): string | null {
  if (!entry) return null;
  if (entry.diff) {
    return resolveDragPath(entry.diff.path, entry.diff.cwd ?? entry.scope.cwd);
  }
  if (resolvedPath) {
    const fromResolved = resolveDragPath(resolvedPath, entry.scope.cwd);
    if (fromResolved) return fromResolved;
  }
  const target = resourceTarget(entry.href);
  if (!target || target.web || !target.path) return null;
  return resolveDragPath(target.path, entry.scope.cwd);
}

function detachDragEndListener(): void {
  if (dragEndListener && typeof window !== 'undefined') {
    window.removeEventListener('dragend', dragEndListener);
  }
  dragEndListener = null;
}

export function clearFilePathDrag(): void {
  activeDrag = null;
  detachDragEndListener();
}

export function startFilePathDrag(
  dt: DataTransfer | null | undefined,
  payload: FilePathDragPayload,
  opts?: {
    effectAllowed?: DataTransfer['effectAllowed'];
    preserveEffectAllowed?: boolean;
    /** 拖到系统磁盘的源（能力地址 + 文件名 / MIME）；没有就退回路径方案 */
    file?: DragSource | null;
  },
): boolean {
  const path = normalizeFsPath(payload.path.trim());
  if (!path) return false;
  const normalized: FilePathDragPayload = {
    path,
    kind: payload.kind === 'dir' ? 'dir' : 'file',
  };

  if (dt) {
    try {
      dt.setData(FILE_PATH_DRAG_MIME, JSON.stringify(normalized));
    } catch {
      /* ignore DataTransfer errors in constrained webviews */
    }
    try {
      dt.setData('text/plain', normalized.path);
    } catch {
      /* ignore DataTransfer errors in constrained webviews */
    }
    /*
     * 拖到系统磁盘：WebKit 只认 `DownloadURL` 这一条「拖出真文件」的通道。
     *
     * 格式固定为 `mime:filename:url`；落下时 WebKit 自己去 fetch 这条地址，
     * 写出去的就是源文件本身（不用把字节搬过 IPC）。
     *
     * 为什么不能用别的：
     *   · 只给 text/uri-list（file://）→ WebKit 交出去的是没有字节的文件承诺，
     *     拖到访达是 0 字节空文件（沙箱读不到那个路径）；
     *   · 只给 text/plain → 系统当成文本剪贴，文件名变成那段绝对路径（用户看到的那个空文件）；
     *   · dt.items.add(File) 在本宿主里不生效（不报错但什么都没写）。
     *
     * 有 DownloadURL 时**不写 uri-list**：两条同时在，系统可能优先认 URL，又变回 0 字节。
     */
    if (opts?.file) {
      try {
        dt.setData('DownloadURL', `${opts.file.mime}:${opts.file.name}:${opts.file.url}`);
      } catch {
        /* ignore DataTransfer errors in constrained webviews */
      }
    } else {
      try {
        dt.setData('text/uri-list', toFileUrl(normalized.path));
      } catch {
        /* ignore DataTransfer errors in constrained webviews */
      }
    }
    if (!opts?.preserveEffectAllowed) {
      try {
        // 'copy'：拖到访达是复制一份，不会把工作区里的文件搬走
        dt.effectAllowed = opts?.effectAllowed ?? 'copy';
      } catch {
        /* ignore readonly effectAllowed */
      }
    }
  }

  detachDragEndListener();
  activeDrag = normalized;
  if (typeof window !== 'undefined') {
    dragEndListener = () => clearFilePathDrag();
    window.addEventListener('dragend', dragEndListener, { once: true });
  }
  return true;
}

function dataTransferTypes(dt: DataTransfer | null | undefined): string[] {
  if (!dt?.types) return [];
  return Array.from(dt.types);
}

export function hasFilePathDrag(dt: DataTransfer | null | undefined): boolean {
  if (!dt) return false;
  const types = dataTransferTypes(dt);
  if (types.includes(FILE_PATH_DRAG_MIME)) return true;
  if (activeDrag !== null && !types.includes('Files')) return true;
  return false;
}

function parseDragPayload(raw: string): FilePathDragPayload | null {
  if (!raw) return null;
  try {
    const parsed = JSON.parse(raw) as unknown;
    if (!parsed || typeof parsed !== 'object') return null;
    const rec = parsed as Record<string, unknown>;
    if (typeof rec.path !== 'string') return null;
    const path = normalizeFsPath(rec.path.trim());
    if (!path) return null;
    const kind = rec.kind === 'dir' ? 'dir' : rec.kind === 'file' ? 'file' : null;
    if (!kind) return null;
    return { path, kind };
  } catch {
    return null;
  }
}

export function readFilePathDrag(dt: DataTransfer | null | undefined): FilePathDragPayload | null {
  if (!dt) return null;
  const types = dataTransferTypes(dt);
  try {
    const raw = dt.getData(FILE_PATH_DRAG_MIME);
    const parsed = parseDragPayload(raw);
    if (parsed) return parsed;
  } catch {
    /* fallback to in-memory activeDrag */
  }
  if (activeDrag !== null && !types.includes('Files')) return activeDrag;
  return null;
}

export function formatDroppedFilePath(payload: FilePathDragPayload, cwd?: string | null): string {
  const normPath = normalizeFsPath(payload.path.trim());
  if (!normPath) return '';

  if (cwd && cwd.trim()) {
    const normCwd = normalizeFsPath(cwd.trim());
    const pathKey = workspaceKey(normPath);
    const cwdKey = workspaceKey(normCwd);
    const prefix = cwdKey === '/' ? '/' : `${cwdKey}/`;
    if (pathKey.startsWith(prefix) && pathKey.length > prefix.length) {
      const rel = normPath.slice(normCwd === '/' ? 1 : normCwd.length + 1);
      if (rel) {
        return formatAtPathInsert({ path: rel, kind: payload.kind, label: basename(rel) });
      }
    }
  }

  return formatAtPathInsert({
    path: normPath,
    kind: payload.kind,
    label: basename(normPath),
  });
}

export function insertPathToken(
  text: string,
  token: string,
  selectionStart: number,
  selectionEnd: number,
): { text: string; caret: number } {
  const len = text.length;
  const rawStart = Math.max(0, Math.min(selectionStart, len));
  const rawEnd = Math.max(0, Math.min(selectionEnd, len));
  const start = Math.min(rawStart, rawEnd);
  const end = Math.max(rawStart, rawEnd);

  const before = text.slice(0, start);
  const after = text.slice(end);
  const leading = before.length > 0 && !/[\s([{'"`]$/.test(before) ? ' ' : '';
  const trailing = after.length === 0 || !/^\s/.test(after) ? ' ' : '';
  const inserted = `${leading}${token}${trailing}`;

  return {
    text: before + inserted + after,
    caret: start + inserted.length,
  };
}

export function dispatchChatDropFilePath(payload: FilePathDragPayload): void {
  if (typeof window === 'undefined') return;
  window.dispatchEvent(
    new CustomEvent<FilePathDragPayload>(CHAT_DROP_FILE_PATH_EVENT, { detail: payload }),
  );
}
