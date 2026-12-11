import { Button, t } from '@nomi-ai/ui';
import React from 'react';

import styles from './Bots.module.css';

interface BotsStatusBannersProps {
  bannerErr: string;
  loopAlert?: string | null;
  showConflict: boolean;
  onDismissErr: () => void;
  onDismissLoopAlert?: () => void;
  onReloadRemote: () => void;
  onKeepLocalDraft: () => void;
}

export const BotsStatusBanners: React.FC<BotsStatusBannersProps> = ({
  bannerErr,
  loopAlert,
  showConflict,
  onDismissErr,
  onDismissLoopAlert,
  onReloadRemote,
  onKeepLocalDraft,
}) => (
  <>
    {bannerErr && (
      <div className={styles.errorBanner} role="alert">
        <span>{bannerErr}</span>
        <Button size="sm" variant="secondary" onClick={onDismissErr}>
          {t('ui.providers-schedule.close')}
        </Button>
      </div>
    )}

    {loopAlert && (
      <div className={styles.warningBanner} role="status">
        <span>{loopAlert}</span>
        <Button size="sm" variant="secondary" onClick={() => onDismissLoopAlert?.()}>
          {t('ui.providers-schedule.close')}
        </Button>
      </div>
    )}

    {showConflict && (
      <div className={styles.warningBanner} role="status" data-testid="bot-conflict-banner">
        <span>{t('ui.bots.conflict-banner')}</span>
        <div className={styles.row}>
          <Button size="sm" variant="secondary" onClick={onReloadRemote}>
            {t('ui.bots.conflict-reload')}
          </Button>
          <Button size="sm" variant="primary" onClick={onKeepLocalDraft}>
            {t('ui.bots.conflict-keep')}
          </Button>
        </div>
      </div>
    )}
  </>
);
