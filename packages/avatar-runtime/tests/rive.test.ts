import { describe, expect, it, vi } from 'vitest';

import {
  createRiveBackend,
  RIVE_EXPRESSIONS,
  RIVE_MOTION_ALIASES,
  RIVE_POC_MOTIONS,
} from '../src/backends/rive';
import { RIVE_FLAG_KEY, isRiveExperimentEnabled } from '../src/riveFlag';

/**
 * Production Rive renderer (docs/brand/rive-complete.md) — guard rails:
 *  1. it is OFF unless explicitly opted in,
 *  2. the backend only fires known view-model triggers.
 * (The official .riv binary and mother SVG live in the standalone character repository.)
 */
describe('rive experiment flag', () => {
  it('is off by default and only on for ?rive=1 or the localStorage opt-in', () => {
    const empty = { getItem: () => null };
    expect(isRiveExperimentEnabled('', empty)).toBe(false);
    expect(isRiveExperimentEnabled('?rive=0', empty)).toBe(false);
    expect(isRiveExperimentEnabled('?rive=1', empty)).toBe(true);
    expect(isRiveExperimentEnabled('?rive=full', empty)).toBe(true);
    expect(
      isRiveExperimentEnabled('', { getItem: (k) => (k === RIVE_FLAG_KEY ? '1' : null) }),
    ).toBe(true);
    expect(isRiveExperimentEnabled('', null)).toBe(false);
  });
});

describe('rive backend', () => {
  it('fires the matching trigger and rejects unknown motions', () => {
    const fire = vi.fn();
    const trigger = vi.fn((name: string) => ({ trigger: () => fire(name) }));
    const b = createRiveBackend(() => ({ trigger }));
    expect(b.kind).toBe('rive');
    expect(b.playMotion('wave')).toBe(true);
    expect(fire).toHaveBeenCalledWith('wave');
    expect(b.playMotion('moonwalk')).toBe(false);
    expect(b.capabilities().motions).toEqual([...RIVE_POC_MOTIONS]);
  });

  it('is a no-op while the Rive instance is not ready', () => {
    const b = createRiveBackend(() => null);
    expect(b.playMotion('wave')).toBe(false);
  });

  it('invokes onWake when triggers, talking state, or mouth envelope arrive', () => {
    const onWake = vi.fn();
    const fire = vi.fn();
    const num = { value: 0 };
    const b = createRiveBackend(
      () => ({
        trigger: (name) => ({ trigger: () => fire(name) }),
        number: () => num,
      }),
      { onWake },
    );
    b.playMotion('wave');
    b.setExpression('happy');
    b.setTalking(true);
    b.setMouthOpen(0.5);
    expect(onWake).toHaveBeenCalled();
    expect(onWake.mock.calls.length).toBeGreaterThanOrEqual(4);
  });

  it('routes every shared AI gesture to an authored native clip', () => {
    const fire = vi.fn();
    const b = createRiveBackend(() => ({
      trigger: (name) => ({ trigger: () => fire(name) }),
    }));
    for (const [alias, native] of Object.entries(RIVE_MOTION_ALIASES)) {
      expect(b.playMotion(alias), alias).toBe(true);
      expect(fire).toHaveBeenLastCalledWith(native);
    }
  });

  it('exposes the authored leg clips (ROUND18 step/squat, ROUND26 walk/run) as native triggers', () => {
    const fire = vi.fn();
    const b = createRiveBackend(() => ({ trigger: (name) => ({ trigger: () => fire(name) }) }));
    for (const clip of ['squat', 'step', 'walk', 'run']) {
      expect(b.playMotion(clip), clip).toBe(true);
      expect(fire).toHaveBeenLastCalledWith(clip);
    }
    expect(b.playMotion('crouch')).toBe(true);
    expect(fire).toHaveBeenLastCalledWith('squat');
    expect(b.playMotion('march')).toBe(true);
    expect(fire).toHaveBeenLastCalledWith('step');
    // ROUND26: walk / run are their own gait clips, no longer aliased to the march-in-place step
    expect(b.playMotion('walk')).toBe(true);
    expect(fire).toHaveBeenLastCalledWith('walk');
    expect(b.playMotion('jog')).toBe(true);
    expect(fire).toHaveBeenLastCalledWith('run');
  });

  it('drives expression, talking, and thresholded lip-sync triggers', () => {
    const fired: string[] = [];
    const b = createRiveBackend(() => ({
      trigger: (name) => ({ trigger: () => fired.push(name) }),
    }));
    b.setExpression('happy');
    b.setExpression('happy'); // no duplicate trigger while the expression is held
    b.setMouthOpen(0.5);
    b.setMouthOpen(0.6); // thresholded, does not spam a trigger every audio frame
    b.setTalking(true);
    b.setTalking(false);
    expect(fired).toEqual(['smile', 'mouth-open', 'talking', 'mouth-close']);
    expect(b.capabilities().expressions).toEqual([...RIVE_EXPRESSIONS]);
    expect(b.capabilities().lipSync).toBe(true);
  });

  it('writes viseme and mouthOpen ViewModel numbers when the host exposes them', () => {
    const nums: Record<string, number> = {};
    const fired: string[] = [];
    const b = createRiveBackend(() => ({
      trigger: (name) => ({ trigger: () => fired.push(name) }),
      number: (name) => ({
        get value() {
          return nums[name] ?? 0;
        },
        set value(v: number) {
          nums[name] = v;
        },
      }),
    }));
    b.setMouthOpen(0.5);
    expect(nums.mouthOpen).toBe(0.5);
    expect(nums.viseme).toBe(1); // A
    expect(fired).toContain('mouth-open');
    b.setMouthOpen(0);
    expect(nums.mouthOpen).toBe(0);
    expect(nums.viseme).toBe(0); // rest
    expect(fired).toContain('mouth-close');
  });
});
