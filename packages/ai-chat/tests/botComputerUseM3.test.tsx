// @vitest-environment happy-dom
import { t } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const computerStateMock = vi.fn().mockResolvedValue({
  sandboxSupported: false,
  isolation: { kind: 'none', supported: false, headless: false, supportsPointer: false },
});
const computerActiveMock = vi.fn().mockResolvedValue({ active: [] as string[] });

vi.mock('../src/services/api', () => ({
  hasTransport: () => true,
  api: {
    on: vi.fn(() => () => {}),
    computer: {
      state: (...args: unknown[]) => computerStateMock(...args),
      active: (...args: unknown[]) => computerActiveMock(...args),
    },
    project: {
      list: vi.fn().mockResolvedValue([]),
      create: vi.fn(),
      update: vi.fn(),
      remove: vi.fn(),
    },
    projectChanged: vi.fn(() => () => {}),
    bots: {
      list: vi.fn().mockResolvedValue([]),
      listManualScopes: vi.fn().mockResolvedValue([]),
      revokeManualScope: vi.fn().mockResolvedValue(true),
    },
  },
}));

import { BotRunsPanel } from '../src/components/Bots/BotRunsPanel';
import { BotSettingsDrawer } from '../src/components/Bots/BotSettingsDrawer';
import type { BotRun, BotSpec, HITLInboxItem } from '../src/components/Bots/DagEditor/types';
import { InboxPanel } from '../src/components/Bots/InboxPanel';
import { __resetProjectsForTest } from '../src/services/projects';

function sampleBot(overrides: Partial<BotSpec> = {}): BotSpec {
  return {
    id: 'bot-cu-ui',
    name: 'Desktop UI Bot',
    enabled: true,
    triggers: [{ id: 'tr-1', kind: 'manual', enabled: true, config: {} }],
    playbook: {
      nodes: [
        { id: 'n_trig', type: 'trigger', label: 'Trigger', config: {} },
        { id: 'n_reply', type: 'llm', label: 'Reply', config: { prompt: 'hi' } },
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
    ...overrides,
  };
}

afterEach(() => {
  cleanup();
  __resetProjectsForTest([]);
  computerStateMock.mockClear();
  computerActiveMock.mockReset();
  computerActiveMock.mockResolvedValue({ active: [] });
});

describe('M3 Bot Computer Use UI', () => {
  it('toggles allowAx and allowPointer orthogonally and warns on unattended triggers without sandbox', async () => {
    let draft = sampleBot({
      triggers: [{ id: 'tr-sched', kind: 'schedule', enabled: true, config: {} }],
    });
    const onUpdateDraft = vi.fn((updater: (prev: BotSpec) => BotSpec) => {
      draft = updater(draft);
    });
    const makeProps = () => ({
      open: true,
      draftBot: draft,
      connectors: [],
      displayedEnabled: true,
      dirty: true,
      botTab: 'settings' as const,
      busy: false,
      runsCount: 0,
      ledgerCount: 0,
      dlqCount: 0,
      onClose: () => {},
      onUpdateDraft,
      onToggleEnabled: () => {},
      onSave: () => {},
      onTestRun: () => {},
      onSelectTab: () => {},
      onBackToHub: () => {},
      onOpenConnectors: () => {},
      onDeleteBot: async () => {},
    });

    const { rerender } = render(<BotSettingsDrawer {...makeProps()} />);

    const axSwitch = screen.getByTestId('bot-grant-computer-ax');
    const ptrSwitch = screen.getByTestId('bot-grant-computer-pointer');
    expect(axSwitch.getAttribute('aria-checked')).toBe('false');
    expect(ptrSwitch.getAttribute('aria-checked')).toBe('false');

    fireEvent.click(axSwitch);
    expect(draft.capabilities.computer?.allowAx).toBe(true);
    expect(draft.capabilities.computer?.allowPointer).toBeUndefined();
    expect(draft.capabilities.allowedTools).toEqual(['kb_search']);

    rerender(<BotSettingsDrawer {...makeProps()} />);
    expect(screen.getByTestId('bot-computer-isolation-hint').textContent).toContain(
      t('ui.bots.computer-isolation-unsupported'),
    );

    fireEvent.click(screen.getByTestId('bot-grant-computer-pointer'));
    expect(draft.capabilities.computer?.allowAx).toBe(true);
    expect(draft.capabilities.computer?.allowPointer).toBe(true);
  });

  it('renders bot.desktop_handoff card and resolves continue, reply, and abort', async () => {
    const onResolve = vi.fn().mockResolvedValue(undefined);
    const item: HITLInboxItem = {
      id: 'hitl-dh-1',
      botId: 'bot-cu-ui',
      runId: 'run-dh-1',
      nodeId: 'n_reply',
      title: String(t('ui.bots.work-desktop-handoff')),
      targetAction: 'bot.desktop_handoff',
      status: 'pending',
      provenance: {
        triggerKind: 'manual',
        summary: 'Paused for 2FA',
        tainted: false,
      },
      impactDiff: {
        app: 'Notes',
        reason: 'Please complete the password prompt on desktop',
        operation: 'computer_type',
        plan: ['Open app', 'Enter password'],
        completed: 1,
      },
      allowedActions: ['approve', 'reject_with_feedback', 'abort'],
      createdAt: 1000,
    };

    render(<InboxPanel items={[item]} onResolve={onResolve} />);

    const card = screen.getByTestId('desktop-handoff-card');
    expect(card.textContent).toContain('Notes');
    expect(card.textContent).toContain('Please complete the password prompt on desktop');

    fireEvent.click(screen.getByRole('button', { name: String(t('ui.bots.work-continue')) }));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('hitl-dh-1', { action: 'approve' });
    });

    const fbInput = screen.getByPlaceholderText(String(t('ui.bots.work-feedback')));
    fireEvent.change(fbInput, { target: { value: 'Unlocked already' } });
    fireEvent.click(screen.getByRole('button', { name: String(t('ui.bots.work-reply')) }));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('hitl-dh-1', {
        action: 'reject_with_feedback',
        feedback: 'Unlocked already',
      });
    });

    fireEvent.click(screen.getByRole('button', { name: String(t('ui.bots.action-abort')) }));
    await waitFor(() => {
      expect(onResolve).toHaveBeenCalledWith('hitl-dh-1', { action: 'abort' });
    });
  });

  it('shows live desktop phase and handoff badges in BotRunsPanel', async () => {
    computerActiveMock.mockResolvedValue({ active: ['Bot · DevBot'] });
    const runs: BotRun[] = [
      {
        id: 'run-acting-1234',
        botId: 'bot-cu-ui',
        status: 'running',
        triggerKind: 'manual',
        createdAt: 1000,
      },
      {
        id: 'run-handoff-5678',
        botId: 'bot-cu-ui',
        status: 'waiting_approval',
        triggerKind: 'manual',
        createdAt: 2000,
      },
    ];
    const inbox: HITLInboxItem[] = [
      {
        id: 'hitl-dh-2',
        botId: 'bot-cu-ui',
        runId: 'run-handoff-5678',
        nodeId: 'n_reply',
        targetAction: 'bot.desktop_handoff',
        status: 'pending',
        provenance: { triggerKind: 'manual', tainted: false },
        impactDiff: { app: 'Notes', reason: '2FA needed' },
        createdAt: 2000,
      },
    ];

    render(
      <BotRunsPanel
        runs={runs}
        botName="DevBot"
        inbox={inbox}
        busy={false}
        onOpenConnectors={() => {}}
        onOpenSettings={() => {}}
        onSwitchToDag={() => {}}
        onInspectXRay={() => {}}
        onCancelRun={() => {}}
      />,
    );

    await waitFor(() => {
      expect(screen.getByTestId('bot-desktop-active').textContent).toContain(
        String(t('ui.bots.desktop-agent-active')),
      );
    });
    expect(screen.getByText(String(t('ui.bots.desktop-phase-acting')))).toBeTruthy();
    expect(screen.getByText(String(t('ui.bots.desktop-phase-handoff', 'Notes')))).toBeTruthy();
  });
});
