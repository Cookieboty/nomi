/**
 * 顶栏手机客户端按钮：
 * - 悬停 / 键盘聚焦时在下方弹出二维码卡片，支持手机扫码下载最新 Android APK，并注明暂不支持 iOS；
 * - 点击按钮直接打开「设置 → 实验性功能」（手机连接所在页）。
 */
import { Button, Icon, t } from '@nomi-ai/ui';
import { IconDeviceMobile, IconExternalLink, IconFlask } from '@tabler/icons-react';
import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import {
  ANDROID_DOWNLOAD_QR_PATH,
  ANDROID_DOWNLOAD_QR_SIZE,
  ANDROID_DOWNLOAD_URL,
} from './androidDownloadQr';
import styles from './index.module.css';

const GAP = 6;
const EDGE = 8;
const HOVER_CLOSE_DELAY_MS = 150;

export interface MobileAppButtonProps {
  active?: boolean;
  placement?: 'bottom' | 'top';
  onOpenSettings: () => void;
}

export const MobileAppButton: React.FC<MobileAppButtonProps> = ({
  active,
  placement = 'bottom',
  onOpenSettings,
}) => {
  const [open, setOpen] = useState(false);
  const [pos, setPos] = useState<React.CSSProperties>({ visibility: 'hidden' });
  const trigger = useRef<HTMLButtonElement>(null);
  const pop = useRef<HTMLDivElement>(null);
  const closeTimer = useRef<number | null>(null);
  const suppressFocusOpen = useRef(false);

  const clearCloseTimer = useCallback(() => {
    if (closeTimer.current !== null) {
      window.clearTimeout(closeTimer.current);
      closeTimer.current = null;
    }
  }, []);

  const openPopover = useCallback(() => {
    clearCloseTimer();
    setOpen(true);
  }, [clearCloseTimer]);

  const scheduleClose = useCallback(() => {
    clearCloseTimer();
    closeTimer.current = window.setTimeout(() => {
      closeTimer.current = null;
      setOpen(false);
    }, HOVER_CLOSE_DELAY_MS);
  }, [clearCloseTimer]);

  useEffect(() => () => clearCloseTimer(), [clearCloseTimer]);

  useLayoutEffect(() => {
    if (!open) return;
    const el = pop.current;
    const btn = trigger.current;
    if (!el || !btn) return;
    const b = btn.getBoundingClientRect();
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    const left = Math.max(EDGE, Math.min(b.left, window.innerWidth - EDGE - w));
    const rawTop = placement === 'top' ? b.top - GAP - h : b.bottom + GAP;
    const top = Math.max(EDGE, Math.min(rawTop, window.innerHeight - EDGE - h));
    setPos({ left, top });
  }, [open, placement]);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => {
      const target = e.target as Node;
      if (pop.current?.contains(target) || trigger.current?.contains(target)) return;
      clearCloseTimer();
      setOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        clearCloseTimer();
        setOpen(false);
        if (document.activeElement !== trigger.current) {
          suppressFocusOpen.current = true;
          trigger.current?.focus();
        }
      }
    };
    const onResize = () => {
      clearCloseTimer();
      setOpen(false);
    };
    window.addEventListener('pointerdown', onDown, true);
    window.addEventListener('keydown', onKey);
    window.addEventListener('resize', onResize);
    return () => {
      window.removeEventListener('pointerdown', onDown, true);
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('resize', onResize);
    };
  }, [open, clearCloseTimer]);

  const handleFocus = useCallback(() => {
    if (suppressFocusOpen.current) {
      suppressFocusOpen.current = false;
      return;
    }
    openPopover();
  }, [openPopover]);

  const handleBlur = useCallback(
    (e: React.FocusEvent<HTMLElement>) => {
      const related = e.relatedTarget as Node | null;
      if (related && (trigger.current?.contains(related) || pop.current?.contains(related))) {
        return;
      }
      suppressFocusOpen.current = false;
      clearCloseTimer();
      setOpen(false);
    },
    [clearCloseTimer],
  );

  const handleClick = useCallback(() => {
    clearCloseTimer();
    setOpen(false);
    onOpenSettings();
  }, [clearCloseTimer, onOpenSettings]);

  const qrViewBox = `0 0 ${ANDROID_DOWNLOAD_QR_SIZE} ${ANDROID_DOWNLOAD_QR_SIZE}`;

  return (
    <>
      <button
        ref={trigger}
        type="button"
        className={styles.trigger}
        onClick={handleClick}
        onMouseEnter={openPopover}
        onMouseLeave={scheduleClose}
        onFocus={handleFocus}
        onBlur={handleBlur}
        aria-label={t('ui.chat-settings.mobile-topbar-label')}
        aria-expanded={open}
        aria-haspopup="dialog"
        data-testid="mobile-app-button"
        data-open={open || undefined}
        data-active={active || undefined}
      >
        <Icon icon={IconDeviceMobile} size={16} />
      </button>
      {open &&
        createPortal(
          <div
            ref={pop}
            className={styles.popover}
            style={pos}
            role="dialog"
            aria-label={t('ui.chat-settings.mobile-topbar-title')}
            data-testid="mobile-app-popover"
            onMouseEnter={openPopover}
            onMouseLeave={scheduleClose}
            onBlur={handleBlur}
          >
            <p className={styles.title}>{t('ui.chat-settings.mobile-topbar-title')}</p>
            <div className={styles.qrFrame}>
              <svg
                className={styles.qrSvg}
                viewBox={qrViewBox}
                shapeRendering="crispEdges"
                role="img"
                aria-label={t('ui.chat-settings.mobile-topbar-qr-alt')}
                data-testid="mobile-app-qr"
              >
                <rect
                  width={ANDROID_DOWNLOAD_QR_SIZE}
                  height={ANDROID_DOWNLOAD_QR_SIZE}
                  fill="#ffffff"
                />
                <path d={ANDROID_DOWNLOAD_QR_PATH} fill="#111111" />
              </svg>
            </div>
            <p className={styles.desc}>{t('ui.chat-settings.mobile-topbar-scan-desc')}</p>
            <p className={styles.note} data-testid="mobile-app-android-only">
              {t('ui.chat-settings.mobile-topbar-android-only')}
            </p>
            <a
              className={styles.link}
              href={ANDROID_DOWNLOAD_URL}
              target="_blank"
              rel="noreferrer"
              data-testid="mobile-app-download-link"
            >
              <span>{t('ui.chat-settings.mobile-topbar-open-release')}</span>
              <Icon icon={IconExternalLink} size={13} />
            </a>
            <Button
              type="button"
              size="sm"
              variant="secondary"
              className={styles.settingsBtn}
              onClick={handleClick}
              data-testid="mobile-app-open-settings"
            >
              <Icon icon={IconFlask} size={14} />
              <span>{t('ui.chat-settings.mobile-topbar-open-experimental')}</span>
            </Button>
          </div>,
          document.body,
        )}
    </>
  );
};
