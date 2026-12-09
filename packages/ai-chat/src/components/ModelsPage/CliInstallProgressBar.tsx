import { t } from '@nomi-ai/ui';
import React from 'react';

import styles from './cliInstallProgress.module.css';

export const CliInstallProgressBar: React.FC<{ name: string; testId?: string }> = ({
  name,
  testId = 'cli-install-progress',
}) => (
  <div className={styles.wrap} data-testid={testId}>
    <span className={styles.label}>
      {t('ui.mascot-theme.cli-installing-progress-hint').replace('{0}', name)}
    </span>
    <div
      className={styles.track}
      role="progressbar"
      aria-label={t('ui.mascot-theme.cli-installing-progress-hint').replace('{0}', name)}
    >
      <div className={styles.fill} />
    </div>
  </div>
);
