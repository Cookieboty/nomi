// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { MemoryPanel } from '../src/components/MemoryPanel';
import { AiChatContextProvider } from '../src/contexts/AiChatContext';
import { ingestConversation, memoryContext } from '../src/services/memClient';

import type { ApiMockState } from './helpers/knowledgeApi';
import { NomiConversation } from './nomiRender';

// mem.* 与对话上下文里的其余能力都走契约（services/api），记进同一个 invoke
const mock = vi.hoisted(() => ({ transport: false }) as ApiMockState);
vi.mock('../src/services/api', async () =>
  (await import('./helpers/knowledgeApi')).createApiMock(mock),
);

afterEach(() => {
  cleanup();
  mock.invoke = undefined;
  mock.transport = false;
});

const ep = {
  id: 'e1',
  conversationId: 'c1',
  title: '杭州搬家',
  summary: '下个月搬去杭州。',
  keywords: ['搬家'],
  createdAt: 1,
  updatedAt: 1,
  messageCount: 4,
  pinned: false,
  edited: false,
};

function mockIpc(extra: Record<string, unknown> = {}) {
  const invoke = vi.fn(async (ch: string, ..._a: unknown[]) => {
    if (ch in extra) {
      const v = extra[ch];
      if (v instanceof Error) throw v;
      return v;
    }
    switch (ch) {
      case 'mem.state':
        return {
          settings: { enabled: true, autoSummarize: true, recall: true, topK: 3, minMessages: 4 },
          stats: { episodes: 1, facts: 1, vectors: 0 },
          busy: [],
          lastError: '',
          personaChars: 0,
        };
      case 'mem.list':
        return {
          episodes: [ep],
          facts: [
            {
              id: 'f1',
              kind: 'identity',
              text: '用户叫小林',
              source: 'distilled',
              createdAt: 1,
              updatedAt: 1,
            },
          ],
        };
      default:
        return true;
    }
  });
  mock.invoke = (name, input) => invoke(name, input);
  mock.transport = true;
  return invoke;
}

describe('memory panel', () => {
  it('lists, edits and deletes episodes and facts', async () => {
    const invoke = mockIpc();
    const r = render(
      <AiChatContextProvider>
        <MemoryPanel isVisible onClose={() => undefined} />
      </AiChatContextProvider>,
    );
    await waitFor(() => expect(r.getAllByTestId('mem-episode')).toHaveLength(1));
    fireEvent.click(r.getByTestId('mem-edit'));
    fireEvent.change(r.getByTestId('mem-edit-summary'), { target: { value: '改了' } });
    fireEvent.click(r.getByTestId('mem-save'));
    await waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('mem.updateEpisode', {
        id: 'e1',
        patch: { title: '杭州搬家', summary: '改了' },
      }),
    );
    fireEvent.click(r.getByTestId('mem-delete'));
    fireEvent.click(r.getByTestId('mem-delete-confirm'));
    await waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('mem.remove', { kind: 'episode', id: 'e1' }),
    );

    fireEvent.click(r.getByRole('tab', { name: '关于我' }));
    await waitFor(() => expect(r.getAllByTestId('mem-fact')).toHaveLength(1));
    fireEvent.change(r.getByTestId('mem-new-fact'), { target: { value: '我对花生过敏' } });
    fireEvent.keyDown(r.getByTestId('mem-new-fact'), { key: 'Enter' });
    await waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('mem.upsertFact', {
        text: '我对花生过敏',
        kind: 'note',
      }),
    );
    fireEvent.click(r.getByTestId('mem-fact-delete'));
    await waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('mem.remove', { kind: 'fact', id: 'f1' }),
    );
  });

  it('saves persona with Ctrl+S', async () => {
    const invoke = mockIpc({ 'mem.persona': '' });
    const r = render(
      <AiChatContextProvider>
        <MemoryPanel isVisible onClose={() => undefined} />
      </AiChatContextProvider>,
    );
    await waitFor(() => r.getByRole('tab', { name: '用户档案' }));
    fireEvent.click(r.getByRole('tab', { name: '用户档案' }));
    const ta = await waitFor(() => r.getByTestId('mem-persona-input'));
    fireEvent.change(ta, { target: { value: '叫我小林' } });
    fireEvent.keyDown(window, { key: 's', ctrlKey: true });
    await waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('mem.setPersona', { text: '叫我小林' }),
    );
  });

  it('context / ingest helpers degrade silently', async () => {
    expect(await memoryContext('x')).toEqual({ text: '', used: [], ids: [] });
    const invoke = mockIpc({ 'mem.context': new Error('boom') });
    expect(await memoryContext('x')).toEqual({ text: '', used: [], ids: [] });
    ingestConversation('c1', [{ role: 'user', content: 'a' }]);
    await new Promise((r) => setTimeout(r, 0));
    expect(invoke).not.toHaveBeenCalledWith('mem.ingest', expect.anything());
    ingestConversation('c1', [
      { role: 'user', content: 'a' },
      { role: 'assistant', content: 'b' },
    ]);
    await vi.waitFor(() =>
      expect(invoke).toHaveBeenCalledWith('mem.ingest', {
        conversationId: 'c1',
        messages: expect.any(Array),
        force: false,
      }),
    );
  });

  it('shows recalled memory merged into minimal steps and reveals memory-tag when expanded', () => {
    const r = render(
      <NomiConversation
        transcriptView="minimal"
        messages={[
          {
            id: 'a',
            role: 'assistant',
            content: 'hi',
            timestamp: 0,
            memories: [{ id: 'e1', kind: 'episode', title: '杭州搬家' }],
          },
        ]}
      />,
    );
    expect(r.queryByTestId('memory-tag')).toBeNull();
    expect(r.getByTestId('minimal-steps-toggle').textContent).toContain('已完成 1 个步骤');
    expect(r.getByText('hi')).toBeTruthy();
    expect(r.getByTestId('conv-agent-label').textContent).toBe('');
    fireEvent.click(r.getByTestId('minimal-steps-toggle'));
    const memTag = r.getByTestId('memory-tag');
    expect(memTag.textContent).toContain('1 条记忆');
    expect(memTag.textContent).toContain('杭州搬家');
  });

  it('merges recalled memory with thinking step into a single completed-steps toggle', () => {
    const r = render(
      <NomiConversation
        transcriptView="minimal"
        messages={[
          {
            id: 'a2',
            role: 'assistant',
            content: '言哥，你在哪个城市？',
            timestamp: 1000,
            memories: [{ id: 'e1', kind: 'episode', title: '杭州搬家' }],
            trace: [{ type: 'thinking', text: '先确认用户所在城市', at: 100, textAt: 0 }],
          },
        ]}
      />,
    );
    expect(r.queryByTestId('memory-tag')).toBeNull();
    expect(r.getByTestId('minimal-steps-toggle').textContent).toContain('已完成 2 个步骤');
    expect(r.getByTestId('conv-agent-label').textContent).toBe('');
    fireEvent.click(r.getByTestId('minimal-steps-toggle'));
    expect(r.getByTestId('memory-tag').textContent).toContain('1 条记忆');
    expect(r.getByTestId('minimal-steps-body').textContent).toContain('先确认用户所在城市');
  });

  it('shows recalled memory as timeline step row in normal view', () => {
    const r = render(
      <NomiConversation
        messages={[
          {
            id: 'a3',
            role: 'assistant',
            content: 'hi',
            timestamp: 0,
            memories: [{ id: 'e1', kind: 'episode', title: '杭州搬家' }],
          },
        ]}
      />,
    );
    expect(r.getByTestId('conv-agent-label').textContent).toBe('');
    expect(r.getByTestId('memory-tag').textContent).toContain('1 条记忆');
  });
});
