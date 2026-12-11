import { t } from '@nomi-ai/ui';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { ChatMessage, ConversationBackend, ConversationMeta } from '../src/types/chat';

const importArchive = vi.fn();
const attachmentsFork = vi.fn();
const createTab = vi.fn();
const seedTabMessages = vi.fn();
const closeTab = vi.fn();
const notifyConversationsChanged = vi.fn();

vi.mock('../src/services/api', () => ({
  api: {
    conversations: {
      importArchive: (...args: unknown[]) => importArchive(...args),
      attachmentsFork: (...args: unknown[]) => attachmentsFork(...args),
    },
  },
  hasTransport: () => true,
}));

vi.mock('../src/services/harnessClient', () => ({
  harnessClient: {
    available: () => true,
    createTab: (...args: unknown[]) => createTab(...args),
    seedTabMessages: (...args: unknown[]) => seedTabMessages(...args),
    closeTab: (...args: unknown[]) => closeTab(...args),
  },
}));

vi.mock('../src/services/conversationStore', () => ({
  notifyConversationsChanged: () => notifyConversationsChanged(),
}));

const { importConversationArchive, importedConversationNotice } =
  await import('../src/services/importConversation');

type FakeStore = Parameters<typeof importConversationArchive>[0]['store'];

function fakeStore(id: string, messages: ChatMessage[]) {
  const metas = new Map<string, ConversationMeta>();
  const switches: string[] = [];
  const deleted: string[] = [];
  const upserted: unknown[] = [];
  metas.set(id, { id, name: 'imported', backend: 'nomi', createdAt: 1, updatedAt: 2 } as never);
  const store = {
    get: (key: string) => metas.get(key),
    delete: (key: string) => {
      deleted.push(key);
      metas.delete(key);
    },
    switchTo: (key: string) => switches.push(key),
    upsertFromTab: (tab: {
      id: string;
      title: string;
      backend: ConversationBackend;
      projectId?: string;
    }) => {
      upserted.push(tab);
      const convId = `conv_${tab.id}`;
      const meta = {
        id: convId,
        name: tab.title,
        backend: tab.backend,
        tabId: tab.id,
        ...(tab.projectId ? { projectId: tab.projectId } : {}),
        createdAt: 3,
        updatedAt: 4,
      } as never;
      metas.set(convId, meta);
      return meta;
    },
    refreshIndex: async () => undefined,
    loadMessagesForSend: async () => messages,
    invalidate: () => undefined,
    flush: async () => undefined,
  };
  return { store: store as unknown as FakeStore, switches, deleted, upserted, metas };
}

const messages: ChatMessage[] = [
  { id: 'u1', role: 'user', content: 'look at this', timestamp: 1 },
  {
    id: 'a1',
    role: 'assistant',
    content: 'done',
    timestamp: 2,
    images: [{ url: 'chat-asset://attachments/import_1/shot.png' } as never],
  },
];

beforeEach(() => {
  vi.clearAllMocks();
  attachmentsFork.mockResolvedValue({ ok: true });
  closeTab.mockResolvedValue(undefined);
  seedTabMessages.mockResolvedValue({});
});

describe('导入会话（ZIP）', () => {
  it('cli 归档：建同端点标签，历史灌进标签，会话 id 与标签对齐', async () => {
    importArchive.mockResolvedValue({
      ok: true,
      id: 'import_1',
      backend: 'codex',
      name: 'codex talk',
      messages: 2,
    });
    createTab.mockResolvedValue({
      id: 'tab-9',
      title: 'codex talk',
      backend: 'codex',
      createdAt: 10,
      updatedAt: 11,
    });
    const { store, switches, deleted, upserted } = fakeStore('import_1', messages);

    const result = await importConversationArchive({ store, projectId: 'p1' });

    expect(createTab).toHaveBeenCalledWith(
      expect.objectContaining({ backend: 'codex', projectId: 'p1', title: 'codex talk' }),
    );
    expect(attachmentsFork).toHaveBeenCalledWith({ from: 'import_1', to: 'tab-9' });
    const seeded = seedTabMessages.mock.calls[0][1] as Array<{ content: string }>;
    expect(seeded).toHaveLength(2);
    // 附件拷到标签名下，消息里的引用跟着改
    expect(seeded[1].content).toBe('done');
    expect(JSON.stringify(seeded)).toContain('chat-asset://attachments/tab-9/shot.png');
    expect(upserted[0]).toMatchObject({ id: 'tab-9', backend: 'codex', projectId: 'p1' });
    // 临时导入会话删掉，侧栏只剩标签那条
    expect(deleted).toEqual(['import_1']);
    // 切视图不归服务管：调用方拿返回的 id 走它们自己的打开路径
    expect(switches).toEqual([]);
    expect(result).toEqual({ id: 'conv_tab-9', backend: 'codex', tabId: 'tab-9' });
    // 文案随 i18n 加载状态变化，跟着同一个 t() 比
    expect(importedConversationNotice(result!)).toBe(t('ui.attachments.import-archive-cli-done'));
  });

  it('nomi 归档：原样打开，不建标签', async () => {
    importArchive.mockResolvedValue({ ok: true, id: 'import_2', backend: 'nomi', messages: 2 });
    const { store, upserted } = fakeStore('import_2', messages);

    const result = await importConversationArchive({ store });

    expect(createTab).not.toHaveBeenCalled();
    expect(upserted).toEqual([]);
    expect(result).toEqual({ id: 'import_2', backend: 'nomi' });
  });

  it('用户取消选文件：什么都不做', async () => {
    importArchive.mockResolvedValue({ ok: false });
    const { store, switches, deleted } = fakeStore('import_3', messages);

    await expect(importConversationArchive({ store })).resolves.toBeNull();
    expect(switches).toEqual([]);
    expect(deleted).toEqual([]);
  });

  it('灌历史失败：关掉刚建的标签，不留下半截会话', async () => {
    importArchive.mockResolvedValue({ ok: true, id: 'import_4', backend: 'codex', messages: 2 });
    createTab.mockResolvedValue({
      id: 'tab-x',
      title: 't',
      backend: 'codex',
      createdAt: 1,
      updatedAt: 2,
    });
    attachmentsFork.mockRejectedValue(new Error('copy failed'));
    const { store, switches, deleted } = fakeStore('import_4', messages);

    await expect(importConversationArchive({ store })).rejects.toThrow('copy failed');
    expect(closeTab).toHaveBeenCalledWith('tab-x');
    expect(switches).toEqual([]);
    expect(deleted).toEqual(['import_4']);
  });
});
