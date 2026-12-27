import React from 'react';
import {
  AbsoluteFill,
  Img,
  interpolate,
  spring,
  staticFile,
  useCurrentFrame,
  useVideoConfig,
} from 'remotion';

import { NomiPresenter } from '../components/NomiPresenter';
import { SubtitleBar } from '../components/SubtitleBar';
import type { SceneNarration } from '../data/narration';
import { BRAND, FONT_MONO, FONT_SANS } from '../theme';

interface SceneProps {
  narration: SceneNarration;
}

const HIGHLIGHTS = [
  { label: 'Go 内核 + Wails v3', value: '原生 WebView，无 Chromium 包袱' },
  { label: '安装包体积', value: '约 25 MB，轻量即开即用' },
  { label: '桌面角色', value: '完全可选，不需要时随时关掉' },
  { label: '开源与隐私', value: 'MIT 开源 · 对话与记忆留在本机' },
];

export const Scene6Outro: React.FC<SceneProps> = ({ narration }) => {
  const frame = useCurrentFrame();
  const { fps } = useVideoConfig();

  const brandEnter = spring({
    frame: Math.max(0, frame - 6),
    fps,
    config: { damping: 14, stiffness: 115 },
  });

  const ctaEnter = spring({
    frame: Math.max(0, frame - 48),
    fps,
    config: { damping: 15, stiffness: 120 },
  });

  return (
    <AbsoluteFill style={{ fontFamily: FONT_SANS }}>
      <NomiPresenter
        bubble={narration.bubble}
        side="left"
        scale={0.96}
        bottomOffset={76}
        audioFile={narration.audioFile}
        audioStartFrame={narration.audioStartFrame}
        audioFrames={narration.audioFrames}
      />

      {/* 右侧收尾主卡片 */}
      <div
        style={{
          position: 'absolute',
          left: 745,
          right: 68,
          top: 124,
          display: 'flex',
          flexDirection: 'column',
          gap: 24,
        }}
      >
        {/* 官方字标卡（墨色配奶油底，遵循 BRAND.md 规范） */}
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 26,
            opacity: brandEnter,
            transform: `translateY(${interpolate(brandEnter, [0, 1], [24, 0])}px)`,
          }}
        >
          <div
            style={{
              padding: '14px 28px',
              borderRadius: 20,
              backgroundColor: BRAND.cream,
              boxShadow: '0 16px 40px rgba(251, 148, 102, 0.22)',
              display: 'flex',
              alignItems: 'center',
              justifyContent: 'center',
            }}
          >
            <Img
              src={staticFile('assets/nomi-wordmark.svg')}
              style={{ width: 220, height: 88, objectFit: 'contain' }}
            />
          </div>

          <div>
            <div style={{ color: BRAND.cream, fontSize: 38, fontWeight: 800, lineHeight: 1.2 }}>
              让每一种 AI 能力，都为你所用。
            </div>
            <div style={{ color: BRAND.warmGray, fontSize: 18, marginTop: 8 }}>
              One place. Every AI capability.
            </div>
          </div>
        </div>

        {/* 4 项轻量架构指标 */}
        <div
          style={{
            display: 'grid',
            gridTemplateColumns: 'repeat(2, 1fr)',
            gap: 16,
          }}
        >
          {HIGHLIGHTS.map((item, idx) => {
            const enter = spring({
              frame: Math.max(0, frame - (20 + idx * 10)),
              fps,
              config: { damping: 16, stiffness: 125 },
            });
            return (
              <div
                key={item.label}
                style={{
                  padding: '20px 22px',
                  borderRadius: 16,
                  backgroundColor: BRAND.bgCard,
                  border: `1px solid ${BRAND.borderSubtle}`,
                  opacity: enter,
                  transform: `translateY(${interpolate(enter, [0, 1], [20, 0])}px)`,
                }}
              >
                <div
                  style={{ color: BRAND.orange, fontSize: 15, fontWeight: 700, marginBottom: 6 }}
                >
                  {item.label}
                </div>
                <div style={{ color: BRAND.cream, fontSize: 20, fontWeight: 600 }}>
                  {item.value}
                </div>
              </div>
            );
          })}
        </div>

        {/* 下载与开源地址 */}
        <div
          style={{
            padding: '22px 26px',
            borderRadius: 18,
            background: `linear-gradient(120deg, rgba(251, 148, 102, 0.18), rgba(32, 26, 22, 0.92))`,
            border: `1px solid ${BRAND.borderAccent}`,
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            opacity: ctaEnter,
            transform: `translateY(${interpolate(ctaEnter, [0, 1], [20, 0])}px)`,
          }}
        >
          <div>
            <div style={{ color: BRAND.cream, fontSize: 22, fontWeight: 700 }}>
              立即下载体验 · 支持 macOS / Windows / Linux
            </div>
            <div
              style={{ color: BRAND.peachLight, fontSize: 16, fontFamily: FONT_MONO, marginTop: 6 }}
            >
              https://withnomi.app · github.com/nomi-agents/nomi
            </div>
          </div>

          <div
            style={{
              padding: '12px 24px',
              borderRadius: 12,
              backgroundColor: BRAND.orange,
              color: BRAND.ink,
              fontSize: 18,
              fontWeight: 800,
            }}
          >
            MIT Open Source
          </div>
        </div>
      </div>

      <SubtitleBar
        text={narration.subtitle}
        audioStartFrame={narration.audioStartFrame}
        audioFrames={narration.audioFrames}
      />
    </AbsoluteFill>
  );
};
