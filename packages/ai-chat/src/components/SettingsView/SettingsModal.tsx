/**
 * 近全屏居中设置大弹窗：保持底层对话与侧栏原样，通过 Portal 挂到 body 上展示 SettingsView。
 * 支持在「工作台定制」下切换为右侧停靠实时预览模式（overlay 透明穿透），便于边调参数边观察工作台变化。
 * z-index 低于二级 <Modal>（--cd-z-modal），确保设置内弹出的「更新设置」「贡献者卡」「近期更新」「重启确认框」等始终在最上层。
 */
import { Icon, IconButton, t, useFocusTrap } from '@nomi-ai/ui';
import {
  IconArrowsMaximize as MaximizeIcon,
  IconLayoutSidebarRight as DockRightIcon,
  IconX as X,
} from '@tabler/icons-react';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';

import { SettingsView } from '../lazyPanels';

import {
  normalizeSettingsTarget,
  type SettingsSection,
  type SettingsSectionInput,
  type SettingsTab,
} from './sections';
import { SettingsDockContext } from './SettingsDockContext';
import styles from './SettingsModal.module.css';

export interface SettingsModalProps {
  section: SettingsSectionInput | null;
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
  const [docked, setDocked] = useState(false);

  if (!section && docked) {
    setDocked(false);
  }

  useEffect(() => {
    closeRef.current = onClose;
  }, [onClose]);

  const handleEscape = useCallback(() => {
    if (!document.querySelector('.cd-modal-overlay')) closeRef.current();
  }, []);

  useFocusTrap(dialogRef, Boolean(section), handleEscape);

  const isDocked = Boolean(section && docked);
  const activeSection = section ? normalizeSettingsTarget(section).section : null;

  const dockValue = useMemo(
    () => ({
      canDock: Boolean(section),
      docked: isDocked,
      setDocked,
      toggleDocked: () => setDocked((v) => !v),
    }),
    [section, isDocked],
  );

  if (!section) return null;

  const overlay = (
    <div
      className={`${styles.overlay} ${isDocked ? styles.overlayDocked : ''}`}
      data-testid="settings-modal-overlay"
      data-docked={isDocked ? 'true' : undefined}
      onPointerDown={(e) => {
        pointerDownInsideRef.current = e.target !== e.currentTarget;
      }}
      onClick={(e) => {
        const fromInside = pointerDownInsideRef.current;
        pointerDownInsideRef.current = false;
        if (!isDocked && !fromInside && e.target === e.currentTarget) onClose();
      }}
    >
      <div
        ref={dialogRef}
        role="dialog"
        aria-modal={!isDocked}
        aria-label={t('ui.foundation.settings')}
        className={`${styles.dialog} ${isDocked ? styles.dialogDocked : ''}`}
        data-testid="settings-modal"
        data-docked={isDocked ? 'true' : undefined}
        onClick={(e) => e.stopPropagation()}
      >
        <SettingsDockContext.Provider value={dockValue}>
          <SettingsView
            section={section}
            deepLink={deepLink}
            onSection={onSection}
            onClose={onClose}
            collapsed={isDocked}
            closeOnEscape={false}
          />
        </SettingsDockContext.Provider>
        <div className={styles.topActions}>
          {(activeSection === 'appearance' || isDocked) && (
            <IconButton
              icon={<Icon icon={isDocked ? MaximizeIcon : DockRightIcon} size={16} />}
              label={
                isDocked ? t('ui.workbench.exit-dock-preview') : t('ui.workbench.dock-preview')
              }
              size="sm"
              data-testid="settings-modal-dock-toggle"
              onClick={() => setDocked((v) => !v)}
            />
          )}
          <IconButton
            icon={<Icon icon={X} size={16} />}
            label={t('ui.providers-schedule.close')}
            size="sm"
            data-testid="settings-modal-close"
            onClick={onClose}
          />
        </div>
      </div>
    </div>
  );

  return typeof document === 'undefined' ? overlay : createPortal(overlay, document.body);
};
