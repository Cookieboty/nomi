import React, { useEffect, useRef } from 'react';

import { hostAssetUrl } from '../../services/api';
import type { WorkbenchBackgroundLayer } from '../../services/workbench';

import styles from './DynamicBackgroundLayers.module.css';
import { ShaderCanvas } from './ShaderCanvas';

const VideoLayer: React.FC<{ layer: WorkbenchBackgroundLayer }> = ({ layer }) => {
  const ref = useRef<HTMLVideoElement | null>(null);
  useEffect(() => {
    const v = ref.current;
    if (!v) return;
    v.playbackRate = layer.playbackRate || 1;
    const onVis = () => {
      if (document.hidden) v.pause();
      else void v.play().catch(() => undefined);
    };
    document.addEventListener('visibilitychange', onVis);
    return () => document.removeEventListener('visibilitychange', onVis);
  }, [layer.playbackRate]);

  if (!layer.src) return null;
  return (
    <video
      ref={ref}
      className={styles.media}
      src={hostAssetUrl(layer.src)}
      autoPlay
      loop
      muted
      playsInline
    />
  );
};

const HtmlLayer: React.FC<{ layer: WorkbenchBackgroundLayer }> = ({ layer }) => {
  const ref = useRef<HTMLIFrameElement | null>(null);
  useEffect(() => {
    const frame = ref.current;
    if (!frame?.contentWindow) return;
    frame.contentWindow.postMessage(
      {
        type: 'nomi:bg-state',
        hour: new Date().getHours(),
      },
      '*',
    );
  }, [layer.htmlCode]);

  const doc = layer.htmlCode?.trim();
  const src = layer.src ? hostAssetUrl(layer.src) : undefined;
  if (!doc && !src) return null;

  return (
    <iframe
      ref={ref}
      title={layer.name || 'Workbench Background'}
      className={`${styles.media} ${layer.interactive ? styles.interactive : ''}`}
      sandbox="allow-scripts"
      srcDoc={doc || undefined}
      src={!doc ? src : undefined}
    />
  );
};

export interface DynamicBackgroundLayersProps {
  layers: WorkbenchBackgroundLayer[];
}

export const DynamicBackgroundLayers: React.FC<DynamicBackgroundLayersProps> = ({ layers }) => {
  const active = layers.filter((l) => l.enabled);
  if (active.length === 0) return null;

  return (
    <div className={styles.root} data-testid="workbench-bg-layers" aria-hidden="true">
      {active.map((layer) => {
        const layerStyle: React.CSSProperties = {
          opacity: layer.opacity,
          filter: layer.blur > 0 ? `blur(${layer.blur}px)` : undefined,
          mixBlendMode: (layer.blendMode || 'normal') as React.CSSProperties['mixBlendMode'],
          transform: layer.blur > 0 ? 'scale(1.04)' : undefined,
        };
        return (
          <div key={layer.id} className={styles.layer} style={layerStyle} data-bg-kind={layer.kind}>
            {layer.kind === 'image' && layer.src ? (
              <img className={styles.media} src={hostAssetUrl(layer.src)} alt="" />
            ) : null}
            {layer.kind === 'gradient' && layer.gradient ? (
              <div className={styles.media} style={{ background: layer.gradient }} />
            ) : null}
            {layer.kind === 'video' ? <VideoLayer layer={layer} /> : null}
            {layer.kind === 'shader' ? (
              <ShaderCanvas
                className={styles.media}
                preset={layer.shaderPreset}
                customCode={layer.shaderCode}
                speed={layer.speed}
              />
            ) : null}
            {layer.kind === 'html' ? <HtmlLayer layer={layer} /> : null}
          </div>
        );
      })}
    </div>
  );
};
