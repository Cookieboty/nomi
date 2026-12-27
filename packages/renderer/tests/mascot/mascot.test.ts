import {
  applyDirective,
  directiveForActivity,
  directiveForEvent,
  expressionForText,
  mascotRegistry,
  type MascotBackend,
} from '@nomi-ai/avatar-runtime';
import { repoPath } from '@nomi-ai/repo-paths';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { mascotReducer, type MascotState } from '../../src/contexts/MascotContext';
import { parseCatalog, pickModel, type MascotModel } from '../../src/mascot/catalog';
import { BUNDLED_PACK } from '../../src/mascot/characterConfig';
import { bubbleText, characterLine } from '../../src/mascot/characterCopy';
import { CHARACTER_LINE_IDS, greetingFor, MOUSEOVER_TIPS } from '../../src/mascot/tips';

const model = (name: string): MascotModel => ({
  name,
  displayName: name,
  path: `./${name}.vrm`,
  author: 'a',
  license: 'CC0-1.0',
  source: 'https://example.com',
});

describe('catalog', () => {
  it('drops entries without a licence', () => {
    const out = parseCatalog({
      models: [model('a'), { name: 'b', path: './b.vrm' }, { ...model('c'), license: '' }],
    });
    expect(out.map((m) => m.name)).toEqual(['a']);
    expect(parseCatalog(null)).toEqual([]);
  });

  it('picks the named model or falls back to the first (Nomi)', () => {
    const list = [model('a'), model('b')];
    expect(pickModel(list, 'b')?.name).toBe('b');
    expect(pickModel(list, 'gone')?.name).toBe('a');
    expect(pickModel(list, null)?.name).toBe('a');
  });

  it('bundles only the selected pack (generated from characters/test-dummy, no VRM)', async () => {
    const { pathToFileURL } = await import('node:url');
    const { loadPack, modelListFor } = await import(
      pathToFileURL(repoPath('scripts/character/pack.mjs')).href
    );
    const { pack } = await loadPack(repoPath('characters/test-dummy'));
    const list = parseCatalog(modelListFor(pack));
    expect(list.map((m) => m.name)).toEqual(['test-dummy']);
    expect(list[0].license).toBe('CC0-1.0');
    expect(list.some((m) => m.path.endsWith('.vrm'))).toBe(false);
  });
});

describe('expressionDirector', () => {
  it('maps text to emotions', () => {
    expect(expressionForText('抱歉，我做不到')).toBe('sad');
    expect(expressionForText('哼！讨厌')).toBe('angry');
    expect(expressionForText('太好了，完成啦')).toBe('happy');
    expect(expressionForText('')).toBe('neutral');
    expect(expressionForText('今天天气不错')).toBe('happy');
  });

  it('maps events to directives', () => {
    expect(directiveForActivity('thinking')).toMatchObject({ expression: 'relaxed', hold: true });
    expect(directiveForEvent({ kind: 'tool:executed', ok: false })?.expression).toBe('sad');
    expect(directiveForEvent({ kind: 'tool:executed', ok: true })?.expression).toBe('happy');
    expect(directiveForEvent({ kind: 'message:complete', text: 'sorry' })?.expression).toBe('sad');
    expect(directiveForEvent({ kind: 'tts:end' })).toBeNull();
  });
});

describe('mascotRegistry + applyDirective', () => {
  afterEach(() => vi.useRealTimers());

  it('applies then reverts expressions on the attached backend', () => {
    vi.useFakeTimers();
    const setExpression = vi.fn();
    const backend = { kind: 'sprite', setExpression } as unknown as MascotBackend;
    const detach = mascotRegistry.attach(backend);
    applyDirective({ expression: 'happy', holdMs: 1000 });
    expect(setExpression).toHaveBeenLastCalledWith('happy');
    vi.advanceTimersByTime(1000);
    expect(setExpression).toHaveBeenLastCalledWith('neutral');
    detach();
    expect(mascotRegistry.current()).toBeNull();
  });
});

describe('MascotContext reducer', () => {
  const base: MascotState = {
    currentMessage: null,
    messagePriority: 0,
    dragEnabled: false,
    modelList: [],
    modelName: 'b',
    panel: null,
  };

  it('keeps a valid saved model and respects message priority', () => {
    let s = mascotReducer(base, { type: 'SET_MODEL_LIST', payload: [model('a'), model('b')] });
    expect(s.modelName).toBe('b');
    s = mascotReducer(s, { type: 'SET_MESSAGE', payload: { text: 'hi', priority: 9 } });
    s = mascotReducer(s, { type: 'SET_MESSAGE', payload: { text: 'low', priority: 1 } });
    expect(s.currentMessage).toBe('hi');
    s = mascotReducer(
      { ...base, modelName: 'gone' },
      { type: 'SET_MODEL_LIST', payload: [model('a')] },
    );
    expect(s.modelName).toBe('a');
  });
});

describe('misc', () => {
  it('resolves character line ids safely (empty when no pack is bundled)', () => {
    expect(MOUSEOVER_TIPS.length).toBeGreaterThan(0);
    expect(CHARACTER_LINE_IDS.has('tip-ask-me-anything')).toBe(true);
    expect(greetingFor(8)).toBeTruthy();
    if (BUNDLED_PACK) {
      expect(bubbleText('tip-ask-me-anything')).toBe(characterLine('tip-ask-me-anything'));
    } else {
      expect(characterLine('tip-ask-me-anything')).toBeUndefined();
      expect(bubbleText('tip-ask-me-anything')).toBe('');
    }
  });
});
