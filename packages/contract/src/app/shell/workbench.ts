import { z } from 'zod';

export const WorkbenchCssScope = z.enum(['global', 'chat', 'mascot']);

export const WorkbenchCssSnippet = z.object({
  id: z.string().max(64),
  name: z.string().max(120),
  enabled: z.boolean(),
  code: z.string(),
  scope: WorkbenchCssScope,
  priority: z.number().int(),
});

export const WorkbenchBackgroundKind = z.enum(['image', 'video', 'shader', 'html', 'gradient']);
export const WorkbenchShaderPreset = z.enum([
  'aurora',
  'cyber-grid',
  'rain',
  'particles',
  'custom',
  '',
]);

export const WorkbenchBackgroundLayer = z.object({
  id: z.string().min(1).max(64),
  name: z.string().max(120),
  kind: WorkbenchBackgroundKind,
  enabled: z.boolean(),
  src: z.string().optional(),
  shaderPreset: WorkbenchShaderPreset.optional(),
  shaderCode: z.string().optional(),
  htmlCode: z.string().optional(),
  gradient: z.string().optional(),
  opacity: z.number().min(0).max(1),
  blur: z.number().min(0).max(40),
  blendMode: z.string().optional(),
  speed: z.number().min(0).max(4),
  interactive: z.boolean(),
  playbackRate: z.number().min(0.1).max(4),
});

export const WorkbenchScopedBackground = z.object({
  id: z.string().min(1).max(64),
  scope: z.enum(['project', 'agent', 'character']),
  targetId: z.string().min(1).max(256),
  layers: z.array(WorkbenchBackgroundLayer),
});

export const WorkbenchBackgroundState = z.object({
  enabled: z.boolean(),
  layers: z.array(WorkbenchBackgroundLayer),
  scoped: z.array(WorkbenchScopedBackground),
});

export const WorkbenchMessageStyle = z.enum([
  'default',
  'flat',
  'bubble',
  'card',
  'document',
  'terminal',
]);

export const WorkbenchDensity = z.enum(['compact', 'comfortable', 'spacious']);

export const WorkbenchLayoutPreset = z.object({
  id: z.string().max(64),
  name: z.string().max(120),
  messageStyle: WorkbenchMessageStyle,
  density: WorkbenchDensity,
  glassBlur: z.number().min(0).max(40),
  surfaceOpacity: z.number().min(0.15).max(1),
  radiusScale: z.number().min(0).max(2),
  fontFamily: z.string().optional(),
  monoFontFamily: z.string().optional(),
  hideTitlebar: z.boolean(),
  hideSidebar: z.boolean(),
  hideRail: z.boolean(),
  hideSideWorkspace: z.boolean(),
  sidebarPosition: z.enum(['left', 'right']),
  composerPosition: z.enum(['bottom', 'floating']),
  maxContentWidth: z.number().int().min(0).max(3840),
});

export const WorkbenchLayoutState = z.object({
  activePresetId: z.string(),
  presets: z.array(WorkbenchLayoutPreset),
});

export const WorkbenchState = z.object({
  safeMode: z.boolean(),
  cssSnippets: z.array(WorkbenchCssSnippet),
  background: WorkbenchBackgroundState,
  layout: WorkbenchLayoutState,
});

export const WorkbenchSafeModeInput = z.object({
  enabled: z.boolean(),
});

export const WorkbenchIdInput = z.object({
  id: z.string().min(1).max(64),
});

export const WorkbenchPickMediaInput = z.object({
  kind: z.enum(['image', 'video', 'font', 'any']).optional(),
});

export const WorkbenchMediaAsset = z.object({
  url: z.string(),
  kind: z.enum(['image', 'video', 'font']),
  mime: z.string(),
  name: z.string(),
  size: z.number().int(),
});
