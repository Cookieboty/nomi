import { afterEach, describe, expect, it, vi } from 'vitest';

import { prepareManagedTurnExtras } from '../src/contexts/sends/managedSend';
import { __setCustomAgentsForTest } from '../src/services/customAgents';
import { resetHooksCacheForTest } from '../src/services/hooks';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(() => {
  resetFakeApi();
  resetHooksCacheForTest();
  __setCustomAgentsForTest([]);
});

const PROMPT_BEFORE_BUILD_HOOK = {
  id: 'h-before',
  name: 'Prompt Hook',
  source: 'user' as const,
  enabled: true,
  event: 'prompt:beforeBuild' as const,
  runtime: 'declarative' as const,
  priority: 1,
  timeoutMs: 1000,
  allowLoopback: false,
  action: 'prepend' as const,
  value: '[H] ',
  updatedAt: 1,
};

describe('prepareManagedTurnExtras', () => {
  it('skips hooks/custom agents for CLI managed backends', async () => {
    installFakeApi({
      'hooks.list': () => [PROMPT_BEFORE_BUILD_HOOK],
      'persona.systemPrompt': () => 'PERSONA',
      'hooks.dispatch': () => {
        throw new Error('should not dispatch for CLI backends');
      },
    });
    __setCustomAgentsForTest([
      {
        id: 'reviewer',
        name: 'Reviewer',
        source: 'user',
        enabled: true,
        systemPrompt: 'Review {{message}}',
        outputStyle: 'balanced',
        model: { providerId: 'x', modelId: 'y', temperature: 0.2 },
        tools: { memoryPolicy: 'shared' },
        appearance: {},
        triggerPrefix: '/review',
        updatedAt: 1,
      },
    ]);
    const res = await prepareManagedTurnExtras('/review please', 'claude');
    expect(res).toEqual({ text: '/review please' });
  });

  it('forwards customAgentId/vars and skips redundant persona when hooks do not modify it', async () => {
    installFakeApi({
      'hooks.list': () => [PROMPT_BEFORE_BUILD_HOOK],
      'persona.systemPrompt': () => 'PERSONA',
      'hooks.dispatch': ({
        event,
        payload,
      }: {
        event: string;
        payload?: Record<string, string>;
      }) => ({
        event,
        blocked: false,
        payload: {
          text:
            event === 'prompt:beforeBuild' ? `[H] ${payload?.text ?? ''}` : (payload?.text ?? ''),
        },
        steps: [],
      }),
      'customAgents.renderPrompt': () => {
        throw new Error('should not call customAgents.renderPrompt for managed api backend');
      },
    });
    __setCustomAgentsForTest([
      {
        id: 'reviewer',
        name: 'Reviewer',
        source: 'user',
        enabled: true,
        systemPrompt: 'Review {{message}}',
        outputStyle: 'balanced',
        model: { providerId: 'x', modelId: 'y', temperature: 0.2 },
        tools: { memoryPolicy: 'shared' },
        appearance: {},
        triggerPrefix: '/review',
        updatedAt: 1,
      },
    ]);
    const modified = await prepareManagedTurnExtras('/review please', 'api');
    expect(modified.text).toBe('please');
    expect(modified.systemExtra).toBe('[H] PERSONA');
    expect(modified.customAgentId).toBe('reviewer');
    expect(modified.customAgentVars).toEqual({ message: 'please' });

    // When hooks return the unmodified persona string, systemExtra must stay undefined (no double injection).
    installFakeApi({
      'hooks.list': () => [PROMPT_BEFORE_BUILD_HOOK],
      'persona.systemPrompt': () => 'PERSONA',
      'hooks.dispatch': ({
        event,
        payload,
      }: {
        event: string;
        payload?: Record<string, string>;
      }) => ({
        event,
        blocked: false,
        payload: payload ?? {},
        steps: [],
      }),
    });
    const unmodified = await prepareManagedTurnExtras('/review please', 'api');
    expect(unmodified.text).toBe('please');
    expect(unmodified.systemExtra).toBeUndefined();
    expect(unmodified.customAgentId).toBe('reviewer');
    expect(unmodified.customAgentVars).toEqual({ message: 'please' });
  });
});
