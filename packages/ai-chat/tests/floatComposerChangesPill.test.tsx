// @vitest-environment happy-dom
/**
 * 浮窗极简态：「N 个文件已更改」pill 移至浮窗外部上方，传入 hideChangesPill 时不在 MessageInput 内部渲染。
 */
import { cleanup, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { MessageInput } from '../src/components/MessageInput';
import { ChangesUiProvider } from '../src/components/SessionWorkspace';
import type { ConvMessage } from '../src/types/conversation';

vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({
    state: { messages: [], isLoading: false, streaming: false },
    actions: { stopGeneration: vi.fn(), sendStreamMessage: vi.fn(), askKnowledge: vi.fn() },
  }),
}));

const messagesWithChanges: ConvMessage[] = [
  {
    id: 'a1',
    role: 'assistant',
    text: 'done',
    at: 1,
    trace: [
      {
        type: 'tool',
        name: 'Edit',
        status: 'done',
        input: JSON.stringify({
          file_path: 'docs/guide.md',
          old_string: 'old\n',
          new_string: 'new\n',
        }),
      },
    ],
  },
];

afterEach(() => {
  cleanup();
});

describe('MessageInput hideChangesPill', () => {
  it('renders composer-changes-pill by default and hides it when hideChangesPill is true', () => {
    const { rerender } = render(
      <ChangesUiProvider>
        <MessageInput floating compact contextMessages={messagesWithChanges} />
      </ChangesUiProvider>,
    );
    expect(screen.getByTestId('composer-changes-pill')).toBeTruthy();

    rerender(
      <ChangesUiProvider>
        <MessageInput floating compact hideChangesPill contextMessages={messagesWithChanges} />
      </ChangesUiProvider>,
    );
    expect(screen.queryByTestId('composer-changes-pill')).toBeNull();
  });
});
