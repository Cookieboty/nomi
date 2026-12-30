import { layoutStore } from '@nomi-ai/avatar-runtime';
import { useEffect, useRef } from 'react';

import { useCompanionMessage } from './useCompanionMessage';

import { IDLE_TIPS, MESSAGES, MOUSEOVER_TIPS, greetingFor } from '@/mascot/tips';

const IDLE_AFTER_MS = 180_000;
const HOVER_TIP_COOLDOWN_MS = 10_000;
const HOVER_TIP_PRIORITY = 4;
/**
 * The startup greeting is a filler line: it sits below AI replies / reminders (priority 9), so a
 * reply that lands before the 1.2 s greeting delay is not replaced by it (E12).
 */
export const GREETING_PRIORITY = 8;
export const GREETING_DELAY_MS = 1200;

/** 注册桌面角色的提示文案：问候、悬停提示、空闲提醒、复制/回到前台。 */
export function useMascotTips(): void {
  const { showMessage } = useCompanionMessage();
  const showRef = useRef(showMessage);
  // 渲染期不写 ref：通过 effect 同步最新 showMessage，供 window 事件回调读取
  useEffect(() => {
    showRef.current = showMessage;
  }, [showMessage]);

  useEffect(() => {
    const say = (t: string | string[], timeout = 4000, priority = 8, clip?: string | null) =>
      showRef.current(t, timeout, priority, false, clip === undefined ? {} : { clip });

    const greet = setTimeout(
      () => say(greetingFor(new Date().getHours()), 6000, GREETING_PRIORITY),
      GREETING_DELAY_MS,
    );

    let lastSelector: string | null = null;
    const hoverCooldown = new Map<string, number>();
    const onOver = (e: MouseEvent) => {
      const target = e.target as HTMLElement | null;
      if (!target?.closest) return;
      const rule = MOUSEOVER_TIPS.find((r) => target.closest(r.selector));
      if (!rule) {
        lastSelector = null;
        return;
      }
      if (rule.selector === lastSelector) return;
      const now = Date.now();
      if (now - (hoverCooldown.get(rule.selector) ?? 0) < HOVER_TIP_COOLDOWN_MS) return;
      hoverCooldown.set(rule.selector, now);
      lastSelector = rule.selector;
      say(rule.text, 4000, HOVER_TIP_PRIORITY);
    };

    let lastActive = Date.now();
    let idleTimer: ReturnType<typeof setTimeout> | undefined;
    const clearIdleTimer = () => {
      if (idleTimer !== undefined) {
        clearTimeout(idleTimer);
        idleTimer = undefined;
      }
    };
    const scheduleIdle = () => {
      clearIdleTimer();
      if (document.hidden) return;
      const remaining = Math.max(0, IDLE_AFTER_MS - (Date.now() - lastActive));
      idleTimer = setTimeout(() => {
        idleTimer = undefined;
        if (document.hidden) return;
        const elapsed = Date.now() - lastActive;
        if (elapsed >= IDLE_AFTER_MS) {
          say(IDLE_TIPS, 6000, 5);
          lastActive = Date.now();
        }
        scheduleIdle();
      }, remaining);
    };
    let lastCursorKey = '';
    const offLayout = layoutStore.subscribe(() => {
      const c = layoutStore.get().cursor;
      if (!c) return;
      const key = `${Math.round(c.x)},${Math.round(c.y)}`;
      if (key !== lastCursorKey) {
        lastCursorKey = key;
        lastActive = Date.now();
      }
    });
    const onActive = () => {
      lastActive = Date.now();
    };
    scheduleIdle();

    const onSay = (e: Event) => {
      const d = (
        e as CustomEvent<{ text?: string; ms?: number; priority?: number; clip?: string | null }>
      ).detail;
      if (d?.text) say(d.text, d.ms ?? 4000, d.priority ?? 9, d.clip);
    };
    const onVisible = () => {
      if (document.hidden) {
        clearIdleTimer();
        return;
      }
      say(MESSAGES.visibility, 4000, 9);
      scheduleIdle();
    };

    window.addEventListener('mouseover', onOver, { passive: true });
    window.addEventListener('mousemove', onActive, { passive: true });
    window.addEventListener('keydown', onActive);
    window.addEventListener('mascot:say', onSay);
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      offLayout();
      clearTimeout(greet);
      clearIdleTimer();
      window.removeEventListener('mouseover', onOver);
      window.removeEventListener('mousemove', onActive);
      window.removeEventListener('keydown', onActive);
      window.removeEventListener('mascot:say', onSay);
      document.removeEventListener('visibilitychange', onVisible);
    };
  }, []);
}
