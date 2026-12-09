/** 窗口级背景层，与设置及挂到 body 的弹层共用，不拦截指针。
 *  当工作台动态背景开启且未进入安全模式时，优先渲染多图层合成器（图片/视频/Shader/HTML/渐变 + 作用域覆盖）；
 *  否则沿用图片主题或自定义主题的静态背景。 */
import { currentTheme, visibleCustomTheme } from '@nomi-ai/ui';
import React, { useEffect, useMemo, useSyncExternalStore } from 'react';
import { createPortal } from 'react-dom';

import { useOptionalFocusedSession } from '../../app/SessionPanesHost';
import {
  chatBgStyle,
  getChatBackground,
  revalidateChatBackground,
  subscribeChatBackground,
} from '../../services/chatBackground';
import { getWorkbenchState, subscribeWorkbench } from '../../services/workbench';

import { DynamicBackgroundLayers } from './DynamicBackgroundLayers';

const subscribeTheme = (fn: () => void) => {
  window.addEventListener('cd:theme-changed', fn);
  return () => window.removeEventListener('cd:theme-changed', fn);
};
const subscribeVisible = (fn: () => void) => {
  window.addEventListener('cd:theme-changed', fn);
  window.addEventListener('cd:theme-preview-changed', fn);
  return () => {
    window.removeEventListener('cd:theme-changed', fn);
    window.removeEventListener('cd:theme-preview-changed', fn);
  };
};

export const ChatBackgroundLayer: React.FC = () => {
  const s = useSyncExternalStore(subscribeChatBackground, getChatBackground);
  const theme = useSyncExternalStore(subscribeTheme, currentTheme);
  const custom = useSyncExternalStore(subscribeVisible, visibleCustomTheme);
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const focused = useOptionalFocusedSession();

  const activeProjectId = focused?.focusedTab?.projectId;
  const activeAgent = focused?.activeCliTab?.backend;

  const dynamicLayers = useMemo(() => {
    if (wb.safeMode || !wb.background.enabled) return null;
    if (activeProjectId) {
      const hit = wb.background.scoped.find(
        (sc) => sc.scope === 'project' && sc.targetId === activeProjectId,
      );
      if (hit) return hit.layers;
    }
    if (activeAgent) {
      const hit = wb.background.scoped.find(
        (sc) => sc.scope === 'agent' && sc.targetId === activeAgent,
      );
      if (hit) return hit.layers;
    }
    return wb.background.layers;
  }, [wb.safeMode, wb.background, activeProjectId, activeAgent]);

  const dynamicActive = Boolean(dynamicLayers && dynamicLayers.some((l) => l.enabled));

  const customBg = custom?.background;
  const imageTheme = theme.pref === 'image' && !customBg;
  const staticActive = !dynamicActive && (imageTheme || !!customBg);

  useEffect(() => {
    const root = document.documentElement;
    if (dynamicActive) root.dataset.chatBg = 'workbench';
    else if (staticActive) root.dataset.chatBg = 'image';
    else delete root.dataset.chatBg;
    return () => {
      delete root.dataset.chatBg;
    };
  }, [dynamicActive, staticActive]);

  useEffect(() => {
    if (!staticActive || !imageTheme || !s.imageUrl || typeof Image === 'undefined') return;
    let cancelled = false;
    const probe = new Image();
    probe.onerror = () => {
      if (!cancelled) void revalidateChatBackground();
    };
    probe.src = s.imageUrl;
    return () => {
      cancelled = true;
      probe.onerror = null;
    };
  }, [staticActive, imageTheme, s.imageUrl]);

  if (dynamicActive && dynamicLayers) {
    return createPortal(<DynamicBackgroundLayers layers={dynamicLayers} />, document.body);
  }
  if (!staticActive) return null;
  return createPortal(
    <div
      className="chat-bg-layer"
      data-testid="chat-bg-layer"
      aria-hidden
      style={chatBgStyle(
        customBg ? { imageUrl: customBg.image, blur: customBg.blur, opacity: customBg.opacity } : s,
      )}
    >
      <div className="chat-bg-image" data-testid="chat-bg-image" />
      <div className="chat-bg-mask" data-testid="chat-bg-mask" />
    </div>,
    document.body,
  );
};
