// @vitest-environment happy-dom
/** 会话续聊补全（CLI 与 Nomi 底座共用：输入框内浅色灰字 + Tab 补全；Bot 不启用） */
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { MessageInput } from '../src/components/MessageInput';
import type { Task } from '../src/services/tasksClient';
import {
  buildCliTaskSuggestions,
  resolveCliGhostCompletion,
  type CliTaskSuggestion,
} from '../src/utils/cliTaskCompletion';

vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({
    state: { messages: [], isLoading: false, streaming: false },
    actions: { stopGeneration: vi.fn(), sendStreamMessage: vi.fn(), askKnowledge: vi.fn() },
  }),
}));

afterEach(cleanup);

const T0 = 1_800_000_000_000;
const makeTask = (overrides: Partial<Task> & { id: string; title: string; cwd?: string }): Task => {
  const { id, title, cwd = 'D:\\repo\\nomi-ai', ...rest } = overrides;
  return {
    id,
    title,
    goal: `Goal for ${title}`,
    origin: { createdBy: 'user', createdAt: T0 },
    trigger: { kind: 'manual' },
    executor: { kind: 'cli', cli: 'claude', cwd, isolation: 'shared' },
    grant: { version: 1, level: 2, paths: [cwd], connections: [], grantedAt: T0 },
    budget: { maxRetries: 3 },
    acceptance: 'user',
    enabled: true,
    gen: 1,
    consecutiveFailures: 0,
    updatedAt: T0,
    status: 'done',
    ...rest,
  } as Task;
};

const makeNomiTask = (overrides: Partial<Task> & { id: string; title: string }): Task => {
  const { id, title, ...rest } = overrides;
  return {
    id,
    title,
    goal: `Goal for ${title}`,
    origin: { createdBy: 'user', createdAt: T0 },
    trigger: { kind: 'manual' },
    executor: { kind: 'nomi', tools: ['read'] },
    grant: { version: 1, level: 1, paths: [], connections: [], grantedAt: T0 },
    budget: { maxRetries: 3 },
    acceptance: 'user',
    enabled: true,
    gen: 1,
    consecutiveFailures: 0,
    updatedAt: T0,
    status: 'done',
    ...rest,
  } as Task;
};

describe('cliTaskCompletion 工具函数', () => {
  it('CLI 模式按工作区过滤并按状态优先级排序（待验收 > 失败 > 完成）', () => {
    const tasks: Task[] = [
      makeTask({ id: 't_done', title: '完成项', status: 'done', updatedAt: T0 + 300 }),
      makeTask({ id: 't_fail', title: '失败项', status: 'failed', updatedAt: T0 + 200 }),
      makeTask({ id: 't_acc', title: '待验收项', status: 'awaiting_accept', updatedAt: T0 + 100 }),
      makeTask({
        id: 't_other',
        title: '别的仓库',
        cwd: 'D:\\other\\repo',
        status: 'awaiting_accept',
        updatedAt: T0 + 999,
      }),
      makeTask({ id: 't_run', title: '运行中', status: 'running', updatedAt: T0 + 999 }),
      makeTask({ id: 't_arch', title: '已归档', status: 'awaiting_accept', archivedAt: T0 + 500 }),
      makeNomiTask({
        id: 't_nomi',
        title: 'Nomi 任务',
        status: 'awaiting_accept',
        updatedAt: T0 + 999,
      }),
    ];
    const got = buildCliTaskSuggestions({
      tasks,
      messages: [],
      cwd: 'd:/repo/nomi-ai/',
    });
    expect(got.map((x) => x.id)).toEqual(['task:t_acc', 'task:t_fail', 'task:t_done']);
    expect(got.map((x) => x.tone)).toEqual(['attention', 'failed', 'done']);
  });

  it('Nomi 模式支持 nomi 与 cli 任务，排除 notify，同会话优先且按工作区过滤', () => {
    const notifyTask: Task = {
      ...makeNomiTask({
        id: 't_notify',
        title: '纯通知',
        status: 'awaiting_accept',
        updatedAt: T0 + 999,
      }),
      executor: { kind: 'notify', text: 'ping' },
    };
    const tasks: Task[] = [
      notifyTask,
      makeTask({
        id: 't_cli_same_ws',
        title: '同目录 CLI',
        cwd: 'D:\\repo\\nomi-ai',
        status: 'awaiting_accept',
        updatedAt: T0 + 500,
      }),
      makeNomiTask({
        id: 't_nomi_same_conv',
        title: '同会话 Nomi',
        origin: { conversationId: 'conv-1', createdBy: 'user', createdAt: T0 },
        status: 'done',
        updatedAt: T0 + 100,
      }),
      makeNomiTask({
        id: 't_nomi_other_ws',
        title: '别目录 Nomi',
        grant: { version: 1, level: 1, paths: ['D:\\other\\repo'], connections: [], grantedAt: T0 },
        status: 'awaiting_accept',
        updatedAt: T0 + 900,
      }),
    ];
    const gotWithWs = buildCliTaskSuggestions({
      mode: 'nomi',
      conversationId: 'conv-1',
      tasks,
      messages: [],
      roots: ['d:/repo/nomi-ai'],
    });
    expect(gotWithWs.map((x) => x.id)).toEqual(['task:t_nomi_same_conv', 'task:t_cli_same_ws']);

    const gotNoWs = buildCliTaskSuggestions({
      mode: 'nomi',
      conversationId: 'conv-1',
      tasks,
      messages: [],
    });
    expect(gotNoWs.map((x) => x.id)).toEqual(['task:t_nomi_same_conv']);
  });

  it('无工作区不会展示其他会话的任务，仍保留当前回复的下一步', () => {
    const tasks = [makeTask({ id: 'foreign', title: '其他项目' })];
    for (const mode of ['cli', 'nomi'] as const) {
      const got = buildCliTaskSuggestions({
        mode,
        tasks,
        roots: [],
        cwd: null,
        messages: [{ id: 'm', role: 'assistant', text: '下一步：继续验证', at: T0 }],
      });
      expect(got.map((s) => s.id)).toEqual(['turn:next']);
    }
  });

  it('区分大小写不同的 POSIX 项目和仅前缀相同的目录', () => {
    const tasks = [makeTask({ id: 'other', title: '其他项目', cwd: '/repo/Alpha' })];
    for (const cwd of ['/repo/alpha', '/repo/Alpha2']) {
      expect(buildCliTaskSuggestions({ tasks, cwd, messages: [] })).toEqual([]);
    }
  });

  it('从上一轮助手回复的「下一步 / 没做完」提取续聊建议（CLI 与 Nomi 通用）', () => {
    const got = buildCliTaskSuggestions({
      mode: 'nomi',
      tasks: [],
      messages: [
        {
          id: 'm1',
          role: 'assistant',
          text: '已完成重构。\n\n下一步：\n- 补充边界单元测试并验证构建\n- 清理旧代码',
          at: T0,
        },
      ],
    });
    expect(got).toHaveLength(1);
    expect(got[0]?.id).toBe('turn:next');
    expect(got[0]?.prompt).toContain('补充边界单元测试并验证构建');
  });

  it('resolveCliGhostCompletion 支持空输入、前缀匹配，并忽略斜杠与 @ 输入', () => {
    const list: CliTaskSuggestion[] = [{ id: 's1', prompt: '继续验收登录重构', tone: 'attention' }];
    expect(resolveCliGhostCompletion('', list)?.fullText).toBe('继续验收登录重构');
    expect(resolveCliGhostCompletion('继续', list)?.suffix).toBe('验收登录重构');
    expect(resolveCliGhostCompletion('完全不同', list)).toBeNull();
    expect(resolveCliGhostCompletion('/help', list)).toBeNull();
    expect(resolveCliGhostCompletion('@src/', list)).toBeNull();
  });
});

describe('MessageInput 浅色文案 + Tab 补全交互', () => {
  const items: CliTaskSuggestion[] = [
    {
      id: 'task:t1',
      prompt: '基于之前待验收的任务「登录模块重构」，继续检查改动',
      tone: 'attention',
    },
    { id: 'task:t2', prompt: '接着之前中断的任务「单测修复」，排查原因并继续完成', tone: 'failed' },
  ];

  it('CLI 模式空输入时仅渲染浅色灰字与 Tab 键帽（不渲染顶部胶囊），Tab 填入且不自动发送', () => {
    const onSend = vi.fn();
    render(<MessageInput onSend={onSend} busyOverride={false} taskCompletions={items} />);
    const input = screen.getByTestId('chat-input') as HTMLTextAreaElement;

    expect(screen.queryByTestId('cli-completion-pills')).toBeNull();
    const ghost = screen.getByTestId('cli-ghost-completion');
    expect(ghost.textContent).toContain(items[0]!.prompt);
    expect(ghost.querySelector('kbd')?.textContent).toBe('Tab');

    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe(items[0]!.prompt);
    expect(onSend).not.toHaveBeenCalled();
  });

  it('Nomi 模式（不传 busyOverride）也支持浅色灰字 + Tab 补全且不自动发送', () => {
    const onSend = vi.fn();
    render(<MessageInput onSend={onSend} taskCompletions={items} />);
    const input = screen.getByTestId('chat-input') as HTMLTextAreaElement;

    expect(screen.queryByTestId('cli-completion-pills')).toBeNull();
    const ghost = screen.getByTestId('cli-ghost-completion');
    expect(ghost.textContent).toContain(items[0]!.prompt);
    expect(ghost.querySelector('kbd')?.textContent).toBe('Tab');

    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe(items[0]!.prompt);
    expect(onSend).not.toHaveBeenCalled();
  });

  it('前缀输入时展示灰字后缀，Esc 收起灰字，重新编辑后 Tab 可补全', () => {
    const onSend = vi.fn();
    render(<MessageInput onSend={onSend} busyOverride={false} taskCompletions={items} />);
    const input = screen.getByTestId('chat-input') as HTMLTextAreaElement;

    fireEvent.change(input, { target: { value: '基于' } });
    expect(screen.getByTestId('cli-ghost-completion').textContent).toContain(
      items[0]!.prompt.slice(2),
    );

    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByTestId('cli-ghost-completion')).toBeNull();

    fireEvent.change(input, { target: { value: '基于之' } });
    expect(screen.getByTestId('cli-ghost-completion')).toBeTruthy();
    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe(items[0]!.prompt);
    expect(onSend).not.toHaveBeenCalled();
  });

  it('未传 taskCompletions（Bot 等）时不渲染灰字，Tab 保持原行为', () => {
    const onSend = vi.fn();
    render(<MessageInput onSend={onSend} />);
    const input = screen.getByTestId('chat-input') as HTMLTextAreaElement;

    expect(screen.queryByTestId('cli-completion-pills')).toBeNull();
    expect(screen.queryByTestId('cli-ghost-completion')).toBeNull();

    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe('');
    expect(onSend).not.toHaveBeenCalled();
  });
});
