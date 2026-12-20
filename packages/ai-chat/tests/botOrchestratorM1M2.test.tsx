// @vitest-environment happy-dom
import { t } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/services/api', () => ({
  hasTransport: () => false,
  api: {
    project: {
      list: vi.fn().mockResolvedValue([]),
      create: vi.fn(),
      update: vi.fn(),
      remove: vi.fn(),
      rulesList: vi.fn().mockResolvedValue([]),
      ruleRead: vi.fn(),
      ruleWrite: vi.fn(),
      ruleDelete: vi.fn(),
      skillsList: vi.fn().mockResolvedValue([]),
      skillRead: vi.fn(),
      skillSave: vi.fn(),
      skillDelete: vi.fn(),
    },
    projectChanged: vi.fn(() => () => {}),
    bots: {
      list: vi.fn().mockResolvedValue([]),
      listManualScopes: vi.fn().mockResolvedValue([]),
      revokeManualScope: vi.fn().mockResolvedValue(true),
    },
  },
}));

import { BotSettingsDrawer } from '../src/components/Bots/BotSettingsDrawer';
import { NodeActionForms } from '../src/components/Bots/DagEditor/NodeActionForms';
import type { BotSpec, DAGNode, HITLInboxItem } from '../src/components/Bots/DagEditor/types';
import { InboxPanel } from '../src/components/Bots/InboxPanel';
import { ThreadItem } from '../src/components/Sidebar/SidebarRows';
import type { Meta } from '../src/components/Sidebar/types';
import { __resetProjectsForTest, __setProjectsForTest } from '../src/services/projects';

function sampleBot(overrides: Partial<BotSpec> = {}): BotSpec {
  const base: BotSpec = {
    id: 'bot-orch-1',
    name: 'Orchestrator Bot',
    enabled: true,
    triggers: [{ id: 'tr-1', kind: 'manual', enabled: true, config: {} }],
    playbook: {
      nodes: [
        { id: 'n_trig', type: 'trigger', label: 'Trigger', config: {} },
        {
          id: 'n_reply',
          type: 'llm',
          label: 'Reply',
          config: { prompt: '{{ trigger.payload.message }}' },
        },
      ],
      edges: [{ id: 'e1', source: 'n_trig', target: 'n_reply' }],
    },
    capabilities: {
      allowedTools: ['kb_search'],
      safeOutputs: [],
    },
    budget: {
      maxStepsPerRun: 12,
      maxLoopIterations: 3,
      maxHops: 2,
    },
    schedulePolicy: {
      timezone: 'UTC',
      quietHoursStart: '',
      quietHoursEnd: '',
      maxRunsPerDay: 10,
      cooldownSec: 0,
      maxConcurrentRuns: 1,
    },
    createdAt: 1,
    updatedAt: 1,
  };
  return { ...base, ...overrides };
}

afterEach(() => {
  cleanup();
  __resetProjectsForTest([]);
});

describe('M1 & M2 Orchestrator UI flows', () => {
  it('toggles orthogonal projectOps and delegation switches without wiping allowedTools', () => {
    __setProjectsForTest([
      {
        id: 'proj-a',
        name: 'repo-a',
        primary: '/work/repo-a',
        folders: ['/work/repo-a'],
        createdAt: 1,
        updatedAt: 1,
      },
    ]);
    let draft = sampleBot();
    const onUpdateDraft = vi.fn((updater: (prev: BotSpec) => BotSpec) => {
      draft = updater(draft);
    });

    const { rerender } = render(
      <BotSettingsDrawer
        open
        draftBot={draft}
        connectors={[]}
        displayedEnabled
        dirty={false}
        botTab="settings"
        busy={false}
        runsCount={0}
        ledgerCount={0}
        dlqCount={0}
        onClose={() => {}}
        onUpdateDraft={onUpdateDraft}
        onToggleEnabled={() => {}}
        onSave={() => {}}
        onTestRun={() => {}}
        onSelectTab={() => {}}
        onBackToHub={() => {}}
        onOpenConnectors={() => {}}
        onDeleteBot={async () => {}}
      />,
    );

    const projectOpsSwitch = screen.getByTestId('bot-grant-project-ops');
    const delegationSwitch = screen.getByTestId('bot-grant-delegation');
    expect(projectOpsSwitch.getAttribute('aria-checked')).toBe('true');
    expect(delegationSwitch.getAttribute('aria-checked')).toBe('true');

    fireEvent.click(projectOpsSwitch);
    expect(draft.capabilities.projectOps).toBe(false);
    expect(draft.capabilities.allowedTools).toEqual(['kb_search']);

    rerender(
      <BotSettingsDrawer
        open
        draftBot={draft}
        connectors={[]}
        displayedEnabled
        dirty
        botTab="settings"
        busy={false}
        runsCount={0}
        ledgerCount={0}
        dlqCount={0}
        onClose={() => {}}
        onUpdateDraft={onUpdateDraft}
        onToggleEnabled={() => {}}
        onSave={() => {}}
        onTestRun={() => {}}
        onSelectTab={() => {}}
        onBackToHub={() => {}}
        onOpenConnectors={() => {}}
        onDeleteBot={async () => {}}
      />,
    );

    fireEvent.click(screen.getByTestId('bot-grant-delegation'));
    expect(draft.capabilities.delegation).toBe(false);
    expect(draft.capabilities.projectOps).toBe(false);
    expect(draft.capabilities.allowedTools).toEqual(['kb_search']);
  });

  it('renders multi-project review HITL card and resolves approve, reject_with_feedback, and abort', async () => {
    const onResolve = vi.fn().mockResolvedValue(undefined);
    const item: HITLInboxItem = {
      id: 'hitl-mp-1',
      botId: 'bot-orch-1',
      runId: 'run-mp-1',
      nodeId: 'n_reply',
      title: String(t('ui.bots.work-multi-project-review')),
      targetAction: 'bot.multi_project_review',
      status: 'pending',
      provenance: {
        triggerKind: 'manual',
        summary: 'Apply cross-repo updates to repo-a and repo-b',
        tainted: false,
      },
      impactDiff: {
        summary: 'Ready to merge worktrees',
        aggregateStatus: 'partially_applied',
        projects: [
          {
            projectId: 'proj-a',
            projectName: 'repo-a',
            baseBranch: 'main',
            branchName: 'bot-runmp1-repo-a',
            status: 'isolated',
            changedFiles: ['a.txt'],
            changedFileCount: 1,
            testSummary: 'go test ok',
          },
          {
            projectId: 'proj-b',
            projectName: 'repo-b',
            baseBranch: 'main',
            branchName: 'bot-runmp1-repo-b',
            status: 'conflict_preserved',
            changedFiles: ['b.txt'],
            changedFileCount: 1,
            conflictMsg: 'main tree has uncommitted changes',
          },
        ],
      },
      allowedActions: ['approve', 'reject_with_feedback', 'abort'],
      createdAt: 1000,
    };

    render(<InboxPanel items={[item]} onResolve={onResolve} />);

    const card = screen.getByTestId('multi-project-review-card');
    expect(card.textContent).toContain('repo-a');
    expect(card.textContent).toContain('repo-b');
    expect(card.textContent).toContain('a.txt');
    expect(card.textContent).toContain('b.txt');
    expect(card.textContent).toContain('go test ok');
    expect(card.textContent).toContain('main tree has uncommitted changes');

    fireEvent.click(
      screen.getByRole('button', { name: String(t('ui.bots.multi-project-retry-apply')) }),
    );
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('hitl-mp-1', { action: 'approve' });
    });

    fireEvent.click(
      screen.getByRole('button', { name: String(t('ui.bots.multi-project-keep-branch-complete')) }),
    );
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('hitl-mp-1', {
        action: 'approve',
        payload: { mode: 'keep_branch' },
      });
    });

    const fbInput = screen.getByPlaceholderText(String(t('ui.bots.reject-feedback-placeholder')));
    fireEvent.change(fbInput, { target: { value: 'split repo-b patch' } });
    fireEvent.click(screen.getByRole('button', { name: String(t('ui.bots.action-reject')) }));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('hitl-mp-1', {
        action: 'reject_with_feedback',
        feedback: 'split repo-b patch',
      });
    });

    fireEvent.click(screen.getByRole('button', { name: String(t('ui.bots.action-abort')) }));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('hitl-mp-1', { action: 'abort' });
    });
  });

  it('edits DAG agent driver and projectId selects cleanly', () => {
    __setProjectsForTest([
      {
        id: 'proj-a',
        name: 'repo-a',
        primary: '/work/repo-a',
        folders: ['/work/repo-a'],
        createdAt: 1,
        updatedAt: 1,
      },
      {
        id: 'proj-b',
        name: 'repo-b',
        primary: '/work/repo-b',
        folders: ['/work/repo-b'],
        createdAt: 2,
        updatedAt: 2,
      },
    ]);

    const node: DAGNode = {
      id: 'n_agent',
      type: 'agent',
      label: 'Worker',
      config: { driver: 'nomi', projectId: 'proj-a', brief: 'Refactor module' },
    };
    let cfg: Record<string, unknown> = { ...(node.config ?? {}) };
    const setCfg = vi.fn((patch: Record<string, unknown>) => {
      cfg = { ...cfg, ...patch };
    });

    render(
      <NodeActionForms
        node={node}
        cfg={cfg}
        setCfg={setCfg}
        jsonDrafts={{}}
        setJsonDrafts={() => {}}
        numDrafts={{}}
        setNumDrafts={() => {}}
        setJsonErr={() => {}}
      />,
    );

    const driverSelect = screen.getByTestId('node-agent-driver-n_agent') as HTMLSelectElement;
    const projectSelect = screen.getByTestId('node-agent-project-n_agent') as HTMLSelectElement;
    expect(driverSelect.value).toBe('nomi');
    expect(projectSelect.value).toBe('proj-a');

    fireEvent.change(driverSelect, { target: { value: 'claude' } });
    expect(setCfg).toHaveBeenLastCalledWith({ driver: 'claude' });

    fireEvent.change(driverSelect, { target: { value: 'builtin' } });
    expect(setCfg).toHaveBeenLastCalledWith({ driver: '' });

    fireEvent.change(projectSelect, { target: { value: 'proj-b' } });
    expect(setCfg).toHaveBeenLastCalledWith({ projectId: 'proj-b' });
  });

  it('displays botOrigin badge on sidebar thread rows only when botOrigin is present', () => {
    const baseMeta: Meta = {
      id: 'bot_nomi_task1',
      name: 'Release audit',
      backend: 'nomi',
      createdAt: 1,
      updatedAt: 1,
      botOrigin: {
        botId: 'bot-orch-1',
        botName: 'Release Bot',
        runId: 'run-1',
        nodeId: 'n_reply',
        taskId: 'task-1',
      },
    };

    const { rerender } = render(
      <ThreadItem c={baseMeta} active={false} onOpen={() => {}} onCtx={() => {}} />,
    );

    const badge = screen.getByTestId('thread-bot-origin-badge');
    expect(badge.textContent).toBe(t('ui.bots.bot-origin-badge', 'Release Bot'));

    rerender(
      <ThreadItem
        c={{ ...baseMeta, id: 'conv-regular', botOrigin: undefined }}
        active={false}
        onOpen={() => {}}
        onCtx={() => {}}
      />,
    );
    expect(screen.queryByTestId('thread-bot-origin-badge')).toBeNull();
  });
});
