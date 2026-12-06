import { FloatingTip, Icon, t as tr } from '@nomi-ai/ui';
import { IconBinaryTree2 as SwarmIcon, IconHierarchy2 as OrchestraIcon } from '@tabler/icons-react';
import React, { useEffect, useId, useRef, useState } from 'react';

import styles from './index.module.css';

const HOVER_DELAY_MS = 120;

/**
 * 紧挨权限档位的会话级协作模式双态胶囊：在「编排」与「蜂群」间直接切换。
 * 悬停/聚焦通过 Portal FloatingTip 弹出结构化说明，不会被输入栏容器裁剪。
 */
export const SwarmComposerChip: React.FC<{
  active: boolean;
  muted?: boolean;
  onToggle: () => void;
}> = ({ active, muted = false, onToggle }) => {
  const mode = active ? 'swarm' : 'orchestra';
  const tipId = useId();
  const btnRef = useRef<HTMLButtonElement>(null);
  const timerRef = useRef<number | null>(null);
  const [tipOpen, setTipOpen] = useState(false);

  const label = active
    ? tr('ui.session-workspace.swarm-sidebar-badge')
    : tr('ui.session-workspace.swarm-topology-orchestra');
  const tipTitle = active
    ? tr('ui.session-workspace.swarm-tip-swarm-title')
    : tr('ui.session-workspace.swarm-tip-orchestra-title');
  const tipDesc = active
    ? tr('ui.session-workspace.swarm-tip-swarm-desc')
    : tr('ui.session-workspace.swarm-tip-orchestra-desc');
  const tipHint = active
    ? tr('ui.session-workspace.swarm-tip-swarm-hint')
    : tr('ui.session-workspace.swarm-tip-orchestra-hint');
  const ariaLabel = active
    ? tr('ui.session-workspace.swarm-toggle-to-orchestra-aria')
    : tr('ui.session-workspace.swarm-toggle-to-swarm-aria');

  const clearTimer = () => {
    if (timerRef.current !== null) {
      window.clearTimeout(timerRef.current);
      timerRef.current = null;
    }
  };

  useEffect(() => () => clearTimer(), []);

  const openDelayed = () => {
    clearTimer();
    timerRef.current = window.setTimeout(() => setTipOpen(true), HOVER_DELAY_MS);
  };

  const closeNow = () => {
    clearTimer();
    setTipOpen(false);
  };

  return (
    <>
      <button
        ref={btnRef}
        type="button"
        className={`${styles.topologyChip} ${active ? styles.topologySwarm : ''} ${muted ? styles.topologyMuted : ''}`}
        onClick={() => {
          closeNow();
          onToggle();
        }}
        onMouseEnter={openDelayed}
        onMouseLeave={closeNow}
        onFocus={(e) => {
          if (e.currentTarget.matches(':focus-visible')) setTipOpen(true);
        }}
        onBlur={closeNow}
        onMouseDown={closeNow}
        aria-pressed={active}
        aria-label={ariaLabel}
        aria-describedby={tipOpen ? tipId : undefined}
        data-mode={mode}
        data-testid="composer-topology-chip"
      >
        <Icon icon={active ? SwarmIcon : OrchestraIcon} size={15} />
        <span className={styles.topologyLabel}>{label}</span>
      </button>
      <FloatingTip
        anchor={tipOpen ? btnRef.current : null}
        placement="bottom"
        id={tipId}
        className={styles.topologyTip}
      >
        <span className={styles.topologyTipTitle}>{tipTitle}</span>
        <span className={styles.topologyTipDesc}>{tipDesc}</span>
        <span className={styles.topologyTipHint}>{tipHint}</span>
      </FloatingTip>
    </>
  );
};
