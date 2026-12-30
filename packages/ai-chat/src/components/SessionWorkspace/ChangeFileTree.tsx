/** 工作区 / 变更文件树（右栏横排「文件」侧；详情页共用） */
import { Icon } from '@nomi-ai/ui';
import {
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconFileCode2 as FileCode2,
  IconCurrentLocation as LocateFixed,
} from '@tabler/icons-react';
import React, { useState } from 'react';

import { api } from '../../services/api';
import {
  clearDragFileCache,
  clearFilePathDrag,
  isNativeFileDragSupported,
  prefetchDragFile,
  resolveDragPath,
  setNativeFileDragSupported,
  startFilePathDrag,
  takeDragFile,
} from '../../utils/filePathDrag';
import type { ChangeTreeNode } from '../../utils/sessionChanges';
import { fileMenuFromEvent, useFileMenu } from '../FileContextMenu';

import treeStyles from './ChangeFileTree.module.css';
import styles from './SessionWorkspace.module.css';

export const ChangeFileTree: React.FC<{
  nodes: ChangeTreeNode[];
  depth?: number;
  active: string | null;
  onPick: (file: string) => void;
  filter?: string;
  testIdPrefix?: string;
  baseCwd?: string | null;
  /** 可选：定位到会话中的编辑步骤 */
  onLocate?: (file: string, messageId?: string) => void;
  messageIdByFile?: Record<string, string>;
  /** 目录默认展开；工作区全树传 false，只展开用户点开的 */
  defaultOpen?: boolean;
  /** 是否给「删除文件」这一项：只有侧边文件列表给，顶栏 / 胶囊不给 */
  allowDelete?: boolean;
  /** 删除成功后的刷新回调（该行已不在磁盘上） */
  onDeleted?: (path: string) => void;
}> = ({
  nodes,
  depth = 0,
  active,
  onPick,
  filter = '',
  testIdPrefix = 'wb',
  baseCwd,
  onLocate,
  messageIdByFile,
  defaultOpen = true,
  allowDelete = false,
  onDeleted,
}) => {
  const [open, setOpen] = useState<Record<string, boolean>>({});
  const fileMenu = useFileMenu();
  // 工作区目录未知时（极少数：旧会话没记 cwd）没有可核对的范围，菜单直接不弹
  const menuCwd = baseCwd ?? '';
  const q = filter.trim().toLowerCase();
  const match = (path: string) => !q || path.toLowerCase().includes(q);

  return (
    <>
      {nodes.map((n) => {
        if (n.kind === 'dir') {
          const any =
            !q ||
            n.children.some(function walk(c): boolean {
              return c.kind === 'file' ? match(c.path) : c.children.some(walk);
            });
          if (!any) return null;
          const isOpen = open[n.path] ?? (n.open || defaultOpen || !!q);
          const dirDragPath = n.path ? resolveDragPath(n.path, baseCwd) : null;
          return (
            <div
              key={n.path || n.name}
              className={treeStyles.wbTreeDir}
              data-ignored={n.ignored || undefined}
            >
              <button
                type="button"
                className={treeStyles.wbTreeDirHead}
                style={{ paddingLeft: 8 + depth * 12 }}
                draggable={!!dirDragPath}
                onDragStart={(event) => {
                  if (!dirDragPath) return;
                  startFilePathDrag(event.dataTransfer, { path: dirDragPath, kind: 'dir' });
                }}
                onDragEnd={() => clearFilePathDrag()}
                onClick={() => setOpen((o) => ({ ...o, [n.path]: !isOpen }))}
                onContextMenu={(event) =>
                  // 目录也能右键：定位目录、把目录拷走、把目录当成上下文加进对话
                  // 目录不给「删除」（内核只删普通文件；一次右键带走整棵子树风险太高）
                  menuCwd
                    ? fileMenuFromEvent(
                        event,
                        { cwd: menuCwd, path: n.path, name: n.name || menuCwd, kind: 'dir' },
                        fileMenu.open,
                      )
                    : undefined
                }
              >
                {isOpen ? (
                  <Icon icon={ChevronDown} size={14} />
                ) : (
                  <Icon icon={ChevronRight} size={14} />
                )}
                <span className={treeStyles.wbFileName} title={n.title ?? n.path}>
                  {n.name || '/'}
                </span>
              </button>
              {isOpen ? (
                <ChangeFileTree
                  nodes={n.children}
                  depth={depth + 1}
                  active={active}
                  onPick={onPick}
                  filter={filter}
                  testIdPrefix={testIdPrefix}
                  baseCwd={baseCwd}
                  onLocate={onLocate}
                  messageIdByFile={messageIdByFile}
                  allowDelete={allowDelete}
                  onDeleted={onDeleted}
                  defaultOpen={defaultOpen}
                />
              ) : null}
            </div>
          );
        }
        if (!match(n.path)) return null;
        const e = n.entry;
        const changed = !!e;
        // 工作区全树里节点是相对路径、变更是原路径：选中 / 高亮统一用变更的原路径
        const id = e?.file ?? n.path;
        const fileDragPath = resolveDragPath(id, baseCwd);
        return (
          <div
            key={n.path}
            className={treeStyles.wbTreeFileRow}
            data-active={active === id || undefined}
            data-changed={changed || undefined}
            data-ignored={n.ignored || undefined}
            data-testid="change-row"
            data-file={n.path}
            /*
             * 右键挂在**行**上（不只行内按钮）：整行除了文件名还有左侧缩进、右侧定位按钮的留白，
             * 点在留白上时之前没人接 contextmenu 事件 → WebKit 直接弹它自己的文本菜单
             * （Look Up / Translate / Copy / Services），这就是「右键还是系统菜单」的来源。
             */
            onContextMenu={(event) =>
              menuCwd
                ? fileMenuFromEvent(
                    event,
                    {
                      cwd: menuCwd,
                      path: id,
                      name: n.name,
                      kind: 'file',
                      canDelete: allowDelete,
                      onDeleted,
                    },
                    fileMenu.open,
                  )
                : undefined
            }
          >
            <button
              type="button"
              className={treeStyles.wbTreeFile}
              style={{ paddingLeft: 8 + depth * 12 }}
              data-active={active === id || undefined}
              data-changed={changed || undefined}
              data-testid={`${testIdPrefix}-file`}
              data-file={n.path}
              draggable={!!fileDragPath}
              onDragStart={(event) => {
                if (!fileDragPath) return;
                /*
                 * 拖到系统磁盘：交给宿主起一次**原生**拖拽（NSDraggingSession + 文件 URL）。
                 *
                 * 网页拖拽在这里永远出不了源文件：WebKit 只往系统粘贴板写字符串类型，
                 * text/plain（绝对路径）会让访达按这段文本建一个空文件；
                 * File 对象与 Chromium 的 DownloadURL 在 WebKit 里都不生效。
                 * 所以这里 preventDefault 掉 HTML5 拖拽，改走原生，放下时系统从磁盘读真实文件。
                 *
                 * 代价：拖进应用内部（输入框 / 标签）的 HTML5 落点拿不到这次拖拽——
                 * 但原生拖拽落回窗口时会被当成**外部文件投放**，输入框那条路会把工作区里的
                 * 文件转成引用胶囊，效果跟「添加到当前对话」一致。
                 */
                const abs = resolveDragPath(fileDragPath, menuCwd);
                if (menuCwd && abs && isNativeFileDragSupported() !== false) {
                  event.preventDefault();
                  void api.harness
                    .workspaceDragOut({ cwd: menuCwd, paths: [abs] })
                    .then((res) => {
                      if (res?.supported === false) {
                        // 无原生拖出：记录平台能力，后续拖拽在 dragstart 同步走网页拖拽
                        // （已 preventDefault 的本次拖拽无法异步补写 DataTransfer）
                        setNativeFileDragSupported(false);
                      }
                    })
                    .catch(() => undefined);
                  return;
                }
                // 已知不支持原生拖出（或没有工作区上下文）：不 preventDefault，同步走网页拖拽
                startFilePathDrag(
                  event.dataTransfer,
                  { path: fileDragPath, kind: 'file' },
                  { file: takeDragFile(fileDragPath) },
                );
              }}
              /*
               * 按下就预取一条能拖出去的源（并在返回里带上 nativeDrag 能力标记）。
               * dragstart 是同步事件，无法 await，所以必须在 pointerdown 提前拿到能力与 DownloadURL。
               */
              onPointerDown={() => {
                if (!fileDragPath || !menuCwd) return;
                void prefetchDragFile(
                  (p) =>
                    api.harness.workspaceDragUrl({
                      cwd: menuCwd,
                      path: p,
                    }) as Promise<{
                      ok?: boolean;
                      name?: string;
                      mime?: string;
                      url?: string;
                      nativeDrag?: boolean;
                    } | null>,
                  fileDragPath,
                );
              }}
              onDragEnd={() => {
                clearDragFileCache(fileDragPath ?? undefined);
                clearFilePathDrag();
              }}
              onClick={() => onPick(id)}
              /*
               * 右键交给外层行统一处理（包括 allowDelete 的开关）：
               * 这里再挂一份就会在文件名上右键时走这条不带 canDelete 的分支（
               * fileMenuFromEvent 会 stopPropagation，外层行收不到），删除项就丢了。
               */
            >
              <Icon icon={FileCode2} size={14} className={treeStyles.wbFileIcon} />
              <span className={treeStyles.wbFileName} title={n.path}>
                {n.name}
              </span>
              {changed ? <span className={treeStyles.wbDot} aria-hidden /> : null}
              {e ? (
                <span className={styles.stat}>
                  <span className={styles.add}>+{e.added}</span>
                  <span className={styles.del}>−{e.removed}</span>
                </span>
              ) : null}
            </button>
            {onLocate && e?.messageId ? (
              <button
                type="button"
                className={styles.iconBtn}
                data-testid="change-locate"
                aria-label="locate"
                onClick={() => onLocate(id, messageIdByFile?.[id] ?? e.messageId)}
              >
                <Icon icon={LocateFixed} size={12} />
              </button>
            ) : null}
          </div>
        );
      })}
    </>
  );
};
