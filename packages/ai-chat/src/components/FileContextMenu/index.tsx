/**
 * 文件右键菜单：文件列表（工作区 / 变更文件树）与顶栏的会话胶囊共用。
 *
 * 动作项在 `FileActionItems`（另一份同样动作的菜单是顶侧标签栏的 PreviewTabMenu）：
 *   1. 在访达中显示 —— harness.workspaceReveal
 *   2. 拷贝 / 剪切**文件本身** —— harness.workspaceClipboardFiles（粘到访达即复制文件）
 *   3. 删除文件 —— harness.workspaceTrash，只有侧边文件列表传 canDelete
 *   4. 添加到当前对话 —— 把路径送进输入框（复用拖拽那条通道）
 *   5. 复制文件地址
 *
 * 这个文件只管「在哪弹、弹多大、怎么关」；用 `fileMenuFromEvent` 把右键事件交进来。
 */
import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';

import { FileActionItems, type FileMenuTarget } from './FileActionItems';
import styles from './index.module.css';

export type { FileMenuTarget };

interface MenuState {
  x: number;
  y: number;
  target: FileMenuTarget;
}

export type FileMenuOpen = (x: number, y: number, target: FileMenuTarget) => void;

export interface FileMenuApi {
  open: FileMenuOpen;
  close: () => void;
}

const noopMenu: FileMenuApi = { open: () => undefined, close: () => undefined };
const FileMenuCtx = React.createContext<FileMenuApi>(noopMenu);

/** 菜单状态挂在调用方（一棵树里所有行、以及顶栏共用一份） */
export function useFileContextMenu() {
  const [state, setState] = useState<MenuState | null>(null);
  const close = useCallback(() => setState(null), []);
  const open = useCallback<FileMenuOpen>((x, y, target) => setState({ x, y, target }), []);
  return { state, open, close };
}

/**
 * 全应用只挂一次：文件树每一行、顶栏的会话胶囊都从 context 拿菜单，
 * 免得每个递归层各存一份状态、各渲染一个浮层。
 * 没有 Provider 时（单测里单独渲染某个组件）退化成空操作，不会崩。
 */
export const FileMenuProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const menu = useFileContextMenu();
  const api = React.useMemo<FileMenuApi>(
    () => ({ open: menu.open, close: menu.close }),
    [menu.open, menu.close],
  );
  return (
    <FileMenuCtx.Provider value={api}>
      {children}
      <FileContextMenu state={menu.state} onClose={menu.close} />
    </FileMenuCtx.Provider>
  );
};

/** 组件里取右键菜单（行上写 onContextMenu 用） */
export const useFileMenu = (): FileMenuApi => React.useContext(FileMenuCtx);

/**
 * 把右键事件变成菜单。
 *
 * **总是接管**（preventDefault + stopPropagation）：这里的元素都是文件名 / 路径，
 * 一旦放行，WebKit 会弹它自带的「文本菜单」（Look Up / Translate / Copy / Services），
 * 跟文件操作完全不对路。早先写的是「有选中文字时让浏览器菜单出来」，结果只要
 * 聊天里先前选过一段字（选择没清），文件树右键就全变成系统菜单 —— 所以去掉了这个分支。
 * 真要复制文件名，菜单里有「复制文件地址」。
 */
export function fileMenuFromEvent(
  event: React.MouseEvent,
  target: FileMenuTarget,
  open: FileMenuOpen,
): boolean {
  event.preventDefault();
  event.stopPropagation();
  /*
   * 先把页面上残留的文字选区清掉。
   * 不清的话它会以系统蓝底的形式**穿透**半透明菜单（菜单是玻璃底）显示在文件名下方，
   * 看着就像菜单里带了「字体 + 蓝色背景」 —— 用户反馈的那种截图就是这个。
   */
  window.getSelection()?.removeAllRanges();
  open(event.clientX, event.clientY, target);
  return true;
}

export const FileContextMenu: React.FC<{
  state: MenuState | null;
  onClose: () => void;
}> = ({ state, onClose }) => {
  const ref = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<{ left: number; top: number } | null>(null);

  // 贴着鼠标放，超出视口就往回收（不产生滚动条）
  useLayoutEffect(() => {
    if (!state) {
      queueMicrotask(() => setPos(null));
      return;
    }
    const el = ref.current;
    const w = el?.offsetWidth ?? 210;
    const h = el?.offsetHeight ?? 160;
    const margin = 8;
    queueMicrotask(() =>
      setPos({
        left: Math.max(margin, Math.min(state.x, window.innerWidth - w - margin)),
        top: Math.max(margin, Math.min(state.y, window.innerHeight - h - margin)),
      }),
    );
  }, [state]);

  useEffect(() => {
    if (!state) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      onClose();
    };
    const onDown = (event: PointerEvent) => {
      if (ref.current && event.target instanceof Node && ref.current.contains(event.target)) return;
      onClose();
    };
    window.addEventListener('keydown', onKey);
    // 捕获阶段：树行自己的 pointerdown（选中 / 起拖）不该抢在关闭之前
    window.addEventListener('pointerdown', onDown, true);
    window.addEventListener('blur', onClose);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('pointerdown', onDown, true);
      window.removeEventListener('blur', onClose);
    };
  }, [state, onClose]);

  if (!state) return null;
  const target = state.target;

  return (
    <div
      ref={ref}
      className={styles.menu}
      style={pos ? { left: pos.left, top: pos.top } : { left: -9999, top: -9999 }}
      role="menu"
      data-testid="file-context-menu"
      onContextMenu={(event) => event.preventDefault()}
    >
      <div className={styles.head} title={target.path || target.cwd}>
        {target.name}
      </div>
      <FileActionItems target={target} onDone={onClose} />
    </div>
  );
};
