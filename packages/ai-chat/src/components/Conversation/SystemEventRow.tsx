import { Icon, t } from '@nomi-ai/ui';
import {
  IconChevronRight as ChevronRight,
  IconInfoCircle as InfoCircle,
  IconShieldCheck as ShieldCheck,
} from '@tabler/icons-react';
import React, { useId, useState } from 'react';

import styles from './Tool.module.css';

/** 运行时写入时间线的紧凑单行系统事件（如内存保护自动清理超限子进程），带详情时可展开 */
export const SystemEventRow: React.FC<{ tag?: string; text: string; detail?: string }> = ({
  tag,
  text,
  detail,
}) => {
  const [open, setOpen] = useState(false);
  const bodyId = useId();
  const isMemory = tag === 'memory';
  const label = isMemory
    ? t('ui.usage-tools.system-event-memory')
    : t('ui.usage-tools.system-event-default');
  const iconCls = isMemory ? `${styles.systemIcon} ${styles.systemIconMemory}` : styles.systemIcon;
  const content = (
    <>
      <Icon icon={isMemory ? ShieldCheck : InfoCircle} size={14} className={iconCls} />
      <span className={styles.systemTag}>{label}</span>
      <span className={styles.systemText}>{text}</span>
    </>
  );

  if (!detail) {
    return (
      <div
        className={`${styles.item} ${styles.systemItem}`}
        data-testid="trace-system-event"
        data-tag={tag || undefined}
        data-no-selection-toolbar=""
      >
        <div className={`${styles.head} ${styles.systemHead} ${styles.systemHeadStatic}`}>
          {content}
        </div>
      </div>
    );
  }

  return (
    <div
      className={`${styles.item} ${styles.systemItem}`}
      data-open={open || undefined}
      data-testid="trace-system-event"
      data-tag={tag || undefined}
      data-no-selection-toolbar=""
    >
      <button
        type="button"
        className={`${styles.head} ${styles.systemHead}`}
        aria-expanded={open}
        aria-controls={bodyId}
        onClick={() => setOpen((v) => !v)}
      >
        <Icon icon={ChevronRight} size={13} className={styles.chevron} />
        {content}
      </button>
      {open && (
        <div id={bodyId} className={styles.body}>
          <div className={styles.section}>
            {isMemory && (
              <div className={styles.sectionLabel}>
                {t('ui.usage-tools.system-event-processes')}
              </div>
            )}
            <pre className={styles.pre} data-testid="trace-system-detail" tabIndex={0}>
              {detail}
            </pre>
          </div>
        </div>
      )}
    </div>
  );
};
