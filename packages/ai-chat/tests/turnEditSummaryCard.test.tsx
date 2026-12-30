// @vitest-environment happy-dom
import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import React from 'react';
import { afterEach, describe, expect, it } from 'vitest';

import {
  ChangesUiProvider,
  TurnEditSummaryCard,
  useChangesUi,
} from '../src/components/SessionWorkspace';
import type { ChangeEntry } from '../src/utils/sessionChanges';
import type { FileDiff } from '../src/utils/toolTrace';

function fakeDiff(file: string, added = 1, removed = 0): FileDiff {
  return {
    file,
    changeKind: 'edit',
    diff: {
      added,
      removed,
      lines: [
        { type: 'del', text: 'old', oldNo: 1 },
        { type: 'add', text: 'new', newNo: 1 },
      ],
    },
  };
}

function entry(file: string, i: number): ChangeEntry {
  return {
    file,
    added: 1 + i,
    removed: i,
    status: 'modified',
    letter: 'M',
    diff: fakeDiff(file, 1 + i, i),
    messageId: 'm1',
  };
}

function WorkbenchProbe() {
  const { workbench } = useChangesUi();
  return workbench ? <div data-testid="opened-wb">{workbench.messageId}</div> : null;
}

describe('TurnEditSummaryCard', () => {
  afterEach(() => {
    cleanup();
  });

  it('renders single-line compact change bar with total files, added and removed counts', () => {
    const entries = [entry('a.ts', 0), entry('b.ts', 1), entry('c.ts', 2)];
    render(
      <ChangesUiProvider>
        <TurnEditSummaryCard messageId="m1" entries={entries} cwd="/tmp" />
        <WorkbenchProbe />
      </ChangesUiProvider>,
    );
    const card = screen.getByTestId('turn-edit-summary');
    expect(card.textContent).toContain('3 个文件');
    expect(card.textContent).toContain('+6');
    expect(card.textContent).toContain('-3');
    expect(screen.queryByTestId('turn-undo')).toBeNull();
    expect(screen.queryByTestId('turn-open-fullscreen')).toBeNull();
    expect(screen.queryByTestId('turn-inline-diffs')).toBeNull();

    fireEvent.click(screen.getByTestId('turn-view-changes'));
    expect(screen.getByTestId('opened-wb').textContent).toBe('m1');
  });

  it('hides +0 -0 stats when entries have no line counts', () => {
    const entries: ChangeEntry[] = [
      { file: 'image.png', added: 0, removed: 0, status: 'added', letter: 'A', messageId: 'm2' },
    ];
    render(
      <ChangesUiProvider>
        <TurnEditSummaryCard messageId="m2" entries={entries} cwd="/tmp" />
      </ChangesUiProvider>,
    );
    const card = screen.getByTestId('turn-edit-summary');
    expect(card.textContent).toContain('1 个文件');
    expect(card.textContent).not.toContain('+0');
    expect(card.textContent).not.toContain('-0');
  });
});
