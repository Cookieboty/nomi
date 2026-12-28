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

import type {
  WorkbenchBackgroundKind,
  WorkbenchBackgroundLayer,
  WorkbenchShaderPreset,
} from '../../../services/workbench';

import { CodeEditorBox } from './CodeEditorBox';
import styles from './WorkbenchStudioSection.module.css';

export const ADD_BG_LABELS: Record<WorkbenchBackgroundKind, string> = {
  image: 'ui.chat-settings.workbench-bg-add-image',
  video: 'ui.chat-settings.workbench-bg-add-video',
  shader: 'ui.chat-settings.workbench-bg-add-shader',
  gradient: 'ui.chat-settings.workbench-bg-add-gradient',
  html: 'ui.chat-settings.workbench-bg-add-html',
};

const DEFAULT_HTML_BG = `<!doctype html>
<html>
<body style="margin:0;overflow:hidden;background:radial-gradient(circle at 30% 30%,#1e293b,#090d16)">
<canvas id="c"></canvas>
<script>
const c=document.getElementById('c'),x=c.getContext('2d');
function rs(){c.width=innerWidth;c.height=innerHeight}
rs();addEventListener('resize',rs);
let t=0;function loop(){t+=0.015;x.clearRect(0,0,c.width,c.height);
for(let i=0;i<24;i++){x.fillStyle='rgba(56,189,248,0.12)';x.beginPath();
x.arc((Math.sin(t+i)*0.4+0.5)*c.width,(Math.cos(t*0.7+i)*0.4+0.5)*c.height,40+i*2,0,7);x.fill();}
requestAnimationFrame(loop);}loop();
</script>
</body>
</html>`;

export function createDefaultBackgroundLayer(
  kind: WorkbenchBackgroundKind,
  index: number,
  id: string,
): WorkbenchBackgroundLayer {
  return {
    id,
    name: `${t(ADD_BG_LABELS[kind])} #${index + 1}`,
    kind,
    enabled: true,
    opacity: 0.9,
    blur: 0,
    blendMode: 'normal',
    speed: 1,
    interactive: false,
    playbackRate: 1,
    ...(kind === 'shader' ? { shaderPreset: 'aurora' } : {}),
    ...(kind === 'gradient'
      ? { gradient: 'linear-gradient(135deg, #0f172a 0%, #312e81 50%, #0f172a 100%)' }
      : {}),
    ...(kind === 'html' ? { htmlCode: DEFAULT_HTML_BG } : {}),
  };
}

interface BackgroundLayerCardProps {
  layer: WorkbenchBackgroundLayer;
  idx: number;
  total: number;
  onPatch: (id: string, patch: Partial<WorkbenchBackgroundLayer>) => void;
  onPatchImmediate?: (id: string, patch: Partial<WorkbenchBackgroundLayer>) => void;
  onMove: (idx: number, delta: -1 | 1) => void;
  onRemove: (id: string) => void;
  onPickMedia: (layer: WorkbenchBackgroundLayer) => void;
}

export const BackgroundLayerCard: React.FC<BackgroundLayerCardProps> = ({
  layer,
  idx,
  total,
  onPatch,
  onPatchImmediate,
  onMove,
  onRemove,
  onPickMedia,
}) => {
  const patchNow = onPatchImmediate ?? onPatch;

  return (
    <div className={styles.card} data-testid={`workbench-bg-layer-${layer.id}`}>
      <div className={styles.cardHeader}>
        <div className={styles.cardTitle}>
          <Input
            size="sm"
            className={styles.compactNameInput}
            value={layer.name}
            aria-label={t('ui.chat-settings.workbench-bg-layer-name')}
            onChange={(e) => onPatch(layer.id, { name: e.target.value })}
          />
          <span className={styles.cardSub}>{layer.kind}</span>
        </div>
        <div className={styles.rowGroup}>
          <Switch
            checked={layer.enabled}
            onChange={(enabled) => patchNow(layer.id, { enabled })}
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

      <div className={styles.compactGridAuto}>
        <div className={styles.sliderCell}>
          <div className={styles.sliderCellHead}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-opacity')}</span>
            <span className={styles.sliderValue}>{Math.round(layer.opacity * 100)}%</span>
          </div>
          <div className={styles.sliderTrackBox}>
            <Slider
              className={styles.flexSlider}
              min={0}
              max={1}
              step={0.05}
              value={layer.opacity}
              aria-label={t('ui.chat-settings.workbench-opacity')}
              onChange={(e) => onPatch(layer.id, { opacity: Number(e.target.value) })}
            />
          </div>
        </div>

        <div className={styles.sliderCell}>
          <div className={styles.sliderCellHead}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-blur')}</span>
            <span className={styles.sliderValue}>{layer.blur}px</span>
          </div>
          <div className={styles.sliderTrackBox}>
            <Slider
              className={styles.flexSlider}
              min={0}
              max={40}
              step={1}
              value={layer.blur}
              aria-label={t('ui.chat-settings.workbench-blur')}
              onChange={(e) => onPatch(layer.id, { blur: Number(e.target.value) })}
            />
          </div>
        </div>

        <div className={styles.field}>
          <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-blend-mode')}</span>
          <Select
            size="sm"
            aria-label={t('ui.chat-settings.workbench-blend-mode')}
            value={layer.blendMode || 'normal'}
            options={[
              { value: 'normal', label: t('ui.workbench.blend-normal') },
              { value: 'screen', label: t('ui.workbench.blend-screen') },
              { value: 'multiply', label: t('ui.workbench.blend-multiply') },
              { value: 'overlay', label: t('ui.workbench.blend-overlay') },
              { value: 'soft-light', label: t('ui.workbench.blend-soft-light') },
              { value: 'color-dodge', label: t('ui.workbench.blend-color-dodge') },
            ]}
            onChange={(e) => patchNow(layer.id, { blendMode: e.target.value })}
          />
        </div>

        {layer.kind === 'video' ? (
          <div className={styles.sliderCell}>
            <div className={styles.sliderCellHead}>
              <span className={styles.fieldLabel}>
                {t('ui.chat-settings.workbench-playback-rate')}
              </span>
              <span className={styles.sliderValue}>{layer.playbackRate.toFixed(1)}x</span>
            </div>
            <div className={styles.sliderTrackBox}>
              <Slider
                className={styles.flexSlider}
                min={0.2}
                max={3}
                step={0.1}
                value={layer.playbackRate}
                aria-label={t('ui.chat-settings.workbench-playback-rate')}
                onChange={(e) => onPatch(layer.id, { playbackRate: Number(e.target.value) })}
              />
            </div>
          </div>
        ) : null}

        {layer.kind === 'shader' && (
          <>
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
                  patchNow(layer.id, {
                    shaderPreset: e.target.value as WorkbenchShaderPreset,
                  })
                }
              />
            </div>
            <div className={styles.sliderCell}>
              <div className={styles.sliderCellHead}>
                <span className={styles.fieldLabel}>
                  {t('ui.chat-settings.workbench-anim-speed')}
                </span>
                <span className={styles.sliderValue}>{layer.speed.toFixed(1)}x</span>
              </div>
              <div className={styles.sliderTrackBox}>
                <Slider
                  className={styles.flexSlider}
                  min={0}
                  max={4}
                  step={0.1}
                  value={layer.speed}
                  aria-label={t('ui.chat-settings.workbench-anim-speed')}
                  onChange={(e) => onPatch(layer.id, { speed: Number(e.target.value) })}
                />
              </div>
            </div>
          </>
        )}
      </div>

      {(layer.kind === 'image' || layer.kind === 'video') && (
        <div className={styles.inlineInputRow}>
          <Input
            size="sm"
            className={styles.flexInput}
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

      {layer.kind === 'shader' && layer.shaderPreset === 'custom' && (
        <CodeEditorBox
          syntax="glsl"
          value={layer.shaderCode ?? ''}
          placeholder="precision mediump float; uniform float u_time; uniform vec2 u_res; void main() { ... }"
          ariaLabel={t('ui.chat-settings.workbench-shader-code')}
          onChange={(shaderCode) => onPatch(layer.id, { shaderCode })}
        />
      )}

      {layer.kind === 'html' && (
        <>
          <SettingRow title={t('ui.chat-settings.workbench-bg-interactive')}>
            <Switch
              checked={layer.interactive}
              onChange={(interactive) => patchNow(layer.id, { interactive })}
              aria-label={t('ui.chat-settings.workbench-bg-interactive')}
            />
          </SettingRow>
          <div className={styles.field}>
            <span className={styles.fieldLabel}>{t('ui.chat-settings.workbench-html-code')}</span>
            <CodeEditorBox
              syntax="html"
              value={layer.htmlCode ?? ''}
              ariaLabel={t('ui.chat-settings.workbench-html-code')}
              onChange={(htmlCode) => onPatch(layer.id, { htmlCode })}
            />
          </div>
        </>
      )}
    </div>
  );
};
