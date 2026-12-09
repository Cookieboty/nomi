// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { PermissionCard } from '../src/components/Conversation/PermissionCard';
import { ApprovalCard } from '../src/components/ManagedRuntimeDock/ApprovalCard';
import {
  ManagedRuntimePanel,
  type ManagedRuntimeView,
} from '../src/components/ManagedRuntimeDock/panel';
import { acpCommandsToSlashCommands } from '../src/slash/acpCommands';
import { buildRegistry } from '../src/slash/registry';
import { applyLiveEvents } from '../src/utils/liveState';
import { classifyTool, diffsOf, reduceTrace } from '../src/utils/toolTrace';

afterEach(cleanup);

describe('ACP liveState extensions', () => {
  it('handles plan-removed, notice, commands, permission options, and working status', () => {
    const s1 = applyLiveEvents(
      undefined,
      [
        {
          tabId: 't1',
          type: 'plan',
          planId: 'p1',
          entries: [{ content: 'Step 1', status: 'in_progress' }],
        },
        { tabId: 't1', type: 'notice', tag: 'warn', text: 'Approaching quota' },
        {
          tabId: 't1',
          type: 'commands',
          commands: [{ name: 'audit', description: 'Audit code', hint: '[dir]' }],
        },
        {
          tabId: 't1',
          type: 'permission',
          id: 'perm-1',
          summary: 'Run rm',
          options: [
            { id: 'opt-allow', kind: 'allow_once', name: 'Allow once' },
            { id: 'opt-deny', kind: 'reject_once', name: 'Reject once' },
          ],
        },
        { tabId: 't1', type: 'status', kind: 'working', text: 'Analyzing repo' },
      ],
      1000,
    );

    expect(s1.trace).toHaveLength(1);
    expect(s1.notice).toEqual({ tag: 'warn', text: 'Approaching quota', at: 1000 });
    expect(s1.commands).toEqual([{ name: 'audit', description: 'Audit code', hint: '[dir]' }]);
    expect(s1.permissions?.[0]?.options).toHaveLength(2);
    expect(s1.status).toMatchObject({ kind: 'working', text: 'Analyzing repo' });

    const s2 = applyLiveEvents(s1, [{ tabId: 't1', type: 'plan-removed', planId: 'p1' }], 1050);
    expect(s2.trace).toHaveLength(0);
  });
});

describe('ACP toolTrace extensions', () => {
  it('updates running tool output, parses unified diff from output without stale cache, and classifies terminal', () => {
    expect(classifyTool('terminal')).toBe('command');

    const eStart = {
      type: 'tool' as const,
      id: 'tc-1',
      name: 'edit_file',
      status: 'start' as const,
      input: '{"file_path":"foo.ts"}',
    };
    const eChunk = {
      type: 'tool' as const,
      id: 'tc-1',
      name: 'edit_file',
      status: 'start' as const,
      output: '--- foo.ts\n+++ foo.ts\n@@ -1,1 +1,1 @@\n-old\n+new',
    };

    const entriesBefore = reduceTrace([eStart]);
    expect(entriesBefore[0]?.type).toBe('tool');
    if (entriesBefore[0]?.type !== 'tool') throw new Error('expected tool entry');
    expect(diffsOf(entriesBefore[0].call)).toEqual([]);

    const entriesAfter = reduceTrace([eStart, eChunk]);
    if (entriesAfter[0]?.type !== 'tool') throw new Error('expected tool entry');
    const diffs = diffsOf(entriesAfter[0].call);
    expect(diffs).toHaveLength(1);
    expect(diffs[0]?.file).toBe('foo.ts');
    expect(diffs[0]?.diff).toMatchObject({ added: 1, removed: 1 });
  });
});

describe('ACP multi-option permission cards and dynamic slash commands', () => {
  it('renders PermissionCard option buttons and forwards optionId', () => {
    const onReply = vi.fn();
    render(
      <PermissionCard
        summary="Edit file"
        options={[
          { id: 'allow-always', kind: 'allow_always', name: 'Always allow' },
          { id: 'reject-once', kind: 'reject_once', name: 'Reject once' },
        ]}
        onReply={onReply}
      />,
    );
    fireEvent.click(screen.getByTestId('conv-permission-option-allow-always'));
    expect(onReply).toHaveBeenCalledWith(true, 'allow-always');
    fireEvent.click(screen.getByTestId('conv-permission-option-reject-once'));
    expect(onReply).toHaveBeenCalledWith(false, 'reject-once');
  });

  it('renders ApprovalCard option buttons and ManagedRuntimePanel notice', () => {
    const onApprove = vi.fn();
    render(
      <ApprovalCard
        approvals={[
          {
            id: 'ap-opt',
            tool: 'run_shell',
            options: [
              { id: 'opt-1', kind: 'allow_once', name: 'Allow once' },
              { id: 'opt-2', kind: 'reject_always', name: 'Never allow' },
            ],
          },
        ]}
        onApprove={onApprove}
      />,
    );
    fireEvent.click(screen.getByTestId('managed-approval-option-ap-opt-opt-1'));
    expect(onApprove).toHaveBeenCalledWith('ap-opt', true, 'opt-1');
    fireEvent.click(screen.getByTestId('managed-approval-option-ap-opt-opt-2'));
    expect(onApprove).toHaveBeenCalledWith('ap-opt', false, 'opt-2');

    const view: ManagedRuntimeView = {
      supported: true,
      managed: true,
      backend: 'antigravity',
      phase: 'running',
      recovery: 'new',
      generation: 1,
      detail: '',
      choices: [],
      busy: true,
      notice: { tag: 'info', text: 'Sandbox active', at: 123 },
    };
    render(<ManagedRuntimePanel view={view} onResolve={vi.fn()} />);
    expect(screen.getByTestId('managed-runtime-notice').textContent).toBe('Sandbox active');
  });

  it('localizes Grok English HITL options, sorts allow_once first, deduplicates Execute title, and localizes risk', () => {
    const onApprove = vi.fn();
    render(
      <ApprovalCard
        approvals={[
          {
            id: 'ap-grok',
            tool: 'Execute `Invoke-RestMethod https://wttr.in/Beijing`',
            summary: 'Execute `Invoke-RestMethod https://wttr.in/Beijing`',
            risk: 'high',
            options: [
              {
                id: 'allow-bash',
                kind: 'allow_always',
                name: "Yes, and don't ask again for bash commands",
              },
              { id: 'allow-once', kind: 'allow_once', name: 'Yes, proceed' },
              {
                id: 'reject-guide',
                kind: 'reject_once',
                name: 'No, and tell Grok what to do differently',
              },
              {
                id: 'reject-cmd',
                kind: 'reject_always',
                name: "No, and don't ask again for this command",
              },
            ],
          },
        ]}
        onApprove={onApprove}
      />,
    );

    const card = screen.getByTestId('managed-approval-item-ap-grok');
    expect(card.textContent).toContain('执行命令');
    expect(screen.getByTestId('managed-approval-risk-ap-grok').textContent).toBe('高风险');
    expect(screen.getByTestId('managed-approval-preview-ap-grok').textContent).toBe(
      'Invoke-RestMethod https://wttr.in/Beijing',
    );
    expect(card.textContent).not.toContain('Yes, proceed');

    const optButtons = card.querySelectorAll('[data-testid^="managed-approval-option-ap-grok-"]');
    expect(Array.from(optButtons).map((el) => el.textContent)).toEqual([
      '允许一次',
      '始终允许执行命令',
      '拒绝并说明做法',
      '始终拒绝此命令',
    ]);

    fireEvent.click(screen.getByTestId('managed-approval-option-ap-grok-allow-once'));
    expect(onApprove).toHaveBeenCalledWith('ap-grok', true, 'allow-once');
    fireEvent.click(screen.getByTestId('managed-approval-option-ap-grok-reject-cmd'));
    expect(onApprove).toHaveBeenCalledWith('ap-grok', false, 'reject-cmd');
  });

  it('localizes Grok English options inside PermissionCard', () => {
    const onReply = vi.fn();
    render(
      <PermissionCard
        summary="Run bash command"
        options={[
          {
            id: 'allow-bash',
            kind: 'allow_always',
            name: "Yes, and don't ask again for bash commands",
          },
          { id: 'allow-once', kind: 'allow_once', name: 'Yes, proceed' },
          {
            id: 'reject-once',
            kind: 'reject_once',
            name: 'No, and tell Grok what to do differently',
          },
        ]}
        onReply={onReply}
      />,
    );

    const card = screen.getByTestId('conv-permission-card');
    const buttons = card.querySelectorAll('[data-testid^="conv-permission-option-"]');
    expect(Array.from(buttons).map((el) => el.textContent)).toEqual([
      '允许一次',
      '始终允许执行命令',
      '拒绝并说明做法',
    ]);
    fireEvent.click(screen.getByTestId('conv-permission-option-allow-once'));
    expect(onReply).toHaveBeenCalledWith(true, 'allow-once');
  });

  it('converts ACP dynamic commands and deduplicates via buildRegistry', () => {
    const dynamic = acpCommandsToSlashCommands([
      { name: '/audit', description: 'Run audit', hint: '[target]' },
      { name: 'audit', description: 'Duplicate ignored' },
    ]);
    expect(dynamic).toHaveLength(1);
    const reg = buildRegistry(dynamic);
    expect(reg[0]).toMatchObject({
      id: 'endpoint:audit',
      name: 'audit',
      label: '/audit',
      args: { hint: '[target]' },
    });
  });
});
