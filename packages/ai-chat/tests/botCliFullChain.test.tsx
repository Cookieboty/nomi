// @vitest-environment happy-dom
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import React from 'react';
import { describe, expect, it, vi } from 'vitest';

import { applyBotRuntime, readBotRuntime } from '../src/components/Bots/botDefaults';
import { BotWorkflowDialog } from '../src/components/Bots/BotWorkflowDialog';
import { BotWorkspacePanel } from '../src/components/Bots/BotWorkspacePanel';
import type { BotSpec } from '../src/components/Bots/DagEditor/types';
import type { BotsDataController } from '../src/components/Bots/useBotsData';

vi.mock('../src/components/Bots/DagEditor/DagEditor', () => ({
  DagEditor: ({
    onGenerateFromPrompt,
  }: {
    onGenerateFromPrompt?: (prompt: string) => Promise<void> | void;
  }) => (
    <button
      type="button"
      data-testid="mock-dag-nl-generate"
      onClick={() => void onGenerateFromPrompt?.('Add approval step')}
    >
      Generate
    </button>
  ),
}));

const multiNodeBot: BotSpec = {
  id: 'bot-cli-1',
  name: 'CLI Digest',
  enabled: true,
  triggers: [{ id: 'tr1', kind: 'manual', enabled: true }],
  schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
  playbook: {
    schemaVersion: 1,
    nodes: [
      { id: 't1', type: 'trigger', label: 'Start', position: { x: 0, y: 0 } },
      {
        id: 'l1',
        type: 'llm',
        label: 'Draft',
        position: { x: 200, y: 0 },
        config: { prompt: 'a' },
      },
      {
        id: 'l2',
        type: 'llm',
        label: 'Polish',
        position: { x: 400, y: 0 },
        config: { prompt: 'b' },
      },
    ],
    edges: [
      { id: 'e1', source: 't1', target: 'l1' },
      { id: 'e2', source: 'l1', target: 'l2' },
    ],
  },
  capabilities: {},
  budget: { maxStepsPerRun: 30, maxLoopIterations: 5, maxHops: 5 },
};

describe('CLI-backed Bots full-chain frontend wiring', () => {
  it('persists and reads top-level runtime on multi-node bots', () => {
    const updated = applyBotRuntime(multiNodeBot, {
      kind: 'cli',
      cli: 'codex',
      source: 'local',
      model: 'gpt-5-codex',
      reasoningEffort: 'high',
    });
    expect(updated.runtime).toEqual({
      kind: 'cli',
      cli: 'codex',
      source: 'local',
      model: 'gpt-5-codex',
      reasoningEffort: 'high',
    });
    expect(updated.capabilities.allowedCustomAgents).toEqual(['codex']);
    expect(readBotRuntime(updated)).toEqual({
      kind: 'cli',
      cli: 'codex',
      source: 'local',
      model: 'gpt-5-codex',
      reasoningEffort: 'high',
    });
  });

  it('preserves backend-resolved CLI runtime when confirming BotWorkflowDialog', async () => {
    const onCreate = vi.fn(async () => undefined);
    const onGenerate = vi.fn(async () => ({
      bot: {
        ...multiNodeBot,
        runtime: { kind: 'cli' as const, cli: 'claude', source: 'local' as const },
      },
      validation: { valid: true, issues: [] },
    }));

    render(
      <BotWorkflowDialog
        initialRuntime={{ kind: 'nomi', modelRef: null }}
        initialPrompt="Summarize daily notes"
        initialName="Daily CLI"
        connectors={[]}
        busy={false}
        onClose={() => undefined}
        onGenerate={onGenerate}
        onCreate={onCreate}
        onOpenConnectors={() => undefined}
      />,
    );

    const dialog = within(screen.getByTestId('workflow-dialog'));
    fireEvent.click(dialog.getByTestId('workflow-generate'));
    await dialog.findByTestId('workflow-confirm');
    fireEvent.click(dialog.getByTestId('workflow-confirm'));

    await waitFor(() => {
      expect(onCreate).toHaveBeenCalledWith(
        expect.objectContaining({
          name: 'Daily CLI',
          runtime: { kind: 'cli', cli: 'claude', source: 'local' },
          capabilities: expect.objectContaining({
            allowedCustomAgents: ['claude'],
          }),
        }),
      );
    });
  });

  it('forwards the Bot CLI runtime from DagEditor canvas prompt generation', async () => {
    const generateFromPrompt = vi.fn(async () => ({
      bot: {
        ...multiNodeBot,
        runtime: { kind: 'cli' as const, cli: 'claude', source: 'local' as const },
      },
      validation: { valid: true, issues: [] },
    }));
    const cliBot: BotSpec = {
      ...multiNodeBot,
      runtime: { kind: 'cli', cli: 'claude', source: 'local' },
    };
    const data = {
      runs: [],
      inbox: [],
      ledger: [],
      boards: [],
      bots: [cliBot],
      connectors: [],
      generateFromPrompt,
      triggerManual: vi.fn(),
      getRunDetail: vi.fn(),
      cancelRun: vi.fn(),
      resolveInbox: vi.fn(),
      updateBot: vi.fn(),
      upsertLedger: vi.fn(),
      deleteLedger: vi.fn(),
      replayDlq: vi.fn(),
      dismissDlq: vi.fn(),
      replayFromStep: vi.fn(),
      createConnector: vi.fn(),
    } as unknown as BotsDataController;

    render(
      <BotWorkspacePanel
        draftBot={cliBot}
        activeBot={cliBot}
        effectiveBotId={cliBot.id!}
        displayedEnabled
        dirty={false}
        botTab="dag"
        settingsOpen={false}
        busy={false}
        data={data}
        botDlq={[]}
        issues={[]}
        scopedRunDetail={null}
        onBackToHub={() => undefined}
        onSelectTab={() => undefined}
        onSetSettingsOpen={() => undefined}
        onUpdateDraft={() => undefined}
        onToggleEnabled={() => undefined}
        onScheduleValidate={() => undefined}
        onCreateBlankBot={() => undefined}
        onOpenTemplates={() => undefined}
        onDeleteBot={async () => undefined}
        onClearDraft={() => undefined}
        onSetIssues={() => undefined}
        onSetRunDetail={() => undefined}
        onOpenHITL={() => undefined}
        onOpenConnectors={() => undefined}
        runSafe={async (fn) => {
          await fn();
        }}
      />,
    );

    fireEvent.click(await screen.findByTestId('mock-dag-nl-generate'));
    await waitFor(() => {
      expect(generateFromPrompt).toHaveBeenCalledWith(
        'Add approval step',
        undefined,
        expect.objectContaining({ kind: 'cli', cli: 'claude', source: 'local' }),
      );
    });
  });
});
