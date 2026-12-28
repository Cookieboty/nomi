// @vitest-environment happy-dom
/**
 * 顶栏手机客户端按钮（MobileAppButton）：
 * - 图标按钮有 aria-label、无原生 title；
 * - 悬停或聚焦在按钮下方弹出含离线 QR SVG、仅支持 Android 提示、releases/latest 外链的浮层；
 * - 鼠标从按钮移入浮层保持展开，离开后延迟关闭；
 * - 点击按钮收起浮层并跳转至设置 → 实验性功能；
 * - 按 Escape 关闭浮层，active 属性反映选中态。
 */
import { setLocalePref } from '@nomi-ai/ui';
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { MobileAppButton } from '../src/components/MobileAppButton';
import {
  ANDROID_DOWNLOAD_QR_PATH,
  ANDROID_DOWNLOAD_QR_SIZE,
  ANDROID_DOWNLOAD_URL,
} from '../src/components/MobileAppButton/androidDownloadQr';

describe('MobileAppButton', () => {
  beforeEach(async () => {
    await setLocalePref('zh-CN');
  });

  afterEach(() => {
    vi.useRealTimers();
    cleanup();
  });

  it('默认仅渲染带 aria-label 且无 title 的触发按钮，不显示浮层', () => {
    const onOpenSettings = vi.fn();
    render(<MobileAppButton onOpenSettings={onOpenSettings} />);

    const btn = screen.getByTestId('mobile-app-button');
    expect(btn.getAttribute('aria-label')).toContain('实验性功能');
    expect(btn.hasAttribute('title')).toBe(false);
    expect(btn.getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByTestId('mobile-app-popover')).toBeNull();
  });

  it('悬停时打开浮层，展示有效 QR SVG、Android 限定说明和最新版本链接', () => {
    const onOpenSettings = vi.fn();
    render(<MobileAppButton onOpenSettings={onOpenSettings} />);

    fireEvent.mouseEnter(screen.getByTestId('mobile-app-button'));

    const popover = screen.getByTestId('mobile-app-popover');
    expect(screen.getByTestId('mobile-app-button').getAttribute('aria-expanded')).toBe('true');

    const qr = screen.getByTestId('mobile-app-qr');
    expect(qr.getAttribute('viewBox')).toBe(
      `0 0 ${ANDROID_DOWNLOAD_QR_SIZE} ${ANDROID_DOWNLOAD_QR_SIZE}`,
    );
    const path = qr.querySelector('path');
    expect(path?.getAttribute('d')).toBe(ANDROID_DOWNLOAD_QR_PATH);
    expect(ANDROID_DOWNLOAD_QR_PATH.length).toBeGreaterThan(100);

    const androidNote = screen.getByTestId('mobile-app-android-only');
    expect(androidNote.textContent).toContain('Android');
    expect(androidNote.textContent).toContain('iOS');

    const link = screen.getByTestId('mobile-app-download-link');
    expect(link.getAttribute('href')).toBe(ANDROID_DOWNLOAD_URL);
    expect(link.getAttribute('href')).toBe('https://github.com/nomi-agents/nomi/releases/latest');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noreferrer');

    const settingsBtn = screen.getByTestId('mobile-app-open-settings');
    expect(settingsBtn.textContent).toContain('前往实验性功能');
    expect(popover.contains(settingsBtn)).toBe(true);
  });

  it('鼠标从按钮移入浮层保持展开，移出浮层延迟后关闭', () => {
    vi.useFakeTimers();
    const onOpenSettings = vi.fn();
    render(<MobileAppButton onOpenSettings={onOpenSettings} />);

    const btn = screen.getByTestId('mobile-app-button');
    fireEvent.mouseEnter(btn);
    const popover = screen.getByTestId('mobile-app-popover');

    fireEvent.mouseLeave(btn);
    act(() => {
      vi.advanceTimersByTime(80);
    });
    fireEvent.mouseEnter(popover);
    act(() => {
      vi.advanceTimersByTime(200);
    });
    expect(screen.queryByTestId('mobile-app-popover')).not.toBeNull();

    fireEvent.mouseLeave(popover);
    act(() => {
      vi.advanceTimersByTime(140);
    });
    expect(screen.queryByTestId('mobile-app-popover')).not.toBeNull();

    act(() => {
      vi.advanceTimersByTime(20);
    });
    expect(screen.queryByTestId('mobile-app-popover')).toBeNull();
  });

  it('点击触发按钮关闭浮层并调用 onOpenSettings', () => {
    const onOpenSettings = vi.fn();
    render(<MobileAppButton onOpenSettings={onOpenSettings} />);

    const btn = screen.getByTestId('mobile-app-button');
    fireEvent.mouseEnter(btn);
    expect(screen.queryByTestId('mobile-app-popover')).not.toBeNull();

    fireEvent.click(btn);
    expect(onOpenSettings).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('mobile-app-popover')).toBeNull();
  });

  it('点击浮层内的前往实验性功能按钮关闭浮层并调用 onOpenSettings', () => {
    const onOpenSettings = vi.fn();
    render(<MobileAppButton onOpenSettings={onOpenSettings} />);

    fireEvent.mouseEnter(screen.getByTestId('mobile-app-button'));
    const settingsBtn = screen.getByTestId('mobile-app-open-settings');
    fireEvent.click(settingsBtn);

    expect(onOpenSettings).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('mobile-app-popover')).toBeNull();
  });

  it('按 Escape 关闭浮层并聚焦回按钮而不立即重开', () => {
    const onOpenSettings = vi.fn();
    render(<MobileAppButton onOpenSettings={onOpenSettings} />);

    const btn = screen.getByTestId('mobile-app-button');
    fireEvent.focus(btn);
    expect(screen.queryByTestId('mobile-app-popover')).not.toBeNull();

    const link = screen.getByTestId('mobile-app-download-link');
    link.focus();
    fireEvent.keyDown(window, { key: 'Escape' });

    expect(screen.queryByTestId('mobile-app-popover')).toBeNull();
    expect(document.activeElement).toBe(btn);
  });

  it('active 为 true 时按钮带 data-active 属性', () => {
    const onOpenSettings = vi.fn();
    const { rerender } = render(<MobileAppButton active onOpenSettings={onOpenSettings} />);
    expect(screen.getByTestId('mobile-app-button').getAttribute('data-active')).toBe('true');

    rerender(<MobileAppButton active={false} onOpenSettings={onOpenSettings} />);
    expect(screen.getByTestId('mobile-app-button').hasAttribute('data-active')).toBe(false);
  });
});
