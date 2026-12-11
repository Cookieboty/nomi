import { Badge, Button, Input, t } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './DagEditor.module.css';
import type { BotRunDetail, ValidationIssue } from './types';

interface DagToolbarProps {
  viewMode: 'canvas' | 'yaml';
  errorIssues: ValidationIssue[];
  runDetail?: BotRunDetail | null;
  showIssues: boolean;
  onToggleIssues: () => void;
  onAutoLayout: () => void;
  onSwitchMode: () => void;
  onSave?: () => void;
  onTestRun?: () => void;
  onGenerateFromPrompt?: (prompt: string) => Promise<void> | void;
  onExitXRay?: () => void;
}

export const DagToolbar: React.FC<DagToolbarProps> = ({
  viewMode,
  errorIssues,
  runDetail,
  showIssues,
  onToggleIssues,
  onAutoLayout,
  onSwitchMode,
  onSave,
  onTestRun,
  onGenerateFromPrompt,
  onExitXRay,
}) => {
  const [nlPrompt, setNlPrompt] = useState('');

  return (
    <>
      <div className={styles.toolbar}>
        {onGenerateFromPrompt && (
          <>
            <Input
              size="sm"
              type="text"
              aria-label={t('ui.bots.nl-prompt-placeholder')}
              className={styles.nlInput}
              placeholder={t('ui.bots.nl-prompt-placeholder')}
              value={nlPrompt}
              onChange={(e) => setNlPrompt(e.target.value)}
            />
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                if (nlPrompt.trim()) void onGenerateFromPrompt(nlPrompt.trim());
              }}
            >
              {t('ui.bots.nl-generate')}
            </Button>
          </>
        )}

        <Button size="sm" variant="secondary" onClick={onAutoLayout}>
          {t('ui.bots.auto-layout')}
        </Button>

        <Button size="sm" variant="secondary" onClick={onSwitchMode}>
          {viewMode === 'canvas' ? t('ui.bots.view-yaml') : t('ui.bots.view-canvas')}
        </Button>

        {errorIssues.length === 0 ? (
          <Badge tone="success">{t('ui.bots.dag-valid')}</Badge>
        ) : (
          <Button size="sm" variant="danger" onClick={onToggleIssues}>
            {t('ui.bots.dag-issues', errorIssues.length)}
          </Button>
        )}

        {runDetail && onExitXRay && (
          <Button size="sm" variant="secondary" onClick={onExitXRay}>
            {t('ui.bots.exit-xray')}
          </Button>
        )}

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

      {showIssues && errorIssues.length > 0 && (
        <div className={styles.issueBanner}>
          {errorIssues.map((iss, idx) => (
            <div key={`${iss.code}-${idx}`}>
              [{iss.code}] {iss.nodeId ? `${iss.nodeId}: ` : ''}
              {iss.message}
            </div>
          ))}
        </div>
      )}
    </>
  );
};
