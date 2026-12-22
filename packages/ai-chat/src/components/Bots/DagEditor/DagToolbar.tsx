import { Badge, Button, Icon, t } from '@nomi-ai/ui';
import {
  IconAlertCircle,
  IconAlertTriangle,
  IconCheck,
  IconCode,
  IconLayoutDistributeHorizontal,
  IconLayoutSidebarLeftCollapse,
  IconLayoutSidebarLeftExpand,
  IconSparkles,
  IconVectorBezier,
} from '@tabler/icons-react';
import React from 'react';

import styles from './DagEditor.module.css';
import type { ValidationIssue } from './types';

interface DagToolbarProps {
  viewMode: 'canvas' | 'yaml';
  paletteOpen: boolean;
  errorIssues: ValidationIssue[];
  warningIssues: ValidationIssue[];
  missingExecutableStep?: boolean;
  showIssues: boolean;
  onTogglePalette: () => void;
  onToggleIssues: () => void;
  onAutoLayout: () => void;
  onSwitchMode: () => void;
  onSave?: () => void;
  onTestRun?: () => void;
  onRepairExecutableStep?: () => void;
  onFocusNode?: (nodeId: string) => void;
}

export const DagToolbar: React.FC<DagToolbarProps> = ({
  viewMode,
  paletteOpen,
  errorIssues,
  warningIssues,
  missingExecutableStep = false,
  showIssues,
  onTogglePalette,
  onToggleIssues,
  onAutoLayout,
  onSwitchMode,
  onSave,
  onTestRun,
  onRepairExecutableStep,
  onFocusNode,
}) => {
  const allIssues = [...errorIssues, ...warningIssues];
  return (
    <>
      <div className={styles.toolbar}>
        <div className={styles.toolbarLeft}>
          {viewMode === 'canvas' && (
            <Button
              size="sm"
              variant={paletteOpen ? 'secondary' : 'ghost'}
              onClick={onTogglePalette}
            >
              <Icon
                icon={paletteOpen ? IconLayoutSidebarLeftCollapse : IconLayoutSidebarLeftExpand}
                size={14}
              />
              {t('ui.bots.palette-toggle')}
            </Button>
          )}

          {errorIssues.length > 0 ? (
            <Button size="sm" variant="danger" onClick={onToggleIssues}>
              <Icon icon={IconAlertCircle} size={14} />
              {t('ui.bots.dag-issues', errorIssues.length)}
            </Button>
          ) : warningIssues.length > 0 ? (
            <Button
              size="sm"
              variant="secondary"
              className={styles.warningToggleBtn}
              onClick={onToggleIssues}
              data-testid="dag-warnings-toggle"
            >
              <Icon icon={IconAlertTriangle} size={14} />
              {t('ui.bots.dag-warnings', warningIssues.length)}
            </Button>
          ) : (
            <Badge tone="success">
              <Icon icon={IconCheck} size={12} />
              {t('ui.bots.dag-valid')}
            </Badge>
          )}
        </div>

        <div className={styles.toolbarRight}>
          {viewMode === 'canvas' && (
            <Button size="sm" variant="ghost" onClick={onAutoLayout}>
              <Icon icon={IconLayoutDistributeHorizontal} size={14} />
              {t('ui.bots.auto-layout')}
            </Button>
          )}

          <Button size="sm" variant="ghost" onClick={onSwitchMode}>
            <Icon icon={viewMode === 'canvas' ? IconCode : IconVectorBezier} size={14} />
            {viewMode === 'canvas' ? t('ui.bots.view-yaml') : t('ui.bots.view-canvas')}
          </Button>

          {onTestRun && (
            <Button size="sm" variant="secondary" onClick={onTestRun}>
              {t('ui.bots.test-run')}
            </Button>
          )}
          {onSave && (
            <Button size="sm" variant="primary" onClick={onSave}>
              {t('ui.bots.save-bot')}
            </Button>
          )}
        </div>
      </div>

      {missingExecutableStep && (
        <div className={styles.warningBanner} role="alert" data-testid="dag-no-executable-banner">
          <div className={styles.warningBannerText}>
            <Icon icon={IconAlertTriangle} size={14} />
            <span>{t('ui.bots.dag-no-executable-steps')}</span>
          </div>
          {onRepairExecutableStep && (
            <Button
              size="sm"
              variant="secondary"
              onClick={onRepairExecutableStep}
              data-testid="dag-add-starter-reply"
            >
              <Icon icon={IconSparkles} size={14} />
              {t('ui.bots.dag-add-starter-reply')}
            </Button>
          )}
        </div>
      )}

      {showIssues && allIssues.length > 0 && (
        <div className={errorIssues.length > 0 ? styles.issueBanner : styles.warningIssueList}>
          {allIssues.map((iss, idx) => (
            <button
              key={`${iss.severity}-${iss.code}-${idx}`}
              type="button"
              className={styles.issueRowBtn}
              onClick={() => iss.nodeId && onFocusNode?.(iss.nodeId)}
            >
              [{iss.severity === 'warning' ? 'warning' : 'error'}:{iss.code}]{' '}
              {iss.nodeId ? `${iss.nodeId}: ` : ''}
              {iss.message}
            </button>
          ))}
        </div>
      )}
    </>
  );
};
