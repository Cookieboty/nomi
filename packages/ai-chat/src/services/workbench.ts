import { createLogger } from '@nomi-ai/ui';

import { api, hasTransport } from './api';

const log = createLogger('workbench');

export type WorkbenchCssScope = 'global' | 'chat' | 'mascot';

export interface WorkbenchCssSnippet {
  id: string;
  name: string;
  enabled: boolean;
  code: string;
  scope: WorkbenchCssScope;
  priority: number;
}

export type WorkbenchBackgroundKind = 'image' | 'video' | 'shader' | 'html' | 'gradient';
export type WorkbenchShaderPreset = 'aurora' | 'cyber-grid' | 'rain' | 'particles' | 'custom' | '';

export interface WorkbenchBackgroundLayer {
  id: string;
  name: string;
  kind: WorkbenchBackgroundKind;
  enabled: boolean;
  src?: string;
  shaderPreset?: WorkbenchShaderPreset;
  shaderCode?: string;
  htmlCode?: string;
  gradient?: string;
  opacity: number;
  blur: number;
  blendMode?: string;
  speed: number;
  interactive: boolean;
  playbackRate: number;
}

export interface WorkbenchScopedBackground {
  id: string;
  scope: 'project' | 'agent' | 'character';
  targetId: string;
  layers: WorkbenchBackgroundLayer[];
}

export interface WorkbenchBackgroundState {
  enabled: boolean;
  layers: WorkbenchBackgroundLayer[];
  scoped: WorkbenchScopedBackground[];
}

export type WorkbenchMessageStyle =
  'default' | 'flat' | 'bubble' | 'card' | 'document' | 'terminal';
export type WorkbenchDensity = 'compact' | 'comfortable' | 'spacious';

export interface WorkbenchLayoutPreset {
  id: string;
  name: string;
  messageStyle: WorkbenchMessageStyle;
  density: WorkbenchDensity;
  glassBlur: number;
  surfaceOpacity: number;
  radiusScale: number;
  fontFamily?: string;
  monoFontFamily?: string;
  hideTitlebar: boolean;
  hideSidebar: boolean;
  hideRail: boolean;
  hideSideWorkspace: boolean;
  sidebarPosition: 'left' | 'right';
  composerPosition: 'bottom' | 'floating';
  maxContentWidth: number;
}

export interface WorkbenchLayoutState {
  activePresetId: string;
  presets: WorkbenchLayoutPreset[];
}

export interface WorkbenchState {
  safeMode: boolean;
  cssSnippets: WorkbenchCssSnippet[];
  background: WorkbenchBackgroundState;
  layout: WorkbenchLayoutState;
}

export interface WorkbenchMediaAsset {
  url: string;
  kind: 'image' | 'video' | 'font';
  mime: string;
  name: string;
  size: number;
}

export const DEFAULT_WORKBENCH_PRESETS: WorkbenchLayoutPreset[] = [
  {
    id: 'default',
    name: 'Standard Workbench',
    messageStyle: 'default',
    density: 'comfortable',
    glassBlur: 0,
    surfaceOpacity: 1,
    radiusScale: 1,
    hideTitlebar: false,
    hideSidebar: false,
    hideRail: false,
    hideSideWorkspace: false,
    sidebarPosition: 'left',
    composerPosition: 'bottom',
    maxContentWidth: 0,
  },
];

export const DEFAULT_WORKBENCH_STATE: WorkbenchState = {
  safeMode: false,
  cssSnippets: [],
  background: {
    enabled: false,
    layers: [],
    scoped: [],
  },
  layout: {
    activePresetId: 'default',
    presets: DEFAULT_WORKBENCH_PRESETS,
  },
};

const STORAGE_KEY = 'cd.workbench.state';
let state: WorkbenchState = { ...DEFAULT_WORKBENCH_STATE };
const listeners = new Set<() => void>();

function emit(next: WorkbenchState): void {
  state = next;
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  } catch {
    /* ignore */
  }
  for (const fn of listeners) fn();
}

export function getWorkbenchState(): WorkbenchState {
  return state;
}

export function subscribeWorkbench(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

export function activeWorkbenchPreset(s: WorkbenchState = state): WorkbenchLayoutPreset {
  return (
    s.layout.presets.find((p) => p.id === s.layout.activePresetId) ??
    s.layout.presets[0] ??
    DEFAULT_WORKBENCH_PRESETS[0]!
  );
}

export function initWorkbench(): () => void {
  try {
    const cached = localStorage.getItem(STORAGE_KEY);
    if (cached) {
      const parsed = JSON.parse(cached) as WorkbenchState;
      if (parsed && typeof parsed === 'object' && parsed.layout) {
        state = parsed;
      }
    }
  } catch {
    /* ignore */
  }
  if (!hasTransport()) return () => undefined;
  void api.workbench
    .get()
    .then((next) => emit(next as WorkbenchState))
    .catch((err) => log.debug('workbench.get unavailable', err));
  return api.on('workbench.changed', (next) => {
    emit(next as WorkbenchState);
  });
}

export async function setWorkbenchSafeMode(enabled: boolean): Promise<WorkbenchState> {
  if (!hasTransport()) {
    const next = { ...state, safeMode: enabled };
    emit(next);
    return next;
  }
  const next = (await api.workbench.setSafeMode({ enabled })) as WorkbenchState;
  emit(next);
  return next;
}

export async function saveCssSnippet(snippet: WorkbenchCssSnippet): Promise<WorkbenchState> {
  if (!hasTransport()) {
    const id = snippet.id || Math.random().toString(36).slice(2, 10);
    const nextSnip = { ...snippet, id };
    const exists = state.cssSnippets.some((s) => s.id === id);
    const next: WorkbenchState = {
      ...state,
      cssSnippets: exists
        ? state.cssSnippets.map((s) => (s.id === id ? nextSnip : s))
        : [...state.cssSnippets, nextSnip],
    };
    emit(next);
    return next;
  }
  const next = (await api.workbench.saveCssSnippet(snippet)) as WorkbenchState;
  emit(next);
  return next;
}

export async function deleteCssSnippet(id: string): Promise<WorkbenchState> {
  if (!hasTransport()) {
    const next: WorkbenchState = {
      ...state,
      cssSnippets: state.cssSnippets.filter((s) => s.id !== id),
    };
    emit(next);
    return next;
  }
  const next = (await api.workbench.deleteCssSnippet({ id })) as WorkbenchState;
  emit(next);
  return next;
}

export async function setWorkbenchBackground(
  background: WorkbenchBackgroundState,
): Promise<WorkbenchState> {
  if (!hasTransport()) {
    const next: WorkbenchState = { ...state, background };
    emit(next);
    return next;
  }
  const next = (await api.workbench.setBackground(background)) as WorkbenchState;
  emit(next);
  return next;
}

export async function pickWorkbenchMedia(
  kind: 'image' | 'video' | 'font' | 'any' = 'any',
): Promise<WorkbenchMediaAsset | null> {
  if (!hasTransport()) return null;
  return (await api.workbench.pickMedia({ kind })) as WorkbenchMediaAsset | null;
}

export async function setWorkbenchLayout(layout: WorkbenchLayoutState): Promise<WorkbenchState> {
  if (!hasTransport()) {
    const next: WorkbenchState = { ...state, layout };
    emit(next);
    return next;
  }
  const next = (await api.workbench.setLayout(layout)) as WorkbenchState;
  emit(next);
  return next;
}

export async function saveLayoutPreset(preset: WorkbenchLayoutPreset): Promise<WorkbenchState> {
  if (!hasTransport()) {
    const id = preset.id || Math.random().toString(36).slice(2, 10);
    const nextPreset = { ...preset, id };
    const exists = state.layout.presets.some((p) => p.id === id);
    const next: WorkbenchState = {
      ...state,
      layout: {
        activePresetId: id,
        presets: exists
          ? state.layout.presets.map((p) => (p.id === id ? nextPreset : p))
          : [...state.layout.presets, nextPreset],
      },
    };
    emit(next);
    return next;
  }
  const next = (await api.workbench.saveLayoutPreset(preset)) as WorkbenchState;
  emit(next);
  return next;
}

export async function deleteLayoutPreset(id: string): Promise<WorkbenchState> {
  if (!hasTransport()) {
    const nextPresets = state.layout.presets.filter((p) => p.id !== id);
    const next: WorkbenchState = {
      ...state,
      layout: {
        activePresetId:
          state.layout.activePresetId === id
            ? (nextPresets[0]?.id ?? 'default')
            : state.layout.activePresetId,
        presets: nextPresets.length ? nextPresets : DEFAULT_WORKBENCH_PRESETS,
      },
    };
    emit(next);
    return next;
  }
  const next = (await api.workbench.deleteLayoutPreset({ id })) as WorkbenchState;
  emit(next);
  return next;
}

export async function resetWorkbench(): Promise<WorkbenchState> {
  if (!hasTransport()) {
    emit({ ...DEFAULT_WORKBENCH_STATE });
    return getWorkbenchState();
  }
  const next = (await api.workbench.reset()) as WorkbenchState;
  emit(next);
  return next;
}
