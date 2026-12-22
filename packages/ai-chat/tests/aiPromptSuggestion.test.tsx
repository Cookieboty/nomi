// @vitest-environment happy-dom
import { act, cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { MessageInput } from '../src/components/MessageInput';
import type * as ApiModule from '../src/services/api';
import { setAiSuggestions } from '../src/services/chatPrefs';
import type { HarnessTabMeta } from '../src/services/harnessClient';
import {
  cleanSuggestion,
  generatePromptSuggestion,
  suggestionTarget,
} from '../src/services/promptSuggestion';
import type { ConvMessage } from '../src/types/conversation';

const { suggestPrompt, sendMessage } = vi.hoisted(() => ({
  suggestPrompt: vi.fn(),
  sendMessage: vi.fn(),
}));
vi.mock('../src/services/api', async (load) => {
  const original = await load<typeof ApiModule>();
  return {
    ...original,
    api: { ...original.api, cliAccount: { suggestPrompt }, ai: { chat: { sendMessage } } },
  };
});
vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({ state: { messages: [], isLoading: false, streaming: false }, actions: {} }),
}));

const tab = {
  id: 'c',
  backend: 'codex',
  source: 'official',
  accountId: 'work',
  lastServedRef: 'elsewhere/old',
} as HarnessTabMeta;
const user: ConvMessage = { id: 'q', at: 10, role: 'user', text: '审查这个仓库' };
const reply: ConvMessage = { id: 'a', at: 20, role: 'assistant', text: '发现三处写入竞态。' };
const suggestion = '给出写入竞态的修复方案';

beforeEach(() => {
  window.localStorage.removeItem('ai-chat:aiSuggestions');
  vi.useFakeTimers();
});
afterEach(() => {
  cleanup();
  window.localStorage.removeItem('ai-chat:aiSuggestions');
  vi.resetAllMocks();
  vi.useRealTimers();
});

describe('AI 续聊提示', () => {
  it('订阅和本机账号只走原生 CLI，第三方只用明确的模型，未知来源不跨账号兜底', () => {
    expect(suggestionTarget(tab)).toEqual({ kind: 'codex', source: 'official', accountId: 'work' });
    expect(suggestionTarget(null, { managed: true, backend: 'claude', source: 'local' })).toEqual({
      kind: 'claude',
      source: 'local',
    });
    expect(
      suggestionTarget(null, {
        managed: true,
        backend: 'codex',
        source: 'thirdParty',
        model: 'p/m',
      }),
    ).toEqual({ kind: 'api', source: 'gateway', provider: 'p', model: 'm' });
    expect(suggestionTarget({ ...tab, source: 'thirdParty', modelOverride: 'p/m' })).toEqual({
      kind: 'api',
      source: 'gateway',
      provider: 'p',
      model: 'm',
    });
    expect(
      suggestionTarget(null, { managed: true, backend: 'api', model: 'provider/current-model' }),
    ).toEqual({
      kind: 'api',
      source: 'gateway',
      provider: 'provider',
      model: 'current-model',
    });
    expect(suggestionTarget(null, { managed: false, backend: '' })).toEqual({
      kind: 'api',
      source: 'gateway',
    });
    expect(
      suggestionTarget(null, { managed: true, backend: 'grok', source: 'official' }),
    ).toBeNull();
    expect(suggestionTarget(null)).toBeNull();
  });
  it('API 与第三方请求也统一经内核 suggestPrompt 发送，去掉进度播报、工具轨迹和附件，排除重复回答', async () => {
    suggestPrompt.mockResolvedValue('重复回答');
    const message = {
      ...reply,
      text: '进度播报重复回答',
      textBreaks: [4],
      raw: { secret: 'hidden' },
    };
    expect(
      await generatePromptSuggestion(
        { kind: 'api', source: 'gateway', provider: 'p', model: 'm' },
        {
          ...user,
          text: user.text + '\n<attached-file name="details">hidden</attached-file>',
        },
        message,
      ),
    ).toBeNull();
    expect(suggestPrompt.mock.calls[0]![0]).toEqual({
      kind: 'api',
      source: 'gateway',
      provider: 'p',
      model: 'm',
      user: user.text,
      assistant: '重复回答',
    });
    expect(sendMessage).not.toHaveBeenCalled();
  });
  it('统一清洗内核返回的建议文本', async () => {
    suggestPrompt.mockResolvedValueOnce('NONE');
    expect(
      await generatePromptSuggestion({ kind: 'api', source: 'gateway' }, user, reply),
    ).toBeNull();
    suggestPrompt.mockResolvedValueOnce('“' + suggestion + '”');
    expect(await generatePromptSuggestion({ kind: 'api', source: 'gateway' }, user, reply)).toBe(
      suggestion,
    );
  });
  it.each([
    'NONE',
    '/clear',
    '@path',
    '我可以先试试',
    '批准发布',
    '我同意发布',
    'git push',
    '先修复这两个问题，',
    '第一句\n第二句',
    '**修复**',
    'a'.repeat(90),
  ])('过滤无效输出 %s', (s) => expect(cleanSuggestion(s)).toBeNull());
  const composer = (busy: boolean, messages: ConvMessage[], id = 'c') => (
    <MessageInput
      draftKey={id}
      busyOverride={busy}
      contextMessages={messages}
      suggestionTab={{ ...tab, id }}
      taskCompletions={[]}
    />
  );
  const tick = () =>
    act(async () => {
      await vi.advanceTimersByTimeAsync(500);
    });
  it('手动关闭后重新打开输入框不生成，重新开启也不补发历史摘录', async () => {
    setAiSuggestions(false);
    const { rerender } = render(composer(true, [user]));
    rerender(composer(false, [user, reply]));
    await tick();
    act(() => setAiSuggestions(true));
    await tick();
    expect(suggestPrompt).not.toHaveBeenCalled();
    expect(sendMessage).not.toHaveBeenCalled();
  });
  it('默认开启，打开历史不会请求。新一轮完成后生成一次，Tab 只填入', async () => {
    suggestPrompt.mockResolvedValue(suggestion);
    const { rerender } = render(composer(false, [user, reply]));
    await tick();
    expect(suggestPrompt).not.toHaveBeenCalled();
    const next = { ...user, id: 'q2' };
    const final = { ...reply, id: 'a2' };
    rerender(composer(true, [user, reply, next]));
    rerender(composer(false, [user, reply, next, final]));
    await tick();
    rerender(composer(false, [user, reply, next, final]));
    await tick();
    expect(suggestPrompt).toHaveBeenCalledTimes(1);
    expect(suggestPrompt.mock.calls[0]![0]).toEqual({
      kind: 'codex',
      source: 'official',
      accountId: 'work',
      user: user.text,
      assistant: reply.text,
    });
    expect(sendMessage).not.toHaveBeenCalled();
    expect(screen.getByTestId('cli-ghost-completion').textContent).toBe(suggestion + 'Tab');
    const input = screen.getByTestId('chat-input') as HTMLTextAreaElement;
    expect(input.value).toBe('');
    fireEvent.keyDown(input, { key: 'Tab' });
    expect(input.value).toBe(suggestion);
  });
  it('切换会话后不使用迟到的结果', async () => {
    setAiSuggestions(true);
    const request = Promise.withResolvers<string>();
    suggestPrompt.mockReturnValue(request.promise);
    const { rerender } = render(composer(true, [user]));
    rerender(composer(false, [user, reply]));
    await tick();
    rerender(composer(false, [user, reply], 'other'));
    expect(suggestPrompt.mock.calls[0]![1].signal.aborted).toBe(true);
    await act(async () => request.resolve(suggestion));
    expect(suggestPrompt).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('cli-ghost-completion')).toBeNull();
  });
  it('同一轮重新投影消息对象不会取消请求或重复计费', async () => {
    setAiSuggestions(true);
    const request = Promise.withResolvers<string>();
    suggestPrompt.mockReturnValue(request.promise);
    const { rerender } = render(composer(true, [user]));
    rerender(composer(false, [user, reply]));
    await tick();
    rerender(composer(false, [{ ...user }, { ...reply }]));
    await act(async () => request.resolve(suggestion));
    expect(suggestPrompt).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('cli-ghost-completion').textContent).toBe(suggestion + 'Tab');
  });
  it('中途换账号或回复来自别的后端时不发送摘录', async () => {
    setAiSuggestions(true);
    const { rerender } = render(composer(true, [user]));
    rerender(composer(false, [user, { ...reply, raw: { runtimeBackend: 'claude' } }]));
    await tick();
    rerender(composer(true, [user]));
    rerender(
      <MessageInput
        draftKey="c"
        busyOverride={false}
        contextMessages={[user, reply]}
        suggestionTab={{ ...tab, accountId: 'other' }}
      />,
    );
    await tick();
    expect(suggestPrompt).not.toHaveBeenCalled();
    expect(sendMessage).not.toHaveBeenCalled();
  });
  it('超时后保留本地提示，不接受迟到的结果', async () => {
    setAiSuggestions(true);
    const request = Promise.withResolvers<string>();
    suggestPrompt.mockReturnValue(request.promise);
    const { rerender } = render(composer(true, [user]));
    rerender(
      <MessageInput
        draftKey="c"
        busyOverride={false}
        contextMessages={[user, reply]}
        suggestionTab={tab}
        taskCompletions={[{ id: 'rule', prompt: '先验证构建', tone: 'turn' }]}
      />,
    );
    await act(async () => {
      await vi.advanceTimersByTimeAsync(17000);
    });
    expect(suggestPrompt.mock.calls[0]![1].signal.aborted).toBe(true);
    await act(async () => request.resolve(suggestion));
    expect(screen.getByTestId('cli-ghost-completion').textContent).toBe('先验证构建Tab');
    expect(sendMessage).not.toHaveBeenCalled();
  });
  it('发送失败或退出会话时不会重新发送历史摘录', async () => {
    setAiSuggestions(true);
    const { rerender } = render(composer(false, [user, reply]));
    rerender(composer(true, [user, reply]));
    rerender(composer(false, [user, reply]));
    await tick();
    expect(suggestPrompt).not.toHaveBeenCalled();
  });
  it('在等待期间按 Esc 收起规则候选不会再被 AI 覆盖', async () => {
    setAiSuggestions(true);
    suggestPrompt.mockResolvedValue(suggestion);
    const { rerender } = render(composer(true, [user]));
    rerender(
      <MessageInput
        draftKey="c"
        busyOverride={false}
        contextMessages={[user, reply]}
        suggestionTab={tab}
        taskCompletions={[{ id: 'rule', prompt: '先验证构建', tone: 'turn' }]}
      />,
    );
    fireEvent.keyDown(screen.getByTestId('chat-input'), { key: 'Escape' });
    await tick();
    expect(suggestPrompt).not.toHaveBeenCalled();
    expect(screen.queryByTestId('cli-ghost-completion')).toBeNull();
  });
});
