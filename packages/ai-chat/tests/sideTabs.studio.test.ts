import { describe, expect, it } from 'vitest';

import {
  EMPTY_SIDE_TABS,
  isPageKey,
  isPluginStudioKey,
  openNewTab,
  openPluginStudioTab,
  pageKey,
  parseSideTabs,
} from '../src/utils/sideTabs';

describe('sideTabs · plugin-studio', () => {
  it('opens, deduplicates by docId, updates title, and replaces new-tab', () => {
    const withNew = openNewTab(EMPTY_SIDE_TABS, 'nt1');
    const newKey = pageKey(withNew.pages[0]!);

    const opened = openPluginStudioTab(
      withNew,
      {
        pluginId: 'nomi.canvas',
        studioType: 'ui-canvas',
        docId: 'doc_1',
        title: 'First Title',
      },
      { replace: newKey },
    );

    expect(opened.pages).toHaveLength(1);
    expect(opened.active).toBe('studio:doc_1');
    expect(isPluginStudioKey(opened.active)).toBe(true);
    expect(isPageKey(opened.active)).toBe(true);

    // Reopening same docId focuses existing tab and updates title instead of duplicating.
    const focused = openPluginStudioTab(opened, {
      pluginId: 'nomi.canvas',
      studioType: 'ui-canvas',
      docId: 'doc_1',
      title: 'Updated Title',
    });
    expect(focused.pages).toHaveLength(1);
    expect(focused.pages[0]).toMatchObject({
      kind: 'plugin-studio',
      docId: 'doc_1',
      title: 'Updated Title',
    });
  });

  it('survives parseSideTabs persistence round-trip', () => {
    const state = openPluginStudioTab(EMPTY_SIDE_TABS, {
      pluginId: 'nomi.slides',
      studioType: 'slides-ppt',
      docId: 'doc_deck',
      title: 'Launch Deck',
    });
    const parsed = parseSideTabs(JSON.parse(JSON.stringify(state)));
    expect(parsed?.pages).toHaveLength(1);
    expect(parsed?.active).toBe('studio:doc_deck');
  });
});
