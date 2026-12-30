/**
 * 侧栏收起时：鼠标移到导航栏的「对话」或端点上，会话面板以浮层弹出，可以直接选；
 * 移出侧栏（导航栏 + 浮层）稍等一下再收起，免得斜着划过去时闪掉。Esc 收起，选了会话也收起。
 */
import { createContext, useCallback, useEffect, useMemo, useRef, useState } from 'react';

/** 供挂到 body 的侧栏二级弹层（新建 / 整理菜单等）通知主浮层保持展开 */
export const SidebarFloatContext = createContext<{
  hold: () => void;
  release: () => void;
} | null>(null);

const FLOATING_PORTAL_SELECTOR =
  '[data-testid="sidebar-popover"], [data-testid="session-peek"], [data-testid="project-peek"]';

export function isPointerEnteringFloatingPortal(relatedTarget: EventTarget | null): boolean {
  return (
    typeof Element !== 'undefined' &&
    relatedTarget instanceof Element &&
    Boolean(relatedTarget.closest(FLOATING_PORTAL_SELECTOR))
  );
}

/** 浮层打开时，把悬停预览卡的 hold / release 联动到主浮层的定时收起 */
export function useLinkedFloatPeek<T extends { hold: () => void; release: () => void }>(
  ctrl: T,
  active: boolean,
  holdFloat: () => void,
  releaseFloat: () => void,
): T {
  return useMemo(
    () =>
      active
        ? {
            ...ctrl,
            hold: () => {
              holdFloat();
              ctrl.hold();
            },
            release: () => {
              ctrl.release();
              releaseFloat();
            },
          }
        : ctrl,
    [active, ctrl, holdFloat, releaseFloat],
  );
}

const HIDE_DELAY = 250;

export function useFloatingPanel(collapsed: boolean) {
  const [open, setOpen] = useState(false);
  const timer = useRef<number | undefined>(undefined);
  const cancelHide = useCallback(() => {
    if (timer.current !== undefined) window.clearTimeout(timer.current);
    timer.current = undefined;
  }, []);
  const show = useCallback(() => {
    cancelHide();
    setOpen(true);
  }, [cancelHide]);
  const hide = useCallback(() => {
    cancelHide();
    setOpen(false);
  }, [cancelHide]);
  const scheduleHide = useCallback(() => {
    cancelHide();
    timer.current = window.setTimeout(() => setOpen(false), HIDE_DELAY);
  }, [cancelHide]);

  const floating = collapsed && open;
  if (!collapsed && open) setOpen(false);
  useEffect(() => {
    if (!collapsed) cancelHide();
  }, [collapsed, cancelHide]);
  useEffect(() => {
    if (!floating) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') hide();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [floating, hide]);
  useEffect(() => cancelHide, [cancelHide]);

  return { floating, show, hide, scheduleHide, cancelHide };
}
