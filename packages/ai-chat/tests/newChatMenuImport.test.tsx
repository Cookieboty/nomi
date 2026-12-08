// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { NewChatMenu } from '../src/components/NewChatMenu';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());
vi.mock('../src/components/ProjectPicker', () => ({ ProjectPicker: () => null }));

afterEach(() => {
  cleanup();
  resetFakeApi();
});

describe('ZIP import destination', () => {
  it.each([
    { chosen: 'selected-project', fixed: undefined, expected: 'selected-project' },
    { chosen: 'selected-project', fixed: 'menu-project', expected: 'menu-project' },
    { chosen: undefined, fixed: undefined, expected: undefined },
  ])('imports to the local destination: $expected', async ({ chosen, fixed, expected }) => {
    const backend = installFakeApi({
      'conversations.importArchive': () => ({ ok: true, id: 'imported' }),
    });
    const onImported = vi.fn();
    const r = render(
      <NewChatMenu
        backends={['nomi']}
        bins={{}}
        project={{ chosen, set: vi.fn() }}
        importProjectId={fixed}
        onImported={onImported}
        onPick={vi.fn()}
      />,
    );
    expect(r.getByTestId('import-conversation-archive').textContent).toBe('导入会话（ZIP）');
    fireEvent.click(r.getByTestId('import-conversation-archive'));
    await waitFor(() => expect(onImported).toHaveBeenCalledOnce());
    expect(backend.inputs('conversations.importArchive')).toEqual([
      expected ? { projectId: expected } : {},
    ]);
  });

  it('keeps ZIP import and its destination after customizing visible backends', async () => {
    const backend = installFakeApi({
      'conversations.importArchive': () => ({ ok: true, id: 'imported' }),
    });
    const onImported = vi.fn();
    const r = render(
      <NewChatMenu
        backends={['nomi', 'codex']}
        bins={{ codex: '/usr/bin/codex' }}
        importProjectId="menu-project"
        onImported={onImported}
        onPick={vi.fn()}
        customization={{
          hideUninstalled: true,
          onHideUninstalledChange: vi.fn(),
          customBackends: null,
          onCustomBackendsChange: vi.fn(),
          onReset: vi.fn(),
          sidebarAgentOrder: null,
        }}
      />,
    );
    fireEvent.click(r.getByTestId('new-chat-customize-toggle'));
    expect(r.getByTestId('new-chat-customize-panel')).toBeTruthy();
    expect(r.queryByTestId('import-conversation-archive')).toBeNull();
    fireEvent.click(r.getByTestId('new-chat-customize-done'));
    fireEvent.click(r.getByTestId('import-conversation-archive'));
    await waitFor(() => expect(onImported).toHaveBeenCalledOnce());
    expect(backend.inputs('conversations.importArchive')).toEqual([{ projectId: 'menu-project' }]);
  });

  it('does not close the menu when the file dialog is cancelled', async () => {
    const backend = installFakeApi({ 'conversations.importArchive': () => ({ ok: false }) });
    const onImported = vi.fn();
    const r = render(
      <NewChatMenu backends={['nomi']} bins={{}} onPick={vi.fn()} onImported={onImported} />,
    );
    fireEvent.click(r.getByTestId('import-conversation-archive'));
    await backend.settle();
    expect(backend.inputs('conversations.importArchive')).toEqual([{}]);
    expect(onImported).not.toHaveBeenCalled();
  });
});
