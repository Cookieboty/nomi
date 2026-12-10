import { Modal, t } from '@nomi-ai/ui';
import React from 'react';

import styles from './Bots.module.css';
import type { BotTemplate } from './DagEditor/types';

export const TemplateGalleryModal: React.FC<{
  open: boolean;
  templates: BotTemplate[];
  onClose: () => void;
  onInstantiate: (templateId: string) => Promise<void> | void;
}> = ({ open, templates, onClose, onInstantiate }) => {
  if (!open) return null;

  return (
    <Modal open={open} onClose={onClose} title={t('ui.bots.template-gallery')}>
      <div className={styles.content}>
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
                className={`${styles.btn} ${styles.btnPrimary}`}
                onClick={async () => {
                  await onInstantiate(tpl.id);
                  onClose();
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
