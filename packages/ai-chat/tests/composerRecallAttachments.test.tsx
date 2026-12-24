// @vitest-environment happy-dom
/**
 * #571：按 ↑ 找回带附件的提问时，正文里不能出现 attached-file / 原图查阅说明等内部标记；
 * 附件要回到输入框的附件列表，换图重发时原图说明按实际附件重新生成（新图的编号）。
 */
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { MessageInput } from '../src/components/MessageInput';
import { splitRecalledMessage } from '../src/services/fileAttachments';

// 引用稳定：MessageInput 的 effect 依赖 ipcClient，每次 render 新建对象会导致 setState 死循环
const aiChatApi = vi.hoisted(() => {
  const ipcClient = { ensureConversationId: () => 'conv-1' };
  const st = {
    messages: [] as unknown[],
    isLoading: false,
    streaming: false,
    viewConvoId: 'conv-1',
    ipcClient,
  };
  return {
    state: st,
    actions: { stopGeneration: vi.fn(), sendStreamMessage: vi.fn(), askKnowledge: vi.fn() },
  };
});

vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => aiChatApi,
}));

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  aiChatApi.state.messages = [];
});

describe('↑ 找回带附件的提问 (#571)', () => {
  it('splitRecalledMessage 拆出原始正文与附件（去掉原图说明与 attached-file 块）', () => {
    const content = [
      '请帮我定位这个报错',
      '',
      '<attached-file name="err.log" path="attachment:att_1">',
      'TypeError: boom',
      '</attached-file>',
      '',
      '[Original image attachments — use view_image with attachment_id: shot1.png: att_2]',
    ].join('\n');
    const out = splitRecalledMessage(content);
    expect(out.text).toBe('请帮我定位这个报错');
    expect(out.text).not.toContain('attached-file');
    expect(out.text).not.toContain('Original image attachments');
    expect(out.files).toHaveLength(1);
    expect(out.files[0]).toMatchObject({
      name: 'err.log',
      path: 'attachment:att_1',
      text: 'TypeError: boom',
    });
  });

  it('按 ↑ 后输入框只有正文，文件与图片附件回到附件列表', async () => {
    aiChatApi.state.messages = [
      { id: 'u1', role: 'user', content: '早先的提问', timestamp: 1 },
      { id: 'a1', role: 'assistant', content: '回答', timestamp: 2 },
      {
        id: 'u2',
        role: 'user',
        timestamp: 3,
        content: [
          '请帮我定位这个报错',
          '',
          '<attached-file name="err.log" path="attachment:att_1">',
          'TypeError: boom',
          '</attached-file>',
          '',
          '[Original image attachments — use view_image with attachment_id: shot1.png: att_2]',
        ].join('\n'),
        images: [
          {
            thumb: 'chat-asset://attachments/conv-1/a1b2c3d4e5f60718293a4b5c',
            width: 10,
            height: 10,
            source: 'paste',
            url: 'chat-asset://attachments/conv-1/a1b2c3d4e5f60718293a4b5c',
          },
        ],
      },
    ];
    const r = render(<MessageInput onSend={vi.fn()} />);
    const input = r.getByTestId('chat-input') as HTMLTextAreaElement;
    fireEvent.keyDown(input, { key: 'ArrowUp' });
    expect(input.value).toBe('请帮我定位这个报错');
    expect(input.value).not.toContain('attached-file');
    expect(input.value).not.toContain('Original image attachments');
    // 文件附件回到了输入框的附件列表
    await waitFor(() => expect(r.getByTestId('file-chip').textContent).toContain('err.log'));
    // 图片附件也回到了输入框（带原来的 attachmentId）
    await waitFor(() => expect(r.getByTestId('attach-open')).toBeTruthy());
  });
});
