import { describe, expect, it } from 'vitest';

import { parseHostFilesEvent } from '../src/services/api';

describe('host file event protocol', () => {
  it('parses structured files and target details', () => {
    expect(
      parseHostFilesEvent({
        files: [{ path: 'C:/work/notes.txt', size: 12 }],
        target: {
          id: 'composer-root',
          attributes: { 'data-nomi-composer-drop-target': 'second' },
        },
      }),
    ).toEqual({
      files: [{ path: 'C:/work/notes.txt', name: 'notes.txt', size: 12 }],
      target: {
        id: 'composer-root',
        attributes: { 'data-nomi-composer-drop-target': 'second' },
      },
    });
  });

  it('keeps accepting the legacy array payload', () => {
    expect(parseHostFilesEvent(['C:/work/notes.txt'])).toEqual({
      files: [{ path: 'C:/work/notes.txt', name: 'notes.txt' }],
    });
  });
});
