import { afterEach, describe, expect, it, vi } from 'vitest';

import { prepareManagedTurnExtras } from '../src/contexts/sends/managedSend';
import { __setCustomAgentsForTest } from '../src/services/customAgents';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(() => {
  resetFakeApi();
  __setCustomAgentsForTest([]);
});

describe('prepareManagedTurnExtras', () => {
  it('skips hooks/custom agents for CLI managed backends', async () => {
    installFakeApi({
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

  it('applies persona hooks and custom-agent extras for api backend', async () => {
    installFakeApi({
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
      'customAgents.renderPrompt': ({ id }: { id: string }) => ({
        renderedPrompt: id === 'reviewer' ? 'Review please' : '',
      }),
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
    const res = await prepareManagedTurnExtras('/review please', 'api');
    expect(res.text).toBe('please');
    expect(res.systemExtra).toContain('[H] PERSONA');
    expect(res.systemExtra).toContain('Review please');
  });

  it('applies custom-agent modelOverride for api backend without session switch fields', async () => {
    installFakeApi({
      'persona.systemPrompt': () => '',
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
      'customAgents.renderPrompt': () => ({ renderedPrompt: 'Review please' }),
    });
    __setCustomAgentsForTest([
      {
        id: 'reviewer',
        name: 'Reviewer',
        source: 'user',
        enabled: true,
        systemPrompt: 'Review {{message}}',
        outputStyle: 'balanced',
        model: {
          providerId: 'openai',
          modelId: 'gpt-4o-mini',
          temperature: 0.15,
          maxTokens: 2048,
          fallbackChainId: 'missing-chain',
        },
        tools: { memoryPolicy: 'shared' },
        appearance: {},
        triggerPrefix: '/review',
        updatedAt: 1,
      },
    ]);
    const res = await prepareManagedTurnExtras('/review please', 'api');
    expect(res.text).toBe('please');
    expect(res.modelOverride).toEqual({
      providerId: 'openai',
      modelId: 'gpt-4o-mini',
      temperature: 0.15,
      maxTokens: 2048,
    });
    expect(res.modelOverride).not.toHaveProperty('fallbackChainId');
    expect(res.modelOverride).not.toHaveProperty('fallbackProviderId');
  });

  it('resolves fallbackChainId provider/model into fallbackProviderId/fallbackModelId', async () => {
    installFakeApi({
      'persona.systemPrompt': () => '',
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
      'customAgents.renderPrompt': () => ({ renderedPrompt: 'Review please' }),
    });
    __setCustomAgentsForTest([
      {
        id: 'reviewer',
        name: 'Reviewer',
        source: 'user',
        enabled: true,
        systemPrompt: 'Review {{message}}',
        outputStyle: 'balanced',
        model: {
          providerId: 'openai',
          modelId: 'gpt-4o-mini',
          temperature: 0.15,
          fallbackChainId: 'acme/backup-model',
        },
        tools: { memoryPolicy: 'shared' },
        appearance: {},
        triggerPrefix: '/review',
        updatedAt: 1,
      },
    ]);
    const res = await prepareManagedTurnExtras('/review please', 'api');
    expect(res.modelOverride).toEqual({
      providerId: 'openai',
      modelId: 'gpt-4o-mini',
      temperature: 0.15,
      fallbackProviderId: 'acme',
      fallbackModelId: 'backup-model',
    });
    expect(res.modelOverride).not.toHaveProperty('fallbackChainId');
  });
});
