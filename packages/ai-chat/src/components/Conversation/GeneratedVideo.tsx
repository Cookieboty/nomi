/** 对话里生成的视频（video_generate 的结果，或委派结果里带回的 chat-asset://videos/<file>）：带播放控制。 */
import React from 'react';

import { hostAssetUrl } from '../../services/api';

import styles from './Tool.module.css';

/** chat-asset:// 在 Go 宿主里换成同源的 /__scheme/chat-asset/... （media-src 'self' 允许） */
export const GeneratedVideo: React.FC<{ src: string }> = ({ src }) => (
  <video
    className={styles.generatedVideo}
    src={hostAssetUrl(src)}
    controls
    playsInline
    preload="metadata"
    data-testid="generated-video"
  />
);
