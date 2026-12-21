/**
 * 轻量角色窗词典子入口（@nomi-ai/i18n/mascot）：
 * 仅静态打包 packages/renderer、packages/ui、packages/voice 实际引用的 9 个 ui/* 词典文件，
 * 不含 electron/*、ui/session-workspace、ui/bots 等主窗口专属大词典。
 * 全量使用静态 JSON import（无 import.meta.glob），兼容 ESM 与 CommonJS 双构建。
 */
import ui_chat_settings_en from './locales/en/ui/chat-settings.json';
import ui_cli_monitor_en from './locales/en/ui/cli-monitor.json';
import ui_foundation_en from './locales/en/ui/foundation.json';
import ui_knowledge_local_en from './locales/en/ui/knowledge-local.json';
import ui_mascot_theme_en from './locales/en/ui/mascot-theme.json';
import ui_models_en from './locales/en/ui/models.json';
import ui_providers_schedule_en from './locales/en/ui/providers-schedule.json';
import ui_usage_tools_en from './locales/en/ui/usage-tools.json';
import ui_voice_mascot_en from './locales/en/ui/voice-mascot.json';
import ui_chat_settings_zh from './locales/zh/ui/chat-settings.json';
import ui_cli_monitor_zh from './locales/zh/ui/cli-monitor.json';
import ui_foundation_zh from './locales/zh/ui/foundation.json';
import ui_knowledge_local_zh from './locales/zh/ui/knowledge-local.json';
import ui_mascot_theme_zh from './locales/zh/ui/mascot-theme.json';
import ui_models_zh from './locales/zh/ui/models.json';
import ui_providers_schedule_zh from './locales/zh/ui/providers-schedule.json';
import ui_usage_tools_zh from './locales/zh/ui/usage-tools.json';
import ui_voice_mascot_zh from './locales/zh/ui/voice-mascot.json';
import { createTranslatorWith, type Locale, type Translate } from './runtime';

export {
  createTranslatorWith,
  format,
  isLocalePref,
  languageForLocale,
  resolveLocale,
  spaceAround,
  type Locale,
  type LocalePref,
  type Translate,
} from './runtime';

export type Language = 'zh' | 'en';

export const DICTIONARIES = {
  zh: {
    ui_chat_settings: ui_chat_settings_zh,
    ui_cli_monitor: ui_cli_monitor_zh,
    ui_foundation: ui_foundation_zh,
    ui_knowledge_local: ui_knowledge_local_zh,
    ui_mascot_theme: ui_mascot_theme_zh,
    ui_models: ui_models_zh,
    ui_providers_schedule: ui_providers_schedule_zh,
    ui_usage_tools: ui_usage_tools_zh,
    ui_voice_mascot: ui_voice_mascot_zh,
  },
  en: {
    ui_chat_settings: ui_chat_settings_en,
    ui_cli_monitor: ui_cli_monitor_en,
    ui_foundation: ui_foundation_en,
    ui_knowledge_local: ui_knowledge_local_en,
    ui_mascot_theme: ui_mascot_theme_en,
    ui_models: ui_models_en,
    ui_providers_schedule: ui_providers_schedule_en,
    ui_usage_tools: ui_usage_tools_en,
    ui_voice_mascot: ui_voice_mascot_en,
  },
} as const;

const MERGED_CACHE: Partial<Record<Language, Record<string, string>>> = {};

export function getDictionary(language: Language): Record<string, string> {
  const cached = MERGED_CACHE[language];
  if (cached) return cached;
  const merged: Record<string, string> = {};
  for (const part of Object.values(DICTIONARIES[language])) {
    Object.assign(merged, part);
  }
  MERGED_CACHE[language] = merged;
  return merged;
}

export function createTranslator(getLocale: () => Locale): Translate {
  return createTranslatorWith(getDictionary, getLocale);
}
