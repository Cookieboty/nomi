import React, {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type CSSProperties,
} from 'react';

import type { ResourceScope } from '../../contexts/ResourceContext';
import { startSplitDrag } from '../../utils/splitDrag';

import { PREVIEW_CHAT_DISMISS, PREVIEW_CHAT_OPEN } from './dismiss';

import { PreviewChat } from './index';

/** 收起状态（右下角按钮）记在这里：用户收起了就一直收起，展开了就一直是展开的 */
const MINIMIZED_KEY = 'ai-chat:previewChatMinimized';
function readStoredMinimized(): boolean {
  try {
    return window.localStorage?.getItem(MINIMIZED_KEY) === '1';
  } catch {
    return false;
  }
}
function storeMinimized(value: boolean): void {
  try {
    if (value) window.localStorage?.setItem(MINIMIZED_KEY, '1');
    else window.localStorage?.removeItem(MINIMIZED_KEY);
  } catch {
    /* ignore */
  }
}

/**
 * Positions the existing chat column; it never creates a second conversation/composer.
 *
 * 三档形态：
 * - **极简（默认）**：抬头 + 一行紧凑输入框（`expanded=false, minimized=false`）；
 * - 展开：抬头 + 会话正文 + 输入框（`expanded=true`）；
 * - 收起：右下角圆形按钮（`minimized=true`）——**只在用户自己收起时才会出现**。
 *
 * 收起与否存在 localStorage：用户的选法记下来，之后进出侧边多少次都沿用（不会每次进入都重新收成按钮）。
 * Esc 逐级收起：会话正文 → 输入框 → 按钮（算用户主动收起，会记住）；
 * 点文档 / 编辑区只把正文收回极简形态，不再自动收成按钮。
 *
 * `opts.onSelected` / `opts.workspaceCwd` 只在主窗口里用文件区覆盖对话区（data-chat-covered）时给：
 * 那时对话列是浮窗，需要它的「切到另一个会话」下拉；预览要是给到了，浮窗顶栏就显示它。
 * 不给时（独立渲染的预览 / 测试）浮窗只有一个按钮，不带会话切换。
 */
export function usePreviewChatWindow(
  active: boolean,
  onSelected?: (scope: ResourceScope) => void,
  workspaceCwd?: string | null,
) {
  const [expanded, setExpanded] = useState(false);
  // 默认展开（极简形态）；只有用户自己收起过才从按钮开始
  const [minimized, setMinimizedState] = useState(readStoredMinimized);
  const setMinimized = useCallback((next: boolean) => {
    setMinimizedState(next);
    storeMinimized(next);
  }, []);
  // 每次进入只把正文收回极简形态；收起与否沿用用户上次的选法
  const [wasActive, setWasActive] = useState(active);
  if (wasActive !== active) {
    setWasActive(active);
    if (active) {
      setExpanded(false);
      setMinimizedState(readStoredMinimized());
    }
  }
  const [focusComposer, setFocusComposer] = useState(0);
  const [offset, setOffset] = useState({ x: 0, y: 0 });
  const ref = useRef<HTMLDivElement>(null);
  const stop = useRef<(() => void) | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const ownedPointers = useRef(new WeakSet<Event>());
  useEffect(() => {
    if (!active || !ref.current) return;
    const column = ref.current;
    const dismiss = (event: Event) => {
      if (event.defaultPrevented || minimized) return;
      event.preventDefault();
      if (expanded) {
        setExpanded(false);
        column.querySelector<HTMLButtonElement>('[data-testid="preview-chat-toggle"]')?.focus();
        return;
      }
      setMinimized(true);
      requestAnimationFrame(() =>
        column.querySelector<HTMLButtonElement>('[data-testid="preview-chat-pill"]')?.focus(),
      );
    };
    const outside = (event: PointerEvent) => {
      if (
        event.button !== 0 ||
        ownedPointers.current.has(event) ||
        column.contains(event.target as Node) ||
        document.querySelector('[role="dialog"][aria-modal="true"]')
      )
        return;
      setExpanded(false);
      // 点别处只收回正文，不再自动收成按钮（除非用户自己点了收起）
    };
    const open = () => {
      setMinimized(false);
      setFocusComposer((n) => n + 1);
    };
    column.addEventListener(PREVIEW_CHAT_DISMISS, dismiss);
    window.addEventListener('pointerdown', outside);
    window.addEventListener(PREVIEW_CHAT_OPEN, open);
    return () => {
      column.removeEventListener(PREVIEW_CHAT_DISMISS, dismiss);
      window.removeEventListener('pointerdown', outside);
      window.removeEventListener(PREVIEW_CHAT_OPEN, open);
    };
  }, [active, expanded, minimized, setMinimized]);
  // 展开后把焦点放进输入框（选区菜单填进来的内容接着写）
  useEffect(() => {
    if (!focusComposer || minimized) return;
    ref.current
      ?.querySelector<HTMLTextAreaElement>('.input-container textarea')
      ?.focus({ preventScroll: true });
  }, [focusComposer, minimized]);
  useEffect(() => {
    if (!active) stop.current?.();
    return () => stop.current?.();
  }, [active]);
  useLayoutEffect(() => {
    if (!active || !ref.current || !ref.current.parentElement) return;
    const column = ref.current;
    const host = column.parentElement!;
    const keepVisible = () => {
      const box = column.getBoundingClientRect();
      const bounds = host.getBoundingClientRect();
      if (!bounds.width || !bounds.height) return;
      const dx = Math.max(bounds.left + 8 - box.left, Math.min(bounds.right - 8 - box.right, 0));
      const dy = Math.max(bounds.top + 8 - box.top, Math.min(bounds.bottom - 8 - box.bottom, 0));
      if (Math.abs(dx) > 0.5 || Math.abs(dy) > 0.5)
        setOffset((old) => ({ x: old.x + dx, y: old.y + dy }));
    };
    keepVisible();
    const observer = new ResizeObserver(keepVisible);
    observer.observe(host);
    observer.observe(column);
    return () => observer.disconnect();
  }, [active, expanded, minimized]);
  const onMoveKey = (event: React.KeyboardEvent<HTMLButtonElement>) => {
    const delta = {
      ArrowLeft: [-16, 0],
      ArrowRight: [16, 0],
      ArrowUp: [0, -16],
      ArrowDown: [0, 16],
    }[event.key];
    if (!delta || !ref.current?.parentElement) return;
    event.preventDefault();
    event.stopPropagation();
    const box = ref.current.getBoundingClientRect();
    const bounds = ref.current.parentElement.getBoundingClientRect();
    setOffset((old) => ({
      x:
        old.x +
        Math.max(bounds.left + 8 - box.left, Math.min(bounds.right - 8 - box.right, delta[0])),
      y:
        old.y +
        Math.max(bounds.top + 8 - box.top, Math.min(bounds.bottom - 8 - box.bottom, delta[1])),
    }));
  };
  const toggle = () => setExpanded((old) => !old);
  const openFromPill = () => {
    setMinimized(false);
    setFocusComposer((n) => n + 1);
  };
  const minimize = () => {
    setExpanded(false);
    setMinimized(true);
  };
  const onPointerDown = useCallback(
    (event: React.PointerEvent<HTMLButtonElement>) => {
      if (event.button !== 0) return;
      // ref 指向承载 float 定位的那一层：独立渲染时是对话列，主窗口里文件区覆盖时是 .session-panes
      const column = ref.current;
      const host = column?.parentElement;
      if (!column || !host) return;
      event.preventDefault();
      stop.current?.();
      const box = column.getBoundingClientRect();
      const bounds = host.getBoundingClientRect();
      const origin = offset;
      stop.current = startSplitDrag({
        el: event.currentTarget,
        pointerId: event.pointerId,
        onMove: (move) =>
          setOffset({
            x:
              origin.x +
              Math.max(
                bounds.left + 8 - box.left,
                Math.min(bounds.right - 8 - box.right, move.clientX - event.clientX),
              ),
            y:
              origin.y +
              Math.max(
                bounds.top + 8 - box.top,
                Math.min(bounds.bottom - 8 - box.bottom, move.clientY - event.clientY),
              ),
          }),
        onEnd: (cancelled) => {
          stop.current = undefined;
          if (cancelled) setOffset(origin);
        },
      });
    },
    [offset],
  );
  return {
    ref,
    expanded: active && expanded && !minimized,
    minimized: active && minimized,
    busy,
    events: {
      // React capture follows owned portals too (session/model/permission menus).
      onPointerDownCapture: (event: React.PointerEvent<HTMLDivElement>) => {
        ownedPointers.current.add(event.nativeEvent);
      },
    },
    style: active
      ? ({
          '--preview-chat-x': `${offset.x}px`,
          '--preview-chat-y': `${offset.y}px`,
        } as CSSProperties)
      : undefined,
    header: active ? (
      <PreviewChat
        expanded={expanded}
        minimized={minimized}
        onOpen={openFromPill}
        onMinimize={minimize}
        onToggle={toggle}
        onDrag={onPointerDown}
        onMoveKey={onMoveKey}
        onExpand={() => setExpanded(true)}
        workspaceCwd={workspaceCwd ?? null}
        onSelected={onSelected ?? (() => undefined)}
        onBusy={setBusy}
      />
    ) : null,
  };
}
