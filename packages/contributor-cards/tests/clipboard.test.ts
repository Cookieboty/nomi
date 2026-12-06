import { afterEach, describe, expect, it, vi } from 'vitest';

import { copyPngToClipboard } from '../src/render';

const origNavigator = Object.getOwnPropertyDescriptor(globalThis, 'navigator');
const origClipboardItem = Object.getOwnPropertyDescriptor(globalThis, 'ClipboardItem');

afterEach(() => {
  if (origNavigator) Object.defineProperty(globalThis, 'navigator', origNavigator);
  else delete (globalThis as Record<string, unknown>).navigator;
  if (origClipboardItem) Object.defineProperty(globalThis, 'ClipboardItem', origClipboardItem);
  else delete (globalThis as Record<string, unknown>).ClipboardItem;
});

describe('copyPngToClipboard', () => {
  it('invokes clipboard.write synchronously with a Promise-backed ClipboardItem before render resolves', async () => {
    let resolvePng!: (blob: Blob) => void;
    const pngPromise = new Promise<Blob>((resolve) => {
      resolvePng = resolve;
    });
    const createdItems: Array<Record<string, unknown>> = [];
    class FakeClipboardItem {
      constructor(readonly items: Record<string, unknown>) {
        createdItems.push(items);
      }
    }
    const write = vi.fn(async (items: FakeClipboardItem[]) => {
      const value = items[0]?.items['image/png'];
      expect(value).toBeInstanceOf(Promise);
      await value;
    });

    Object.defineProperty(globalThis, 'ClipboardItem', {
      configurable: true,
      value: FakeClipboardItem,
    });
    Object.defineProperty(globalThis, 'navigator', {
      configurable: true,
      value: { clipboard: { write } },
    });

    const copyTask = copyPngToClipboard(() => pngPromise);
    expect(write).toHaveBeenCalledTimes(1);
    expect(createdItems).toHaveLength(1);
    expect(createdItems[0]!['image/png']).toBeInstanceOf(Promise);

    const blob = new Blob(['png'], { type: 'image/png' });
    resolvePng(blob);
    await copyTask;
    await expect(createdItems[0]!['image/png']).resolves.toBe(blob);
  });

  it('falls back to waiting for the Blob when ClipboardItem rejects Promise synchronously with TypeError', async () => {
    class BlobOnlyClipboardItem {
      constructor(readonly items: Record<string, unknown>) {
        if (items['image/png'] instanceof Promise) {
          throw new TypeError('Promise values unsupported');
        }
      }
    }
    const write = vi.fn(async () => {});
    Object.defineProperty(globalThis, 'ClipboardItem', {
      configurable: true,
      value: BlobOnlyClipboardItem,
    });
    Object.defineProperty(globalThis, 'navigator', {
      configurable: true,
      value: { clipboard: { write } },
    });

    const blob = new Blob(['png'], { type: 'image/png' });
    await copyPngToClipboard(async () => blob);
    expect(write).toHaveBeenCalledTimes(1);
    const written = (write.mock.calls[0]?.[0] as BlobOnlyClipboardItem[] | undefined)?.[0];
    expect(written?.items['image/png']).toBe(blob);
  });

  it('propagates clipboard.write rejection', async () => {
    class FakeClipboardItem {
      constructor(readonly items: Record<string, unknown>) {}
    }
    const write = vi.fn(async () => {
      throw new Error('denied');
    });
    Object.defineProperty(globalThis, 'ClipboardItem', {
      configurable: true,
      value: FakeClipboardItem,
    });
    Object.defineProperty(globalThis, 'navigator', {
      configurable: true,
      value: { clipboard: { write } },
    });

    await expect(
      copyPngToClipboard(async () => new Blob(['png'], { type: 'image/png' })),
    ).rejects.toThrow('denied');
  });
});
