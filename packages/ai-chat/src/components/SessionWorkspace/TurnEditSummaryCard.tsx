/** 单行轻量文件变更摘要条：图标 + 文件数 + +A -R …… 查看变更 > */
import { Icon, t } from '@nomi-ai/ui';
import { IconChevronRight, IconGitCompare } from '@tabler/icons-react';
import React, { useMemo } from 'react';

import { summarizeChanges, type ChangeEntry } from '../../utils/sessionChanges';
import styles from '../Conversation/AssistantHeader.module.css';

import { useChangesUi } from './ChangesUiContext';

/** 保留导出以兼容既有引用方 */
export const INLINE_DIFF_MAX_FILES = 3;

export const TurnEditSummaryCard: React.FC<{
  messageId: string;
  entries: ChangeEntry[];
  cwd?: string | null;
  /** 项目的全部文件夹 */
  roots?: readonly string[] | null;
  sourceLabel?: string;
}> = ({ messageId, entries, sourceLabel }) => {
  const { openWorkbench } = useChangesUi();
  const summary = useMemo(() => summarizeChanges(entries), [entries]);

  if (!entries.length) return null;

  const open = () =>
    openWorkbench({
      messageId,
      entries,
      sourceLabel: sourceLabel || messageId.slice(0, 12),
      file: entries[0]?.file,
    });

  const showStats = summary.added > 0 || summary.removed > 0;

  return (
    <div className={styles.summaryBar} data-testid="turn-edit-summary" data-message-id={messageId}>
      <div className={styles.summaryLeft}>
        <Icon icon={IconGitCompare} size={16} />
        <span className={styles.summaryCount}>{t('ui.usage-tools.files', summary.files)}</span>
        {showStats && (
          <>
            <span className={styles.summaryAdd}>+{summary.added}</span>
            <span className={styles.summaryDel}>-{summary.removed}</span>
          </>
        )}
      </div>
      <button
        type="button"
        className={styles.summaryLink}
        onClick={open}
        data-testid="turn-view-changes"
      >
        <span>{t('ui.session-workspace.view-changes')}</span>
        <Icon icon={IconChevronRight} size={16} />
      </button>
    </div>
  );
};
