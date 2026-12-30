import { readFileSync } from 'node:fs';

import { repoPath } from '@nomi-ai/repo-paths';
import { describe, expect, it } from 'vitest';

const read = (rel: string) => readFileSync(repoPath(rel), 'utf8');
const ruleBodies = (css: string, selector: string) => {
  const escaped = selector.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  return [...css.matchAll(new RegExp(`(?:^|[}/])\\s*${escaped}\\s*\\{([^}]*)\\}`, 'g'))].map(
    (match) => match[1] ?? '',
  );
};

describe('conversation typography boundaries', () => {
  it('keeps a 14px / 22px CSS fallback and fixed control sizes', () => {
    const css = read('packages/ai-chat/src/components/Conversation/index.module.css');
    const root = ruleBodies(css, '.root').join('\n');
    expect(root).toContain('--conv-text: 14px');
    expect(root).toContain('--conv-leading: 22px');
    expect(root).toContain('--conv-code: 14px');
    expect(root).toContain('--conv-ui: 14px');
    expect(root).toContain('--conv-meta: 13px');
  });

  it('keeps the message input fixed at 14px', () => {
    const css = read('packages/ai-chat/src/components/MessageInput/index.module.css');
    expect(css).toMatch(/\.textareaWrap\s*\{[^}]*--cd-composer-font-size:\s*14px/);
    expect(css).toMatch(
      /\.ghostLayer,\s*\.messageTextarea\s*\{[^}]*font-size:\s*var\(--cd-composer-font-size\)/,
    );
    expect(css).not.toContain('--composer-text');
  });

  it('keeps platform-specific sizing for ordinary UI only', () => {
    const css = read('packages/ai-chat/src/App.css');
    expect(css).toMatch(/html\[data-platform='win32'\][\s\S]*?--cd-font-size-md:\s*15px/);
    expect(css).toMatch(/html\[data-platform='linux'\][\s\S]*?--cd-font-size-md:\s*14\.5px/);
  });

  it('uses compact xs typography for composer toolbar chips and keeps icons aligned with text', () => {
    const chipFiles = [
      'packages/ai-chat/src/components/ModelControls/index.module.css',
      'packages/ai-chat/src/components/PermissionModeChip/index.module.css',
      'packages/ai-chat/src/components/MessageInput/SwarmComposerChip.module.css',
      'packages/ai-chat/src/components/MessageInput/index.module.css',
    ];
    for (const file of chipFiles) {
      const chip = ruleBodies(read(file), '.chip').join('\n');
      expect(chip, file).toContain('font-size: var(--cd-font-size-xs);');
      expect(chip, file).toContain('line-height: var(--cd-line-height-xs);');
    }

    const sidebarCss = read('packages/ai-chat/src/components/Sidebar/index.module.css');
    expect(sidebarCss).toContain('grid-template-columns: 16px minmax(0, 1fr) auto;');
    expect(sidebarCss).not.toContain('grid-template-columns: 14px minmax(0, 1fr) auto;');

    const toolCss = read('packages/ai-chat/src/components/Conversation/Tool.module.css');
    const toolLabel = ruleBodies(toolCss, '.label').join('\n');
    expect(toolLabel).toContain('align-items: center;');

    const modelCss = read('packages/ai-chat/src/components/ModelControls/index.module.css');
    const modelBrandIcon = ruleBodies(modelCss, '.brandIcon').join('\n');
    const modelLabel = ruleBodies(modelCss, '.label').join('\n');
    expect(modelBrandIcon).toContain('top: 0.5px;');
    expect(modelLabel).toContain('top: -1px;');
  });
});
