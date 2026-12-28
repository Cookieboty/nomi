import { Button, Icon, Notice, SettingsGroup, Switch, t } from '@nomi-ai/ui';
import { IconBolt, IconPhoto, IconPlus, IconSparkles, IconX } from '@tabler/icons-react';
import React, { useSyncExternalStore } from 'react';

import { getInstalledPlugins, subscribePlugins } from '../../../services/plugins';
import {
  pickWorkbenchMedia,
  setWorkbenchBackground,
  setWorkbenchBackgroundDebounced,
  type WorkbenchBackgroundKind,
  type WorkbenchBackgroundLayer,
  type WorkbenchState,
} from '../../../services/workbench';
import { DynamicBackgroundLayers } from '../../ChatBackground/DynamicBackgroundLayers';

import {
  ADD_BG_LABELS,
  BackgroundLayerCard,
  createDefaultBackgroundLayer,
} from './BackgroundLayerCard';
import { ScopedBackgroundSection } from './ScopedBackgroundSection';
import redesignStyles from './WorkbenchStudioRedesign.module.css';
import styles from './WorkbenchStudioSection.module.css';

interface Props {
  wb: WorkbenchState;
}

const nextId = (prefix: string) =>
  `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;

const TWILIGHT_GRADIENT =
  'radial-gradient(ellipse at 20% 20%, rgba(196, 92, 60, 0.28), transparent 58%), radial-gradient(ellipse at 80% 75%, rgba(74, 128, 204, 0.24), transparent 60%)';

type AmbientPresetId = 'none' | 'aurora' | 'particles' | 'twilight' | 'cyber' | 'media';

function detectActiveAmbient(bg: WorkbenchState['background']): AmbientPresetId | null {
  if (!bg.enabled || bg.layers.length === 0) return 'none';
  if (bg.layers.length !== 1) return null;
  const first = bg.layers[0]!;
  if (first.id === 'preset-aurora') return 'aurora';
  if (first.id === 'preset-particles') return 'particles';
  if (first.id === 'preset-twilight') return 'twilight';
  if (first.id === 'preset-cyber') return 'cyber';
  if (first.kind === 'image' || first.kind === 'video') return 'media';
  return null;
}

export const BackgroundTab: React.FC<Props> = ({ wb }) => {
  const bg = wb.background;
  const plugins = useSyncExternalStore(subscribePlugins, getInstalledPlugins);
  const pluginHasBackground = plugins.some(
    (p) => p.enabled && !p.error && (p.manifest.contributes?.backgrounds?.length ?? 0) > 0,
  );
  const activeAmbient = detectActiveAmbient(bg);

  const updateLayersImmediate = (layers: WorkbenchBackgroundLayer[]) => {
    void setWorkbenchBackground({ ...bg, layers });
  };

  const applyAmbientPreset = async (presetId: AmbientPresetId) => {
    if (presetId === 'none') {
      void setWorkbenchBackground({ ...bg, enabled: false, layers: [] });
      return;
    }
    if (presetId === 'media') {
      const picked = await pickWorkbenchMedia('any');
      if (!picked) return;
      const isVideo = /\.(mp4|webm|mov)$/i.test(picked.name || picked.url);
      const layer: WorkbenchBackgroundLayer = {
        ...createDefaultBackgroundLayer(isVideo ? 'video' : 'image', 0, nextId('bg')),
        name: picked.name || t('ui.workbench.bg-preset-media'),
        src: picked.url,
      };
      void setWorkbenchBackground({ ...bg, enabled: true, layers: [layer] });
      return;
    }
    if (presetId === 'twilight') {
      void setWorkbenchBackground({
        ...bg,
        enabled: true,
        layers: [
          {
            id: 'preset-twilight',
            name: t('ui.workbench.bg-preset-twilight'),
            kind: 'gradient',
            enabled: true,
            opacity: 0.85,
            blur: 0,
            blendMode: 'normal',
            speed: 1,
            interactive: false,
            playbackRate: 1,
            gradient: TWILIGHT_GRADIENT,
          },
        ],
      });
      return;
    }
    const shaderMap = {
      aurora: {
        shaderPreset: 'aurora' as const,
        name: t('ui.workbench.bg-preset-aurora'),
        opacity: 0.42,
        speed: 0.8,
      },
      particles: {
        shaderPreset: 'particles' as const,
        name: t('ui.workbench.bg-preset-particles'),
        opacity: 0.45,
        speed: 0.7,
      },
      cyber: {
        shaderPreset: 'cyber-grid' as const,
        name: t('ui.workbench.bg-preset-cyber'),
        opacity: 0.32,
        speed: 0.7,
      },
    };
    const cfg = shaderMap[presetId];
    void setWorkbenchBackground({
      ...bg,
      enabled: true,
      layers: [
        {
          id: `preset-${presetId}`,
          name: cfg.name,
          kind: 'shader',
          shaderPreset: cfg.shaderPreset,
          enabled: true,
          opacity: cfg.opacity,
          blur: 0,
          blendMode: 'normal',
          speed: cfg.speed,
          interactive: false,
          playbackRate: 1,
        },
      ],
    });
  };

  const addLayer = (kind: WorkbenchBackgroundKind) => {
    const base = createDefaultBackgroundLayer(kind, bg.layers.length, nextId('bg'));
    void setWorkbenchBackground({ ...bg, enabled: true, layers: [...bg.layers, base] });
  };

  const patchLayerDebounced = (id: string, patch: Partial<WorkbenchBackgroundLayer>) => {
    setWorkbenchBackgroundDebounced({
      ...bg,
      layers: bg.layers.map((l) => (l.id === id ? { ...l, ...patch } : l)),
    });
  };

  const patchLayerImmediate = (id: string, patch: Partial<WorkbenchBackgroundLayer>) => {
    updateLayersImmediate(bg.layers.map((l) => (l.id === id ? { ...l, ...patch } : l)));
  };

  const moveLayer = (idx: number, delta: -1 | 1) => {
    const nextIdx = idx + delta;
    if (nextIdx < 0 || nextIdx >= bg.layers.length) return;
    const copy = [...bg.layers];
    const [item] = copy.splice(idx, 1);
    if (item) copy.splice(nextIdx, 0, item);
    updateLayersImmediate(copy);
  };

  const removeLayer = (id: string) => {
    updateLayersImmediate(bg.layers.filter((l) => l.id !== id));
  };

  const handlePickMedia = async (layer: WorkbenchBackgroundLayer) => {
    const kind = layer.kind === 'video' ? 'video' : 'image';
    const picked = await pickWorkbenchMedia(kind);
    if (picked) {
      patchLayerImmediate(layer.id, { src: picked.url, name: picked.name || layer.name });
    }
  };

  const ambientCards: Array<{
    id: AmbientPresetId;
    label: string;
    swatchClass: string;
    icon?: React.ReactNode;
  }> = [
    {
      id: 'none',
      label: t('ui.workbench.bg-preset-none'),
      swatchClass: redesignStyles.ambientSwatchPlain,
      icon: <Icon icon={IconX} size={18} />,
    },
    {
      id: 'aurora',
      label: t('ui.workbench.bg-preset-aurora'),
      swatchClass: redesignStyles.ambientSwatchAurora,
      icon: <Icon icon={IconSparkles} size={18} />,
    },
    {
      id: 'particles',
      label: t('ui.workbench.bg-preset-particles'),
      swatchClass: redesignStyles.ambientSwatchParticles,
    },
    {
      id: 'twilight',
      label: t('ui.workbench.bg-preset-twilight'),
      swatchClass: redesignStyles.ambientSwatchTwilight,
    },
    {
      id: 'cyber',
      label: t('ui.workbench.bg-preset-cyber'),
      swatchClass: redesignStyles.ambientSwatchCyber,
      icon: <Icon icon={IconBolt} size={18} />,
    },
    {
      id: 'media',
      label: t('ui.workbench.bg-preset-media'),
      swatchClass: redesignStyles.ambientSwatchMedia,
      icon: <Icon icon={IconPhoto} size={18} />,
    },
  ];

  return (
    <div className={styles.cardList}>
      {pluginHasBackground && (
        <Notice tone="info" data-testid="workbench-plugin-bg-notice">
          {t('ui.workbench.plugin-bg-override-notice')}
        </Notice>
      )}

      <SettingsGroup
        title={t('ui.workbench.bg-presets-title')}
        description={t('ui.workbench.bg-presets-desc')}
        actions={
          <Switch
            checked={bg.enabled}
            onChange={(enabled) => void setWorkbenchBackground({ ...bg, enabled })}
            aria-label={t('ui.chat-settings.workbench-bg-enable')}
          />
        }
      >
        <div className={styles.formStack}>
          <div className={redesignStyles.ambientPresetGrid}>
            {ambientCards.map((card) => (
              <button
                key={card.id}
                type="button"
                aria-pressed={activeAmbient === card.id}
                data-testid={`workbench-bg-preset-${card.id}`}
                className={`${redesignStyles.ambientCard} ${
                  activeAmbient === card.id ? redesignStyles.ambientCardActive : ''
                }`}
                onClick={() => void applyAmbientPreset(card.id)}
              >
                <span className={`${redesignStyles.ambientSwatch} ${card.swatchClass}`}>
                  {card.icon}
                </span>
                <span className={redesignStyles.ambientLabel}>{card.label}</span>
              </button>
            ))}
          </div>

          {bg.layers.length > 0 && (
            <div className={styles.bgPreviewStage} data-testid="workbench-bg-live-preview">
              <span className={styles.bgPreviewBadge}>{t('ui.workbench.bg-live-preview')}</span>
              <DynamicBackgroundLayers layers={bg.layers} inline />
            </div>
          )}

          <div className={redesignStyles.layerSectionHead}>
            <span className={styles.fieldLabel}>
              {t('ui.workbench.bg-layers-summary', String(bg.layers.length))}
            </span>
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
        </div>
      </SettingsGroup>

      {bg.layers.map((layer, idx) => (
        <BackgroundLayerCard
          key={layer.id}
          layer={layer}
          idx={idx}
          total={bg.layers.length}
          onPatch={patchLayerDebounced}
          onPatchImmediate={patchLayerImmediate}
          onMove={moveLayer}
          onRemove={removeLayer}
          onPickMedia={(l) => void handlePickMedia(l)}
        />
      ))}

      <ScopedBackgroundSection bg={bg} nextId={nextId} />
    </div>
  );
};
