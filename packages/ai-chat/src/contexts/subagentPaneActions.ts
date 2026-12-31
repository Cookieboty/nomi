import type { SettingsSectionInput, SettingsTab } from '../components/SettingsView/sections';

/**
 * 主窗口的面板入口：侧栏里的设置 / 插件 / 模型 / 扩展等按钮和斜杠命令打开的就是主窗口这一份
 * （和主列输入栏是同一组回调）。不传时这些按钮不显示。
 */
export interface SubagentPaneActions {
  openPlugins?: () => void;
  openProviders?: () => void;
  /** 打开统一设置页（输入栏的设置按钮） */
  openSettings?: (section?: SettingsSectionInput, endpoint?: string, tab?: SettingsTab) => void;
  /** 打开某个 agent 的设置（斜杠命令 /config 之类） */
  openCodingSettings?: (backend: string) => void;
  openDesktop?: () => void;
  openHub?: () => void;
  openExt?: () => void;
  openLocal?: () => void;
}
