/**
 * 侧栏分区标题（Codex 式）：灰色小字 + 后面的「>」，点一下收起 / 展开整个分区，展开时箭头转向下。
 * 「项目」「其他对话」「本机历史」共用。
 */
import { Icon } from '@nomi-ai/ui';
import { IconChevronRight as ChevronRight } from '@tabler/icons-react';
import React from 'react';

import styles from './index.module.css';

export const SectionHeader: React.FC<{
  label: string;
  open: boolean;
  onToggle: () => void;
  testId: string;
  /** 标题旁的元信息（计数 / 收起态状态点） */
  meta?: React.ReactNode;
  /** 标题右侧的按钮（整理「…」、新建「+」、刷新） */
  actions?: React.ReactNode;
  title?: string;
  showActions?: boolean;
}> = ({ label, open, onToggle, testId, meta, actions, showActions }) => (
  <div className={styles.secHead}>
    <button
      type="button"
      className={styles.secToggle}
      aria-expanded={open}
      onClick={onToggle}
      data-testid={testId}
    >
      <span>{label}</span>
      {meta}
      <span className={styles.secChevron} data-open={open || undefined} aria-hidden>
        <Icon icon={ChevronRight} size={14} />
      </span>
    </button>
    {actions && (
      <span className={styles.secActions} data-visible={showActions || undefined}>
        {actions}
      </span>
    )}
  </div>
);
