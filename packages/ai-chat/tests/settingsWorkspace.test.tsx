// @vitest-environment happy-dom
/** 设置以近全屏居中弹窗打开：底层侧栏与对话区保持原样不切换，会话输入框保持同一个实例。 */
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, expect, it } from 'vitest';

import App from '../src/App';
import { onboardingClient } from '../src/components/Onboarding/client';

afterEach(cleanup);

it('以全屏弹窗打开设置，底层侧栏与草稿保持不变，关闭后继续使用', async () => {
  onboardingClient.setPreparedDone(true);
  const r = render(<App />);
  const input = (await r.findByTestId('chat-input')) as HTMLTextAreaElement;
  fireEvent.change(input, { target: { value: '尚未发送的草稿' } });
  const sidebar = r.getByTestId('chat-sidebar');
  const sidebarPanel = r.getByTestId('sidebar-panel');
  // 顶部用户菜单不再放设置按钮（其它 hover 内容保留），改由会话栏底部打开
  fireEvent.click(r.getByTestId('user-menu-toggle'));
  expect(r.queryByTestId('user-menu-settings')).toBeNull();
  fireEvent.click(r.getByTestId('sidebar-settings'));
  const settings = await r.findByTestId('settings-view');
  // 弹窗挂在 body 上，不再替换工作台内容区，也不撤下侧栏会话面板
  expect(settings.closest('[data-testid="settings-modal"]')).toBeTruthy();
  expect(settings.closest('[data-testid="workspace-card"]')).toBeNull();
  expect(r.getByTestId('chat-sidebar')).toBe(sidebar);
  expect(r.getByTestId('sidebar-panel')).toBe(sidebarPanel);
  expect(r.queryByTestId('settings-brand')).toBeNull();
  // 点小房子先关闭设置弹窗，侧栏与草稿不变
  fireEvent.click(r.getByTestId('pill-sidebar-toggle'));
  await waitFor(() => expect(r.queryByTestId('settings-view')).toBeNull());
  expect(r.getByTestId('chat-input')).toBe(input);
  expect(input.value).toBe('尚未发送的草稿');
  expect(r.getByTestId('sidebar-panel')).toBe(sidebarPanel);
  // 再从会话栏底部打开设置 → Esc 也能关
  fireEvent.click(r.getByTestId('sidebar-settings'));
  await r.findByTestId('settings-view');
  fireEvent.keyDown(document, { key: 'Escape' });
  await waitFor(() => expect(r.queryByTestId('settings-view')).toBeNull());
  expect(r.getByTestId('chat-input')).toBe(input);
  expect(input.value).toBe('尚未发送的草稿');
});
