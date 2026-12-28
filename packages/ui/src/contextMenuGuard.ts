const installed = new WeakMap<Document, () => void>();

const NON_TEXT_INPUT_TYPES = new Set([
  'button',
  'checkbox',
  'color',
  'file',
  'hidden',
  'image',
  'radio',
  'range',
  'reset',
  'submit',
]);

function isEditableTarget(el: Element): boolean {
  if (el.tagName === 'TEXTAREA') {
    return !(el as HTMLTextAreaElement).disabled;
  }
  if (el.tagName === 'INPUT') {
    const input = el as HTMLInputElement;
    if (input.disabled) return false;
    const type = (input.getAttribute('type') || 'text').trim().toLowerCase();
    return !NON_TEXT_INPUT_TYPES.has(type);
  }
  if ((el as HTMLElement).isContentEditable) return true;
  return !!el.closest('[contenteditable]:not([contenteditable="false"])');
}

function isEventOnSelection(event: MouseEvent, target: Element, win: Window): boolean {
  const sel = win.getSelection?.();
  if (!sel || sel.isCollapsed || !sel.toString().trim()) return false;
  if (sel.rangeCount <= 0) return false;

  const isKeyboard =
    (event as Partial<{ pointerType: string }>).pointerType === '' ||
    (event.button === 0 && event.clientX === 0 && event.clientY === 0);

  for (let i = 0; i < sel.rangeCount; i += 1) {
    const range = sel.getRangeAt(i);
    if (isKeyboard) {
      if (typeof range.intersectsNode === 'function') {
        try {
          if (range.intersectsNode(target)) return true;
        } catch {
          // ignore cross-document or detached node errors
        }
      } else if (target.contains(range.commonAncestorContainer)) {
        return true;
      }
      continue;
    }
    const rects = range.getClientRects?.();
    if (!rects) continue;
    for (let j = 0; j < rects.length; j += 1) {
      const r = rects[j];
      if (!r || (r.width === 0 && r.height === 0)) continue;
      if (
        event.clientX >= r.left - 4 &&
        event.clientX <= r.right + 4 &&
        event.clientY >= r.top - 4 &&
        event.clientY <= r.bottom + 4
      ) {
        return true;
      }
    }
  }
  return false;
}

/**
 * 判断本次 contextmenu 事件是否应放行浏览器 / WebView 原生右键菜单。
 * 仅允许：已被显式标记 `[data-allow-native-contextmenu]` 的区域、非禁用的文本输入区、
 * 以及直接右键在当前非空文本选区上的操作；其余空白区域一律拦截，避免误触「刷新」等原生菜单。
 */
export function shouldAllowNativeContextMenu(event: MouseEvent, doc: Document = document): boolean {
  const win = doc.defaultView;
  const raw = event.target;
  const el = raw instanceof Element ? raw : raw instanceof Node ? raw.parentElement : null;
  if (!el) return false;
  if (el.closest('[data-allow-native-contextmenu]')) return true;
  if (isEditableTarget(el)) return true;
  if (win && isEventOnSelection(event, el, win)) return true;
  return false;
}

/**
 * 在冒泡阶段拦住屏幕空白处与非编辑区域的原生右键菜单（不 stopPropagation，
 * 以便 React / window 上的自定义右键菜单如文件树、会话行、桌面角色菜单正常响应）。
 *
 * 返回卸载函数；同一 Document 重复调用只装一次。
 */
export function installContextMenuGuard(doc: Document = document): () => void {
  const win = doc.defaultView;
  if (!win) return () => {};
  const existing = installed.get(doc);
  if (existing) return existing;

  const onContextMenu = (event: MouseEvent) => {
    if (event.defaultPrevented) return;
    if (!shouldAllowNativeContextMenu(event, doc)) {
      event.preventDefault();
    }
  };

  win.addEventListener('contextmenu', onContextMenu, false);
  const dispose = () => {
    win.removeEventListener('contextmenu', onContextMenu, false);
    installed.delete(doc);
  };
  installed.set(doc, dispose);
  return dispose;
}
