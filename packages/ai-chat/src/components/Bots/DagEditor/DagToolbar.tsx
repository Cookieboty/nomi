import { Badge, Button, Icon, t } from '@nomi-ai/ui';
import {
  IconAlertCircle,
  IconCheck,
  IconCode,
  IconEyeOff,
  IconLayoutDistributeHorizontal,
  IconLayoutSidebarLeftCollapse,
  IconLayoutSidebarLeftExpand,
  IconVectorBezier,
} from '@tabler/icons-react';
import React from 'react';

import styles from './DagEditor.module.css';
import type { BotRunDetail, ValidationIssue } from './types';

interface DagToolbarProps {
  viewMode: 'canvas' | 'yaml';
  paletteOpen: boolean;
  errorIssues: ValidationIssue[];
  runDetail?: BotRunDetail | null;
  showIssues: boolean;
  onTogglePalette: () => void;
  onToggleIssues: () => void;
  onAutoLayout: () => void;
  onSwitchMode: () => void;
  onSave?: () => void;
  onTestRun?: () => void;
  onExitXRay?: () => void;
  onFocusNode?: (nodeId: string) => void;
}

export const DagToolbar: React.FC<DagToolbarProps> = ({
  viewMode,
  paletteOpen,
  errorIssues,
  runDetail,
  showIssues,
  onTogglePalette,
  onToggleIssues,
  onAutoLayout,
  onSwitchMode,
  onSave,
  onTestRun,
  onExitXRay,
  onFocusNode,
}) => (
  <>
    <div className={styles.toolbar}>
      <div className={styles.toolbarLeft}>
        {viewMode === 'canvas' && (
          <Button size="sm" variant={paletteOpen ? 'secondary' : 'ghost'} onClick={onTogglePalette}>
            <Icon
              icon={paletteOpen ? IconLayoutSidebarLeftCollapse : IconLayoutSidebarLeftExpand}
              size={14}
            />
            {t('ui.bots.palette-toggle')}
          </Button>
        )}

        {errorIssues.length === 0 ? (
          <Badge tone="success">
            <Icon icon={IconCheck} size={12} />
            {t('ui.bots.dag-valid')}
          </Badge>
        ) : (
          <Button size="sm" variant="danger" onClick={onToggleIssues}>
            <Icon icon={IconAlertCircle} size={14} />
            {t('ui.bots.dag-issues', errorIssues.length)}
          </Button>
        )}

        {runDetail && (
          <Badge tone="accent">{t('ui.bots.xray-running-bar', runDetail.run.status)}</Badge>
        )}
        {runDetail && onExitXRay && (
          <Button size="sm" variant="secondary" onClick={onExitXRay}>
            <Icon icon={IconEyeOff} size={14} />
            {t('ui.bots.exit-xray')}
          </Button>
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

    {showIssues && errorIssues.length > 0 && (
      <div className={styles.issueBanner}>
        {errorIssues.map((iss, idx) => (
          <button
            key={`${iss.code}-${idx}`}
            type="button"
            className={styles.issueRowBtn}
            onClick={() => iss.nodeId && onFocusNode?.(iss.nodeId)}
          >
            [{iss.code}] {iss.nodeId ? `${iss.nodeId}: ` : ''}
            {iss.message}
          </button>
        ))}
      </div>
    )}
  </>
);
