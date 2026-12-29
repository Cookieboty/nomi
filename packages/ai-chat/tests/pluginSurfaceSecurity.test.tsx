// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const confirmMock = vi.fn();

vi.mock('../src/components/ConfirmDialog', () => ({
  confirmDialog: (opts: unknown) => confirmMock(opts),
}));

const handlers = new Map<
  string,
  (ctx: Record<string, unknown>, params: Record<string, unknown>) => Promise<unknown> | unknown
>();

vi.mock('../src/services/pluginBridge', () => ({
  hasEffectivePluginPermission: () => true,
  registerLocalBridgeHandler: (
    method: string,
    fn: (
      ctx: Record<string, unknown>,
      params: Record<string, unknown>,
    ) => Promise<unknown> | unknown,
  ) => {
    handlers.set(method, fn);
    return () => handlers.delete(method);
  },
}));

vi.mock('../src/services/plugins', () => ({
  getInstalledPlugins: () => [
    {
      id: 'vendor.routerone',
      enabled: true,
      error: '',
      runtimeRevision: 'rev-1',
      manifest: { version: '1.0.0', name: { zh: 'RouterOne', en: 'RouterOne' } },
      resolvedUISlots: [],
    },
  ],
  resolvePluginSlotTitle: () => 'Title',
}));

const exportSourceMock = vi.fn();
vi.mock('../src/services/exportConversation', () => ({
  loadExportSource: (...args: unknown[]) => exportSourceMock(...args),
}));

vi.mock('@nomi-ai/ui', async () => {
  const actual = await vi.importActual<Record<string, unknown>>('@nomi-ai/ui');
  return {
    ...actual,
    getLocale: () => 'zh',
    t: (key: string, ...args: string[]) => `${key}:${args.join(',')}`,
  };
});

import {
  redactSensitiveExportText,
  sanitizeAttachmentName,
  usePluginSurfaceBridge,
} from '../src/hooks/usePluginSurfaceBridge';
import type { ConversationStore } from '../src/services/conversationStore';

const Harness: React.FC = () => {
  usePluginSurfaceBridge({
    getConversationStore: () => ({}) as ConversationStore,
    getActiveSessionId: () => 'sess_1',
  });
  return null;
};

describe('usePluginSurfaceBridge security hardening', () => {
  beforeEach(() => {
    handlers.clear();
    confirmMock.mockReset();
    exportSourceMock.mockReset();
  });

  afterEach(() => {
    cleanup();
  });

  it('redacts local paths and credential patterns while keeping public https URLs', () => {
    const sample = [
      'see /Users/alice/secret/token.txt',
      'file:///Users/alice/notes.md',
      'win C:\\Users\\bob\\id_rsa',
      'key sk-abcdefghijklmnop123456',
      'r1 r1-live-secret-abcdef123456',
      'docs https://routerone.ai/docs/getting-started',
    ].join('\n');
    const redacted = redactSensitiveExportText(sample);
    expect(redacted).not.toContain('/Users/alice');
    expect(redacted).not.toContain('C:\\Users\\bob');
    expect(redacted).not.toContain('sk-abcdefghijklmnop123456');
    expect(redacted).not.toContain('r1-live-secret-abcdef123456');
    expect(redacted).toContain('https://routerone.ai/docs/getting-started');
    expect(sanitizeAttachmentName('/Users/alice/sk-abcdefghijklmnop123456.png')).toBe(
      '[REDACTED_SECRET].png',
    );
  });

  it('returns zero metadata when user rejects export', async () => {
    exportSourceMock.mockResolvedValue({
      id: 'sess_1',
      title: 'Private /Users/alice/project',
      backend: 'nomi',
      updatedAt: 12345,
      messages: [{ id: 'm1', role: 'user', content: 'hello', timestamp: 1 }],
    });
    confirmMock.mockResolvedValue(false);
    render(<Harness />);

    const fn = handlers.get('conversations.exportTurns');
    expect(fn).toBeTruthy();
    const res = (await fn!({ pluginId: 'vendor.routerone' }, {})) as Record<string, unknown>;
    expect(res).toEqual({
      cancelled: true,
      sessionId: '',
      title: '',
      backend: '',
      updatedAt: 0,
      turns: [],
    });
  });

  it('redacts title/content/error and exports only user-checked turns bound to target scope', async () => {
    exportSourceMock.mockResolvedValue({
      id: 'sess_1',
      title: 'Debug /Users/alice/app',
      backend: 'nomi',
      updatedAt: 99,
      messages: [
        { id: 'm1', role: 'user', content: 'token=my_secret_value_123', timestamp: 1 },
        {
          id: 'm2',
          role: 'assistant',
          content: 'path /Users/alice/file.ts',
          error: 'failed at C:\\temp\\x.log',
          timestamp: 2,
          images: [{ name: '/Users/alice/shot.png' }],
        },
        { id: 'draft_1', role: 'user', content: 'draft secret', timestamp: 3 },
      ],
    });
    confirmMock.mockImplementation(async (opts: { message: React.ReactNode }) => {
      // 用户取消勾选第一条消息，仅保留第二条
      const view = render(<>{opts.message}</>);
      const boxes = view.getAllByRole('checkbox');
      // boxes[0] = 全选, boxes[1] = m1, boxes[2] = m2
      fireEvent.click(boxes[1]);
      view.unmount();
      return true;
    });
    render(<Harness />);

    const fn = handlers.get('conversations.exportTurns');
    const res = (await fn!(
      { pluginId: 'vendor.routerone' },
      {
        scope: {
          accountId: 'u1',
          workspaceId: 'ws1',
          workspaceName: 'Acme Team',
          targetConversationId: 'tc1',
        },
      },
    )) as {
      title: string;
      turns: Array<{ id: string; content: string; error?: string }>;
    };

    expect(res.title).toBe('Debug [REDACTED_PATH]');
    expect(res.turns).toHaveLength(1);
    expect(res.turns[0].id).toBe('m2');
    expect(res.turns[0].content).not.toContain('/Users/alice');
    expect(res.turns[0].error).not.toContain('C:\\temp');
    expect(res.turns[0].content).toContain('[image: shot.png]');

    // 换一个目标团队会话必须重新触发确认（不复用不同目标的授权）
    confirmMock.mockClear();
    confirmMock.mockResolvedValue(false);
    const second = (await fn!(
      { pluginId: 'vendor.routerone' },
      {
        scope: {
          accountId: 'u1',
          workspaceId: 'ws1',
          targetConversationId: 'tc2',
        },
      },
    )) as { cancelled?: boolean; sessionId: string };
    expect(confirmMock).toHaveBeenCalledTimes(1);
    expect(second.cancelled).toBe(true);
    expect(second.sessionId).toBe('');
  });
});
