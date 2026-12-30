// @vitest-environment happy-dom
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { Sidebar } from '../src/components/Sidebar';
import { SidebarToggleButton } from '../src/components/TitleBar/SidebarToggleButton';
import { setChatMode } from '../src/services/chatPrefs';

const mockAiState = vi.hoisted(() => ({
  value: {
    messages: [],
    busyConvos: [] as string[],
    doneConvos: [] as string[],
    unreadConvos: [] as string[],
    convoOutcomes: {} as Record<string, string>,
    viewConvoId: 'active-chat',
    ipcClient: {
      listConversations: async () => [
        { id: 'active-chat', name: '当前对话', backend: 'nomi', createdAt: 1, updatedAt: 10 },
        { id: 'bg-chat', name: 'Orbit 欢迎页', backend: 'nomi', createdAt: 1, updatedAt: 20 },
      ],
      currentConversationId: () => 'active-chat',
      conversationStore: () => ({
        list: () => [
          { id: 'active-chat', name: '当前对话', backend: 'nomi', createdAt: 1, updatedAt: 10 },
          { id: 'bg-chat', name: 'Orbit 欢迎页', backend: 'nomi', createdAt: 1, updatedAt: 20 },
        ],
      }),
    },
  },
}));

vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({ state: mockAiState.value, actions: {} }),
}));

vi.mock('../src/contexts/HarnessTabsContext', () => ({
  useHarnessTabs: () => ({ state: { tabs: [], activeTabId: 'main' } }),
}));

beforeEach(() => {
  setChatMode('dev');
  mockAiState.value = {
    ...mockAiState.value,
    busyConvos: [],
    doneConvos: [],
    unreadConvos: [],
    convoOutcomes: {},
  };
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  localStorage.clear();
});

describe('侧栏收起态边缘悬停浮现', () => {
  it('鼠标移入左边缘感应区浮现菜单栏，移出延迟后收起，Escape 立即收起', () => {
    vi.useFakeTimers();
    const view = render(<Sidebar collapsed onToggle={vi.fn()} onNewChat={() => undefined} />);
    const edge = view.getByTestId('sidebar-hover-edge');
    expect(view.queryByTestId('sidebar-panel')).toBeNull();

    // 鼠标移至左边缘，菜单栏浮现
    fireEvent.mouseEnter(edge);
    const panel = view.getByTestId('sidebar-panel');
    expect(panel.getAttribute('data-floating')).toBe('true');

    // 移入浮层面板取消收起
    fireEvent.mouseLeave(edge);
    fireEvent.mouseEnter(panel);
    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(view.getByTestId('sidebar-panel')).toBeTruthy();

    // 移出浮层面板，延迟 250ms 后进入退场动画（data-closing="true"），再完成卸载
    fireEvent.mouseLeave(panel);
    act(() => {
      vi.advanceTimersByTime(300);
    });
    expect(view.queryByTestId('sidebar-panel')?.getAttribute('data-closing')).toBe('true');
    act(() => {
      vi.advanceTimersByTime(300);
    });
    expect(view.queryByTestId('sidebar-panel')).toBeNull();

    // 再次唤出后按 Escape 立即进入退场并卸载
    fireEvent.mouseEnter(edge);
    expect(view.getByTestId('sidebar-panel')).toBeTruthy();
    fireEvent.keyDown(window, { key: 'Escape' });
    expect(view.queryByTestId('sidebar-panel')?.getAttribute('data-closing')).toBe('true');
    act(() => {
      vi.advanceTimersByTime(300);
    });
    expect(view.queryByTestId('sidebar-panel')).toBeNull();
  });

  it('拖拽压窄侧栏触发收起后，悬停浮层仍保持合法宽度并在退场后归位宽度变量', () => {
    vi.useFakeTimers();
    const onToggle = vi.fn();
    const view = render(
      <Sidebar collapsed={false} onToggle={onToggle} onNewChat={() => undefined} />,
    );
    const handle = view.getByTestId('sidebar-resize-handle');
    fireEvent.pointerDown(handle, { button: 0, pointerId: 1, clientX: 260 });
    fireEvent.pointerMove(window, { pointerId: 1, clientX: 18 });
    fireEvent.pointerUp(window, { pointerId: 1, clientX: 18 });
    expect(onToggle).toHaveBeenCalledTimes(1);
    expect(document.documentElement.style.getPropertyValue('--sidebar-panel-w-user')).toBe('18px');

    // 切为收起态并唤出浮层：--sb-float-w 应为收起前合法宽度 260px
    view.rerender(<Sidebar collapsed onToggle={onToggle} onNewChat={() => undefined} />);
    fireEvent.mouseEnter(view.getByTestId('sidebar-hover-edge'));
    const panel = view.getByTestId('sidebar-panel');
    expect(panel.style.getPropertyValue('--sb-float-w')).toBe('260px');

    // 停靠面板退场动画（220ms）结束后，根元素宽度变量恢复为 260px
    act(() => {
      vi.advanceTimersByTime(260);
    });
    expect(document.documentElement.style.getPropertyValue('--sidebar-panel-w-user')).toBe('260px');
  });

  it('浮层内不渲染重复底栏设置按钮，且新建会话菜单可打开并在移入时保持浮层展开', () => {
    vi.useFakeTimers();
    const view = render(
      <Sidebar collapsed onToggle={vi.fn()} onNewChat={() => undefined} onOpenSettings={vi.fn()} />,
    );
    fireEvent.mouseEnter(view.getByTestId('sidebar-hover-edge'));
    const panel = view.getByTestId('sidebar-panel');
    expect(view.queryByTestId('sidebar-settings')).toBeNull();

    fireEvent.click(view.getByTestId('new-chat'));
    const popover = screen.getByTestId('sidebar-popover');
    expect(popover).toBeTruthy();

    // 鼠标从主浮层移入二级菜单不会收起浮层
    fireEvent.mouseLeave(panel, { relatedTarget: popover });
    fireEvent.mouseEnter(popover);
    act(() => {
      vi.advanceTimersByTime(400);
    });
    expect(view.getByTestId('sidebar-panel')).toBeTruthy();

    // 移出二级菜单后延迟 250ms 进入退场动画，随后完成卸载
    fireEvent.mouseLeave(popover);
    act(() => {
      vi.advanceTimersByTime(300);
    });
    expect(view.queryByTestId('sidebar-panel')?.getAttribute('data-closing')).toBe('true');
    act(() => {
      vi.advanceTimersByTime(300);
    });
    expect(view.queryByTestId('sidebar-panel')).toBeNull();
  });
});

describe('顶部侧栏图标消息状态展示', () => {
  it('无后台状态改变时不显示蓝色圆点；侧栏收起且后台有新状态时显示圆点与状态文案', () => {
    const onClick = vi.fn();
    const view = render(<SidebarToggleButton sidebarCollapsed onClick={onClick} />);
    expect(screen.queryByTestId('sidebar-status-dot')).toBeNull();

    mockAiState.value = {
      ...mockAiState.value,
      doneConvos: ['bg-chat'],
    };
    view.rerender(<SidebarToggleButton sidebarCollapsed onClick={onClick} />);
    expect(screen.getByTestId('sidebar-status-dot')).toBeTruthy();
    expect(screen.getByTestId('pill-sidebar-toggle').getAttribute('aria-label')).toContain(
      '1 个对话有新状态',
    );
    expect(screen.getByTestId('pill-sidebar-toggle').getAttribute('aria-label')).toContain(
      'Orbit 欢迎页',
    );
    expect(screen.getByTestId('sidebar-status-pill').textContent).toContain('Orbit 欢迎页');

    // 展开侧栏后隐藏状态点
    view.rerender(<SidebarToggleButton sidebarCollapsed={false} onClick={onClick} />);
    expect(screen.queryByTestId('sidebar-status-dot')).toBeNull();
  });

  it('后台会话正在运行中时也在顶部侧栏图标上显示蓝点提示', () => {
    mockAiState.value = {
      ...mockAiState.value,
      busyConvos: ['bg-chat'],
    };
    render(<SidebarToggleButton sidebarCollapsed onClick={vi.fn()} />);
    expect(screen.getByTestId('sidebar-status-dot')).toBeTruthy();
    expect(screen.getByTestId('pill-sidebar-toggle').getAttribute('aria-label')).toContain(
      '1 个对话进行中',
    );
  });
});
