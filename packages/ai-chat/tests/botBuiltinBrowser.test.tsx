// @vitest-environment jsdom
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type * as ApiMod from '../src/services/api';

const mocks = vi.hoisted(() => ({
  handlers: new Map<string, (payload: unknown) => void>(),
  show: vi.fn(async () => ({ ok: true })),
  setRegion: vi.fn(async () => true),
  navigate: vi.fn(async () => true),
  reload: vi.fn(async () => true),
  close: vi.fn(async () => true),
  closeAll: vi.fn(async () => undefined),
  sync: vi.fn(async () => []),
  resume: vi.fn(async () => true),
}));

vi.mock('../src/services/api', async (importOriginal) => {
  const mod = await importOriginal<typeof ApiMod>();
  return {
    ...mod,
    hasTransport: () => true,
    api: {
      ...mod.api,
      on: (event: string, fn: (payload: unknown) => void) => {
        mocks.handlers.set(event, fn);
        return () => mocks.handlers.delete(event);
      },
      browserWindow: {
        show: mocks.show,
        setRegion: mocks.setRegion,
        navigate: mocks.navigate,
        reload: mocks.reload,
        close: mocks.close,
        closeAll: mocks.closeAll,
        sync: mocks.sync,
        resume: mocks.resume,
      },
      bots: {
        ...mod.api.bots,
        listManualScopes: vi.fn(async () => []),
        generateExample: vi.fn(async () => ({ input: 'hi', result: 'ok' })),
      },
    },
  };
});

import { BotChatPanel } from '../src/components/Bots/BotChatPanel';
import { BUILTIN_BROWSER_TOOLS, GENERAL_ASSISTANT_TOOLS } from '../src/components/Bots/botDefaults';
import { BotSettingsDrawer } from '../src/components/Bots/BotSettingsDrawer';
import type { BotSpec } from '../src/components/Bots/DagEditor/types';

function makeBot(overrides?: Partial<BotSpec>): BotSpec {
  return {
    id: 'bot-browser-1',
    name: 'Analyst Bot',
    enabled: true,
    triggers: [{ id: 'tr1', kind: 'manual', enabled: true }],
    schedulePolicy: { mode: 'serial', maxConcurrency: 1 },
    playbook: {
      schemaVersion: 1,
      nodes: [
        { id: 'n_trigger', type: 'trigger', label: 'Start', position: { x: 0, y: 0 } },
        { id: 'n_reply', type: 'llm', label: 'Reply', position: { x: 200, y: 0 } },
      ],
      edges: [{ id: 'e1', source: 'n_trigger', target: 'n_reply' }],
    },
    capabilities: {},
    budget: { maxStepsPerRun: 20, maxLoopIterations: 3, maxHops: 3 },
    ...overrides,
  };
}

describe('Bot built-in browser integration', () => {
  beforeEach(() => {
    mocks.handlers.clear();
    vi.clearAllMocks();
    Element.prototype.scrollIntoView = vi.fn();
  });

  it('includes built-in browser tools in GENERAL_ASSISTANT_TOOLS', () => {
    for (const tool of BUILTIN_BROWSER_TOOLS) {
      expect(GENERAL_ASSISTANT_TOOLS).toContain(tool);
    }
  });

  it('shows built-in browser toggle ON by default for legacy bots and writes browser=false when turned off', () => {
    let draft = makeBot({ capabilities: {} });
    const onUpdateDraft = vi.fn((updater: (prev: BotSpec) => BotSpec) => {
      draft = updater(draft);
    });
    render(
      <BotSettingsDrawer
        open
        draftBot={draft}
        connectors={[]}
        displayedEnabled
        dirty={false}
        botTab="chat"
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
    const toggle = screen.getByRole('switch', {
      name: /操作内置浏览器|Use the built-in browser/,
    });
    expect(toggle.getAttribute('aria-checked')).toBe('true');
    fireEvent.click(toggle);
    expect(draft.capabilities.browser).toBe(false);
    for (const tool of BUILTIN_BROWSER_TOOLS) {
      expect(draft.capabilities.allowedTools ?? []).not.toContain(tool);
    }
  });

  it('opens BrowserTab inside BotSideDrawer on matching handoff event', async () => {
    const bot = makeBot();
    render(
      <BotChatPanel
        active
        bot={bot}
        runs={[
          {
            id: 'run-b1',
            botId: bot.id!,
            status: 'running',
            triggerKind: 'manual',
            hopCount: 0,
            taintedFromExternal: false,
            usage: { inputTokens: 0, outputTokens: 0, totalTokens: 0, costUsd: 0 },
            startedAt: Date.now(),
          },
        ]}
        inbox={[]}
        busy={false}
        onSendMessage={async () => {}}
        onGetRunDetail={async () => null}
        onCancelRun={async () => {}}
        onResolveInbox={async () => {}}
        onInspectXRay={() => {}}
        onSwitchToDag={() => {}}
        onOpenConnectors={() => {}}
        onOpenSettings={() => {}}
      />,
    );

    act(() => {
      mocks.handlers.get('browserWindow.assist')?.({
        id: 'tab-handoff-1',
        runId: 'run-b1',
        action: 'handoff',
        url: 'https://example.com/export',
        actor: bot.name,
        site: 'example.com',
        request: 'req-handoff-1',
        background: true,
      });
    });

    await waitFor(() => {
      expect(screen.getByTestId('bot-side-drawer')).toBeTruthy();
      expect(screen.getByTestId('browser-surface')).toBeTruthy();
    });
    expect(mocks.show).toHaveBeenCalledWith(
      expect.objectContaining({
        id: 'browser:browser:tab-handoff-1',
        url: 'https://example.com/export',
      }),
    );
  });
});
