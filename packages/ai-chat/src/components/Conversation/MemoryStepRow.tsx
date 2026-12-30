/** 参考记忆步骤行：复用时间线折叠样式，合并进极简步骤折叠流与常规时间线顶部 */
import { Icon, t } from '@nomi-ai/ui';
import {
  IconBrain as Brain,
  IconCheck as Check,
  IconChevronRight as ChevronRight,
} from '@tabler/icons-react';
import React, { useId, useState } from 'react';

import type { ConvRecalledMemory } from '../../types/conversation';

import styles from './Tool.module.css';
import { useTranscriptViewMode } from './transcriptViewContext';

export const MemoryStepRow: React.FC<{
  memories: ReadonlyArray<ConvRecalledMemory>;
}> = ({ memories }) => {
  const view = useTranscriptViewMode();
  const [manual, setManual] = useState<{ view: typeof view; open: boolean } | null>(null);
  const open = manual?.view === view ? manual.open : view === 'verbose';
  const bodyId = useId();
  if (!memories.length) return null;
  const preview = memories
    .map((mem) => t(mem.title))
    .filter(Boolean)
    .join(' · ');

  return (
    <div
      className={`${styles.item} ${styles.row}`}
      data-testid="memory-tag"
      data-status="done"
      data-open={open}
      data-no-selection-toolbar=""
    >
      <button
        type="button"
        className={styles.head}
        aria-expanded={open}
        aria-controls={bodyId}
        onClick={() => setManual({ view, open: !open })}
      >
        <Icon icon={ChevronRight} size={13} className={styles.chevron} />
        <Icon icon={Brain} size={14} className={styles.kindIcon} />
        <span className={styles.label}>
          <span className={styles.verb}>
            {t('ui.providers-schedule.used')} {memories.length}{' '}
            {t('ui.providers-schedule.memories')}
          </span>
          {preview && !open && (
            <span className={`${styles.target} ${styles.targetProse}`}>{preview}</span>
          )}
        </span>
        <span className={styles.tail}>
          <span
            className={`${styles.status} ${styles.statusDone}`}
            role="img"
            aria-label={t('ui.usage-tools.done')}
          >
            <Icon icon={Check} size={13} />
          </span>
        </span>
      </button>
      {open && (
        <ul id={bodyId} className={styles.memoryList}>
          {memories.map((mem) => (
            <li key={mem.id}>{t(mem.title)}</li>
          ))}
        </ul>
      )}
    </div>
  );
};
