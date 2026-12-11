/**
 * 「导入会话」按钮：在项目行上与「…」「新建会话」并排，单独一个入口。
 *
 * 一个动作：选一个 zip 归档（本应用导出的会话归档）导进来，导进这个项目。
 * 导入过程中禁用（归档里可能带附件，读盘 + 建标签要一会儿），不弹二次确认。
 */
import { Icon } from '@nomi-ai/ui';
import { IconFileImport } from '@tabler/icons-react';
import React from 'react';

export const ImportConversationButton: React.FC<{
  label: string;
  busy?: boolean;
  /** 按钮样式：项目行传 ProjectGroups 的 wsNew，与旁边的动作一致 */
  className?: string;
  size?: number;
  testId?: string;
  onClick: () => void;
}> = ({ label, busy = false, className, size = 16, testId = 'import-conversation', onClick }) => (
  <button
    type="button"
    className={className}
    aria-label={label}
    aria-busy={busy || undefined}
    disabled={busy}
    onClick={onClick}
    data-testid={testId}
  >
    <Icon icon={IconFileImport} size={size} />
  </button>
);
