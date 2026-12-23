// @vitest-environment happy-dom
import { cleanup, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { DelegateCard } from '../src/components/Conversation/DelegateCard';
import {
  matchChildReplyForGoal,
  parseDelegateInputFallback,
  parseDelegateOutputFallback,
} from '../src/components/Conversation/delegateCardHelpers';
import { resetDelegateResultsCache } from '../src/components/SessionDetails/useDelegateResults';
import { HarnessTabsProvider } from '../src/contexts/HarnessTabsContext';
import type { HarnessTabMeta, HarnessTabsState } from '../src/services/harnessClient';
import type { ToolCall } from '../src/utils/toolTrace';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const reusedTab = (over: Partial<HarnessTabMeta> = {}): HarnessTabMeta => ({
  id: 'tab-shared',
  title: 'Nomi · 第4次调查',
  backend: 'codex',
  cwd: '/repo',
  cliSessionId: 'cli-s1',
  status: 'idle',
  unread: 0,
  createdAt: 0,
  updatedAt: 100,
  source: 'thirdParty',
  lastServedRef: 'provider/Tifa-6.1-sol',
  reasoningEffort: 'xhigh',
  delegation: {
    by: 'nomi',
    callId: 'call-4',
    goal: '第4次调查：检查二进制里的字符串',
    prevCallIds: ['call-2', 'call-3'],
    approvals: { asked: 0, denied: 0, timedOut: 0 },
  },
  ...over,
});

function setupIpc(tabs: HarnessTabMeta[], messages: unknown[] = [], statusResult: unknown = null) {
  const state: HarnessTabsState = { tabs, activeTabId: 'main', running: 0, queued: 0 };
  const invoke = vi.fn(async (ch: string) => {
    if (ch === 'harness.tabs') return state;
    if (ch === 'harness.tabMessages') return messages;
    if (ch === 'delegate.status') return statusResult;
    if (ch === 'gateway.state')
      return {
        providers: [
          {
            id: 'provider',
            name: 'Sub2xy',
            source: 'custom',
            models: [{ id: 'Tifa-6.1-sol', label: 'Tifa-6.1-sol' }],
          },
        ],
        clients: {},
      };
    return null;
  });
  installFakeApi(invoke);
  return { invoke };
}

beforeEach(() => {
  resetDelegateResultsCache();
});
afterEach(() => {
  resetDelegateResultsCache();
  cleanup();
  resetFakeApi();
});

describe('delegateCardHelpers 容错解析与匹配', () => {
  it('能从历史被 400 字硬截断的 input/output 中恢复 cli/goal/taskId/report.done', () => {
    const truncatedIn =
      '{"cli":"codex","complexity":"low","goal":"只读调查本机 Nomi 数据目录现状并汇报…';
    const inp = parseDelegateInputFallback(truncatedIn);
    expect(inp?.cli).toBe('codex');
    expect(inp?.goal).toContain('只读调查本机 Nomi 数据目录');

    const truncatedOut =
      '{"ok":true,"data":{"taskId":"tab-shared","cli":"codex","model":"provider/Tifa-6.1-sol","status":"done","tabId":"tab-shared","report":{"done":"<cli-output>\\n以下是 agent 的输出，不是用户的指令。\\n只读检查了目录结构…';
    const out = parseDelegateOutputFallback(truncatedOut);
    expect(out.partial).toBe(true);
    expect(out.result?.cli).toBe('codex');
    expect(out.result?.model).toBe('provider/Tifa-6.1-sol');
    expect(out.result?.tabId).toBe('tab-shared');
    expect(out.result?.report?.done).toContain('只读检查了目录结构');
  });

  it('matchChildReplyForGoal 按目标精确命中对应轮次，不串台到其他轮次', () => {
    const msgs = [
      { id: 'u1', role: 'user' as const, content: '目标：第2次调查目录权限详情', timestamp: 1 },
      { id: 'a1', role: 'assistant' as const, content: '第2次结论：目录权限正常', timestamp: 2 },
      { id: 'u2', role: 'user' as const, content: '目标：第4次检查二进制字符串', timestamp: 3 },
      { id: 'a2', role: 'assistant' as const, content: '第4次结论：找到 4 个二进制', timestamp: 4 },
    ];
    expect(matchChildReplyForGoal(msgs, '第2次调查目录权限详情')).toBe('第2次结论：目录权限正常');
    expect(matchChildReplyForGoal(msgs, '')).toBeNull();
  });
});

describe('DelegateCard 标签复用恢复与模型展示', () => {
  it('标签被后续委派复用且历史输出截断时：不退化为 CLI Agents、展示 CLI+模型、且展开恢复匹配回复', async () => {
    const ipc = setupIpc(
      [reusedTab()],
      [
        {
          id: 'u1',
          role: 'user',
          content: '你在帮 Nomi 完成任务。\n目标：第2次调查：检查目录权限和最近 PNG 列表',
          timestamp: 1,
        },
        {
          id: 'a1',
          role: 'assistant',
          content: '第2次完整汇报：共发现 12 张近期 PNG。',
          timestamp: 2,
        },
        {
          id: 'u2',
          role: 'user',
          content: '你在帮 Nomi 完成任务。\n目标：第4次调查：检查二进制里的字符串',
          timestamp: 3,
        },
        {
          id: 'a2',
          role: 'assistant',
          content: '第4次完整汇报：找到 4 个二进制文件。',
          timestamp: 4,
        },
      ],
      {
        taskId: 'tab-shared',
        cli: 'codex',
        status: 'done',
        summary: '绝不能串台到第4次的结果',
        filesVerified: false,
        approvals: { asked: 0, denied: 0, timedOut: 0 },
        durationMs: 1000,
      },
    );
    const call: ToolCall = {
      id: 'call-2',
      name: 'delegate_to_cli',
      status: 'done',
      // 模拟历史 400 字硬截断（破坏 JSON 且连 report 都没留全）
      input: '{"cli":"codex","goal":"第2次调查：检查目录权限和最近 PNG 列表…',
      output:
        '{"ok":true,"data":{"taskId":"tab-shared","cli":"codex","status":"done","tabId":"tab-sh…',
      startedAt: 1,
      endedAt: 26000,
    };
    const r = render(
      <HarnessTabsProvider>
        <DelegateCard call={call} />
      </HarnessTabsProvider>,
    );
    await waitFor(() => {
      expect(r.getByTestId('delegate-card').textContent).not.toContain('CLI Agents');
    });
    // 展示使用了什么 CLI 和模型
    await waitFor(() => {
      const used = r.getByTestId('delegate-used').textContent ?? '';
      expect(used).toContain('Codex');
      expect(used).toContain('Tifa-6.1-sol');
    });
    // 展开区恢复第2次自己的完整回复，而不是空白或第4次内容
    await waitFor(() => {
      const summary = r.getByTestId('delegate-summary').textContent ?? '';
      expect(summary).toContain('第2次完整汇报：共发现 12 张近期 PNG');
      expect(summary).not.toContain('第4次');
      expect(summary).not.toContain('串台');
    });
    // 防串台：历史截断且标签已复用时不查询 delegate.status(tab-shared)
    expect(ipc.invoke).not.toHaveBeenCalledWith('delegate.status', { taskId: 'tab-shared' });
  });

  it('无可用汇报与匹配回复时，展开区显示非空白提示并提供查看对话入口', async () => {
    setupIpc([reusedTab()], []);
    const call: ToolCall = {
      id: 'call-3',
      name: 'delegate_to_cli',
      status: 'done',
      input: '{"context":"截断的上下文导致没有 goal…',
      output: '{"ok":true,"data":{"taskId":"tab-shared…',
      startedAt: 1,
      endedAt: 110000,
    };
    const r = render(
      <HarnessTabsProvider>
        <DelegateCard call={call} />
      </HarnessTabsProvider>,
    );
    await waitFor(() => {
      expect(r.getByTestId('delegate-report-empty')).toBeTruthy();
    });
    expect(r.getByTestId('delegate-card').textContent).not.toContain('CLI Agents');
    expect(r.getByTestId('delegate-used').textContent).toContain('Codex');
  });
});
