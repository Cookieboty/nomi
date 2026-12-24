import { parseReferenceDraft } from '../components/MessageInput/useReferenceDraft';

export interface StudioQuoteItemRef {
  id: string;
  title?: string;
}

export interface ParsedStudioQuoteRef {
  docId: string;
  docTitle?: string;
  items: StudioQuoteItemRef[];
  commentCount: number;
}

const SAFE_ID_RE = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,79}$/;
const DOC_LINE_RE = /^doc:\s*studio:\/\/doc\/([a-zA-Z0-9][a-zA-Z0-9._-]{0,79})(?:\s*\([^)]*\))?$/;
const ITEMS_LINE_RE = /^items\s*\(\d+\):\s*(.+)$/;
const ITEM_IDS_LINE_RE = /^itemIds:\s*(.+)$/;
const ITEM_ENTRY_ID_RE = /\(([a-zA-Z0-9][a-zA-Z0-9._-]{0,79})\)(?:,\s*|$)/g;
const GROUP_VARIANT_SUFFIX_RE = /\s*\[[^\]]*\]\s*$/;

function parseItemsSummary(raw: string): StudioQuoteItemRef[] {
  const out: StudioQuoteItemRef[] = [];
  const seen = new Set<string>();
  let lastIndex = 0;
  ITEM_ENTRY_ID_RE.lastIndex = 0;
  let match: RegExpExecArray | null;
  while ((match = ITEM_ENTRY_ID_RE.exec(raw)) !== null) {
    const id = match[1]!;
    const before = raw.slice(lastIndex, match.index);
    lastIndex = ITEM_ENTRY_ID_RE.lastIndex;
    if (!SAFE_ID_RE.test(id) || seen.has(id)) continue;
    seen.add(id);
    const cleaned = before
      .replace(/^[\s,]+/, '')
      .trim()
      .replace(GROUP_VARIANT_SUFFIX_RE, '')
      .trim();
    out.push(cleaned && cleaned !== id ? { id, title: cleaned } : { id });
  }
  return out;
}

function parseItemIdsLine(raw: string): StudioQuoteItemRef[] {
  const out: StudioQuoteItemRef[] = [];
  const seen = new Set<string>();
  for (const part of raw.split(',')) {
    const id = part.trim();
    if (!SAFE_ID_RE.test(id) || seen.has(id)) continue;
    seen.add(id);
    out.push({ id });
  }
  return out;
}

function extractDocTitle(source?: string): string | undefined {
  const trimmed = source?.trim() ?? '';
  if (!trimmed) return undefined;
  const sepIdx = trimmed.indexOf(' · ');
  const candidate = sepIdx >= 0 ? trimmed.slice(sepIdx + 3).trim() : trimmed;
  return candidate || undefined;
}

/**
 * 解析由画板 / 产物面板写入对话引用块的 Studio 文档引用（`studio://doc/<docId>`）。
 * 非 Studio 引用或 docId 非法时返回 null。
 */
export function parseStudioQuoteRef(quote: {
  text: string;
  source?: string;
}): ParsedStudioQuoteRef | null {
  if (!quote?.text || !quote.text.includes('studio://doc/')) return null;
  const lines = quote.text.split(/\r?\n/);
  let docId = '';
  let items: StudioQuoteItemRef[] = [];
  let inComments = false;
  let commentCount = 0;

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line) continue;
    if (!docId) {
      const docMatch = DOC_LINE_RE.exec(line);
      if (docMatch) {
        docId = docMatch[1]!;
        continue;
      }
    }
    if (/^comments:\s*$/.test(line)) {
      inComments = true;
      continue;
    }
    if (inComments) {
      if (line.startsWith('- ')) {
        commentCount += 1;
        continue;
      }
      inComments = false;
    }
    if (items.length === 0) {
      const itemsMatch = ITEMS_LINE_RE.exec(line);
      if (itemsMatch) {
        items = parseItemsSummary(itemsMatch[1]!);
        continue;
      }
      const idsMatch = ITEM_IDS_LINE_RE.exec(line);
      if (idsMatch) {
        items = parseItemIdsLine(idsMatch[1]!);
        continue;
      }
    }
  }

  if (!docId || !SAFE_ID_RE.test(docId)) return null;
  const docTitle = extractDocTitle(quote.source);
  return {
    docId,
    ...(docTitle ? { docTitle } : {}),
    items,
    commentCount,
  };
}

/** 为 Studio 引用生成简洁可读的展示标签 */
export function formatStudioQuoteLabel(ref: ParsedStudioQuoteRef): string {
  if (ref.items.length === 1 && ref.items[0]?.title) {
    return ref.items[0].title;
  }
  if (ref.items.length > 1) {
    return ref.docTitle || ref.items[0]?.title || ref.docId;
  }
  return ref.docTitle || ref.docId;
}

/** 从用户消息 Markdown 中提取所有 Studio 引用块（自动跳过 fenced code block） */
export function extractStudioQuoteRefs(text: string): ParsedStudioQuoteRef[] {
  if (!text || !text.includes('studio://doc/')) return [];
  const stream = parseReferenceDraft(text);
  const out: ParsedStudioQuoteRef[] = [];
  for (const ref of stream.references) {
    if (!ref.quote) continue;
    const parsed = parseStudioQuoteRef(ref.quote);
    if (parsed) out.push(parsed);
  }
  return out;
}
