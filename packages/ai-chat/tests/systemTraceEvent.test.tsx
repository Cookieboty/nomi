// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';

import { ToolTimeline } from '../src/components/Conversation/ToolTimeline';
import type { HarnessTraceEvent } from '../src/services/harnessClient';
import { layoutBody, planBody, planLength, sliceBody } from '../src/utils/convSegments';
import { splitMinimalTurnSections } from '../src/utils/minimalTurn';
import { shapeTimeline } from '../src/utils/timelineShape';
import { buildTimeline, hasRunning, reduceTrace } from '../src/utils/toolTrace';

afterEach(cleanup);

describe('system trace event', () => {
  it('threads through reduceTrace, buildTimeline, shapeTimeline, and minimalTurn without inflating stepCount or passthrough', () => {
    const events: HarnessTraceEvent[] = [
      {
        type: 'tool',
        id: 't1',
        name: 'bash',
        status: 'done',
        input: '{"command":"pnpm test"}',
        at: 100,
        endedAt: 200,
        textAt: 0,
      },
      {
        type: 'system',
        tag: 'memory',
        text: '已清理超限子进程（8.6 GB / 上限 8.0 GB）',
        detail: 'node(1234):5.2 GB, vitest(5678):3.4 GB',
        at: 210,
        textAt: 0,
      },
      {
        type: 'tool',
        id: 't2',
        name: 'bash',
        status: 'done',
        input: '{"command":"pnpm test --maxWorkers=2"}',
        at: 220,
        endedAt: 320,
        textAt: 0,
      },
    ];

    const entries = reduceTrace(events);
    expect(entries.some((e) => e.type === 'system')).toBe(true);

    const items = buildTimeline(entries);
    expect(hasRunning(items)).toBe(false);
    expect(items.filter((it) => it.type === 'system')).toHaveLength(1);

    // shapeTimeline 应保留 system 事件不被合并进活动组
    const shaped = shapeTimeline(items, 'normal');
    expect(shaped.filter((it) => it.type === 'system')).toHaveLength(1);

    // minimalTurn 中 system 事件不计入 stepCount，也不进入 passthrough（随折叠过程留痕）
    const layout = layoutBody(entries);
    const plan = planBody(layout, planLength(layout, 12));
    const segments = sliceBody('已完成全部检查。', plan);
    const sections = splitMinimalTurnSections(segments);
    expect(sections).toHaveLength(1);
    expect(sections[0]!.split.stepCount).toBe(2);
    expect(sections[0]!.split.passthrough).toHaveLength(0);
    expect(
      sections[0]!.split.collapsed.some(
        (seg) => seg.type === 'activity' && seg.items.some((it) => it.type === 'system'),
      ),
    ).toBe(true);
  });

  it('renders expandable row when detail is present and static row when detail is absent', () => {
    const withDetail = buildTimeline(
      reduceTrace([
        {
          type: 'system',
          tag: 'memory',
          text: '已清理超限子进程（8.6 GB / 上限 8.0 GB）',
          detail: 'node(1234):5.2 GB',
          at: 100,
        },
      ]),
    );
    const { rerender } = render(<ToolTimeline items={withDetail} rawOrder />);

    const row = screen.getByTestId('trace-system-event');
    expect(row.getAttribute('data-tag')).toBe('memory');
    expect(row.textContent).toContain('内存保护');
    expect(row.textContent).toContain('已清理超限子进程（8.6 GB / 上限 8.0 GB）');
    expect(screen.queryByTestId('trace-system-detail')).toBeNull();

    const btn = row.querySelector('button');
    expect(btn).not.toBeNull();
    expect(btn?.getAttribute('aria-expanded')).toBe('false');
    fireEvent.click(btn!);
    expect(btn?.getAttribute('aria-expanded')).toBe('true');
    expect(screen.getByTestId('trace-system-detail').textContent).toBe('node(1234):5.2 GB');

    const withoutDetail = buildTimeline(
      reduceTrace([
        {
          type: 'system',
          tag: 'info',
          text: '已切换为低内存模式',
          at: 200,
        },
      ]),
    );
    rerender(<ToolTimeline items={withoutDetail} rawOrder />);
    const staticRow = screen.getByTestId('trace-system-event');
    expect(staticRow.querySelector('button')).toBeNull();
    expect(staticRow.textContent).toContain('已切换为低内存模式');
  });
});
