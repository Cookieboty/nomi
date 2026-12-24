// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { CONVERSATIONS_CHANGED_EVENT, ConversationStore } from '../src/services/conversationStore';
import { forkCrossBackend, forkSameBackend } from '../src/services/forkConversation';
import { harnessClient, type HarnessTabMeta } from '../src/services/harnessClient';
import type { ChatMessage } from '../src/types/chat';

const msg = (id: string, role: ChatMessage['role'], content: string) =>
  ({ id, role, content, timestamp: Number(id) }) as ChatMessage;

vi.mock('../src/services/harnessClient', () => {
  const tabs: Record<string, unknown[]> = {};
  let n = 0;
  return {
    MAIN_TAB_ID: 'main',
    harnessClient: {
      available: () => true,
      activateTab: vi.fn(async () => undefined),
      setBackend: vi.fn(async () => undefined),
      tabs: vi.fn(async () => ({ tabs: [] as HarnessTabMeta[], activeTabId: 'main' })),
      setTabSource: vi.fn(async () => undefined),
      setTabAccount: vi.fn(async () => undefined),
      setTabModel: vi.fn(async () => undefined),
      setTabEffort: vi.fn(async () => undefined),
      setTabLongContext: vi.fn(async () => undefined),
      closeTab: vi.fn(async () => undefined),
      tabMessages: vi.fn(async (id: string) => tabs[id] ?? []),
      createTab: vi.fn(async (o: { backend: string; title?: string; messages?: unknown[] }) => {
        const id = `tab${++n}`;
        tabs[id] = o.messages ?? [];
        return {
          id,
          title: o.title ?? o.backend,
          backend: o.backend,
          cwd: '/tmp',
          cliSessionId: null,
          status: 'idle',
          unread: 0,
          createdAt: 1,
          updatedAt: 1,
        };
      }),
    },
  };
});

describe('forkConversation', () => {
  let store: ConversationStore;
  beforeEach(() => {
    vi.clearAllMocks();
    let n = 0;
    store = new ConversationStore({
      now: () => 1000 + ++n,
      newId: () => `c${++n}`,
    });
  });

  it('同端分叉广播 conversations-changed（侧栏据此立即刷新，D1 回归）', async () => {
    const src = store.create({ name: '周报', backend: 'nomi' });
    store.append(msg('1', 'user', '你好'));
    const onChange = vi.fn();
    window.addEventListener(CONVERSATIONS_CHANGED_EVENT, onChange);
    try {
      await forkSameBackend(store, src.id);
      expect(onChange).toHaveBeenCalledTimes(1);
    } finally {
      window.removeEventListener(CONVERSATIONS_CHANGED_EVENT, onChange);
    }
  });

  it('forks same-backend Nomi with copied messages', async () => {
    const a = store.create({ name: 'A', backend: 'nomi' });
    store.append(msg('1', 'user', 'hi'));
    store.append(msg('2', 'assistant', 'hello'));
    const r = await forkSameBackend(store, a.id);
    expect(r.backend).toBe('nomi');
    expect(r.title).toContain('副本');
    expect(store.getMessages(r.conversationId).map((m) => m.content)).toEqual(['hi', 'hello']);
    expect(store.getMessages(a.id)).toHaveLength(2);
  });

  it('forks same-backend Nomi keeping interjected user messages in the fork context (#565)', async () => {
    const a = store.create({ name: '销售汇总', backend: 'nomi' });
    store.append(msg('1', 'user', '请做销售汇总'));
    store.append({
      id: '2',
      role: 'assistant',
      content: '按照要求完成了汇总。',
      timestamp: 2,
      trace: [{ type: 'interject', text: '只统计第四季度', at: 5, textAt: 2 }],
    } as ChatMessage);
    const r = await forkSameBackend(store, a.id);
    const forkedMessages = store.getMessages(r.conversationId);
    expect(forkedMessages.map((m) => m.content)).toEqual(['请做销售汇总', '按照要求完成了汇总。']);
    // 副本下一轮的请求上下文仍有这条补充
    const { buildProviderMessages } = await import('../src/services/history');
    const provider = buildProviderMessages(forkedMessages, '下一问');
    expect(provider.some((p) => p.role === 'user' && p.content === '只统计第四季度')).toBe(true);
    // 源会话不变
    expect(store.getMessages(a.id)).toHaveLength(2);
  });

  it('全部轮次分叉保留全部消息（45 轮不被 40 轮展示上限截断，#570）', async () => {
    const a = store.create({ name: '长对话', backend: 'nomi' });
    for (let i = 0; i < 45; i++) {
      store.append(msg(String(i * 2 + 1), 'user', `record-${String(i * 2).padStart(3, '0')}`));
      store.append(
        msg(String(i * 2 + 2), 'assistant', `record-${String(i * 2 + 1).padStart(3, '0')}`),
      );
    }
    expect(store.getMessages(a.id)).toHaveLength(90);
    const all = await forkSameBackend(store, a.id);
    const forked = store.getMessages(all.conversationId);
    expect(forked).toHaveLength(90);
    expect(forked[0]!.content).toBe('record-000');
    expect(forked[89]!.content).toBe('record-089');

    // 41 轮同样完整
    const b = store.create({ name: '41 轮', backend: 'nomi' });
    for (let i = 0; i < 41; i++) {
      store.append(msg(String(i * 2 + 1), 'user', `q${i}`));
      store.append(msg(String(i * 2 + 2), 'assistant', `a${i}`));
    }
    const r41 = await forkSameBackend(store, b.id);
    expect(store.getMessages(r41.conversationId)).toHaveLength(82);

    // 最近 20 轮只带 20 轮（40 条）
    const last20 = await forkSameBackend(store, a.id, { turns: 20 });
    const kept20 = store.getMessages(last20.conversationId);
    expect(kept20).toHaveLength(40);
    expect(kept20[0]!.content).toBe('record-050');
    // 源会话不受影响
    expect(store.getMessages(a.id)).toHaveLength(90);
  });

  it('只带最近几轮：同端新对话与跨端标签都只有这几轮', async () => {
    const a = store.create({ name: 'A', backend: 'nomi' });
    store.append(msg('1', 'user', 'q1'));
    store.append(msg('2', 'assistant', 'a1'));
    store.append(msg('3', 'user', 'q2'));
    store.append(msg('4', 'assistant', 'a2'));
    const same = await forkSameBackend(store, a.id, { turns: 1 });
    expect(store.getMessages(same.conversationId).map((m) => m.content)).toEqual(['q2', 'a2']);
    const cross = await forkCrossBackend(store, a.id, 'gemini', { turns: 1 });
    const seeded = (await harnessClient.tabMessages(cross.tabId!)) as Array<{ content: string }>;
    expect(seeded.map((m) => m.content)).toEqual(['q2', 'a2']);
  });

  it('forks cross-backend into a CLI tab with seeded messages', async () => {
    const a = store.create({ name: 'A', backend: 'nomi' });
    store.append(msg('1', 'user', 'q'));
    store.append(msg('2', 'assistant', 'a'));
    const r = await forkCrossBackend(store, a.id, 'codex');
    expect(r.backend).toBe('codex');
    expect(r.tabId).toBeTruthy();
    const meta = store.get(r.conversationId)!;
    expect(meta.tabId).toBe(r.tabId);
    expect(meta.backend).toBe('codex');
  });
  it('专注模式分叉保留纯图片消息、项目和官方账号模型设置，按消息截断', async () => {
    const source: HarnessTabMeta = {
      id: 'source',
      title: '图片分析',
      backend: 'codex',
      projectId: 'project-a',
      cwd: '/tmp/project-a',
      cliSessionId: null,
      status: 'idle',
      unread: 0,
      createdAt: 1,
      updatedAt: 1,
      source: 'official',
      accountId: 'account-a',
      modelOverride: 'model-a',
      reasoningEffort: 'high',
      longContext: { model: 'model-a', on: true },
    };
    vi.mocked(harnessClient.tabs).mockResolvedValue({ tabs: [source], activeTabId: source.id });
    const image = { thumb: 'chat-asset://images/user-a.png', width: 32, height: 32 };
    vi.mocked(harnessClient.tabMessages).mockResolvedValueOnce([
      { id: '1', role: 'user', content: '', timestamp: 1, images: [image] },
      { id: '2', role: 'assistant', content: '图中有一只猫', timestamp: 2 },
      { id: '3', role: 'user', content: '不应带入的新消息', timestamp: 3 },
    ]);
    const src = store.upsertFromTab({
      ...source,
      cliSessionId: undefined,
    });
    await forkSameBackend(store, src.id, { inheritSettings: true, upto: '2' });
    const request = vi.mocked(harnessClient.createTab).mock.calls.at(-1)![0];
    expect(request.projectId).toBe('project-a');
    expect(request.messages).toEqual([
      expect.objectContaining({ id: '1', content: '', images: [image] }),
      expect.objectContaining({ id: '2', content: '图中有一只猫' }),
    ]);
    const tabId = (await vi.mocked(harnessClient.createTab).mock.results.at(-1)!.value).id;
    expect(harnessClient.setTabSource).toHaveBeenCalledWith(tabId, 'official', undefined);
    expect(harnessClient.setTabAccount).toHaveBeenCalledWith(tabId, 'account-a');
    expect(harnessClient.setTabModel).toHaveBeenCalledWith(tabId, 'model-a', {
      expectSource: 'official',
    });
    expect(harnessClient.setTabEffort).toHaveBeenCalledWith(tabId, 'high');
    expect(harnessClient.setTabLongContext).toHaveBeenCalledWith(tabId, true);
  });

  it('专注模式分叉继承第三方模型，设置失败时关闭新标签', async () => {
    const source: HarnessTabMeta = {
      id: 'third-party',
      title: '第三方',
      backend: 'claude',
      projectId: 'project-b',
      cwd: '/tmp/project-b',
      cliSessionId: null,
      status: 'idle',
      unread: 0,
      createdAt: 1,
      updatedAt: 1,
      source: 'thirdParty',
      lastServedRef: 'provider/model',
    };
    vi.mocked(harnessClient.tabs).mockResolvedValue({ tabs: [source], activeTabId: source.id });
    const src = store.upsertFromTab({
      ...source,
      cliSessionId: undefined,
    });
    store.switchTo(src.id);
    vi.mocked(harnessClient.setTabSource).mockRejectedValueOnce(new Error('model unavailable'));
    await expect(
      forkSameBackend(store, src.id, { inheritSettings: true, projectId: 'override' }),
    ).rejects.toThrow('model unavailable');
    expect(harnessClient.createTab).toHaveBeenCalledWith(
      expect.objectContaining({ projectId: 'override' }),
    );
    expect(harnessClient.setTabSource).toHaveBeenCalledWith(
      expect.any(String),
      'thirdParty',
      'provider/model',
    );
    expect(harnessClient.closeTab).toHaveBeenCalledWith(expect.any(String));
    expect(harnessClient.setTabAccount).not.toHaveBeenCalled();
    expect(store.currentId()).toBe(src.id);
  });

  it('allows same-backend and cross-backend forking with antigravity', async () => {
    const nomi = store.create({ name: 'N', backend: 'nomi' });
    store.append(msg('1', 'user', 'hi'));
    await forkCrossBackend(store, nomi.id, 'antigravity');

    const agyTab: HarnessTabMeta = {
      id: 'agy-tab-1',
      title: 'Agy',
      backend: 'antigravity',
      cwd: '/tmp/p',
      cliSessionId: null,
      status: 'idle',
      unread: 0,
      createdAt: 1,
      updatedAt: 1,
    };
    vi.mocked(harnessClient.tabs).mockResolvedValueOnce({
      tabs: [agyTab],
      activeTabId: agyTab.id,
    });
    vi.mocked(harnessClient.tabMessages).mockResolvedValueOnce([
      { id: '1', role: 'user', content: 'hi', timestamp: 1 },
    ]);
    const agyMeta = store.upsertFromTab({ ...agyTab, cliSessionId: undefined });
    await forkSameBackend(store, agyMeta.id);
    await forkCrossBackend(store, agyMeta.id, 'codex');

    const managedAgy = store.create({ name: 'ManagedAgy', backend: 'nomi' });
    store.switchTo(managedAgy.id);
    store.append({
      id: 'm_agy',
      role: 'assistant',
      content: 'reply',
      timestamp: 10,
      runtimeBackend: 'antigravity',
    } as ChatMessage);
    await forkSameBackend(store, managedAgy.id);
    expect(harnessClient.createTab).toHaveBeenCalled();
  });
});
