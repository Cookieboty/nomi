// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React, { useState } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import type { SettingsSection } from '../src/components/SettingsView/sections';
import { SettingsModal } from '../src/components/SettingsView/SettingsModal';
import { AiChatContextProvider } from '../src/contexts/AiChatContext';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(() => {
  cleanup();
  resetFakeApi();
});

function renderModal(initial: SettingsSection | null = 'about', onCloseSpy = vi.fn()) {
  const Harness = () => {
    const [section, setSection] = useState<SettingsSection | null>(initial);
    return (
      <AiChatContextProvider>
        <SettingsModal
          section={section}
          onSection={setSection}
          onClose={() => {
            onCloseSpy();
            setSection(null);
          }}
        />
      </AiChatContextProvider>
    );
  };
  return { onCloseSpy, ...render(<Harness />) };
}

describe('SettingsModal', () => {
  it('renders nothing when section is null', () => {
    renderModal(null);
    expect(screen.queryByTestId('settings-modal-overlay')).toBeNull();
    expect(screen.queryByTestId('settings-modal')).toBeNull();
  });

  it('portals a modal dialog to document.body and closes via close button or backdrop', async () => {
    const { container, onCloseSpy } = renderModal('general');
    const overlay = await screen.findByTestId('settings-modal-overlay');
    const dialog = await screen.findByTestId('settings-modal');
    expect(overlay.parentElement).toBe(document.body);
    expect(container.contains(overlay)).toBe(false);
    expect(dialog.getAttribute('role')).toBe('dialog');
    expect(dialog.getAttribute('aria-modal')).toBe('true');

    // 从弹窗内部 pointerDown 拖到遮罩松手 click 时不误关
    fireEvent.pointerDown(dialog);
    fireEvent.click(overlay);
    expect(onCloseSpy).not.toHaveBeenCalled();

    // 直接点击遮罩关闭
    fireEvent.pointerDown(overlay);
    fireEvent.click(overlay);
    expect(onCloseSpy).toHaveBeenCalledTimes(1);
  });

  it('closes via top-right close button (without native title)', async () => {
    const { onCloseSpy } = renderModal('general');
    const closeBtn = await screen.findByTestId('settings-modal-close');
    expect(closeBtn.getAttribute('title')).toBeNull();
    fireEvent.click(closeBtn);
    expect(onCloseSpy).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('settings-modal')).toBeNull();
  });

  it('closes via Escape when no nested modal is open, and preserves itself when nested modal closes via Escape', async () => {
    installFakeApi({
      'updates.get': () => ({ status: 'idle', currentVersion: '2.5.15', autoCheck: true }),
      'updates.setAutoCheck': (input) => ({
        status: 'idle',
        currentVersion: '2.5.15',
        autoCheck: (input as { on: boolean }).on,
      }),
    });
    const { onCloseSpy } = renderModal('about');
    await screen.findByTestId('settings-about', {}, { timeout: 5000 });

    // 打开设置内的二级弹窗「更新设置」
    fireEvent.click(screen.getByTestId('updates-open-prefs'));
    expect(await screen.findByTestId('updates-prefs-modal')).toBeTruthy();

    // 第一次按 Esc 只关闭二级弹窗，设置弹窗仍在
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(screen.queryByTestId('updates-prefs-modal')).toBeNull();
    expect(screen.getByTestId('settings-modal')).toBeTruthy();
    expect(onCloseSpy).not.toHaveBeenCalled();

    // 第二次按 Esc 关闭设置弹窗本身
    fireEvent.keyDown(document, { key: 'Escape' });
    expect(onCloseSpy).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('settings-modal')).toBeNull();
  });
});
