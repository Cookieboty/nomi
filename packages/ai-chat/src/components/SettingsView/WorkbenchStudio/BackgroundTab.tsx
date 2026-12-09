import {
  Button,
  Icon,
  IconButton,
  Input,
  Select,
  SettingRow,
  SettingsGroup,
  Slider,
  Switch,
  t,
} from '@nomi-ai/ui';
import { IconArrowDown, IconArrowUp, IconPlus, IconTrash } from '@tabler/icons-react';
import React from 'react';

import {
  pickWorkbenchMedia,
  setWorkbenchBackground,
  type WorkbenchBackgroundKind,
  type WorkbenchBackgroundLayer,
  type WorkbenchScopedBackground,
  type WorkbenchShaderPreset,
  type WorkbenchState,
} from '../../../services/workbench';

import styles from './WorkbenchStudioSection.module.css';

interface Props {
  wb: WorkbenchState;
}

const nextId = (prefix: string) => `${prefix}-${Date.now().toString(36)}`;

const ADD_BG_LABELS: Record<WorkbenchBackgroundKind, string> = {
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

export const BackgroundTab: React.FC<Props> = ({ wb }) => {
  const bg = wb.background;

  const updateLayers = (layers: WorkbenchBackgroundLayer[]) => {
    void setWorkbenchBackground({ ...bg, layers });
  };

  const addLayer = (kind: WorkbenchBackgroundKind) => {
    const id = nextId('bg');
    const base: WorkbenchBackgroundLayer = {
      id,
      name: `${kind.toUpperCase()} #${bg.layers.length + 1}`,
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
    void setWorkbenchBackground({ ...bg, enabled: true, layers: [...bg.layers, base] });
  };

  const patchLayer = (id: string, patch: Partial<WorkbenchBackgroundLayer>) => {
    updateLayers(bg.layers.map((l) => (l.id === id ? { ...l, ...patch } : l)));
  };

  const moveLayer = (idx: number, delta: -1 | 1) => {
    const nextIdx = idx + delta;
    if (nextIdx < 0 || nextIdx >= bg.layers.length) return;
    const copy = [...bg.layers];
    const [item] = copy.splice(idx, 1);
    if (item) copy.splice(nextIdx, 0, item);
    updateLayers(copy);
  };

  const removeLayer = (id: string) => {
    updateLayers(bg.layers.filter((l) => l.id !== id));
  };

  const handlePickMedia = async (layer: WorkbenchBackgroundLayer) => {
    const kind = layer.kind === 'video' ? 'video' : 'image';
    const picked = await pickWorkbenchMedia(kind);
    if (picked) {
      patchLayer(layer.id, { src: picked.url, name: picked.name || layer.name });
    }
  };

  return (
    <div className={styles.cardList}>
      <SettingsGroup title={t('ui.chat-settings.workbench-bg-compositor')}>
        <SettingRow
          title={t('ui.chat-settings.workbench-bg-enable')}
          description={t('ui.chat-settings.workbench-bg-enable-desc')}
        >
          <Switch
            checked={bg.enabled}
            onChange={(enabled) => void setWorkbenchBackground({ ...bg, enabled })}
            aria-label={t('ui.chat-settings.workbench-bg-enable')}
          />
        </SettingRow>
      </SettingsGroup>

      <div className={styles.toolbar}>
        <div className={styles.rowGroup}>
          {(['image', 'video', 'shader', 'gradient', 'html'] as WorkbenchBackgroundKind[]).map(
            (kind) => (
              <Button key={kind} size="sm" variant="secondary" onClick={() => addLayer(kind)}>
                <Icon icon={IconPlus} size={14} />
                {t(ADD_BG_LABELS[kind])}
              </Button>
            ),
          )}
        </div>
      </div>

      {bg.layers.map((layer, idx) => (
        <div key={layer.id} className={styles.card} data-testid={`workbench-bg-layer-${layer.id}`}>
          <div className={styles.cardHeader}>
            <div className={styles.cardTitle}>
              <Input
                size="sm"
                value={layer.name}
                aria-label={t('ui.chat-settings.workbench-bg-layer-name')}
                onChange={(e) => patchLayer(layer.id, { name: e.target.value })}
              />
              <span className={styles.cardSub}>{layer.kind}</span>
            </div>
            <div className={styles.rowGroup}>
              <Switch
                checked={layer.enabled}
                onChange={(enabled) => patchLayer(layer.id, { enabled })}
                aria-label={t('ui.chat-settings.workbench-bg-layer-enable')}
              />
              <IconButton
                icon={<Icon icon={IconArrowUp} size={14} />}
                label={t('ui.chat-settings.workbench-move-up')}
                size="sm"
                disabled={idx === 0}
                onClick={() => moveLayer(idx, -1)}
              />
              <IconButton
                icon={<Icon icon={IconArrowDown} size={14} />}
                label={t('ui.chat-settings.workbench-move-down')}
                size="sm"
                disabled={idx === bg.layers.length - 1}
                onClick={() => moveLayer(idx, 1)}
              />
              <IconButton
                icon={<Icon icon={IconTrash} size={14} />}
                label={t('ui.foundation.delete')}
                size="sm"
                onClick={() => removeLayer(layer.id)}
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
                  onChange={(e) => patchLayer(layer.id, { opacity: Number(e.target.value) })}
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
                  onChange={(e) => patchLayer(layer.id, { blur: Number(e.target.value) })}
                />
                <span className={styles.sliderValue}>{layer.blur}px</span>
              </div>
            </div>

            <div className={styles.field}>
              <span className={styles.fieldLabel}>
                {t('ui.chat-settings.workbench-blend-mode')}
              </span>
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
                onChange={(e) => patchLayer(layer.id, { blendMode: e.target.value })}
              />
            </div>

            {layer.kind === 'video' ? (
              <div className={styles.field}>
                <span className={styles.fieldLabel}>
                  {t('ui.chat-settings.workbench-playback-rate')}
                </span>
                <div className={styles.sliderWrap}>
                  <Slider
                    min={0.2}
                    max={3}
                    step={0.1}
                    value={layer.playbackRate}
                    aria-label={t('ui.chat-settings.workbench-playback-rate')}
                    onChange={(e) => patchLayer(layer.id, { playbackRate: Number(e.target.value) })}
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
                onChange={(e) => patchLayer(layer.id, { src: e.target.value })}
              />
              <Button size="sm" variant="secondary" onClick={() => void handlePickMedia(layer)}>
                {t('ui.chat-settings.workbench-pick-media')}
              </Button>
            </div>
          )}

          {layer.kind === 'gradient' && (
            <div className={styles.field}>
              <span className={styles.fieldLabel}>
                {t('ui.chat-settings.workbench-bg-gradient')}
              </span>
              <Input
                size="sm"
                value={layer.gradient ?? ''}
                aria-label={t('ui.chat-settings.workbench-bg-gradient')}
                onChange={(e) => patchLayer(layer.id, { gradient: e.target.value })}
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
                      { value: 'aurora', label: 'Aurora' },
                      { value: 'cyber-grid', label: 'Cyber Grid' },
                      { value: 'rain', label: 'Neon Rain' },
                      { value: 'particles', label: 'Particles' },
                      { value: 'custom', label: t('ui.chat-settings.workbench-shader-custom') },
                    ]}
                    onChange={(e) =>
                      patchLayer(layer.id, {
                        shaderPreset: e.target.value as WorkbenchShaderPreset,
                      })
                    }
                  />
                </div>
                <div className={styles.field}>
                  <span className={styles.fieldLabel}>
                    {t('ui.chat-settings.workbench-anim-speed')}
                  </span>
                  <div className={styles.sliderWrap}>
                    <Slider
                      min={0}
                      max={4}
                      step={0.1}
                      value={layer.speed}
                      aria-label={t('ui.chat-settings.workbench-anim-speed')}
                      onChange={(e) => patchLayer(layer.id, { speed: Number(e.target.value) })}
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
                  onChange={(e) => patchLayer(layer.id, { shaderCode: e.target.value })}
                />
              )}
            </>
          )}

          {layer.kind === 'html' && (
            <>
              <SettingRow title={t('ui.chat-settings.workbench-bg-interactive')}>
                <Switch
                  checked={layer.interactive}
                  onChange={(interactive) => patchLayer(layer.id, { interactive })}
                  aria-label={t('ui.chat-settings.workbench-bg-interactive')}
                />
              </SettingRow>
              <div className={styles.field}>
                <span className={styles.fieldLabel}>
                  {t('ui.chat-settings.workbench-html-code')}
                </span>
                <textarea
                  className={styles.codeArea}
                  value={layer.htmlCode ?? ''}
                  aria-label={t('ui.chat-settings.workbench-html-code')}
                  onChange={(e) => patchLayer(layer.id, { htmlCode: e.target.value })}
                />
              </div>
            </>
          )}
        </div>
      ))}

      <SettingsGroup
        title={t('ui.chat-settings.workbench-bg-scoped')}
        description={t('ui.chat-settings.workbench-bg-scoped-desc')}
        actions={
          <Button
            size="sm"
            variant="secondary"
            onClick={() => {
              const nextScoped: WorkbenchScopedBackground = {
                id: nextId('sc'),
                scope: 'agent',
                targetId: 'claude',
                layers: bg.layers.map((l) => ({ ...l })),
              };
              void setWorkbenchBackground({ ...bg, scoped: [...bg.scoped, nextScoped] });
            }}
          >
            <Icon icon={IconPlus} size={14} />
            {t('ui.chat-settings.workbench-bg-scoped-add')}
          </Button>
        }
      >
        {bg.scoped.map((sc) => (
          <SettingRow
            key={sc.id}
            title={`${sc.scope}: ${sc.targetId}`}
            description={t('ui.chat-settings.workbench-bg-scoped-layers', String(sc.layers.length))}
          >
            <div className={styles.rowGroup}>
              <Select
                size="sm"
                aria-label={t('ui.chat-settings.workbench-bg-scope-type')}
                value={sc.scope}
                options={[
                  { value: 'agent', label: 'agent' },
                  { value: 'project', label: 'project' },
                  { value: 'character', label: 'character' },
                ]}
                onChange={(e) =>
                  void setWorkbenchBackground({
                    ...bg,
                    scoped: bg.scoped.map((item) =>
                      item.id === sc.id
                        ? { ...item, scope: e.target.value as 'project' | 'agent' | 'character' }
                        : item,
                    ),
                  })
                }
              />
              <Input
                size="sm"
                value={sc.targetId}
                aria-label={t('ui.chat-settings.workbench-bg-scope-target')}
                onChange={(e) =>
                  void setWorkbenchBackground({
                    ...bg,
                    scoped: bg.scoped.map((item) =>
                      item.id === sc.id ? { ...item, targetId: e.target.value } : item,
                    ),
                  })
                }
              />
              <IconButton
                icon={<Icon icon={IconTrash} size={14} />}
                label={t('ui.foundation.delete')}
                size="sm"
                onClick={() =>
                  void setWorkbenchBackground({
                    ...bg,
                    scoped: bg.scoped.filter((item) => item.id !== sc.id),
                  })
                }
              />
            </div>
          </SettingRow>
        ))}
      </SettingsGroup>
    </div>
  );
};
