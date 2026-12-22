// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React, { useRef } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const currentTargetId = vi.hoisted(() => ({ value: '' }));
const hostListeners = vi.hoisted(
  () => [] as Array<(files: Array<{ path: string; name: string }>, target?: unknown) => void>,
);

vi.mock('../src/services/api', () => ({
  currentHostDropTargetId: () => currentTargetId.value,
  hostDropTargetId: (target: { attributes?: Record<string, string> } | undefined) =>
    target?.attributes?.['data-nomi-composer-drop-target'] ?? '',
  isGoHost: () => false,
  onHostOnlyFiles: (
    fn: (files: Array<{ path: string; name: string }>, target?: unknown) => void,
  ) => {
    hostListeners.push(fn);
    return () => {
      const index = hostListeners.indexOf(fn);
      if (index >= 0) hostListeners.splice(index, 1);
    };
  },
  setCurrentHostDropTarget: vi.fn((id: string) => {
    currentTargetId.value = id;
  }),
}));

import { useDragDrop } from '../src/components/MessageInput/useDragDrop';

afterEach(() => {
  cleanup();
  hostListeners.length = 0;
  currentTargetId.value = '';
  document.body.removeAttribute('data-file-drop-target');
});

type Props = {
  id: string;
  onFiles: (files: File[]) => boolean;
  onHostFiles: (files: Array<{ path: string; name: string }>) => Promise<void>;
};

function Composer({ id, onFiles, onHostFiles }: Props) {
  const ref = useRef<HTMLDivElement>(null);
  useDragDrop(onFiles, onHostFiles, ref, id);
  return (
    <div ref={ref} data-testid={id} data-nomi-composer-drop-target={id} data-file-drop-target="" />
  );
}

describe('MessageInput file routing', () => {
  it('only handles a DOM drop in the composer that received it', () => {
    const first = vi.fn(() => true);
    const second = vi.fn(() => true);
    const file = new File(['hello'], 'notes.txt', { type: 'text/plain' });
    const { getByTestId } = render(
      <>
        <Composer id="first" onFiles={first} onHostFiles={async () => undefined} />
        <Composer id="second" onFiles={second} onHostFiles={async () => undefined} />
      </>,
    );

    fireEvent.drop(window, { dataTransfer: { types: ['Files'], files: [file] } });
    expect(first).not.toHaveBeenCalled();
    expect(second).not.toHaveBeenCalled();
    fireEvent.drop(getByTestId('second'), {
      dataTransfer: { types: ['Files'], files: [file] },
    });

    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledTimes(1);
    expect(second).toHaveBeenCalledWith([file]);
  });

  it('only delivers a host-only drop to the matching composer target', async () => {
    const first = vi.fn(async () => undefined);
    const second = vi.fn(async () => undefined);
    render(
      <>
        <Composer id="first" onFiles={() => true} onHostFiles={first} />
        <Composer id="second" onFiles={() => true} onHostFiles={second} />
      </>,
    );

    await waitFor(() => expect(hostListeners).toHaveLength(2));
    hostListeners[0]!([{ path: '/tmp/notes.txt', name: 'notes.txt' }], {
      attributes: { 'data-nomi-composer-drop-target': 'second' },
    });
    hostListeners[1]!([{ path: '/tmp/notes.txt', name: 'notes.txt' }], {
      attributes: { 'data-nomi-composer-drop-target': 'second' },
    });

    expect(first).not.toHaveBeenCalled();
    expect(second).toHaveBeenCalledWith([{ path: '/tmp/notes.txt', name: 'notes.txt' }]);
  });

  it('delivers blank-area DOM and host-only drops to a single visible composer even when body is a drop target', async () => {
    document.body.setAttribute('data-file-drop-target', '');
    const onFiles = vi.fn(() => true);
    const onHostFiles = vi.fn(async () => undefined);
    const file = new File(['hello'], 'blank.txt', { type: 'text/plain' });
    render(<Composer id="only" onFiles={onFiles} onHostFiles={onHostFiles} />);

    fireEvent.drop(document.body, { dataTransfer: { types: ['Files'], files: [file] } });
    expect(onFiles).toHaveBeenCalledTimes(1);
    expect(onFiles).toHaveBeenCalledWith([file]);

    await waitFor(() => expect(hostListeners).toHaveLength(1));
    hostListeners[0]!([{ path: '/tmp/blank.txt', name: 'blank.txt' }], { id: '' });
    expect(onHostFiles).toHaveBeenCalledWith([{ path: '/tmp/blank.txt', name: 'blank.txt' }]);
  });

  it('does not fall back to stale currentHostDropTargetId when host reports a target without composer attribute', async () => {
    document.body.setAttribute('data-file-drop-target', '');
    currentTargetId.value = 'first';
    const first = vi.fn(async () => undefined);
    const second = vi.fn(async () => undefined);
    render(
      <>
        <Composer id="first" onFiles={() => true} onHostFiles={first} />
        <Composer id="second" onFiles={() => true} onHostFiles={second} />
      </>,
    );

    await waitFor(() => expect(hostListeners).toHaveLength(2));
    const files = [{ path: '/tmp/blank.txt', name: 'blank.txt' }];
    for (const listener of [...hostListeners]) listener(files, { id: '' });

    expect(first).not.toHaveBeenCalled();
    expect(second).not.toHaveBeenCalled();
  });
});
