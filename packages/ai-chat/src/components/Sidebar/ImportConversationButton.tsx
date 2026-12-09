/**
 * 顶行左侧的「导入会话」按钮：和新对话按钮并排，单独一个入口。
 *
 * 一个动作：选一个 zip 归档（本应用导出的会话归档）导进来。导入过程中禁用
 * （归档里可能带附件，读盘 + 建标签要一会儿），不弹二次确认。
 */
import { Icon } from '@nomi-ai/ui';
import { IconFileImport } from '@tabler/icons-react';
import React from 'react';

import styles from './index.module.css';

export const ImportConversationButton: React.FC<{
  label: string;
  busy?: boolean;
  onClick: () => void;
}> = ({ label, busy = false, onClick }) => (
  <button
    type="button"
    className={styles.headBtn}
    aria-label={label}
    aria-busy={busy || undefined}
    disabled={busy}
    onClick={onClick}
    data-testid="import-conversation"
  >
    <Icon icon={IconFileImport} size={16} />
  </button>
);
