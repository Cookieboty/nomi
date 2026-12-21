// @vitest-environment happy-dom
/** 会话续聊补全（CLI 与 Nomi 底座共用：输入框内浅色灰字 + Tab 补全；Bot 不启用） */
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { MessageInput } from '../src/components/MessageInput';
import type { Task } from '../src/services/tasksClient';
import type { ConvMessage } from '../src/types/conversation';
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
const reply = (text: string): ConvMessage => ({ id: 'm', role: 'assistant', text, at: T0 });
const suggestions = (text: string) =>
  buildCliTaskSuggestions({ tasks: [], messages: [reply(text)] });
const review = [
  '**结论：架构重构方向合理，但目前不建议直接合并发布。** 发现了并发竞态、数据一致性问题、资源释放缺陷。',
  '完整审查报告和复现材料已保存在仓库外的临时目录。',
  '[完整审查报告](/tmp/report.md) · [复现测试日志](/tmp/test.log)',
  '**本次仅做审查，没有修改仓库代码。**',
].join('\n\n');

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
    expect(got[0]?.prompt).toBe('补充边界单元测试并验证构建');
  });

  it.each([
    ['**下一步：** 先修复 `foo_bar` 的竞态。这样能避免重复写入。', '先修复 foo_bar 的竞态'],
    ['## 下一步建议\n1. **补充**[登录模块](/src/login.ts)的回归测试', '补充登录模块的回归测试'],
    ['没做完的：\n- [x] 更新文档\n- [ ] 验证构建', '验证构建'],
    ['**Next steps:**\n- Run `pnpm test`. Then check the output.', 'Run pnpm test'],
    ['我建议先补一组并发测试。', '先补一组并发测试'],
    ['- **下一步：** 核对配置并运行测试', '核对配置并运行测试'],
    ['建议先跑一遍单测。', '先跑一遍单测'],
    ['建议：更新文档\n\n下一步：修复死锁', '修复死锁'],
    [review + '\n\n下一步：补充并发回归测试', '补充并发回归测试'],
    ['建议：暂无。\n\n## 日志\n- 见附件\n\n下一步：修复死锁', '修复死锁'],
  ])('从明确的下一步生成可直接发送的短句 %s', (text, expected) => {
    expect(suggestions(text).map((s) => s.prompt)).toEqual([expected]);
  });

  it.each([
    '结论：**不建议发布。** 存在风险。',
    '这个建议涉及三个模块：登录、支付和搜索。',
    '未完成的任务数：0',
    '下一步：不建议直接合并',
    '下一步：目前不建议直接合并发布。',
    '下一步：先不要改代码。',
    '建议：这次重构存在并发风险。',
    '我建议的修复方案是分阶段上线。',
    '下一步：补充用例...',
    '下一步：\n- [x] 更新文档\n- ~~重新部署~~',
    '`下一步：更新配置`',
    '下一步：无。\n- [测试日志](/tmp/test.log)',
    '需要你决定的：是否立即发布？',
    'Next steps: None.\n\n## Results\n- All tests passed',
    '> 下一步：重装系统\n\n```md\nTODO: rebuild everything\n```',
    '下一步：/clear',
    '下一步：修复' + '很长的任务描述'.repeat(20),
  ])('没有明确行动时不把结论、示例或截断的句子塞进输入框 %s', (text) => {
    expect(suggestions(text)).toEqual([]);
  });

  it('不会从较早的回复、已执行的进度播报或未成功结束的轮次找建议', () => {
    const old = reply('下一步：修复死锁');
    const progress = old.text + '\n\n';
    const tails: ConvMessage[] = [
      { ...old, role: 'user' },
      { ...old, error: 'failed' },
      { ...old, stopped: true },
      { ...old, interrupted: true },
      { ...old, origin: 'compaction' },
      { ...old, origin: 'background' },
      { ...reply(progress + '死锁已修复。'), textBreaks: [progress.length] },
    ];
    for (const tail of tails) {
      expect(buildCliTaskSuggestions({ tasks: [], messages: [old, tail] })).toEqual([]);
    }
  });

  it('跳过尚未开始和标题过长的任务，给出与状态相符的短句', () => {
    const tasks = [
      makeTask({ id: 'idle', title: '下周任务', status: 'idle' }),
      makeTask({ id: 'long', title: '长标题'.repeat(40) }),
      makeTask({ id: 'done', title: '登录重构' }),
    ];
    const got = buildCliTaskSuggestions({ tasks, messages: [], cwd: 'D:/repo/nomi-ai' });
    expect(got.map((s) => s.prompt)).toEqual(['验证「登录重构」的结果']);
  });

  it('resolveCliGhostCompletion 支持空输入、前缀匹配，并忽略斜杠与 @ 输入', () => {
    const list: CliTaskSuggestion[] = [{ id: 's1', prompt: '继续验收登录重构', tone: 'attention' }];
    expect(resolveCliGhostCompletion('', list)?.fullText).toBe('继续验收登录重构');
    expect(resolveCliGhostCompletion('继续', list)?.suffix).toBe('验收登录重构');
    expect(resolveCliGhostCompletion('完全不同', list)).toBeNull();
    expect(resolveCliGhostCompletion('/help', list)).toBeNull();
    expect(resolveCliGhostCompletion('@src/', list)).toBeNull();
    expect(resolveCliGhostCompletion('run', [{ ...list[0]!, prompt: 'Run tests' }])?.fullText).toBe(
      'run tests',
    );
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

  it('审查阻止合并时提示先要修复方案，Tab 填入的就是预览内容', () => {
    const onSend = vi.fn();
    render(<MessageInput onSend={onSend} taskCompletions={suggestions(review)} />);
    const input = screen.getByTestId('chat-input') as HTMLTextAreaElement;
    const prompt = '按优先级列出合并前的修复方案和验证步骤';
    expect(screen.getByTestId('cli-ghost-completion').textContent).toBe(prompt + 'Tab');
    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe(prompt);
    expect(onSend).not.toHaveBeenCalled();
  });

  it('空草稿按 Esc 只收起当前会话的这条提示', () => {
    const { rerender } = render(<MessageInput draftKey="a" taskCompletions={items} />);
    const input = screen.getByTestId('chat-input');
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByTestId('cli-ghost-completion')).toBeNull();
    rerender(<MessageInput draftKey="b" taskCompletions={items} />);
    expect(screen.getByTestId('cli-ghost-completion').textContent).toContain(items[0]!.prompt);
    fireEvent.keyDown(input, { key: 'Escape' });
    rerender(<MessageInput draftKey="b" taskCompletions={items.slice(1)} />);
    expect(screen.getByTestId('cli-ghost-completion').textContent).toContain(items[1]!.prompt);
  });

  it('输入法组字、选中文本或光标移到中间时，Tab 不覆盖正在编辑的内容', () => {
    render(<MessageInput taskCompletions={items} />);
    const input = screen.getByTestId('chat-input') as HTMLTextAreaElement;
    fireEvent.compositionStart(input);
    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe('');
    input.value = '基于';
    fireEvent.compositionEnd(input);
    expect(screen.getByTestId('cli-ghost-completion')).toBeTruthy();
    input.setSelectionRange(0, 2);
    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe('基于');
    input.setSelectionRange(1, 1);
    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe('基于');
  });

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
