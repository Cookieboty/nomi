import {
  Button,
  Icon,
  IconButton,
  Input,
  Select,
  SettingRow,
  Slider,
  Switch,
  t,
} from '@nomi-ai/ui';
import { IconArrowDown, IconArrowUp, IconTrash } from '@tabler/icons-react';
import React from 'react';

import type { WorkbenchBackgroundLayer, WorkbenchShaderPreset } from '../../../services/workbench';

import styles from './WorkbenchStudioSection.module.css';

interface BackgroundLayerCardProps {
  layer: WorkbenchBackgroundLayer;
  idx: number;
  total: number;
  onPatch: (id: string, patch: Partial<WorkbenchBackgroundLayer>) => void;
  onMove: (idx: number, delta: -1 | 1) => void;
  onRemove: (id: string) => void;
  onPickMedia: (layer: WorkbenchBackgroundLayer) => void;
}

export const BackgroundLayerCard: React.FC<BackgroundLayerCardProps> = ({
  layer,
  idx,
  total,
  onPatch,
  onMove,
  onRemove,
  onPickMedia,
}) => (
  <div className={styles.card} data-testid={`workbench-bg-layer-${layer.id}`}>
    <div className={styles.cardHeader}>
      <div className={styles.cardTitle}>
        <Input
          size="sm"
          value={layer.name}
          aria-label={t('ui.chat-settings.workbench-bg-layer-name')}
          onChange={(e) => onPatch(layer.id, { name: e.target.value })}
        />
        <span className={styles.cardSub}>{layer.kind}</span>
      </div>
      <div className={styles.rowGroup}>
        <Switch
          checked={layer.enabled}
          onChange={(enabled) => onPatch(layer.id, { enabled })}
          aria-label={t('ui.chat-settings.workbench-bg-layer-enable')}
        />
        <IconButton
          icon={<Icon icon={IconArrowUp} size={14} />}
          label={t('ui.chat-settings.workbench-move-up')}
          size="sm"
          disabled={idx === 0}
          onClick={() => onMove(idx, -1)}
        />
        <IconButton
          icon={<Icon icon={IconArrowDown} size={14} />}
          label={t('ui.chat-settings.workbench-move-down')}
          size="sm"
          disabled={idx === total - 1}
          onClick={() => onMove(idx, 1)}
        />
        <IconButton
          icon={<Icon icon={IconTrash} size={14} />}
          label={t('ui.foundation.delete')}
          size="sm"
          onClick={() => onRemove(layer.id)}
        />
      </div>
    </div>

    <div className={styles.grid2}>
      <div className={styles.field}>
        <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-opacity')}</span>
        <div className={styles.sliderWrap}>
          <Slider
            min={0}
            max={1}
            step={0.05}
            value={layer.opacity}
            aria-label={t('ui.chat-settings.workbench-opacity')}
            onChange={(e) => onPatch(layer.id, { opacity: Number(e.target.value) })}
          />
          <span className={styles.sliderValue}>{Math.round(layer.opacity * 100)}%</span>
        </div>
      </div>

      <div className={styles.field}>
        <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-blur')}</span>
        <div className={styles.sliderWrap}>
          <Slider
            min={0}
            max={40}
            step={1}
            value={layer.blur}
            aria-label={t('ui.chat-settings.workbench-blur')}
            onChange={(e) => onPatch(layer.id, { blur: Number(e.target.value) })}
          />
          <span className={styles.sliderValue}>{layer.blur}px</span>
        </div>
      </div>

      <div className={styles.field}>
        <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-blend-mode')}</span>
        <Select
          size="sm"
          aria-label={t('ui.chat-settings.workbench-blend-mode')}
          value={layer.blendMode || 'normal'}
          options={[
            { value: 'normal', label: 'normal' },
            { value: 'screen', label: 'screen' },
            { value: 'multiply', label: 'multiply' },
            { value: 'overlay', label: 'overlay' },
            { value: 'soft-light', label: 'soft-light' },
            { value: 'color-dodge', label: 'color-dodge' },
          ]}
          onChange={(e) => onPatch(layer.id, { blendMode: e.target.value })}
        />
      </div>

      {layer.kind === 'video' ? (
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-playback-rate')}</span>
          <div className={styles.sliderWrap}>
            <Slider
              min={0.2}
              max={3}
              step={0.1}
              value={layer.playbackRate}
              aria-label={t('ui.chat-settings.workbench-playback-rate')}
              onChange={(e) => onPatch(layer.id, { playbackRate: Number(e.target.value) })}
            />
            <span className={styles.sliderValue}>{layer.playbackRate.toFixed(1)}x</span>
          </div>
        </div>
      ) : null}
    </div>

    {(layer.kind === 'image' || layer.kind === 'video') && (
      <div className={styles.rowGroup}>
        <Input
          size="sm"
          value={layer.src ?? ''}
          placeholder="workbench-asset://media/..."
          aria-label={t('ui.chat-settings.workbench-bg-media-url')}
          onChange={(e) => onPatch(layer.id, { src: e.target.value })}
        />
        <Button size="sm" variant="secondary" onClick={() => onPickMedia(layer)}>
          {t('ui.chat-settings.workbench-pick-media')}
        </Button>
      </div>
    )}

    {layer.kind === 'gradient' && (
      <div className={styles.field}>
        <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-bg-gradient')}</span>
        <Input
          size="sm"
          value={layer.gradient ?? ''}
          aria-label={t('ui.chat-settings.workbench-bg-gradient')}
          onChange={(e) => onPatch(layer.id, { gradient: e.target.value })}
        />
      </div>
    )}

    {layer.kind === 'shader' && (
      <>
        <div className={styles.grid2}>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>
              {t('ui.chat-settings.workbench-shader-preset')}
            </span>
            <Select
              size="sm"
              aria-label={t('ui.chat-settings.workbench-shader-preset')}
              value={layer.shaderPreset || 'aurora'}
              options={[
                { value: 'aurora', label: t('ui.chat-settings.workbench-shader-aurora') },
                {
                  value: 'cyber-grid',
                  label: t('ui.chat-settings.workbench-shader-cyber-grid'),
                },
                { value: 'rain', label: t('ui.chat-settings.workbench-shader-rain') },
                { value: 'particles', label: t('ui.chat-settings.workbench-shader-particles') },
                { value: 'custom', label: t('ui.chat-settings.workbench-shader-custom') },
              ]}
              onChange={(e) =>
                onPatch(layer.id, {
                  shaderPreset: e.target.value as WorkbenchShaderPreset,
                })
              }
            />
          </div>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-anim-speed')}</span>
            <div className={styles.sliderWrap}>
              <Slider
                min={0}
                max={4}
                step={0.1}
                value={layer.speed}
                aria-label={t('ui.chat-settings.workbench-anim-speed')}
                onChange={(e) => onPatch(layer.id, { speed: Number(e.target.value) })}
              />
              <span className={styles.sliderValue}>{layer.speed.toFixed(1)}x</span>
            </div>
          </div>
        </div>
        {layer.shaderPreset === 'custom' && (
          <textarea
            className={styles.codeArea}
            value={layer.shaderCode ?? ''}
            placeholder="precision mediump float; uniform float u_time; uniform vec2 u_res; void main() { ... }"
            aria-label={t('ui.chat-settings.workbench-shader-code')}
            onChange={(e) => onPatch(layer.id, { shaderCode: e.target.value })}
          />
        )}
      </>
    )}

    {layer.kind === 'html' && (
      <>
        <SettingRow title={t('ui.chat-settings.workbench-bg-interactive')}>
          <Switch
            checked={layer.interactive}
            onChange={(interactive) => onPatch(layer.id, { interactive })}
            aria-label={t('ui.chat-settings.workbench-bg-interactive')}
          />
        </SettingRow>
        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-html-code')}</span>
          <textarea
            className={styles.codeArea}
            value={layer.htmlCode ?? ''}
            aria-label={t('ui.chat-settings.workbench-html-code')}
            onChange={(e) => onPatch(layer.id, { htmlCode: e.target.value })}
          />
        </div>
      </>
    )}
  </div>
);
