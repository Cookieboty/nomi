// @vitest-environment happy-dom
/** 输入框「+」菜单：加东西 / 决定这条消息怎么处理；去别的页面的入口（模型、设置）不在这里 */
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { MessageInput } from '../src/components/MessageInput';
import { getNextDelegate, setNextDelegate } from '../src/services/delegateClient';
import type * as DelegateClientModule from '../src/services/delegateClient';
import { getNextSwarm, setNextSwarm } from '../src/services/swarmClient';

vi.mock('../src/contexts/AiChatContext', () => ({
  useAiChat: () => ({
    state: { messages: [], isLoading: false, streaming: false },
    actions: { stopGeneration: vi.fn(), sendStreamMessage: vi.fn(), askKnowledge: vi.fn() },
  }),
}));

const settings = vi.fn();
vi.mock('../src/services/delegateClient', async (orig) => {
  const real = await orig<typeof DelegateClientModule>();
  return {
    ...real,
    delegateClient: { ...real.delegateClient, available: () => true, settings: () => settings() },
  };
});

beforeEach(() => {
  settings.mockReset();
  setNextDelegate(null);
  setNextSwarm(null);
});
afterEach(cleanup);

const openMenu = (r: ReturnType<typeof render>) => fireEvent.click(r.getByTestId('composer-more'));

describe('「+」菜单', () => {
  it('Nomi 对话：添加图片或文件 / 交给 agent；没有供应商与模型、全部设置', () => {
    const r = render(
      <MessageInput
        onSend={vi.fn()}
        delegate
        onSettingsClick={vi.fn()}
        onProvidersClick={vi.fn()}
      />,
    );
    openMenu(r);
    expect(r.getByTestId('composer-attach')).toBeTruthy();
    expect(r.getByTestId('composer-delegate')).toBeTruthy();
    expect(r.queryByTestId('open-providers')).toBeNull();
    expect(r.queryByTestId('composer-settings')).toBeNull();
    // 没有工作区时不能 @ 引用文件
    expect(r.queryByTestId('composer-mention')).toBeNull();
  });

  it('CLI 标签：没有「交给 agent」', () => {
    const r = render(<MessageInput onSend={vi.fn()} cwd="/w" />);
    openMenu(r);
    expect(r.queryByTestId('composer-delegate')).toBeNull();
    expect(r.getByTestId('composer-mention')).toBeTruthy();
  });

  it('添加图片或文件：打开文件选择，不清掉草稿', () => {
    const r = render(<MessageInput onSend={vi.fn()} />);
    const input = r.getByTestId('chat-input') as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: '草稿' } });
    const file = r.getByTestId('composer-file-input') as HTMLInputElement;
    const click = vi.spyOn(file, 'click').mockImplementation(() => undefined);
    openMenu(r);
    fireEvent.click(r.getByTestId('composer-attach'));
    expect(click).toHaveBeenCalledTimes(1);
    expect(input.value).toBe('草稿');
    expect(r.queryByTestId('composer-menu')).toBeNull();
  });

  it('引用文件：在光标处插入 @（前面不是空白先补空格）', () => {
    const r = render(<MessageInput onSend={vi.fn()} cwd="/w" />);
    const input = r.getByTestId('chat-input') as HTMLTextAreaElement;
    fireEvent.change(input, { target: { value: '看看', selectionStart: 2 } });
    openMenu(r);
    fireEvent.click(r.getByTestId('composer-mention'));
    expect(input.value).toBe('看看 @');
  });

  it('交给 agent：第二层列出已安装的，选了钉住下一条；返回回到上一层', async () => {
    settings.mockResolvedValue({ enabled: true, installed: ['claude', 'codex'] });
    const r = render(<MessageInput onSend={vi.fn()} delegate />);
    openMenu(r);
    fireEvent.click(r.getByTestId('composer-delegate'));
    await waitFor(() => r.getByTestId('composer-delegate-codex'));
    expect(r.queryByTestId('composer-delegate-grok')).toBeNull();
    fireEvent.click(r.getByTestId('composer-delegate-back'));
    expect(r.getByTestId('composer-attach')).toBeTruthy();
    fireEvent.click(r.getByTestId('composer-delegate'));
    fireEvent.click(await r.findByTestId('composer-delegate-codex'));
    expect(getNextDelegate()).toBe('codex');
    expect(r.queryByTestId('composer-menu')).toBeNull();
    expect(r.getByTestId('next-delegate-chip')).toBeTruthy();
  });

  it('委派没开：只给说明', async () => {
    settings.mockResolvedValue({ enabled: false, installed: ['claude'] });
    const r = render(<MessageInput onSend={vi.fn()} delegate />);
    openMenu(r);
    fireEvent.click(r.getByTestId('composer-delegate'));
    await waitFor(() => r.getByTestId('composer-delegate-off'));
    expect(r.queryByTestId('composer-delegate-claude')).toBeNull();
  });

  it('交给 agent：预设双行展示名称与长模型摘要，与内置 CLI 分隔且可选中', async () => {
    settings.mockResolvedValue({
      enabled: true,
      installed: ['claude', 'codex'],
      presets: [
        {
          id: 'fast',
          label: '省钱轻量',
          cli: 'claude',
          source: 'thirdParty',
          model: 'MAAS/deepseek-v4.1-flash',
        },
      ],
    });
    const r = render(<MessageInput onSend={vi.fn()} delegate />);
    openMenu(r);
    fireEvent.click(r.getByTestId('composer-delegate'));
    const presetBtn = await r.findByTestId('composer-delegate-preset-fast');
    expect(presetBtn.textContent).toContain('省钱轻量');
    expect(presetBtn.textContent).toContain('Claude Code · MAAS/deepseek-v4.1-flash');
    expect(r.getAllByRole('separator').length).toBe(2);
    expect(r.queryByTestId('composer-delegate-swarm')).toBeNull();
    fireEvent.click(presetBtn);
    expect(getNextDelegate()).toBe('preset:fast');
    expect(r.queryByTestId('composer-menu')).toBeNull();
    expect(r.getByTestId('next-delegate-chip')).toBeTruthy();
  });

  it('编排 ↔ 蜂群协作模式菜单：紧挨档位常驻，展开菜单切换且与单代理委派互斥', async () => {
    settings.mockResolvedValue({ enabled: true, installed: ['claude', 'codex'] });
    const r = render(<MessageInput onSend={vi.fn()} delegate />);
    const chip = r.getByTestId('composer-topology-chip');
    expect(chip.getAttribute('data-mode')).toBe('orchestra');
    expect(chip.getAttribute('aria-expanded')).toBe('false');

    // 点击展开协作模式弹出菜单，选「蜂群」切换为蜂群协作
    fireEvent.click(chip);
    expect(chip.getAttribute('aria-expanded')).toBe('true');
    expect(r.getByTestId('composer-topology-menu')).toBeTruthy();
    fireEvent.click(r.getByTestId('composer-topology-swarm'));
    expect(getNextSwarm()).toEqual({ preferredCLIs: [] });
    expect(chip.getAttribute('data-mode')).toBe('swarm');
    expect(chip.getAttribute('aria-expanded')).toBe('false');

    // 选择单代理委派应自动退回编排
    openMenu(r);
    fireEvent.click(r.getByTestId('composer-delegate'));
    fireEvent.click(await r.findByTestId('composer-delegate-claude'));
    expect(getNextDelegate()).toBe('claude');
    expect(getNextSwarm()).toBeNull();
    expect(chip.getAttribute('data-mode')).toBe('orchestra');

    // 再次展开菜单选「蜂群」应清除单代理委派，再选「编排」切回编排
    fireEvent.click(chip);
    fireEvent.click(r.getByTestId('composer-topology-swarm'));
    expect(getNextSwarm()).toEqual({ preferredCLIs: [] });
    expect(getNextDelegate()).toBeNull();
    expect(chip.getAttribute('data-mode')).toBe('swarm');

    fireEvent.click(chip);
    fireEvent.click(r.getByTestId('composer-topology-orchestra'));
    expect(getNextSwarm()).toBeNull();
    expect(chip.getAttribute('data-mode')).toBe('orchestra');
  });
});
