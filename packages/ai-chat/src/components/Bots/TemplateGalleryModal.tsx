import { Modal, t, useLocale } from '@nomi-ai/ui';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import type { BotTemplate } from './DagEditor/types';

export const TemplateGalleryModal: React.FC<{
  open: boolean;
  templates: BotTemplate[];
  onClose: () => void;
  onInstantiate: (templateId: string) => Promise<void> | void;
}> = ({ open, templates, onClose, onInstantiate }) => {
  useLocale();
  const [busyId, setBusyId] = useState('');
  const [errMsg, setErrMsg] = useState('');

  if (!open) return null;

  return (
    <Modal open={open} onClose={onClose} title={t('ui.bots.template-gallery')}>
      <div className={styles.content}>
        {errMsg && (
          <div className={styles.errorBanner} role="alert">
            <span>{errMsg}</span>
            <button type="button" className={styles.btn} onClick={() => setErrMsg('')}>
              {t('ui.providers-schedule.close')}
            </button>
          </div>
        )}
        {templates.map((tpl) => (
          <div key={tpl.id} className={styles.card}>
            <div className={styles.rowBetween}>
              <strong>{tpl.name}</strong>
              <span className={styles.badgeNeutral}>{tpl.source}</span>
            </div>
            <div className={styles.muted}>{tpl.description}</div>
            <div className={styles.rowBetween}>
              <span className={styles.muted}>
                {t('ui.bots.template-bots-count', tpl.bots.length)}
              </span>
              <button
                type="button"
                disabled={busyId !== ''}
                className={`${styles.btn} ${styles.btnPrimary}`}
                onClick={async () => {
                  setBusyId(tpl.id);
                  setErrMsg('');
                  try {
                    await onInstantiate(tpl.id);
                    onClose();
                  } catch (err) {
                    setErrMsg(err instanceof Error ? err.message : String(err));
                  } finally {
                    setBusyId('');
                  }
                }}
              >
                {t('ui.bots.template-instantiate')}
              </button>
            </div>
          </div>
        ))}
      </div>
    </Modal>
  );
};
