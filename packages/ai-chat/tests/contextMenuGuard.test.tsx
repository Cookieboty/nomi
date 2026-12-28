// @vitest-environment happy-dom
import { installContextMenuGuard } from '@nomi-ai/ui';
import { cleanup, fireEvent, render } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

describe('installContextMenuGuard', () => {
  let dispose: () => void;

  beforeEach(() => {
    dispose = installContextMenuGuard(document);
  });

  afterEach(() => {
    cleanup();
    dispose();
  });

  it('blocks native context menu on blank areas, buttons, and non-text inputs', () => {
    const { getByTestId } = render(
      <div data-testid="blank">
        <button type="button" data-testid="btn">
          Click
        </button>
        <input type="checkbox" data-testid="chk" />
        <input type="range" data-testid="rng" />
        <input type="text" disabled data-testid="disabled-txt" />
      </div>,
    );

    for (const id of ['blank', 'btn', 'chk', 'rng', 'disabled-txt']) {
      const allowed = fireEvent.contextMenu(getByTestId(id), { clientX: 50, clientY: 50 });
      expect(allowed).toBe(false);
    }
  });

  it('allows native context menu on editable controls and opt-in regions', () => {
    const { getByTestId } = render(
      <div>
        <input type="text" data-testid="txt" />
        <input type="password" data-testid="pwd" />
        <textarea data-testid="ta" />
        <div contentEditable suppressContentEditableWarning data-testid="ce">
          editable
        </div>
        <div data-allow-native-contextmenu>
          <span data-testid="opt-in">allowed</span>
        </div>
      </div>,
    );

    for (const id of ['txt', 'pwd', 'ta', 'ce', 'opt-in']) {
      const allowed = fireEvent.contextMenu(getByTestId(id), { clientX: 20, clientY: 20 });
      expect(allowed).toBe(true);
    }
  });

  it('lets custom React context menu handlers run before blocking default', () => {
    const onCustom = vi.fn((e: React.MouseEvent) => {
      expect(e.defaultPrevented).toBe(false);
      e.preventDefault();
    });
    const { getByTestId } = render(
      <div data-testid="row" onContextMenu={onCustom}>
        Row
      </div>,
    );

    const allowed = fireEvent.contextMenu(getByTestId('row'), { clientX: 10, clientY: 10 });
    expect(onCustom).toHaveBeenCalledTimes(1);
    expect(allowed).toBe(false);
  });

  it('allows native context menu only when right-clicking directly on an active selection', () => {
    const { getByTestId } = render(<p data-testid="para">selected text here</p>);
    const para = getByTestId('para');
    const textNode = para.firstChild!;
    const range = document.createRange();
    range.setStart(textNode, 0);
    range.setEnd(textNode, 8);
    range.getClientRects = () =>
      [
        {
          left: 10,
          top: 10,
          right: 90,
          bottom: 30,
          width: 80,
          height: 20,
          x: 10,
          y: 10,
          toJSON: () => ({}),
        },
      ] as unknown as DOMRectList;

    const sel = window.getSelection()!;
    sel.removeAllRanges();
    sel.addRange(range);

    expect(fireEvent.contextMenu(para, { clientX: 40, clientY: 20 })).toBe(true);
    expect(fireEvent.contextMenu(para, { clientX: 300, clientY: 300 })).toBe(false);

    sel.removeAllRanges();
  });
});
