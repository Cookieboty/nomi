export type ProjectColor =
  'blue' | 'purple' | 'green' | 'amber' | 'rose' | 'teal' | 'orange' | 'slate';

export const PROJECT_COLORS: readonly ProjectColor[] = [
  'blue',
  'purple',
  'green',
  'amber',
  'rose',
  'teal',
  'orange',
  'slate',
];

const PROJECT_COLOR_VARS: Record<ProjectColor, string> = {
  blue: 'var(--cd-project-color-blue)',
  purple: 'var(--cd-project-color-purple)',
  green: 'var(--cd-project-color-green)',
  amber: 'var(--cd-project-color-amber)',
  rose: 'var(--cd-project-color-rose)',
  teal: 'var(--cd-project-color-teal)',
  orange: 'var(--cd-project-color-orange)',
  slate: 'var(--cd-project-color-slate)',
};

/** 返回项目标记颜色对应的 CSS 变量表达式；未设置或未知时返回 undefined */
export function projectColorVar(color: ProjectColor | string | undefined): string | undefined {
  if (!color) return undefined;
  return color in PROJECT_COLOR_VARS ? PROJECT_COLOR_VARS[color as ProjectColor] : undefined;
}
