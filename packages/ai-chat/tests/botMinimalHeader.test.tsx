// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { BotAvatar } from '../src/components/Bots/BotAvatar';
import {
  deriveBotAvatarMood,
  deriveBotChatAvatarState,
  deriveSidebarBotAvatarState,
  hasActiveToolTrace,
  inferBotMessageExpression,
  reduceSidebarRunStream,
} from '../src/components/Bots/botAvatarExpression';
import { BotChatPanel } from '../src/components/Bots/BotChatPanel';
import { BotHeaderBar } from '../src/components/Bots/BotHeaderBar';
import { BotTitleBarTrigger, type BotStudioHeaderState } from '../src/components/Bots/BotTitleMenu';
import type { BotRun, BotSpec } from '../src/components/Bots/DagEditor/types';
import { SidebarBots } from '../src/components/Sidebar/SidebarBots';

afterEach(() => cleanup());

const sampleBot: BotSpec = {
  id: 'bot-cookie',
  name: '小熊饼干',
  description: '演讲稿审阅助手',
  enabled: true,
  triggers: [{ id: 't1', kind: 'manual', enabled: true }],
  playbook: { nodes: [], edges: [] },
  capabilities: { tools: [] },
};

describe('Bot 方案三极简顶部与下沉入口', () => {
  it('BotHeaderBar 在 chat 对话态返回 null，在 dag 子视图显示操作栏', () => {
    const { container, rerender } = render(
      <BotHeaderBar
        draftBot={sampleBot}
        displayedEnabled
        dirty={false}
        botTab="chat"
        detailsOpen={false}
        busy={false}
        onToggleDetails={vi.fn()}
        onBackToChat={vi.fn()}
        onSave={vi.fn()}
        onTestRun={vi.fn()}
      />,
    );
    expect(container.firstChild).toBeNull();

    rerender(
      <BotHeaderBar
        draftBot={sampleBot}
        displayedEnabled
        dirty={false}
        botTab="dag"
        detailsOpen={false}
        busy={false}
        onToggleDetails={vi.fn()}
        onBackToChat={vi.fn()}
        onSave={vi.fn()}
        onTestRun={vi.fn()}
      />,
    );
    expect(screen.getByTestId('bot-back-to-chat')).toBeTruthy();
    expect(screen.getByTestId('bot-details-toggle')).toBeTruthy();
  });

  it('BotTitleBarTrigger 显示 Bot 名称，点击展开下拉菜单并触发对应导航回调', () => {
    const onToggleSettings = vi.fn();
    const onSelectTab = vi.fn();
    const onBackToHub = vi.fn();
    const state: BotStudioHeaderState = {
      botId: 'bot-cookie',
      name: '小熊饼干',
      icon: 'data:image/png;base64,iVBORw0KGgo=',
      enabled: true,
      running: false,
      dirty: true,
      botTab: 'chat',
      onToggleSettings,
      onSelectTab,
      onBackToHub,
    };

    render(<BotTitleBarTrigger state={state} />);
    const trigger = screen.getByTestId('titlebar-bot-menu');
    expect(trigger.textContent).toContain('小熊饼干');
    const avatarImg = trigger.querySelector('img');
    expect(avatarImg?.getAttribute('src')).toBe(state.icon);

    fireEvent.click(trigger);
    const menu = screen.getByTestId('bot-title-menu');
    fireEvent.click(within(menu).getByTestId('bot-menu-settings'));
    expect(onToggleSettings).toHaveBeenCalledTimes(1);

    fireEvent.click(trigger);
    fireEvent.click(within(screen.getByTestId('bot-title-menu')).getByTestId('bot-menu-dag'));
    expect(onSelectTab).toHaveBeenCalledWith('dag');

    fireEvent.click(trigger);
    fireEvent.click(within(screen.getByTestId('bot-title-menu')).getByTestId('bot-menu-runs'));
    expect(onSelectTab).toHaveBeenCalledWith('runs');

    fireEvent.click(trigger);
    fireEvent.click(within(screen.getByTestId('bot-title-menu')).getByTestId('bot-menu-hub'));
    expect(onBackToHub).toHaveBeenCalledTimes(1);
  });

  it('SidebarBots 右键点击条目弹出快捷菜单并触发 onOpenSettings / onOpenRuns', () => {
    const onOpenSettings = vi.fn();
    const onOpenWorkflow = vi.fn();
    const onOpenRuns = vi.fn();

    render(
      <SidebarBots
        items={[
          {
            id: 'bot-cookie',
            name: '小熊饼干',
            description: '演讲稿审阅助手',
            enabled: true,
            pendingCount: 0,
          },
        ]}
        activeId="bot-cookie"
        onOpenChat={vi.fn()}
        onOpenWorkflow={onOpenWorkflow}
        onOpenSettings={onOpenSettings}
        onOpenRuns={onOpenRuns}
        onCreate={vi.fn()}
      />,
    );

    fireEvent.contextMenu(screen.getByTestId('sidebar-bot-item-bot-cookie'));
    const menu = screen.getByTestId('sidebar-bot-context-menu');
    fireEvent.click(within(menu).getByTestId('bot-menu-settings'));
    expect(onOpenSettings).toHaveBeenCalledWith('bot-cookie');

    fireEvent.contextMenu(screen.getByTestId('sidebar-bot-item-bot-cookie'));
    fireEvent.click(
      within(screen.getByTestId('sidebar-bot-context-menu')).getByTestId('bot-menu-runs'),
    );
    expect(onOpenRuns).toHaveBeenCalledWith('bot-cookie');
  });

  it('BotTitleBarTrigger 在 BoopFace 头像下透传 mood 并保持非拦截', () => {
    const state: BotStudioHeaderState = {
      botId: 'bot-cookie',
      name: '小熊饼干',
      enabled: true,
      running: false,
      mood: 'thinking',
      expression: null,
      dirty: false,
      botTab: 'chat',
      onToggleSettings: vi.fn(),
      onSelectTab: vi.fn(),
      onBackToHub: vi.fn(),
    };
    render(<BotTitleBarTrigger state={state} />);
    const trigger = screen.getByTestId('titlebar-bot-menu');
    const host = trigger.querySelector('[data-boop-mood]');
    expect(host?.getAttribute('data-boop-mood')).toBe('thinking');
  });

  it('BotChatPanel 移除消息流每条回复左侧头像并上报情绪与表情', async () => {
    const onAvatarStateChange = vi.fn();
    const run: BotRun = {
      id: 'run-1',
      botId: 'bot-cookie',
      triggerKind: 'manual',
      triggerPayload: { message: '帮我分析这份演讲稿' },
      status: 'completed',
      hopCount: 0,
      taintedFromExternal: false,
      startedAt: 1000,
      finishedAt: 2500,
      usage: { inputTokens: 80, outputTokens: 40, totalTokens: 120, costUsd: 0 },
    };
    render(
      <BotChatPanel
        bot={sampleBot}
        runs={[run]}
        inbox={[]}
        busy={false}
        onSendMessage={vi.fn(async () => null)}
        onGetRunDetail={vi.fn(async () => ({
          run,
          checkpoints: [
            {
              runId: 'run-1',
              nodeId: 'n_reply',
              status: 'completed',
              attempt: 1,
              output: '已完成审阅，建议精简第二部分。',
              startedAt: 1000,
              finishedAt: 2500,
              durationMs: 1500,
            },
          ],
          traces: [],
          artifacts: [],
        }))}
        onCancelRun={vi.fn(async () => {})}
        onResolveInbox={vi.fn(async () => {})}
        onInspectXRay={vi.fn()}
        onSwitchToDag={vi.fn()}
        onAvatarStateChange={onAvatarStateChange}
      />,
    );

    const turn = screen.getByTestId('bot-chat-turn-run-1');
    expect(turn.querySelector('[data-boop-head]')).toBeNull();
    expect(turn.querySelector('img')).toBeNull();

    await waitFor(() => {
      expect(onAvatarStateChange).toHaveBeenCalledWith({
        mood: 'idle',
        expression: {
          action: 'inspect',
          key: 'bot-cookie:run-1:completed',
        },
      });
    });
  });
});

describe('botAvatarExpression 推导规则', () => {
  it('deriveBotAvatarMood 按优先级返回持续状态', () => {
    const base = {
      enabled: true,
      hasApproval: false,
      isSending: false,
      isRunning: false,
      hasLiveText: false,
      hasActiveTool: false,
      hasDraft: false,
    };
    expect(deriveBotAvatarMood({ ...base, enabled: false, hasApproval: true })).toBe('sleeping');
    expect(deriveBotAvatarMood({ ...base, hasApproval: true, isRunning: true })).toBe('approval');
    expect(
      deriveBotAvatarMood({ ...base, isRunning: true, hasLiveText: true, hasActiveTool: true }),
    ).toBe('speaking');
    expect(deriveBotAvatarMood({ ...base, isRunning: true, hasActiveTool: true })).toBe('tool');
    expect(deriveBotAvatarMood({ ...base, isRunning: true })).toBe('thinking');
    expect(deriveBotAvatarMood({ ...base, isSending: true })).toBe('thinking');
    expect(deriveBotAvatarMood({ ...base, hasDraft: true })).toBe('typing');
    expect(deriveBotAvatarMood(base)).toBe('idle');
  });

  it('inferBotMessageExpression 覆盖全部表情分支', () => {
    const base = { botId: 'b1', itemId: 'r1', status: 'completed' as const };
    expect(inferBotMessageExpression({ ...base, status: 'running' })).toBeNull();
    expect(inferBotMessageExpression({ ...base, status: 'queued' })).toBeNull();
    expect(inferBotMessageExpression({ ...base, status: 'waiting_approval' })).toBeNull();
    expect(inferBotMessageExpression({ ...base, status: 'cancelled' })?.action).toBe('shake');
    expect(
      inferBotMessageExpression({ ...base, status: 'failed', replyText: '权限不足，操作被拒绝' })
        ?.action,
    ).toBe('refuse');
    expect(
      inferBotMessageExpression({ ...base, status: 'timed_out', replyText: '请求超时' })?.action,
    ).toBe('failure');
    expect(inferBotMessageExpression({ ...base, triggerOnly: true })?.action).toBe('dizzy');
    expect(
      inferBotMessageExpression({
        ...base,
        userText: '谢谢你',
        replyText: '不客气，随时找我',
      })?.action,
    ).toBe('bow');
    expect(
      inferBotMessageExpression({ ...base, userText: '太棒了辛苦了', replyText: '好的' })?.action,
    ).toBe('love');
    expect(
      inferBotMessageExpression({ ...base, replyText: '抱歉，暂时不能直接处理这个请求。' })?.action,
    ).toBe('puppy-eyes');
    expect(
      inferBotMessageExpression({ ...base, replyText: '注意风险，这里存在高危操作。' })?.action,
    ).toBe('wary');
    expect(
      inferBotMessageExpression({ ...base, replyText: '你好！有什么可以帮你的吗？' })?.action,
    ).toBe('wink');
    expect(
      inferBotMessageExpression({
        ...base,
        replyText: '这是主要内容。要不要我直接帮你选择方案 A？',
      })?.action,
    ).toBe('ponder');
    expect(
      inferBotMessageExpression({
        ...base,
        replyText: '读完了，下面给出具体修改建议与优化优先级。',
      })?.action,
    ).toBe('inspect');
    expect(inferBotMessageExpression({ ...base, replyText: '✅ 已经全部搞定。' })?.action).toBe(
      'bounce',
    );
    expect(inferBotMessageExpression({ ...base, replyText: '好的，收到。' })?.action).toBe(
      'success',
    );
    expect(inferBotMessageExpression({ ...base, replyText: '好的。' })?.key).toBe(
      'b1:r1:completed',
    );
  });

  it('hasActiveToolTrace 与 deriveBotChatAvatarState 正确识别工具调用与输出态', () => {
    expect(
      hasActiveToolTrace([
        { type: 'tool', id: 't1', status: 'start' },
        { type: 'tool', id: 't1', status: 'done' },
      ]),
    ).toBe(false);
    expect(hasActiveToolTrace([{ type: 'tool', id: 't2', status: 'start' }])).toBe(true);

    const state = deriveBotChatAvatarState({
      botId: 'b1',
      enabled: true,
      runs: [{ id: 'r1', status: 'running' }],
      liveStreams: { r1: { text: '', trace: [{ type: 'tool', id: 't1', status: 'start' }] } },
      detailsByRunId: {},
      isSending: false,
      hasDraft: false,
      latest: null,
    });
    expect(state).toEqual({ mood: 'tool', expression: null });
  });

  it('reduceSidebarRunStream 正确处理 reset / tool / delta 且无变化保持引用', () => {
    const s0 = reduceSidebarRunStream(undefined, { runId: 'r1', botId: 'b1', kind: 'reset' });
    expect(s0).toEqual({
      botId: 'b1',
      hasText: false,
      openToolIds: new Set(),
      anonToolActive: false,
    });

    const s1 = reduceSidebarRunStream(s0 ?? undefined, {
      runId: 'r1',
      botId: 'b1',
      kind: 'trace',
      event: { type: 'tool', id: 't1', status: 'start' },
    });
    expect(s1?.openToolIds.has('t1')).toBe(true);

    const s2 = reduceSidebarRunStream(s1 ?? undefined, {
      runId: 'r1',
      botId: 'b1',
      kind: 'trace',
      event: { type: 'tool', id: 't1', status: 'done' },
    });
    expect(s2?.openToolIds.size).toBe(0);

    const s2Anon = reduceSidebarRunStream(s2 ?? undefined, {
      runId: 'r1',
      botId: 'b1',
      kind: 'trace',
      event: { type: 'tool', status: 'start' },
    });
    expect(s2Anon?.anonToolActive).toBe(true);

    const s2AnonDone = reduceSidebarRunStream(s2Anon ?? undefined, {
      runId: 'r1',
      botId: 'b1',
      kind: 'trace',
      event: { type: 'tool', status: 'error' },
    });
    expect(s2AnonDone?.anonToolActive).toBe(false);

    const s3 = reduceSidebarRunStream(s2AnonDone ?? undefined, {
      runId: 'r1',
      botId: 'b1',
      kind: 'delta',
      text: '   ',
    });
    expect(s3).toBe(s2AnonDone);

    const s4 = reduceSidebarRunStream(s3 ?? undefined, {
      runId: 'r1',
      botId: 'b1',
      kind: 'delta',
      text: '你好',
    });
    expect(s4?.hasText).toBe(true);

    const s5 = reduceSidebarRunStream(s4 ?? undefined, {
      runId: 'r1',
      botId: 'b1',
      kind: 'delta',
      text: '世界',
    });
    expect(s5).toBe(s4);
  });

  it('deriveSidebarBotAvatarState 正确处理 activeHeader、chatMemory、terminal 与 preview 优先级', () => {
    const base = {
      botId: 'b1',
      enabled: true,
      pendingCount: 0,
      running: false,
      preview: '✅ 已经全部搞定。',
    };

    expect(
      deriveSidebarBotAvatarState({
        ...base,
        activeHeader: {
          mood: 'typing',
          expression: { action: 'wink', key: 'b1:t1:completed' },
        },
        terminal: { runId: 'r2', status: 'failed', error: '网络异常', at: 500 },
      }),
    ).toEqual({
      mood: 'typing',
      expression: { action: 'wink', key: 'b1:t1:completed' },
    });

    expect(
      deriveSidebarBotAvatarState({
        ...base,
        chatMemory: { expression: { action: 'inspect', key: 'b1:r1:completed' }, at: 200 },
        terminal: { runId: 'r2', status: 'cancelled', at: 300 },
      }),
    ).toEqual({
      mood: 'idle',
      expression: { action: 'shake', key: 'b1:r2:cancelled' },
    });

    expect(
      deriveSidebarBotAvatarState({
        ...base,
        chatMemory: { expression: { action: 'inspect', key: 'b1:r1:completed' }, at: 400 },
        terminal: { runId: 'r2', status: 'cancelled', at: 300 },
      }),
    ).toEqual({
      mood: 'idle',
      expression: { action: 'inspect', key: 'b1:r1:completed' },
    });

    expect(deriveSidebarBotAvatarState(base)).toEqual({
      mood: 'idle',
      expression: { action: 'bounce', key: 'b1:preview:✅ 已经全部搞定。:completed' },
    });

    expect(
      deriveSidebarBotAvatarState({
        ...base,
        running: true,
        hasActiveTool: true,
      }).mood,
    ).toBe('tool');

    expect(
      deriveSidebarBotAvatarState({
        ...base,
        running: true,
        hasLiveText: true,
        hasActiveTool: true,
      }).mood,
    ).toBe('speaking');
  });

  it('SidebarBots 头像同步 mood 且不拦截条目点击', () => {
    const onOpenChat = vi.fn();
    render(
      <SidebarBots
        items={[
          { id: 'b-run', name: 'Run Bot', enabled: true, pendingCount: 0, running: true },
          { id: 'b-wait', name: 'Wait Bot', enabled: true, pendingCount: 1, running: false },
          {
            id: 'b-type',
            name: 'Type Bot',
            enabled: true,
            pendingCount: 0,
            running: false,
            mood: 'typing',
            expression: null,
          },
          {
            id: 'b-done',
            name: 'Done Bot',
            enabled: true,
            pendingCount: 0,
            running: false,
            preview: '已完成审阅，建议修改结构。',
          },
        ]}
        onOpenChat={onOpenChat}
        onCreate={vi.fn()}
      />,
    );

    const runRow = screen.getByTestId('sidebar-bot-item-b-run');
    expect(runRow.querySelector('[data-boop-mood]')?.getAttribute('data-boop-mood')).toBe(
      'thinking',
    );
    expect(
      screen
        .getByTestId('sidebar-bot-item-b-wait')
        .querySelector('[data-boop-mood]')
        ?.getAttribute('data-boop-mood'),
    ).toBe('approval');
    expect(
      screen
        .getByTestId('sidebar-bot-item-b-type')
        .querySelector('[data-boop-mood]')
        ?.getAttribute('data-boop-mood'),
    ).toBe('typing');
    expect(
      screen
        .getByTestId('sidebar-bot-item-b-done')
        .querySelector('[data-boop-mood]')
        ?.getAttribute('data-boop-mood'),
    ).toBe('idle');

    fireEvent.click(runRow);
    expect(onOpenChat).toHaveBeenCalledWith('b-run');
  });

  it('BoopFaceAvatar 在 pointerRangePx 范围内跟随鼠标并在移出后唤醒回正', () => {
    const { container } = render(
      <BotAvatar seed="b1" size="sm" pointerFollow pointerRangePx={220} />,
    );
    const face = container.querySelector('boop-face') as
      | (HTMLElement & {
          _pointer?: { x: number; y: number; active: boolean; influence: number; lastMove: number };
          _sleeping?: boolean;
          _resumeFrames?: () => void;
        })
      | null;
    expect(face).not.toBeNull();
    if (!face) return;

    const resumeSpy = vi.fn();
    face._pointer = { x: 0, y: 0, active: false, influence: 0, lastMove: 0 };
    face._sleeping = false;
    face._resumeFrames = resumeSpy;
    vi.spyOn(face, 'getBoundingClientRect').mockReturnValue({
      x: 20,
      y: 100,
      left: 20,
      top: 100,
      right: 50,
      bottom: 130,
      width: 30,
      height: 30,
      toJSON: () => ({}),
    });

    const dispatchMove = (clientX: number, clientY: number) => {
      const ev = new Event('pointermove') as PointerEvent;
      Object.defineProperty(ev, 'clientX', { value: clientX });
      Object.defineProperty(ev, 'clientY', { value: clientY });
      window.dispatchEvent(ev);
    };

    // 中心点 (35, 115)，距离 100px < 220px
    dispatchMove(135, 115);
    expect(face._pointer.active).toBe(true);
    expect(face._pointer.x).toBeGreaterThan(0);
    expect(face._pointer.influence).toBeGreaterThan(0);
    expect(resumeSpy).toHaveBeenCalledTimes(1);

    // 移出范围：距离 400px > 220px，应置为非活跃并再次唤醒帧循环回正
    dispatchMove(435, 115);
    expect(face._pointer.active).toBe(false);
    expect(face._pointer.influence).toBe(0);
    expect(resumeSpy).toHaveBeenCalledTimes(2);

    // 已经静止时继续在范围外移动，不应重复唤醒帧循环
    dispatchMove(500, 115);
    expect(resumeSpy).toHaveBeenCalledTimes(2);
  });
});
