// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  StudioArtifactCard,
  extractStudioArtifact,
} from '../src/components/Conversation/StudioArtifactCard';
import * as pluginBridge from '../src/services/pluginBridge';
import { initPlugins, refreshPlugins } from '../src/services/plugins';
import {
  getStudioSummary,
  initStudio,
  resetStudioStoreForTests,
  subscribeStudioHandoff,
} from '../src/services/studio';
import {
  DEFAULT_WORKBENCH_STATE,
  resetWorkbench,
  setWorkbenchSafeMode,
} from '../src/services/workbench';

import { installFakeApi, resetFakeApi } from './helpers/fakeApi';

vi.mock('../src/services/api', async () => (await import('./helpers/fakeApi')).fakeApiModule());

const openPluginStudioMock = vi.fn();

vi.mock('../src/contexts/SubagentPaneContext', () => ({
  useSubagentPane: () => ({
    openPluginStudio: openPluginStudioMock,
  }),
}));

afterEach(async () => {
  cleanup();
  openPluginStudioMock.mockReset();
  resetStudioStoreForTests();
  resetFakeApi();
  await resetWorkbench();
});

describe('Studio frontend service & StudioArtifactCard', () => {
  it('subscribes to summaryChanged, docChanged -> bridge, and handoffRequested', async () => {
    const fake = installFakeApi({
      'studio.summary': () => ({
        byProject: {
          proj_1: {
            docCount: 1,
            itemCount: 4,
            changedCount: 2,
            openComments: 1,
            latestDocId: 'doc_1',
            latestStudioType: 'ui-canvas',
            latestTitle: 'Mobile Kit',
          },
        },
        bySession: {},
        totalDocs: 1,
      }),
    });
    const broadcastSpy = vi.spyOn(pluginBridge, 'broadcastBridgeEvent');
    const handoffSpy = vi.fn();
    const offHandoff = subscribeStudioHandoff(handoffSpy);

    const stop = initStudio();
    await waitFor(() => {
      expect(getStudioSummary().totalDocs).toBe(1);
    });
    expect(getStudioSummary().byProject.proj_1?.itemCount).toBe(4);

    await fake.emit('studio.docChanged', {
      docId: 'doc_1',
      studioType: 'ui-canvas',
      projectId: 'proj_secret',
      sessionId: 'sess_secret',
      revision: 3,
      reason: 'upsert',
      updatedItemIds: ['itm_1'],
    });
    expect(broadcastSpy).toHaveBeenCalledWith(
      'studio.docChanged',
      expect.objectContaining({ docId: 'doc_1', revision: 3 }),
      expect.any(Function),
    );
    const broadcastedPayload = broadcastSpy.mock.calls[0]?.[1] as Record<string, unknown>;
    expect(broadcastedPayload).not.toHaveProperty('projectId');
    expect(broadcastedPayload).not.toHaveProperty('sessionId');

    await fake.emit('studio.handoffRequested', {
      sourceDocId: 'doc_1',
      targetDocId: 'doc_2',
      targetStudioType: 'slides-ppt',
      targetTitle: 'Review Deck',
      copiedItemIds: ['itm_1'],
    });
    expect(handoffSpy).toHaveBeenCalledWith(
      expect.objectContaining({ targetDocId: 'doc_2', targetStudioType: 'slides-ppt' }),
    );

    offHandoff();
    stop();
    broadcastSpy.mockRestore();
  });

  it('extracts StudioArtifactInfo and opens matching studio plugin on click', async () => {
    installFakeApi({
      'workbench.get': () => DEFAULT_WORKBENCH_STATE,
      'workbench.setSafeMode': ({ enabled }: { enabled: boolean }) => ({
        ...DEFAULT_WORKBENCH_STATE,
        safeMode: enabled,
      }),
      'workbench.reset': () => DEFAULT_WORKBENCH_STATE,
      'plugins.list': () => [
        {
          id: 'nomi.canvas',
          enabled: true,
          tier: 'sandboxed',
          installedAt: 1,
          grantedAt: 1,
          manifest: {
            schemaVersion: 1,
            id: 'nomi.canvas',
            version: '1.0.0',
            name: { en: 'Canvas' },
          },
          resolvedStudios: [
            {
              pluginId: 'nomi.canvas',
              studioType: 'ui-canvas',
              id: 'canvas',
              title: { en: 'UI Canvas' },
              entry: 'index.html',
              url: 'plugin://nomi.canvas/index.html',
            },
          ],
        },
      ],
    });
    await refreshPlugins();
    initPlugins();

    const call = {
      id: 'c1',
      name: 'studio_upsert_items',
      status: 'done' as const,
      input: '{}',
      output: JSON.stringify({
        ok: true,
        docId: 'doc_ui_1',
        studioType: 'ui-canvas',
        title: 'Settings Redesign',
        itemCount: 6,
        updatedItemIds: ['a', 'b', 'c'],
        changedCount: 3,
        openComments: 1,
      }),
    };
    const extracted = extractStudioArtifact(call);
    expect(extracted).toMatchObject({
      docId: 'doc_ui_1',
      studioType: 'ui-canvas',
      updatedCount: 3,
      changedCount: 3,
    });

    render(<StudioArtifactCard call={call} />);
    const openBtn = await screen.findByTestId('studio-artifact-open');
    expect((openBtn as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(openBtn);

    expect(openPluginStudioMock).toHaveBeenCalledWith({
      pluginId: 'nomi.canvas',
      studioType: 'ui-canvas',
      docId: 'doc_ui_1',
      title: 'Settings Redesign',
    });

    // Safe Mode disables the button cleanly.
    await setWorkbenchSafeMode(true);
    await waitFor(() => {
      expect((screen.getByTestId('studio-artifact-open') as HTMLButtonElement).disabled).toBe(true);
    });
  });
});
