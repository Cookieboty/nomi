let toggleImpl: (() => Promise<void>) | null = null;

export function registerMascotHandsfreeToggle(fn: (() => Promise<void>) | null): void {
  toggleImpl = fn;
}

/** 工具栏菜单项 / 右键：切换免按键对话 */
export function toggleMascotHandsfree(): Promise<void> {
  return toggleImpl ? toggleImpl() : Promise.resolve();
}
