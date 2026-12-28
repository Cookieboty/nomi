import { describe, expect, it } from 'vitest';

import {
  normalizeSettingsTarget,
  SECTION_TABS,
  SETTINGS_NAV_CATEGORIES,
  SETTINGS_NAV_GROUPS,
  SETTINGS_SECTIONS,
  tabOf,
} from '../src/components/SettingsView/sections';

describe('设置分区：分类菜单', () => {
  it('13 个分区归入 5 大分类；偏好与外观 / 智能体与能力 / 扩展与生态 / 用量与安全 / 系统与关于', () => {
    expect(SETTINGS_SECTIONS.map((s) => s.id)).toEqual([
      'general',
      'appearance',
      'nomi',
      'ai',
      'knowledge',
      'computer',
      'ext',
      'marketplace',
      'connections',
      'usage',
      'privacy',
      'experimental',
      'about',
    ]);
    // 命令面板的设置条目由分区生成：不再有单独的「快捷键」入口
    expect(SETTINGS_SECTIONS.some((s) => (s.id as string) === 'shortcuts')).toBe(false);
    expect(SETTINGS_SECTIONS.map((s) => s.label)).toEqual([
      'ui.chat-settings.general',
      'ui.chat-settings.appearance',
      'ui.chat-settings.nomi-section',
      'ui.chat-settings.models-and-coding',
      'ui.chat-settings.knowledge-memory',
      'ui.chat-settings.computer-section',
      'ui.foundation.extensions-mcp',
      'ui.foundation.plugin-marketplace',
      'ui.providers-schedule.connections',
      'ui.chat-settings.usage-and-analytics',
      'ui.chat-settings.privacy-permissions',
      'ui.chat-settings.experimental-section',
      'ui.chat-settings.about-section',
    ]);
    expect(SETTINGS_NAV_CATEGORIES.map((c) => c.id)).toEqual([
      'preferences',
      'intelligence',
      'ecosystem',
      'governance',
      'system',
    ]);
    for (const cat of SETTINGS_NAV_CATEGORIES) {
      expect(cat.items.length).toBeGreaterThanOrEqual(2);
      expect(cat.items.length).toBeLessThanOrEqual(4);
    }
    expect(SETTINGS_NAV_CATEGORIES.flatMap((c) => c.items)).toEqual(
      SETTINGS_SECTIONS.map((s) => s.id),
    );
    expect(SETTINGS_NAV_GROUPS.flat()).toEqual(SETTINGS_SECTIONS.map((s) => s.id));
  });

  it('有标签页的分区：标签 id 唯一、分区存在，tabOf 只认本分区的标签', () => {
    for (const [section, tabs] of Object.entries(SECTION_TABS)) {
      const ids = tabs.map((t) => t.id);
      expect(new Set(ids).size).toBe(ids.length);
      expect(SETTINGS_SECTIONS.map((s) => s.id as string)).toContain(section);
    }
    expect(SECTION_TABS.general.map((t) => t.id)).toEqual([
      'basics',
      'shortcuts',
      'voice',
      'notify',
    ]);
    expect(SECTION_TABS.appearance.map((t) => t.id)).toEqual(['layout', 'backgrounds']);
    expect(SECTION_TABS.ai.map((t) => t.id)).toEqual([
      'routing',
      'assistants',
      'custom-agents',
      'providers',
      'local',
      'monitor',
    ]);
    expect(SECTION_TABS.usage.map((t) => t.id)).toEqual([
      'overview',
      'quota',
      'details',
      'quality',
      'config',
    ]);
    expect(SECTION_TABS.knowledge.map((t) => t.id)).toEqual(['kb', 'memory', 'schedule']);
    // 桌面权限从「隐私与权限」挪到「Nomi」（Nomi 自己的工具权限）
    // 已归档的对话从「通用」挪到「Nomi」（归档的是 Nomi 对话）
    // 权限与委派合在「permissions」一个标签下
    expect(SECTION_TABS.nomi.map((t) => t.id)).toEqual(['permissions', 'tools', 'archived']);
    // 手机控制面已移至「实验性功能」分区；隐私与权限保持三个标签
    expect(SECTION_TABS.privacy.map((t) => t.id)).toEqual(['data', 'outbound', 'export']);
    expect(tabOf('usage', 'quality')).toBe('quality');
    expect(tabOf('usage', 'requests')).toBeUndefined();
    expect(tabOf('knowledge', 'schedule')).toBe('schedule');
    expect(tabOf('knowledge', 'notes')).toBeUndefined();
    expect(tabOf('privacy', 'export')).toBe('export');
    expect(tabOf('privacy', 'phone')).toBeUndefined();
    expect(tabOf('privacy', undefined)).toBeUndefined();
  });

  it('normalizeSettingsTarget：兼容旧 models / coding 及 privacy+phone 深链接归一化', () => {
    expect(normalizeSettingsTarget('privacy', 'phone')).toEqual({
      section: 'experimental',
    });
    expect(normalizeSettingsTarget('usage', 'cost')).toEqual({
      section: 'usage',
      tab: 'overview',
    });
    expect(normalizeSettingsTarget('usage', 'requests')).toEqual({
      section: 'usage',
      tab: 'quality',
    });
    expect(normalizeSettingsTarget('usage', 'pricing')).toEqual({
      section: 'usage',
      tab: 'config',
    });
    expect(normalizeSettingsTarget('models', 'local')).toEqual({
      section: 'ai',
      tab: 'local',
    });
    expect(normalizeSettingsTarget('models', 'providers')).toEqual({
      section: 'ai',
      tab: 'providers',
    });
    expect(normalizeSettingsTarget('models', 'routing')).toEqual({
      section: 'ai',
      tab: 'routing',
    });
    expect(normalizeSettingsTarget('coding')).toEqual({
      section: 'ai',
      tab: 'assistants',
    });
    expect(normalizeSettingsTarget('studio')).toEqual({
      section: 'appearance',
      tab: 'layout',
    });
    expect(normalizeSettingsTarget('studio', 'backgrounds')).toEqual({
      section: 'appearance',
      tab: 'backgrounds',
    });
    expect(normalizeSettingsTarget('studio', 'plugins')).toEqual({
      section: 'marketplace',
    });
    expect(normalizeSettingsTarget('studio', 'css')).toEqual({
      section: 'appearance',
      tab: 'layout',
    });
    expect(normalizeSettingsTarget('studio', 'agents')).toEqual({
      section: 'ai',
      tab: 'custom-agents',
    });
    expect(normalizeSettingsTarget('studio', 'hooks')).toEqual({
      section: 'ext',
    });
    expect(normalizeSettingsTarget('coding', 'monitor')).toEqual({
      section: 'ai',
      tab: 'monitor',
    });
  });
});
