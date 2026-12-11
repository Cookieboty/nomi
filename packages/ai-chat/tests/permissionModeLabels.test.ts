import { describe, expect, it } from 'vitest';

import { modeHint, modeLabel, supportedModes } from '../src/utils/permissionModes';

describe('per-CLI permission labels', () => {
  it('Kimi: Nomi auto is native yolo (still asks on risky actions), bypass is native auto (approves all)', () => {
    expect(modeLabel('auto', 'kimi')).toBe('日常自动');
    expect(modeLabel('bypass', 'kimi')).toBe('全部自动');
    expect(modeHint('auto', 'kimi')).toContain('危险动作仍询问');
    expect(modeHint('bypass', 'kimi')).toContain('不再询问');
  });

  it('every built-in CLI shows distinct labels for its supported modes', () => {
    for (const backend of ['antigravity', 'gemini', 'kimi', 'minimax', 'grok'] as const) {
      const labels = supportedModes(backend).map((m) => modeLabel(m, backend));
      expect(new Set(labels).size, `${backend}: ${labels.join(' | ')}`).toBe(labels.length);
    }
  });

  it('Grok exposes only its 4 real ACP modes (plan, manual, auto, bypass)', () => {
    expect(supportedModes('grok')).toEqual(['plan', 'manual', 'auto', 'bypass']);
    expect(modeLabel('auto', 'grok')).toBe('自动策略');
  });
});
