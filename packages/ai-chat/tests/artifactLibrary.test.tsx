// @vitest-environment happy-dom
import { t } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React, { useState } from 'react';
import { afterEach, expect, it, vi } from 'vitest';

import { ArtifactComposer } from '../src/components/AssetLibrary/ArtifactComposer';
import { DocumentPreview } from '../src/components/AssetLibrary/DocumentPreview';
import {
  ArtifactLibraryProvider,
  useLibrary,
  mergeArtifact,
} from '../src/contexts/ArtifactLibrary';
import { refreshPlugins } from '../src/services/plugins';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(() => {
  cleanup();
  resetFakeApi();
});

const request = { sessionId: 'a', messageId: 'a1', markdown: '# Weekend\n5000' };
function Save() {
  const library = useLibrary()!;
  return <button onClick={() => void library.save(request)}>save</button>;
}
function Host({ sessionId = 'a', children }: React.PropsWithChildren<{ sessionId?: string }>) {
  return (
    <ArtifactLibraryProvider
      active
      sessionId={sessionId}
      openMarket={vi.fn()}
      market={false}
      openLibrary={vi.fn()}
      leave={vi.fn()}
      toast={vi.fn()}
    >
      {children}
    </ArtifactLibraryProvider>
  );
}

it('saves visible Markdown directly from a reply without requiring a built-in library plugin', async () => {
  const fake = installFakeApi({
    'plugins.list': () => [],
    'studio.saveAnswer': () => ({ id: 'doc' }),
  });
  await refreshPlugins();
  render(
    <Host>
      <Save />
    </Host>,
  );
  fireEvent.click(screen.getByText('save'));
  await vi.waitFor(() =>
    expect(fake.inputs('studio.saveAnswer')).toEqual([{ ...request, title: 'Weekend' }]),
  );
});

it('rejects a mismatched pinned response and resets the same document when its link changes', async () => {
  installFakeApi({
    'plugins.list': () => [],
    'studio.getDoc': () => ({
      document: { id: 'd', title: 'Plan', items: {}, contentVersion: 2 },
      payloads: { body: 'live' },
    }),
    'studio.listRevisions': () => [{ contentVersion: 1 }, { contentVersion: 2 }],
  });
  await refreshPlugins();
  const view = (version: number) => (
    <Host>
      <DocumentPreview docId="d" version={version} onBack={vi.fn()} />
    </Host>
  );
  const root = render(view(2));
  await screen.findByText('live');
  root.rerender(view(1));
  expect(screen.queryByText('live')).toBeNull();
  await screen.findByText(t('ui.media.artifact-expired'));
  expect(screen.queryByText('live')).toBeNull();
  expect(screen.queryByText(t('ui.chat-settings.keep-editing'))).toBeNull();
});

it('pins old references, prevents edits on v1 and isolates drafts across sessions', async () => {
  const fake = installFakeApi({
    'plugins.list': () => [],
    'studio.getDoc': ({ version }) => ({
      document: { id: 'd', title: 'Plan', items: {}, contentVersion: version ?? 2 },
      payloads: { body: version === 1 ? '5000' : '4000' },
    }),
    'studio.listRevisions': () => [{ contentVersion: 1 }, { contentVersion: 2 }],
  });
  await refreshPlugins();
  const view = (id: string) => (
    <Host sessionId={id}>
      <DocumentPreview docId="d" version={1} onBack={vi.fn()} />
      <ArtifactComposer open={false} close={vi.fn()} recent={false} />
    </Host>
  );
  const root = render(view('b'));
  await screen.findByText('5000');
  expect(fake.inputs('studio.getDoc')).toContainEqual({
    docId: 'd',
    includePayloads: true,
    version: 1,
  });
  expect(screen.queryByText(t('ui.chat-settings.keep-editing'))).toBeNull();
  fireEvent.click(screen.getByText(t('ui.media.artifact-reference')));
  expect(screen.getByText(/Plan v1/)).toBeTruthy();
  root.rerender(view('c'));
  expect(screen.queryByText(/Plan v1/)).toBeNull();
  root.rerender(view('b'));
  expect(screen.getByText(/Plan v1/)).toBeTruthy();
  fireEvent.click(screen.getByText(t('ui.media.artifact-latest')));
  await screen.findByText('4000');
  fireEvent.click(screen.getByText(t('ui.chat-settings.keep-editing')));
  expect(screen.getByText(/Plan v2/)).toBeTruthy();
  expect(screen.queryByText(/Plan v1/)).toBeNull();
  expect(fake.inputs('studio.restoreRevision')).toHaveLength(0);
});

it('deduplicates references and keeps one write target', () => {
  const edit = { docId: 'a', title: 'A', version: 1, intent: 'edit' as const };
  const reference = { docId: 'b', title: 'B', version: 2, intent: 'reference' as const };
  const derive = { ...edit, docId: 'c', intent: 'derive' as const };
  expect(mergeArtifact([edit, reference], derive)).toEqual([reference, derive]);
  expect(mergeArtifact([edit, reference], reference)).toEqual([edit, reference]);
});

it('binds the first document selection to the newly allocated chat', async () => {
  const doc = { id: 'd', title: 'Weekend', studioType: 'markdown', contentVersion: 1 };
  installFakeApi({
    'plugins.list': () => [],
    'studio.listDocs': () => [doc],
  });
  await refreshPlugins();
  function Welcome() {
    const [session, setSession] = useState<string>();
    const [open, setOpen] = useState(true);
    return (
      <ArtifactLibraryProvider
        active
        sessionId={session}
        bindSession={() => {
          setSession('first');
          return 'first';
        }}
        openMarket={vi.fn()}
        market={false}
        openLibrary={vi.fn()}
        leave={vi.fn()}
        toast={vi.fn()}
      >
        <ArtifactComposer open={open} close={() => setOpen(false)} recent={false} />
      </ArtifactLibraryProvider>
    );
  }
  render(<Welcome />);
  fireEvent.click(await screen.findByRole('checkbox'));
  fireEvent.click(screen.getByText(t('ui.media.artifact-add', 1)));
  expect(screen.getByText(/Weekend v1/)).toBeTruthy();
});
