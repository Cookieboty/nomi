import { Badge, t } from '@nomi-ai/ui';
import React from 'react';

import {
  BUILTIN_WORKBENCH_PRESET_MAP,
  type WorkbenchLayoutPreset,
} from '../../../services/workbench';

import styles from './WorkbenchStudioSection.module.css';

interface WorkbenchMiniPreviewProps {
  preset: WorkbenchLayoutPreset;
  safeMode: boolean;
  bgEnabled: boolean;
  compact?: boolean;
}

export const WorkbenchMiniPreview: React.FC<WorkbenchMiniPreviewProps> = ({
  preset,
  safeMode,
  bgEnabled,
  compact = false,
}) => {
  const effective = safeMode ? BUILTIN_WORKBENCH_PRESET_MAP.default! : preset;
  const radiusPx = Math.round(10 * effective.radiusScale);
  const gapPx = effective.density === 'compact' ? 3 : effective.density === 'spacious' ? 8 : 5;
  const narrow = effective.maxContentWidth > 0 && effective.maxContentWidth <= 1120;

  return (
    <div
      className={compact ? undefined : styles.miniPreviewBox}
      data-testid={compact ? undefined : 'workbench-mini-preview'}
      data-safe-mode={safeMode ? 'true' : undefined}
      data-message-style={effective.messageStyle}
      data-sidebar-pos={effective.sidebarPosition}
      aria-label={compact ? undefined : t('ui.workbench.mini-preview-label')}
      aria-hidden={compact ? 'true' : undefined}
    >
      {!compact && (
        <div className={styles.miniPreviewHead}>
          <span className={styles.fieldLabel}>{t('ui.workbench.mini-preview-label')}</span>
        </div>
      )}
      <div className={`${styles.miniStage} ${bgEnabled && !safeMode ? styles.miniStageBg : ''}`}>
        {safeMode && (
          <div className={styles.miniSafeOverlay}>
            <Badge tone="warning">{t('ui.workbench.mini-preview-safe-mode')}</Badge>
          </div>
        )}
        {!effective.hideTitlebar && <div className={styles.miniTitlebar} />}
        <div
          className={styles.miniWorkbench}
          style={{
            flexDirection: effective.sidebarPosition === 'right' ? 'row-reverse' : 'row',
          }}
        >
          {!effective.hideSidebar && <div className={styles.miniSidebar} />}
          <div
            className={styles.miniCard}
            style={{
              borderRadius: `${radiusPx}px`,
              opacity: effective.surfaceOpacity,
            }}
          >
            <div
              className={styles.miniPanes}
              style={{
                gap: `${gapPx}px`,
                maxWidth: narrow ? '72%' : '100%',
              }}
            >
              <div className={styles.miniMsgUser} data-style={effective.messageStyle} />
              <div className={styles.miniMsgAssistant} data-style={effective.messageStyle} />
            </div>
            <div
              className={`${styles.miniComposer} ${
                effective.composerPosition === 'floating' ? styles.miniComposerFloating : ''
              }`}
            />
          </div>
          {!effective.hideSideWorkspace && <div className={styles.miniSideWorkspace} />}
        </div>
      </div>
    </div>
  );
};
