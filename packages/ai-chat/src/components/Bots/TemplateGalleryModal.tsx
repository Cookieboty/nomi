import { Badge, Button, Modal, t, useLocale } from '@nomi-ai/ui';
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

  return (
    <Modal open={open} onClose={onClose} title={t('ui.bots.template-gallery')}>
      <div className={styles.content}>
        {errMsg && (
          <div className={styles.errorBanner} role="alert">
            <span>{errMsg}</span>
            <Button size="sm" variant="secondary" onClick={() => setErrMsg('')}>
              {t('ui.providers-schedule.close')}
            </Button>
          </div>
        )}
        {templates.map((tpl) => (
          <div key={tpl.id} className={styles.card}>
            <div className={styles.rowBetween}>
              <strong>{tpl.name}</strong>
              <Badge tone="neutral">{tpl.source}</Badge>
            </div>
            <div className={styles.muted}>{tpl.description}</div>
            <div className={styles.rowBetween}>
              <span className={styles.muted}>
                {t('ui.bots.template-bots-count', tpl.bots.length)}
              </span>
              <Button
                size="sm"
                variant="primary"
                disabled={busyId !== ''}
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
              </Button>
            </div>
          </div>
        ))}
      </div>
    </Modal>
  );
};
