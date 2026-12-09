import {
  Button,
  Input,
  NumberField,
  SegmentedControl,
  Select,
  SettingRow,
  SettingsGroup,
  Slider,
  Switch,
  t,
} from '@nomi-ai/ui';
import React from 'react';

import {
  activeWorkbenchPreset,
  deleteLayoutPreset,
  resetWorkbench,
  saveLayoutPreset,
  setWorkbenchLayout,
  setWorkbenchSafeMode,
  type WorkbenchDensity,
  type WorkbenchLayoutPreset,
  type WorkbenchMessageStyle,
  type WorkbenchState,
} from '../../../services/workbench';
import { confirmDialog, promptDialog } from '../../ConfirmDialog';

import styles from './WorkbenchStudioSection.module.css';

interface Props {
  wb: WorkbenchState;
}

export const LayoutTab: React.FC<Props> = ({ wb }) => {
  const active = activeWorkbenchPreset(wb);

  const patchPreset = (patch: Partial<WorkbenchLayoutPreset>) => {
    void saveLayoutPreset({ ...active, ...patch });
  };

  const handleCreatePreset = async () => {
    const name = await promptDialog({
      title: t('ui.chat-settings.workbench-new-preset'),
      placeholder: t('ui.chat-settings.workbench-preset-name-placeholder'),
    });
    if (!name?.trim()) return;
    const id = `preset-${Date.now().toString(36)}`;
    await saveLayoutPreset({ ...active, id, name: name.trim() });
  };

  const handleDeletePreset = async () => {
    if (active.id === 'default') return;
    const ok = await confirmDialog({
      message: t('ui.chat-settings.workbench-delete-preset-confirm', active.name),
      danger: true,
    });
    if (ok) await deleteLayoutPreset(active.id);
  };

  const handleReset = async () => {
    const ok = await confirmDialog({
      message: t('ui.chat-settings.workbench-reset-confirm'),
      danger: true,
    });
    if (ok) await resetWorkbench();
  };

  return (
    <div className={styles.cardList}>
      <SettingsGroup title={t('ui.chat-settings.workbench-layout-presets')}>
        <SettingRow
          title={t('ui.chat-settings.workbench-active-preset')}
          description={t('ui.chat-settings.workbench-active-preset-desc')}
        >
          <div className={styles.rowGroup}>
            <Select
              size="sm"
              aria-label={t('ui.chat-settings.workbench-active-preset')}
              value={active.id}
              options={wb.layout.presets.map((p) => ({ value: p.id, label: p.name }))}
              onChange={(e) =>
                void setWorkbenchLayout({ ...wb.layout, activePresetId: e.target.value })
              }
            />
            <Button size="sm" variant="secondary" onClick={() => void handleCreatePreset()}>
              {t('ui.chat-settings.workbench-new-preset')}
            </Button>
            {active.id !== 'default' ? (
              <Button size="sm" variant="ghost" onClick={() => void handleDeletePreset()}>
                {t('ui.foundation.delete')}
              </Button>
            ) : null}
          </div>
        </SettingRow>

        <SettingRow
          title={t('ui.chat-settings.workbench-safe-mode')}
          description={t('ui.chat-settings.workbench-safe-mode-desc')}
        >
          <Switch
            checked={wb.safeMode}
            onChange={(checked) => void setWorkbenchSafeMode(checked)}
            aria-label={t('ui.chat-settings.workbench-safe-mode')}
          />
        </SettingRow>
      </SettingsGroup>

      <SettingsGroup title={t('ui.chat-settings.workbench-style-surface')}>
        <SettingRow title={t('ui.chat-settings.workbench-message-style')}>
          <Select
            size="sm"
            aria-label={t('ui.chat-settings.workbench-message-style')}
            value={active.messageStyle}
            options={[
              { value: 'default', label: t('ui.chat-settings.workbench-style-default') },
              { value: 'flat', label: t('ui.chat-settings.workbench-style-flat') },
              { value: 'bubble', label: t('ui.chat-settings.workbench-style-bubble') },
              { value: 'card', label: t('ui.chat-settings.workbench-style-card') },
              { value: 'document', label: t('ui.chat-settings.workbench-style-document') },
              { value: 'terminal', label: t('ui.chat-settings.workbench-style-terminal') },
            ]}
            onChange={(e) => patchPreset({ messageStyle: e.target.value as WorkbenchMessageStyle })}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-density')}>
          <SegmentedControl<WorkbenchDensity>
            aria-label={t('ui.chat-settings.workbench-density')}
            value={active.density}
            onChange={(density) => patchPreset({ density })}
            options={[
              { value: 'compact', label: t('ui.chat-settings.workbench-density-compact') },
              { value: 'comfortable', label: t('ui.chat-settings.workbench-density-comfortable') },
              { value: 'spacious', label: t('ui.chat-settings.workbench-density-spacious') },
            ]}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-glass-blur')}>
          <div className={styles.sliderWrap}>
            <Slider
              min={0}
              max={40}
              step={1}
              value={active.glassBlur}
              aria-label={t('ui.chat-settings.workbench-glass-blur')}
              onChange={(e) => patchPreset({ glassBlur: Number(e.target.value) })}
            />
            <span className={styles.sliderValue}>{active.glassBlur}px</span>
          </div>
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-surface-opacity')}>
          <div className={styles.sliderWrap}>
            <Slider
              min={0.15}
              max={1}
              step={0.05}
              value={active.surfaceOpacity}
              aria-label={t('ui.chat-settings.workbench-surface-opacity')}
              onChange={(e) => patchPreset({ surfaceOpacity: Number(e.target.value) })}
            />
            <span className={styles.sliderValue}>{Math.round(active.surfaceOpacity * 100)}%</span>
          </div>
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-max-width')}>
          <NumberField
            size="sm"
            min={0}
            max={3840}
            step={40}
            value={active.maxContentWidth}
            aria-label={t('ui.chat-settings.workbench-max-width')}
            onChange={(e) => patchPreset({ maxContentWidth: Number(e.target.value) || 0 })}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-font-sans')}>
          <Input
            size="sm"
            value={active.fontFamily ?? ''}
            placeholder="Inter, PingFang SC, sans-serif"
            aria-label={t('ui.chat-settings.workbench-font-sans')}
            onChange={(e) => patchPreset({ fontFamily: e.target.value })}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-font-mono')}>
          <Input
            size="sm"
            value={active.monoFontFamily ?? ''}
            placeholder="JetBrains Mono, monospace"
            aria-label={t('ui.chat-settings.workbench-font-mono')}
            onChange={(e) => patchPreset({ monoFontFamily: e.target.value })}
          />
        </SettingRow>
      </SettingsGroup>

      <SettingsGroup title={t('ui.chat-settings.workbench-panels-structure')}>
        <SettingRow title={t('ui.chat-settings.workbench-sidebar-position')}>
          <SegmentedControl<'left' | 'right'>
            aria-label={t('ui.chat-settings.workbench-sidebar-position')}
            value={active.sidebarPosition}
            onChange={(sidebarPosition) => patchPreset({ sidebarPosition })}
            options={[
              { value: 'left', label: t('ui.chat-settings.workbench-pos-left') },
              { value: 'right', label: t('ui.chat-settings.workbench-pos-right') },
            ]}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-composer-position')}>
          <SegmentedControl<'bottom' | 'floating'>
            aria-label={t('ui.chat-settings.workbench-composer-position')}
            value={active.composerPosition}
            onChange={(composerPosition) => patchPreset({ composerPosition })}
            options={[
              { value: 'bottom', label: t('ui.chat-settings.workbench-pos-bottom') },
              { value: 'floating', label: t('ui.chat-settings.workbench-pos-floating') },
            ]}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-hide-titlebar')}>
          <Switch
            checked={active.hideTitlebar}
            onChange={(hideTitlebar) => patchPreset({ hideTitlebar })}
            aria-label={t('ui.chat-settings.workbench-hide-titlebar')}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-hide-sidebar')}>
          <Switch
            checked={active.hideSidebar}
            onChange={(hideSidebar) => patchPreset({ hideSidebar })}
            aria-label={t('ui.chat-settings.workbench-hide-sidebar')}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-hide-side-workspace')}>
          <Switch
            checked={active.hideSideWorkspace}
            onChange={(hideSideWorkspace) => patchPreset({ hideSideWorkspace })}
            aria-label={t('ui.chat-settings.workbench-hide-side-workspace')}
          />
        </SettingRow>
      </SettingsGroup>

      <div className={styles.toolbar}>
        <Button size="sm" variant="danger" onClick={() => void handleReset()}>
          {t('ui.chat-settings.workbench-reset-all')}
        </Button>
      </div>
    </div>
  );
};
