/**
 * 代码块语法高亮（rehype 插件）：整个应用共用一个按需加载的 highlight.js 实例。
 *
 * highlight.js 的 common 入口在 Node 和浏览器打包环境都能正常解析。lowlight@3 的
 * ESM registry 入口包含无扩展名语言导入，Windows 下的 Vitest 原生 ESM 无法解析它，
 * 所以这里直接使用 common 实例，并把高亮 HTML 转成受限的 HAST 子树。
 */

export interface HastNode {
  type: string;
  value?: string;
  tagName?: string;
  properties?: { className?: unknown };
  children?: HastNode[];
}

type Highlighter = {
  highlight: (
    value: string,
    options: { language: string; ignoreIllegals?: boolean },
  ) => { value: string };
  getLanguage: (name: string) => unknown;
};

let highlighter: Highlighter | null = null;
let loading: Promise<void> | null = null;
const listeners = new Set<() => void>();

/** 高亮器是否已加载完成 */
export function isHighlighterReady(): boolean {
  return highlighter !== null;
}

/** 订阅「高亮器加载完成」（useSyncExternalStore 用）；返回取消订阅函数 */
export function subscribeHighlighter(fn: () => void): () => void {
  listeners.add(fn);
  return () => void listeners.delete(fn);
}

/** 触发加载（幂等）；失败时静默退回纯文本，下次出现代码块再重试 */
export function loadHighlighter(): Promise<void> {
  if (highlighter) return Promise.resolve();
  loading ??= import('highlight.js/lib/common')
    .then((module) => {
      highlighter = (module.default ?? module) as Highlighter;
      listeners.forEach((fn) => fn());
    })
    .catch(() => undefined)
    .finally(() => {
      loading = null;
    });
  return loading;
}

/** 取 `language-xxx` / `lang-xxx`；显式 `no-highlight` 返回 false；没写语言返回 undefined */
function languageOf(node: HastNode): string | false | undefined {
  const list = node.properties?.className;
  if (!Array.isArray(list)) return undefined;
  let name: string | undefined;
  for (const raw of list) {
    const value = String(raw);
    if (value === 'no-highlight' || value === 'nohighlight') return false;
    if (!name && value.startsWith('lang-')) name = value.slice(5);
    if (!name && value.startsWith('language-')) name = value.slice(9);
  }
  return name;
}

function textOf(node: HastNode): string {
  if (node.type === 'text') return node.value ?? '';
  return node.children ? node.children.map(textOf).join('') : '';
}

/** 高亮器已加载且认识这个语言（含 highlight.js 自带别名） */
export function canHighlight(language: string): boolean {
  return !!highlighter && !!language && !!highlighter.getLanguage(language);
}

/** 将 highlight.js 的安全输出转换为只包含文本和 hljs span 的 HAST 子树。 */
function parseHighlightedHtml(html: string): HastNode[] {
  const root: HastNode = { type: 'root', children: [] };
  const stack: HastNode[] = [root];
  const appendText = (value: string) => {
    if (!value) return;
    stack[stack.length - 1]!.children!.push({ type: 'text', value });
  };
  const decode = (value: string): string =>
    value.replace(
      /&(nbsp|amp|lt|gt|quot|#39|#x27|#(\d+)|#x([\da-f]+));/gi,
      (full, name, dec, hex) => {
        const lower = String(name).toLowerCase();
        if (lower === 'nbsp') return '\u00a0';
        if (lower === 'amp') return '&';
        if (lower === 'lt') return '<';
        if (lower === 'gt') return '>';
        if (lower === 'quot') return '"';
        if (lower === '#39' || lower === '#x27') return "'";
        const cp = dec !== undefined ? Number(dec) : parseInt(hex, 16);
        if (!Number.isFinite(cp) || cp < 0 || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff)) {
          return full;
        }
        return String.fromCodePoint(cp);
      },
    );
  const pushed: boolean[] = [];
  const token = /<!--[\s\S]*?-->|<span\b([^>]*)>|<\/span>|([^<]+)/gi;
  let match: RegExpExecArray | null;
  while ((match = token.exec(html))) {
    if (match[0].startsWith('<!--')) continue;
    if (match[0].toLowerCase() === '</span>') {
      if (pushed.pop() && stack.length > 1) stack.pop();
      continue;
    }
    if (match[1] !== undefined) {
      const classMatch = /\bclass\s*=\s*["']([^"']*)["']/i.exec(match[1]);
      const className = classMatch?.[1] ?? '';
      if (/\b(?:hljs|language)-[\w-]+\b/.test(className)) {
        const node: HastNode = {
          type: 'element',
          tagName: 'span',
          properties: { className: className.split(/\s+/).filter(Boolean) },
          children: [],
        };
        stack[stack.length - 1]!.children!.push(node);
        stack.push(node);
        pushed.push(true);
      } else {
        pushed.push(false);
      }
      continue;
    }
    appendText(decode(match[2] ?? ''));
  }
  return root.children ?? [];
}

const HL_CACHE_MAX = 200;
const hlHtmlCache = new Map<string, string>();

/** 直接返回 highlight.js 的高亮 HTML（带 LRU 缓存），供 CodeBlock 跳过 HAST→React→HTML 往返。 */
export function highlightCodeHtml(language: string, text: string): string | undefined {
  if (!highlighter || !language || !highlighter.getLanguage(language)) return undefined;
  if (text.length > 100_000) return undefined;
  const key = `${language}\u0000${text}`;
  const hit = hlHtmlCache.get(key);
  if (hit !== undefined) {
    hlHtmlCache.delete(key);
    hlHtmlCache.set(key, hit);
    return hit;
  }
  const html = highlighter.highlight(text, { language, ignoreIllegals: true }).value;
  hlHtmlCache.set(key, html);
  if (hlHtmlCache.size > HL_CACHE_MAX) {
    const oldest = hlHtmlCache.keys().next().value;
    if (oldest !== undefined) hlHtmlCache.delete(oldest);
  }
  return html;
}

/** 按语言高亮一段纯文本（diff 等非 Markdown 场景用）。 */
export function highlightCode(language: string, text: string): HastNode[] | undefined {
  if (!highlighter || !language || !highlighter.getLanguage(language)) return;
  if (text.length > 100_000) return;
  const result = highlighter.highlight(text, { language, ignoreIllegals: true });
  return parseHighlightedHtml(result.value);
}

function highlightPre(pre: HastNode): void {
  const code = pre.children?.find((child) => child.type === 'element' && child.tagName === 'code');
  if (!code) return;
  const language = languageOf(code);
  if (!language || !canHighlight(language)) return;
  const className = Array.isArray(code.properties?.className)
    ? (code.properties!.className as unknown[])
    : [];
  if (!className.includes('hljs')) className.unshift('hljs');
  code.properties = { ...code.properties, className };
  const result = highlightCode(language, textOf(code));
  if (result && result.length > 0) code.children = result;
}

function walk(node: HastNode): void {
  if (node.type === 'element' && node.tagName === 'pre') {
    highlightPre(node);
    return;
  }
  node.children?.forEach(walk);
}

/** rehype 插件：只对带语言标记的围栏代码块高亮（不做语言猜测）。 */
export function rehypeHighlightShared() {
  return (tree: HastNode): void => {
    if (highlighter) walk(tree);
  };
}
