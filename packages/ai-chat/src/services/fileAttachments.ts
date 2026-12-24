/**
 * 拖入 / 粘贴的非图片文件附件：所有文件先保存不可变原件；小文本同时内联，其余通过会话附件工具重读。
 * 附件按 <attached-file> 块拼在消息正文末尾，随正文走完所有通道（Nomi / agents / 持久化），
 * 显示时再从正文里拆出来画成卡片，所以不需要在消息结构里另加字段。
 * 路径经 `services/api` 的 hostPathForFile（宿主从原生拖放事件 / 剪贴板里拿）取；浏览器预览里拿不到路径。
 */
import { hasTransport, hostPathForFile, type HostDroppedFile } from './api';
import { bytesBase64, stripImageAttachmentNote } from './conversationAttachments';

export interface FileAttachment {
  id: string;
  name: string;
  /** 发送前为源路径，保存后为 attachment:<id>，不以历史路径授权文件访问 */
  path: string;
  size: number;
  /** 文本内容；二进制或太大的文件没有 */
  text?: string;
  /** Original bytes, kept only in the unsent composer draft. */
  data?: string;
}

export const MAX_FILE_ATTACHMENTS = 10;
/** 超过这个大小不内联；原件仍完整保存，按附件 ID 重读 */
export const MAX_TEXT_BYTES = 200 * 1024;

/**
 * 粘贴多长的文字就改成「黏贴文件」而不是直接落到输入框。
 *
 * 为什么要有这道：一大段日志 / 代码塞进 textarea 会把输入框撑成整屏、草稿同步也跟着变卡，
 * 而且这种内容本来就不是「话」，而是一份材料。
 * 超过行数或字符数任一项就当材料：先生成一个附件（名字叫「黏贴文本-….txt」），
 * 发出去时走 <attached-file> 通道，模型照样能读到全文。
 * 阈值保守一点（1500 字 / 25 行），普通错误信息、两行命令不会触发。
 */
export const PASTE_AS_FILE_MIN_CHARS = 1500;
export const PASTE_AS_FILE_MIN_LINES = 25;

/** 该不该把这段粘贴变成粘帖文件 */
export function shouldPasteAsFile(text: string): boolean {
  if (text.length >= PASTE_AS_FILE_MIN_CHARS) return true;
  // 末尾那个换行不算一行，否则从编辑器复制整段常会多算一行
  const lines = text.replace(/\n+$/, '').split('\n').length;
  return lines >= PASTE_AS_FILE_MIN_LINES;
}

const TAG = 'attached-file';

const newId = () => `f_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 8)}`;

/** 非本地文件（如网页拖来的内容）没有路径 */
const pathOf = (f: File): Promise<string> => hostPathForFile(f);

/** 能按 UTF-8 解码且不含 NUL 的才算文本 */
async function readText(f: File): Promise<string | undefined> {
  if (f.size > MAX_TEXT_BYTES) return undefined;
  try {
    const buf = await f.arrayBuffer();
    const text = new TextDecoder('utf-8', { fatal: true }).decode(buf);
    return text.includes('\0') ? undefined : text;
  } catch {
    return undefined;
  }
}

/** 有宿主连接时可直接保存原件，剪贴板里的二进制文件不一定带本机路径。 */
export async function fileAttachmentFrom(f: File): Promise<FileAttachment | null> {
  if (f.size > 50 * 1024 * 1024) return null;
  const [path, text, buf] = await Promise.all([pathOf(f), readText(f), f.arrayBuffer()]);
  if (!path && text === undefined && !hasTransport()) return null;
  return {
    id: newId(),
    name: f.name,
    path,
    size: f.size,
    data: bytesBase64(new Uint8Array(buf)),
    ...(text !== undefined && { text }),
  };
}

/** 「黏贴文本-20261207-153012.txt」：名字带时间，一份一份不重名 */
function pasteFileName(at: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `黏贴文本-${at.getFullYear()}${p(at.getMonth() + 1)}${p(at.getDate())}-${p(
    at.getHours(),
  )}${p(at.getMinutes())}${p(at.getSeconds())}.txt`;
}

/**
 * 长文本粘贴 → 文件附件（用户说的「黏贴文件」）。
 *
 * 故意**不给 path**：这份内容只存在于这次消息里，磁盘上没有对应文件。
 * 不给 path 才能保证 `stripInlineTextForPathAttachments` 不会把正文抽掉
 * （CLI 后端只对「有路径」的附件省略内联内容，因为它们能自己去读文件）。
 */
export function pasteTextAttachment(text: string, at = new Date()): FileAttachment {
  return {
    id: newId(),
    name: pasteFileName(at),
    path: '',
    size: new TextEncoder().encode(text).length,
    text,
  };
}

/** 按扩展名判断宿主拖入的文件是不是图片（还没读内容，没有 MIME） */
export const isImagePath = (p: string) => /\.(png|jpe?g|gif|webp|bmp)$/i.test(p);

/** 读宿主拖入文件的一次性临时地址（同源）；读不到返回 null */
export async function fetchHostFile(f: HostDroppedFile): Promise<File | null> {
  if (!f.url) return null;
  try {
    const r = await fetch(f.url);
    if (!r.ok) return null;
    const blob = await r.blob();
    return new File([blob], f.name, { type: blob.type });
  } catch {
    return null;
  }
}

/**
 * 只有宿主路径的拖入文件（macOS / Linux 的 Go 版没有 File）→ 文件附件：路径直接用，
 * 小文件经临时地址读出文本（规则同 fileAttachmentFrom）
 */
export async function fileAttachmentFromHost(f: HostDroppedFile): Promise<FileAttachment> {
  const file = f.url && (f.size ?? 0) <= 50 * 1024 * 1024 ? await fetchHostFile(f) : null;
  const text = file && (f.size ?? file.size) <= MAX_TEXT_BYTES ? await readText(file) : undefined;
  return {
    id: newId(),
    name: f.name,
    path: f.path,
    size: f.size ?? file?.size ?? 0,
    ...(file ? { data: bytesBase64(new Uint8Array(await file.arrayBuffer())) } : {}),
    ...(text !== undefined && { text }),
  };
}

const escAttr = (s: string) =>
  s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;');
const unescAttr = (s: string) =>
  s
    .replace(/&lt;/g, '<')
    .replace(/&quot;/g, '"')
    .replace(/&amp;/g, '&');
const CLOSE = `</${TAG}>`;
const CLOSE_ESC = `<\\/${TAG}>`;

function serialize(f: FileAttachment): string {
  const attrs = `name="${escAttr(f.name)}"${f.path ? ` path="${escAttr(f.path)}"` : ''}`;
  if (f.text === undefined) return `<${TAG} ${attrs} />`;
  return `<${TAG} ${attrs}>\n${f.text.split(CLOSE).join(CLOSE_ESC)}\n${CLOSE}`;
}

/** 正文 + 附件块 → 发给模型的完整消息 */
export function joinFileAttachments(text: string, files: FileAttachment[]): string {
  if (!files.length) return text;
  const blocks = files.map(serialize).join('\n\n');
  return text ? `${text}\n\n${blocks}` : blocks;
}

const BLOCK = new RegExp(
  `<${TAG} name="([^"]*)"(?: path="([^"]*)")?\\s*(?:/>|>\\n?([\\s\\S]*?)\\n?${CLOSE})`,
  'g',
);

/**
 * 托管 CLI / ACP 运行时能自行读取工作区或本机文件：对已带有非空本机路径的
 * `<attached-file name="..." path="...">正文</attached-file>` 剥离内联全文，
 * 转为自闭合路径引用 `<attached-file name="..." path="..." />`，避免大图/大文件撑爆预算。
 * 无本机路径的附件及普通正文保持原样，且函数幂等。
 */
export function stripInlineTextForPathAttachments(full: string): string {
  if (!full.includes(`<${TAG} `)) return full;
  return full.replace(BLOCK, (match, name: string, path: string | undefined) => {
    if (!path || path.startsWith('attachment:')) return match;
    return `<${TAG} name="${name}" path="${path}" />`;
  });
}

/** 完整消息 → 正文 + 附件（显示 / 编辑重发用） */
export function splitFileAttachments(full: string): { text: string; files: FileAttachment[] } {
  if (!full.includes(`<${TAG} `)) return { text: full, files: [] };
  const files: FileAttachment[] = [];
  const text = full
    .replace(BLOCK, (_m, name: string, path: string | undefined, body: string | undefined) => {
      const content = body?.split(CLOSE_ESC).join(CLOSE);
      files.push({
        id: `f_${files.length}`,
        name: unescAttr(name),
        path: path ? unescAttr(path) : '',
        size: content?.length ?? 0,
        ...(content !== undefined && { text: content }),
      });
      return '';
    })
    .trim();
  return { text, files };
}

/**
 * 按 ↑ 找回上一条提问用：把已发出的消息正文拆回「原始正文 + 附件列表」。
 * 发出的消息里带着 `<attached-file>` 块与原图查阅说明（见 conversationAttachments），
 * 找回时不能把这些内部标记原样放进输入框；附件回到输入框自己的附件列表里随重发一起走，
 * 重发时原图说明按实际附件重新生成（换图后编号才对得上）。
 */
export function splitRecalledMessage(full: string): { text: string; files: FileAttachment[] } {
  const { text, files } = splitFileAttachments(stripImageAttachmentNote(full));
  // 找回的附件给新的 id：和在输入框里新加的附件不能撞 id
  return { text, files: files.map((f) => ({ ...f, id: newId() })) };
}
