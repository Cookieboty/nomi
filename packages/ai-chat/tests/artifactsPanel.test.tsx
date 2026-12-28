// @vitest-environment happy-dom
import { t } from '@nomi-ai/ui';
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { DocumentTab } from '../src/components/SideWorkspace/DocumentTab';
import { ArtifactLibraryProvider } from '../src/contexts/ArtifactLibrary';
import { normalizeArtifactSessionId, studioTypeToArtifactKind } from '../src/services/artifacts';
import { resetStudioStoreForTests } from '../src/services/studio';
import {
  ARTIFACTS_SIDE_TAB,
  EMPTY_SIDE_TABS,
  openArtifactsTab,
  parseSideTabs,
  resolveActive,
  sideTabItems,
} from '../src/utils/sideTabs';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

afterEach(() => {
  cleanup();
  resetStudioStoreForTests();
  resetFakeApi();
});

describe('artifacts helpers & sideTabs state', () => {
  it('maps studio types to artifact kinds and normalizes sessionId', () => {
    expect(studioTypeToArtifactKind('ui-canvas')).toBe('canvas');
    expect(studioTypeToArtifactKind('slides-ppt')).toBe('slides');
    expect(studioTypeToArtifactKind('rich-doc')).toBe('doc');
    expect(studioTypeToArtifactKind('web-artifact')).toBe('web');
    expect(studioTypeToArtifactKind('sheet-table')).toBe('sheet');
    expect(studioTypeToArtifactKind('unknown-x')).toBe('other');

    expect(normalizeArtifactSessionId('nomi:conv-123')).toBe('conv-123');
    expect(normalizeArtifactSessionId('conv-123')).toBe('conv-123');
    expect(normalizeArtifactSessionId('  ')).toBe('');
  });

  it('opens and persists artifacts tab uniquely in sideTabs', () => {
    const s1 = openArtifactsTab(EMPTY_SIDE_TABS, { docId: 'doc_1', kindFilter: 'slides' });
    expect(resolveActive(s1, false)).toBe(ARTIFACTS_SIDE_TAB);
    expect(sideTabItems(s1).some((x) => x.kind === 'artifacts')).toBe(true);

    const s2 = openArtifactsTab(s1, { docId: 'doc_2' });
    expect(s2.pages).toHaveLength(1);
    expect(s2.pages[0]).toMatchObject({ kind: 'artifacts', docId: 'doc_2' });

    const roundtrip = parseSideTabs(JSON.parse(JSON.stringify(s2)));
    expect(roundtrip?.pages).toHaveLength(1);
    expect(roundtrip?.pages[0]).toMatchObject({ kind: 'artifacts', docId: 'doc_2' });
  });
});

describe('DocumentTab lightweight preview', () => {
  it('shows marketplace entry when no docId is selected', () => {
    const openLibrary = vi.fn();
    render(
      <ArtifactLibraryProvider
        active
        sessionId="s1"
        market={false}
        openMarket={vi.fn()}
        openLibrary={openLibrary}
        leave={vi.fn()}
        toast={vi.fn()}
      >
        <DocumentTab />
      </ArtifactLibraryProvider>,
    );
    fireEvent.click(screen.getByText(t('ui.media.artifact-open')));
    expect(openLibrary).toHaveBeenCalled();
  });

  it('renders Markdown preview directly when docId is provided', async () => {
    installFakeApi({
      'studio.getDoc': () => ({
        document: { id: 'doc_md', title: 'Summary', items: {}, contentVersion: 1 },
        payloads: { body: 'Hello Markdown' },
      }),
      'studio.listRevisions': () => [{ contentVersion: 1 }],
    });
    render(
      <ArtifactLibraryProvider
        active
        sessionId="s1"
        market={false}
        openMarket={vi.fn()}
        openLibrary={vi.fn()}
        leave={vi.fn()}
        toast={vi.fn()}
      >
        <DocumentTab docId="doc_md" />
      </ArtifactLibraryProvider>,
    );
    await screen.findByText('Hello Markdown');
  });
});
