import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../src/services/api', () => ({
  hasTransport: () => false,
  api: {
    customAgents: {
      list: async () => [],
      renderPrompt: async ({ id }: { id: string }) => ({ renderedPrompt: `PROMPT:${id}` }),
      templates: async () => [],
      save: async (a: unknown) => a,
      delete: async () => undefined,
    },
    on: () => () => undefined,
  },
}));

import {
  __setCustomAgentsForTest,
  matchCustomAgentTrigger,
  resolveCustomAgentSystemExtra,
  setActiveChatCustomAgent,
  type CustomAgent,
} from '../src/services/customAgents';

const base = (over: Partial<CustomAgent> = {}): CustomAgent => ({
  id: 'reviewer',
  name: 'Reviewer',
  source: 'user',
  enabled: true,
  systemPrompt: 'Review {{message}}',
  outputStyle: 'concise',
  model: { providerId: 'openai', modelId: 'gpt-4o', temperature: 0.2 },
  tools: { memoryPolicy: 'shared' },
  appearance: {},
  updatedAt: 1,
  triggerPrefix: '/review',
  ...over,
});

describe('custom agent chat triggers', () => {
  beforeEach(() => {
    setActiveChatCustomAgent(null);
    __setCustomAgentsForTest([]);
  });

  it('matches the longest trigger prefix', () => {
    __setCustomAgentsForTest([
      base({ id: 'a', triggerPrefix: '/re' }),
      base({ id: 'b', triggerPrefix: '/review' }),
    ]);
    const hit = matchCustomAgentTrigger('/review this diff');
    expect(hit?.agent.id).toBe('b');
    expect(hit?.rest).toBe('this diff');
  });

  it('ignores disabled agents', () => {
    __setCustomAgentsForTest([base({ enabled: false })]);
    expect(matchCustomAgentTrigger('/review x')).toBeNull();
  });

  it('resolves active agent extra without a trigger', async () => {
    __setCustomAgentsForTest([base({ id: 'arch', triggerPrefix: undefined })]);
    setActiveChatCustomAgent('arch');
    const res = await resolveCustomAgentSystemExtra('hello');
    expect(res.extra).toBe('PROMPT:arch');
    expect(res.message).toBe('hello');
  });
});
