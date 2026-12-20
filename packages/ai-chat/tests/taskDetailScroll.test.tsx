// @vitest-environment happy-dom
/** 任务详情抽屉滚动边界：长验收摘要 / 等待说明不应挤出按钮与 Tab 区 */
import { readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { TasksPage } from '../src/components/Tasks/TasksPage';

import { installFakeApi, resetFakeApi, type FakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/components/ConfirmDialog', () => import('./helpers/confirmViaWindow'));

const T0 = 1_800_000_000_000;
const longSummary = Array.from(
  { length: 60 },
  (_, i) => `第 ${i + 1} 行：非常长的验收摘要内容`,
).join('\n');

const longTask = {
  id: 'task_long',
  title: '长摘要待验收任务',
  goal: '完成重构并给出详细报告',
  status: 'awaiting_accept',
  origin: { createdBy: 'user', createdAt: T0 },
  trigger: { kind: 'manual' },
  executor: { kind: 'cli', cli: 'claude', cwd: '/repo' },
  grant: { version: 1, level: 2, paths: ['/repo'], connections: [], grantedAt: T0 },
  budget: { maxRetries: 3 },
  acceptance: 'user',
  enabled: true,
  gen: 1,
  consecutiveFailures: 0,
  updatedAt: T0,
};

let fake: FakeApi;
beforeEach(() => {
  localStorage.removeItem('nomi.tasks.view');
  fake = installFakeApi({
    'tasks.list': () => ({ tasks: [longTask], legacy: [] }),
    'tasks.get': () => ({
      task: longTask,
      attempts: [
        {
          id: 'att_long',
          gen: 1,
          cause: { kind: 'manual' },
          status: 'awaiting_accept',
          startedAt: T0,
          usage: { inputTokens: 100, outputTokens: 50, costKnown: false },
          result: { summary: longSummary, artifacts: [] },
        },
      ],
    }),
    'tasks.journal': () => [],
    'harness.state': () => ({ bins: { claude: '/bin/claude' } }),
    'harness.recentCwds': () => ['/repo'],
  });
});

afterEach(() => {
  cleanup();
  resetFakeApi();
  vi.restoreAllMocks();
});

describe('任务详情滚动约束', () => {
  it('CSS 对 .detailAlerts 与长摘要 / 等待说明启用滚动与高度上限', () => {
    const cssPath = resolve(
      dirname(fileURLToPath(import.meta.url)),
      '../src/components/Tasks/index.module.css',
    );
    const css = readFileSync(cssPath, 'utf8');

    const block = (selector: string) => {
      const idx = css.indexOf(`${selector} {`);
      expect(idx, `missing CSS rule ${selector}`).toBeGreaterThanOrEqual(0);
      const end = css.indexOf('}', idx);
      return css.slice(idx, end + 1);
    };

    const alertsBlock = block('.detailAlerts');
    expect(alertsBlock).toContain('flex: 0 1 auto;');
    expect(alertsBlock).toContain('min-height: 0;');
    expect(alertsBlock).toContain('max-height:');
    expect(alertsBlock).toContain('overflow-y: auto;');

    const alertActionBlock = block('.detailAlerts .action');
    expect(alertActionBlock).toContain('flex: none;');

    const alertTextBlock = block('.detailAlerts .waitDetail,\n.detailAlerts .result');
    expect(alertTextBlock).toContain('max-height:');
    expect(alertTextBlock).toContain('overflow-y: auto;');

    const baseResultBlock = block('.waitDetail,\n.result');
    expect(baseResultBlock).toContain('overflow-wrap: anywhere;');
  });

  it('长摘要待验收任务渲染验收卡片、操作按钮与双 Tab', async () => {
    render(<TasksPage active onBack={vi.fn()} onOpenSchedule={vi.fn()} />);
    await act(() => fake.settle());

    fireEvent.click(screen.getByTestId('task-task_long'));
    await act(() => fake.settle());

    expect(screen.getByTestId('task-accept-card')).toBeTruthy();
    expect(screen.getByTestId('task-accept')).toBeTruthy();
    expect(screen.getByTestId('task-reject')).toBeTruthy();
    expect(screen.getByTestId('task-tab-conversation')).toBeTruthy();
    expect(screen.getByTestId('task-tab-settings')).toBeTruthy();
  });
});
