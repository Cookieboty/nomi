// @vitest-environment happy-dom
import { act, cleanup, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { useAppCommands } from '../src/app/useAppCommands';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/hooks/useDispatchNomi', () => ({ useDispatchNomi: () => vi.fn() }));
vi.mock('../src/hooks/useChatMode', () => ({ useChatMode: () => ({ hasAgents: true }) }));

afterEach(() => {
  cleanup();
  resetFakeApi();
  localStorage.clear();
});

describe('command palette ZIP import destination', () => {
  it.each([
    {
      cli: false,
      mainProject: 'main-project',
      tabProject: 'tab-project',
      expected: 'main-project',
    },
    { cli: true, mainProject: 'main-project', tabProject: 'tab-project', expected: 'tab-project' },
    { cli: true, mainProject: 'main-project', tabProject: undefined, expected: undefined },
    { cli: false, mainProject: undefined, tabProject: 'tab-project', expected: undefined },
  ])(
    'uses the current conversation project: $expected',
    async ({ cli, mainProject, tabProject, expected }) => {
      const backend = installFakeApi({
        'conversations.importArchive': () => ({ ok: true, id: 'imported' }),
      });
      const opts = {
        actions: {},
        ipcClient: {
          currentConversationId: () => 'main',
          conversationStore: () => ({ get: () => ({ projectId: mainProject }) }),
        },
        tabs: { isCliTab: cli, activeTab: { id: 'tab', projectId: tabProject } },
        isDev: true,
        panels: {},
        setToast: vi.fn(),
        cwd: null,
      } as unknown as Parameters<typeof useAppCommands>[0];
      const { result } = renderHook(() => useAppCommands(opts));
      await act(async () => {
        result.current.paletteCommands.find((c) => c.id === 'import-conversation-archive')!.run();
        await backend.settle();
      });
      expect(backend.inputs('conversations.importArchive')).toEqual([
        expected ? { projectId: expected } : {},
      ]);
    },
  );
});
