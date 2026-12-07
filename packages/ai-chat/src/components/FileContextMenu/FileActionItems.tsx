/**
 * 菜单里的「文件操作项」本体，顺序按使用频率排：
 *
 *   ① 添加到当前对话
 *   ── 文件操作 ──
 *   ② 拷贝文件  ③ 删除文件（仅侧边文件列表给）
 *   ── 定位 ──
 *   ④ 复制文件地址  ⑤ 打开文件所在位置
 *
 * 「剪切文件」已下掉：访达的「移动」是访达自己的内部状态，第三方应用做不成真正的剪切，
 * 粘出去仍然是复制一份，跟拷贝重复而多一个选项只是噪声。
 *
 * 只在 FileContextMenu（文件树行、顶栏会话胶囊、文档全屏顶栏）里用。
 * 顶侧标签栏的菜单（PreviewTabMenu）只放标签操作，不再混文件动作。
 */
import { Icon, t } from '@nomi-ai/ui';
import {
  IconClipboard as Clipboard,
  IconFolderSearch as FolderSearch,
  IconLink as Link,
  IconMessagePlus as MessagePlus,
  IconTrash as Trash,
} from '@tabler/icons-react';
import React, { useEffect, useRef, useState } from 'react';

import { api } from '../../services/api';
import { dispatchChatDropFilePath } from '../../utils/filePathDrag';
import { dispatchFileReference } from '../../utils/fileReference';
import { confirmDialog } from '../ConfirmDialog';

import styles from './index.module.css';

export interface FileMenuTarget {
  /** 会话工作区（cwd），内核用它做路径守卫 */
  cwd: string;
  /** 相对 cwd 的路径（也可以直接给绝对路径，内核会核对它在工作区内）；空串表示 cwd 目录自己 */
  path: string;
  /** 显示用的名字（文件名或目录名） */
  name: string;
  kind: 'file' | 'dir';
  /** 是否给「删除文件」这一项（只有侧边文件列表给，顶栏 / 胶囊 / 标签栏都不给） */
  canDelete?: boolean;
  /** 删除成功后叫回调用方刷新树（路径是刚被删的那个） */
  onDeleted?: (path: string) => void;
}

/** 把 cwd + 相对路径拼成绝对路径（复制文件地址用）。已经绝对就直接返回。 */
export function absolutePath(cwd: string, path: string): string {
  // 空路径 = 工作区目录自己
  if (!path) return cwd;
  if (path.startsWith('/') || /^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\\\')) return path;
  // Windows 的 cwd 用反斜杠；macOS / Linux 用斜杠
  const sep = cwd.includes('\\') && !cwd.includes('/') ? '\\' : '/';
  return `${cwd.replace(/[\\/]+$/, '')}${sep}${path}`;
}

export const FileActionItems: React.FC<{
  target: FileMenuTarget;
  /** 动作结束、菜单该收起时调用（复制 / 剪切 / 复制地址会留在原地展示一下反馈再叫） */
  onDone: () => void;
}> = ({ target, onDone }) => {
  // 这个平台能不能把文件放进剪贴板：一旦内核说不行就置灰，之后不再问
  const [clipboardUnsupported, setClipboardUnsupported] = useState(false);
  const [note, setNote] = useState('');
  const closeTimerRef = useRef<number | null>(null);

  useEffect(() => {
    return () => {
      if (closeTimerRef.current !== null) {
        window.clearTimeout(closeTimerRef.current);
      }
    };
  }, []);

  const scheduleDone = (delayMs: number) => {
    if (closeTimerRef.current !== null) {
      window.clearTimeout(closeTimerRef.current);
    }
    closeTimerRef.current = window.setTimeout(() => {
      closeTimerRef.current = null;
      onDone();
    }, delayMs);
  };

  const reveal = () => {
    // 路径交内核核对（必须在已知工作区内）；失败不弹错——菜单已经收起，再弹窗更吵
    void api.harness.workspaceReveal({ cwd: target.cwd, path: target.path }).catch(() => undefined);
    onDone();
  };

  const putToClipboard = async () => {
    try {
      const res = await api.harness.workspaceClipboardFiles({
        cwd: target.cwd,
        paths: [target.path],
      });
      if (res?.supported === false) {
        setClipboardUnsupported(true);
        setNote(t('ui.file-menu.unsupported'));
        return;
      }
      if (!res?.ok) {
        setNote(t('ui.file-menu.failed'));
        return;
      }
      // 给一眼反馈再收起，避免「点了没反应」
      setNote(t('ui.file-menu.copied'));
      scheduleDone(420);
    } catch {
      setNote(t('ui.file-menu.failed'));
    }
  };

  const addToChat = () => {
    /*
     * 文件 → 引用卡片（`[AGENTS.md](/abs/path)`），不再插 `@路径` 纯文本。
     * 卡片是一个独立的附件小胶囊，发送时序列化成 markdown 链接：模型和文件预览
     * 都能按链接直接打开原文件，也不会把路径拼进正文。
     * 目录没有行号概念，还是走 @ 路径（当目录上下文用）。
     */
    if (target.kind === 'dir') {
      // 空路径 = 工作区目录自己（例如顶栏会话胶囊），回落为 target.cwd 避免空路径被忽略
      dispatchChatDropFilePath({ path: target.path || target.cwd, kind: target.kind });
    } else {
      dispatchFileReference(target.cwd, target.path, 'file');
    }
    onDone();
  };

  const copyPath = () => {
    void navigator.clipboard
      ?.writeText(absolutePath(target.cwd, target.path))
      .catch(() => undefined);
    setNote(t('ui.file-menu.path-copied'));
    scheduleDone(420);
  };

  const remove = async () => {
    // 删文件是不可逆操作（虽然进废纸篓），先问一句
    const ok = await confirmDialog({
      title: t('ui.file-menu.delete-confirm-title'),
      message: t('ui.file-menu.delete-confirm', target.name),
      confirmLabel: t('ui.file-menu.delete'),
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await api.harness.workspaceTrash({ cwd: target.cwd, path: target.path });
      if (!res?.ok) {
        setNote(t('ui.file-menu.failed'));
        return;
      }
      setNote(t('ui.file-menu.deleted', target.name));
      target.onDeleted?.(target.path);
      scheduleDone(500);
    } catch {
      setNote(t('ui.file-menu.failed'));
    }
  };

  return (
    <>
      {/* ① 把文件当上下文送进对话（最常用，放最上面） */}
      <button
        type="button"
        role="menuitem"
        className={styles.item}
        onClick={addToChat}
        data-testid="file-menu-add-to-chat"
      >
        <Icon icon={MessagePlus} size={14} />
        <span>{t('ui.file-menu.add-to-chat')}</span>
      </button>
      {/* ② 文件操作：拷贝 / 删除（剪切已下掉：跨应用移动做不到，拷贝就够用了） */}
      <div className={styles.sep} role="separator" />
      <button
        type="button"
        role="menuitem"
        className={styles.item}
        disabled={clipboardUnsupported}
        onClick={() => void putToClipboard()}
        data-testid="file-menu-copy"
      >
        <Icon icon={Clipboard} size={14} />
        <span>{t('ui.file-menu.copy')}</span>
      </button>
      {/* 删除文件：只在侧边文件列表给（顶栏 / 胶囊 / 标签栏都不传 canDelete） */}
      {target.canDelete ? (
        <button
          type="button"
          role="menuitem"
          className={`${styles.item} ${styles.danger}`}
          onClick={() => void remove()}
          data-testid="file-menu-delete"
        >
          <Icon icon={Trash} size={14} />
          <span>{t('ui.file-menu.delete')}</span>
        </button>
      ) : null}
      {/* ③ 定位：先拿地址，再去文件管理器里看 */}
      <div className={styles.sep} role="separator" />
      <button
        type="button"
        role="menuitem"
        className={styles.item}
        onClick={copyPath}
        data-testid="file-menu-copy-path"
      >
        <Icon icon={Link} size={14} />
        <span>{t('ui.file-menu.copy-path')}</span>
      </button>
      <button
        type="button"
        role="menuitem"
        className={styles.item}
        onClick={reveal}
        data-testid="file-menu-reveal"
      >
        <Icon icon={FolderSearch} size={14} />
        <span>{t('ui.file-menu.reveal')}</span>
      </button>
      {note && (
        <div className={styles.note} role="status" data-testid="file-menu-status">
          {note}
        </div>
      )}
    </>
  );
};
