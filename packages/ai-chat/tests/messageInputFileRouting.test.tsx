// @vitest-environment happy-dom
import { cleanup, fireEvent, render, waitFor } from '@testing-library/react';
import React, { useRef } from 'react';
import { afterEach, describe, expect, it, vi } from 'vitest';

const hostListeners = vi.hoisted(
  () => [] as Array<(files: Array<{ path: string; name: string }>, target?: unknown) => void>,
);

vi.mock('../src/services/api', () => ({
  currentHostDropTargetId: () => '',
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
  setCurrentHostDropTarget: vi.fn(),
}));

import { useDragDrop } from '../src/components/MessageInput/useDragDrop';

afterEach(() => {
  cleanup();
  hostListeners.length = 0;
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
});
