import {
  Badge,
  Button,
  Disclosure,
  Icon,
  Notice,
  SegmentedControl,
  SettingRow,
  SettingsGroup,
  Slider,
  Switch,
  Tooltip,
  t,
} from '@nomi-ai/ui';
import { IconPlus } from '@tabler/icons-react';
import React, { useState } from 'react';

import {
  activeWorkbenchPreset,
  deleteLayoutPreset,
  isBuiltinPresetModified,
  isBuiltinWorkbenchPreset,
  resetSinglePresetValues,
  resetWorkbench,
  saveLayoutPreset,
  saveLayoutPresetDebounced,
  setWorkbenchLayout,
  setWorkbenchSafeMode,
  type WorkbenchDensity,
  type WorkbenchLayoutPreset,
  type WorkbenchMessageStyle,
  type WorkbenchState,
} from '../../../services/workbench';
import { confirmDialog, promptDialog } from '../../ConfirmDialog';
import type { AppearanceTab } from '../sections';

import { FontSettingField } from './FontSettingField';
import { WorkbenchMiniPreview } from './WorkbenchMiniPreview';
import redesignStyles from './WorkbenchStudioRedesign.module.css';
import styles from './WorkbenchStudioSection.module.css';

interface Props {
  wb: WorkbenchState;
  onSwitchTab?: (tab: AppearanceTab) => void;
}

type WidthMode = 'full' | '860' | '1120' | 'custom';

function getWidthMode(px: number): WidthMode {
  if (px <= 0) return 'full';
  if (px === 860) return '860';
  if (px === 1120) return '1120';
  return 'custom';
}

function presetDisplayName(p: WorkbenchLayoutPreset): string {
  if (p.id === 'default' && p.name === 'Standard Workbench') {
    return t('ui.workbench.preset-standard');
  }
  if (p.id === 'focus' && p.name === 'Focus Writing') {
    return t('ui.workbench.preset-focus');
  }
  if (p.id === 'command-deck' && p.name === 'Command Deck') {
    return t('ui.workbench.preset-command-deck');
  }
  return p.name;
}

function presetSummaryText(p: WorkbenchLayoutPreset): string {
  if (p.id === 'default') return t('ui.workbench.preset-standard-desc');
  if (p.id === 'focus') return t('ui.workbench.preset-focus-desc');
  if (p.id === 'command-deck') return t('ui.workbench.preset-command-deck-desc');
  return p.composerPosition === 'floating'
    ? t('ui.chat-settings.workbench-pos-floating')
    : t('ui.chat-settings.workbench-pos-bottom');
}

const MESSAGE_STYLE_OPTIONS: Array<{ value: WorkbenchMessageStyle; labelKey: string }> = [
  { value: 'default', labelKey: 'ui.chat-settings.workbench-style-default' },
  { value: 'bubble', labelKey: 'ui.chat-settings.workbench-style-bubble' },
  { value: 'card', labelKey: 'ui.chat-settings.workbench-style-card' },
  { value: 'flat', labelKey: 'ui.chat-settings.workbench-style-flat' },
  { value: 'document', labelKey: 'ui.chat-settings.workbench-style-document' },
  { value: 'terminal', labelKey: 'ui.chat-settings.workbench-style-terminal' },
];

export const LayoutTab: React.FC<Props> = ({ wb, onSwitchTab }) => {
  const active = activeWorkbenchPreset(wb);
  const [fontNotice, setFontNotice] = useState('');

  const isBuiltin = isBuiltinWorkbenchPreset(active.id);
  const isPluginPreset = active.id.startsWith('plugin.');
  const builtinModified = isBuiltin && isBuiltinPresetModified(active);
  const widthMode = getWidthMode(active.maxContentWidth);
  const bothChromeHidden = active.hideTitlebar && active.hideSidebar;
  const hasAdvancedCustomizations =
    active.glassBlur > 0 ||
    active.surfaceOpacity < 0.99 ||
    Math.abs(active.radiusScale - 1) > 0.01 ||
    Boolean(active.fontFamily?.trim()) ||
    Boolean(active.monoFontFamily?.trim());

  const patchPresetImmediate = (patch: Partial<WorkbenchLayoutPreset>) => {
    void saveLayoutPreset({ ...active, ...patch });
  };

  const patchPresetDebounced = (patch: Partial<WorkbenchLayoutPreset>) => {
    saveLayoutPresetDebounced({ ...active, ...patch });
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

  const handleRenamePreset = async () => {
    if (isBuiltin || isPluginPreset) return;
    const name = await promptDialog({
      title: t('ui.workbench.rename-preset-title'),
      defaultValue: active.name,
      placeholder: t('ui.chat-settings.workbench-preset-name-placeholder'),
    });
    if (!name?.trim()) return;
    await saveLayoutPreset({ ...active, name: name.trim() });
  };

  const handleDeletePreset = async () => {
    if (active.id === 'default') return;
    const ok = await confirmDialog({
      message: t('ui.chat-settings.workbench-delete-preset-confirm', presetDisplayName(active)),
      danger: true,
    });
    if (ok) await deleteLayoutPreset(active.id);
  };

  const handleRestorePreset = () => {
    void saveLayoutPreset(resetSinglePresetValues(active));
  };

  const handleResetAll = async () => {
    const ok = await confirmDialog({
      message: t('ui.chat-settings.workbench-reset-confirm'),
      danger: true,
    });
    if (ok) await resetWorkbench();
  };

  const handleWidthMode = (mode: WidthMode) => {
    if (mode === 'full') patchPresetImmediate({ maxContentWidth: 0 });
    else if (mode === '860') patchPresetImmediate({ maxContentWidth: 860 });
    else if (mode === '1120') patchPresetImmediate({ maxContentWidth: 1120 });
    else if (active.maxContentWidth <= 0) patchPresetImmediate({ maxContentWidth: 960 });
  };

  return (
    <div className={styles.cardList}>
      <SettingsGroup
        title={t('ui.chat-settings.workbench-layout-presets')}
        description={t('ui.chat-settings.workbench-active-preset-desc')}
        actions={
          <div className={styles.rowGroup}>
            {builtinModified && (
              <Button
                size="sm"
                variant="ghost"
                onClick={handleRestorePreset}
                data-testid="workbench-restore-preset"
              >
                {t('ui.workbench.restore-preset')}
              </Button>
            )}
            {!isBuiltin && !isPluginPreset && (
              <>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => void handleRenamePreset()}
                  data-testid="workbench-rename-preset"
                >
                  {t('ui.cli-monitor.rename')}
                </Button>
                <Button size="sm" variant="ghost" onClick={() => void handleDeletePreset()}>
                  {t('ui.foundation.delete')}
                </Button>
              </>
            )}
            <Button size="sm" variant="secondary" onClick={() => void handleCreatePreset()}>
              <Icon icon={IconPlus} size={14} />
              {t('ui.chat-settings.workbench-new-preset')}
            </Button>
          </div>
        }
      >
        <div className={redesignStyles.presetCardGrid}>
          {wb.layout.presets.map((p) => {
            const isSelected = p.id === active.id;
            const showModified = isSelected && builtinModified;
            return (
              <button
                key={p.id}
                type="button"
                aria-pressed={isSelected}
                data-testid={`workbench-preset-card-${p.id}`}
                className={`${redesignStyles.presetCard} ${
                  isSelected ? redesignStyles.presetCardActive : ''
                }`}
                onClick={() => void setWorkbenchLayout({ ...wb.layout, activePresetId: p.id })}
              >
                <WorkbenchMiniPreview
                  preset={p}
                  safeMode={wb.safeMode && isSelected}
                  bgEnabled={wb.background.enabled}
                  compact
                />
                <span className={redesignStyles.presetCardHead}>
                  <span className={redesignStyles.presetCardName}>{presetDisplayName(p)}</span>
                  {showModified && (
                    <Badge tone="warning" data-testid="workbench-preset-modified-badge">
                      {t('ui.workbench.preset-modified')}
                    </Badge>
                  )}
                </span>
                <span className={redesignStyles.presetCardDesc}>{presetSummaryText(p)}</span>
              </button>
            );
          })}
        </div>
      </SettingsGroup>

      <SettingsGroup
        title={t('ui.chat-settings.workbench-panels-structure')}
        actions={
          !wb.background.enabled && onSwitchTab ? (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => onSwitchTab('backgrounds')}
              data-testid="workbench-goto-backgrounds"
            >
              {t('ui.workbench.goto-backgrounds')}
            </Button>
          ) : undefined
        }
      >
        <SettingRow title={t('ui.chat-settings.workbench-message-style')}>
          <div className={redesignStyles.stylePillGrid}>
            {MESSAGE_STYLE_OPTIONS.map((opt) => {
              const on = active.messageStyle === opt.value;
              return (
                <button
                  key={opt.value}
                  type="button"
                  aria-pressed={on}
                  className={`${redesignStyles.stylePill} ${
                    on ? redesignStyles.stylePillActive : ''
                  }`}
                  onClick={() => patchPresetImmediate({ messageStyle: opt.value })}
                >
                  {t(opt.labelKey)}
                </button>
              );
            })}
          </div>
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-density')}>
          <SegmentedControl<WorkbenchDensity>
            size="sm"
            aria-label={t('ui.chat-settings.workbench-density')}
            value={active.density}
            onChange={(density) => patchPresetImmediate({ density })}
            options={[
              { value: 'compact', label: t('ui.chat-settings.workbench-density-compact') },
              {
                value: 'comfortable',
                label: t('ui.chat-settings.workbench-density-comfortable'),
              },
              { value: 'spacious', label: t('ui.chat-settings.workbench-density-spacious') },
            ]}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-max-width')}>
          <SegmentedControl<WidthMode>
            size="sm"
            aria-label={t('ui.chat-settings.workbench-max-width')}
            value={widthMode}
            onChange={handleWidthMode}
            options={[
              { value: 'full', label: t('ui.workbench.width-unlimited') },
              { value: '860', label: t('ui.workbench.width-comfortable') },
              { value: '1120', label: t('ui.workbench.width-wide') },
              { value: 'custom', label: t('ui.providers-schedule.custom') },
            ]}
          />
        </SettingRow>

        {widthMode !== 'full' && (
          <SettingRow title={t('ui.workbench.width-slider-label')}>
            <div className={redesignStyles.sliderInline}>
              <Slider
                className={styles.flexSlider}
                min={480}
                max={2400}
                step={40}
                value={Math.max(480, active.maxContentWidth)}
                aria-label={t('ui.workbench.width-slider-label')}
                data-testid="workbench-max-width-slider"
                onChange={(e) =>
                  patchPresetDebounced({ maxContentWidth: Number(e.target.value) || 480 })
                }
              />
              <span className={styles.sliderValue}>{active.maxContentWidth}px</span>
            </div>
          </SettingRow>
        )}

        <SettingRow title={t('ui.chat-settings.workbench-sidebar-position')}>
          <SegmentedControl<'left' | 'right'>
            size="sm"
            aria-label={t('ui.chat-settings.workbench-sidebar-position')}
            value={active.sidebarPosition}
            onChange={(sidebarPosition) => patchPresetImmediate({ sidebarPosition })}
            options={[
              { value: 'left', label: t('ui.chat-settings.workbench-pos-left') },
              { value: 'right', label: t('ui.chat-settings.workbench-pos-right') },
            ]}
          />
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-composer-position')}>
          <SegmentedControl<'bottom' | 'floating'>
            size="sm"
            aria-label={t('ui.chat-settings.workbench-composer-position')}
            value={active.composerPosition}
            onChange={(composerPosition) => patchPresetImmediate({ composerPosition })}
            options={[
              { value: 'bottom', label: t('ui.chat-settings.workbench-pos-bottom') },
              { value: 'floating', label: t('ui.chat-settings.workbench-pos-floating') },
            ]}
          />
        </SettingRow>

        <div className={styles.toggleCardGrid}>
          {[
            {
              id: 'hide-titlebar',
              label: t('ui.chat-settings.workbench-hide-titlebar'),
              checked: active.hideTitlebar,
              onToggle: (hideTitlebar: boolean) => patchPresetImmediate({ hideTitlebar }),
            },
            {
              id: 'hide-sidebar',
              label: t('ui.chat-settings.workbench-hide-sidebar'),
              checked: active.hideSidebar,
              onToggle: (hideSidebar: boolean) => patchPresetImmediate({ hideSidebar }),
            },
            {
              id: 'hide-side-workspace',
              label: t('ui.chat-settings.workbench-hide-side-workspace'),
              checked: active.hideSideWorkspace,
              onToggle: (hideSideWorkspace: boolean) => patchPresetImmediate({ hideSideWorkspace }),
            },
          ].map((item) => (
            <div
              key={item.id}
              className={styles.toggleCard}
              data-checked={item.checked || undefined}
              data-testid={`workbench-toggle-${item.id}`}
              onClick={(e) => {
                if (!(e.target as HTMLElement).closest('.cd-switch')) {
                  item.onToggle(!item.checked);
                }
              }}
            >
              <Switch checked={item.checked} onChange={item.onToggle} aria-label={item.label} />
              <span className={styles.propLabel}>{item.label}</span>
            </div>
          ))}
        </div>

        {bothChromeHidden && (
          <Notice tone="warning" data-testid="workbench-both-chrome-hidden-notice">
            <span>{t('ui.workbench.both-chrome-hidden-warn')}</span>
            <Button
              size="sm"
              variant="secondary"
              onClick={() => patchPresetImmediate({ hideTitlebar: false, hideSidebar: false })}
              data-testid="workbench-restore-nav-inline"
            >
              {t('ui.workbench.restore-nav-chrome')}
            </Button>
          </Notice>
        )}
      </SettingsGroup>

      <Disclosure
        defaultOpen={hasAdvancedCustomizations}
        summary={t('ui.workbench.advanced-surface-summary')}
        className={redesignStyles.advancedDisclosure}
        summaryClassName={redesignStyles.advancedSummary}
        bodyClassName={redesignStyles.advancedBody}
        data-testid="workbench-advanced-surface"
      >
        <SettingRow
          title={t('ui.chat-settings.workbench-glass-blur')}
          description={t('ui.workbench.glass-blur-hint')}
        >
          <div className={redesignStyles.sliderInline}>
            <Slider
              className={styles.flexSlider}
              min={0}
              max={40}
              step={1}
              value={active.glassBlur}
              aria-label={t('ui.chat-settings.workbench-glass-blur')}
              onChange={(e) => patchPresetDebounced({ glassBlur: Number(e.target.value) })}
            />
            <span className={styles.sliderValue}>{active.glassBlur}px</span>
          </div>
        </SettingRow>

        <SettingRow title={t('ui.chat-settings.workbench-surface-opacity')}>
          <div className={redesignStyles.sliderInline}>
            <Slider
              className={styles.flexSlider}
              min={0.15}
              max={1}
              step={0.05}
              value={active.surfaceOpacity}
              aria-label={t('ui.chat-settings.workbench-surface-opacity')}
              onChange={(e) => patchPresetDebounced({ surfaceOpacity: Number(e.target.value) })}
            />
            <span className={styles.sliderValue}>{Math.round(active.surfaceOpacity * 100)}%</span>
          </div>
        </SettingRow>

        <SettingRow title={t('ui.workbench.radius-scale')}>
          <div className={redesignStyles.sliderInline}>
            <Slider
              className={styles.flexSlider}
              min={0.5}
              max={1.5}
              step={0.05}
              value={active.radiusScale}
              aria-label={t('ui.workbench.radius-scale')}
              onChange={(e) => patchPresetDebounced({ radiusScale: Number(e.target.value) })}
            />
            <span className={styles.sliderValue}>{Math.round(active.radiusScale * 100)}%</span>
          </div>
        </SettingRow>

        <FontSettingField
          kind="sans"
          className={styles.propRowStack}
          title={t('ui.chat-settings.workbench-font-sans')}
          value={active.fontFamily ?? ''}
          placeholder="Inter, PingFang SC, sans-serif"
          onChange={(fontFamily) => patchPresetDebounced({ fontFamily })}
          onImportedNotice={setFontNotice}
        />
        <FontSettingField
          kind="mono"
          className={`${styles.propRowStack} ${styles.propRowNoBorder}`}
          title={t('ui.chat-settings.workbench-font-mono')}
          value={active.monoFontFamily ?? ''}
          placeholder="JetBrains Mono, monospace"
          onChange={(monoFontFamily) => patchPresetDebounced({ monoFontFamily })}
          onImportedNotice={setFontNotice}
        />

        {fontNotice && (
          <Notice tone="success" data-testid="workbench-font-imported-notice">
            {fontNotice}
          </Notice>
        )}
      </Disclosure>

      <div className={styles.footerCard}>
        <div className={styles.rowGroup}>
          <Switch
            checked={wb.safeMode}
            onChange={(checked) => void setWorkbenchSafeMode(checked)}
            aria-label={t('ui.chat-settings.workbench-safe-mode')}
          />
          <div className={styles.heroSafeText}>
            <span className={styles.rowTitle}>{t('ui.chat-settings.workbench-safe-mode')}</span>
            <span className={styles.cardSub}>{t('ui.chat-settings.workbench-safe-mode-desc')}</span>
          </div>
        </div>
        <div className={styles.rowGroup}>
          <Tooltip content={t('ui.workbench.restore-current-preset-desc')} placement="top-end">
            <Button
              size="sm"
              variant="secondary"
              onClick={handleRestorePreset}
              data-testid="workbench-restore-current-preset"
            >
              {t('ui.workbench.restore-current-preset-title')}
            </Button>
          </Tooltip>
          <Tooltip content={t('ui.workbench.reset-all-desc')} placement="top-end">
            <Button
              size="sm"
              variant="danger"
              onClick={() => void handleResetAll()}
              data-testid="workbench-reset-all"
            >
              {t('ui.chat-settings.workbench-reset-all')}
            </Button>
          </Tooltip>
        </div>
      </div>
    </div>
  );
};
