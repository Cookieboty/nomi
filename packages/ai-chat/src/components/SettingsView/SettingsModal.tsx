/**
 * 近全屏居中设置大弹窗：保持底层对话与侧栏原样，通过 Portal 挂到 body 上展示 SettingsView。
 * z-index 低于二级 <Modal>（--cd-z-modal），确保设置内弹出的「更新设置」「贡献者卡」「近期更新」「重启确认框」等始终在最上层。
 */
import { Icon, IconButton, t, useFocusTrap } from '@nomi-ai/ui';
import { IconX as X } from '@tabler/icons-react';
import React, { useCallback, useEffect, useRef } from 'react';
import { createPortal } from 'react-dom';

import { SettingsView } from '../lazyPanels';

import type { SettingsSection, SettingsTab } from './sections';
import styles from './SettingsModal.module.css';

export interface SettingsModalProps {
  section: SettingsSection | null;
  deepLink?: { tab?: SettingsTab };
  onSection: (s: SettingsSection) => void;
  onClose: () => void;
}

export const SettingsModal: React.FC<SettingsModalProps> = ({
  section,
  deepLink,
  onSection,
  onClose,
}) => {
  const dialogRef = useRef<HTMLDivElement>(null);
  const pointerDownInsideRef = useRef(false);
  const closeRef = useRef(onClose);
  useEffect(() => {
    closeRef.current = onClose;
  }, [onClose]);

  const handleEscape = useCallback(() => {
    if (!document.querySelector('.cd-modal-overlay')) closeRef.current();
  }, []);

  useFocusTrap(dialogRef, Boolean(section), handleEscape);

  if (!section) return null;

  const overlay = (
    <div
      className={styles.overlay}
      data-testid="settings-modal-overlay"
      onPointerDown={(e) => {
        pointerDownInsideRef.current = e.target !== e.currentTarget;
      }}
      onClick={(e) => {
        const fromInside = pointerDownInsideRef.current;
        pointerDownInsideRef.current = false;
        if (!fromInside && e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal="true"
        aria-label={t('ui.foundation.settings')}
        className={styles.dialog}
        data-testid="settings-modal"
        onClick={(e) => e.stopPropagation()}
      >
        <SettingsView
          section={section}
          deepLink={deepLink}
          onSection={onSection}
          onClose={onClose}
          closeOnEscape={false}
        />
        <IconButton
          icon={<Icon icon={X} size={16} />}
          label={t('ui.providers-schedule.close')}
          size="sm"
          className={styles.closeBtn}
          data-testid="settings-modal-close"
          onClick={onClose}
        />
      </div>
    </div>
  );

  return typeof document === 'undefined' ? overlay : createPortal(overlay, document.body);
};
