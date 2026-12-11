import { Button, Icon, SettingRow, SettingsGroup, Switch, t } from '@nomi-ai/ui';
import { IconPlus } from '@tabler/icons-react';
import React from 'react';

import {
  pickWorkbenchMedia,
  setWorkbenchBackground,
  type WorkbenchBackgroundKind,
  type WorkbenchBackgroundLayer,
  type WorkbenchState,
} from '../../../services/workbench';

import { BackgroundLayerCard } from './BackgroundLayerCard';
import { ScopedBackgroundSection } from './ScopedBackgroundSection';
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
        <BackgroundLayerCard
          key={layer.id}
          layer={layer}
          idx={idx}
          total={bg.layers.length}
          onPatch={patchLayer}
          onMove={moveLayer}
          onRemove={removeLayer}
          onPickMedia={(l) => void handlePickMedia(l)}
        />
      ))}

      <ScopedBackgroundSection bg={bg} nextId={nextId} />
    </div>
  );
};
