import { Badge, Button, Icon, Input, Modal, t, useLocale } from '@nomi-ai/ui';
import { IconArrowRight, IconSparkles } from '@tabler/icons-react';
import React, { useState } from 'react';

import styles from './Bots.module.css';
import { scenarioFor, scenes, starters, type Scene, type StarterScenario } from './botScenarios';
import type { BotTemplate } from './DagEditor/types';

export const TemplateGalleryModal: React.FC<{
  open: boolean;
  templates: BotTemplate[];
  onClose: () => void;
  onChoose: (scenario: StarterScenario) => void;
  onInstantiate: (templateId: string) => Promise<void> | void;
}> = ({ open, templates, onClose, onChoose, onInstantiate }) => {
  useLocale();
  const [busyId, setBusyId] = useState('');
  const [errMsg, setErrMsg] = useState('');

  const [query, setQuery] = useState('');
  const [scene, setScene] = useState<Scene>('all');
  if (!open) return null;
  const matches = (category: Scene, ...fields: string[]) =>
    (scene === 'all' || category === scene) &&
    fields.join(' ').toLowerCase().includes(query.trim().toLowerCase());
  const quick = starters().filter((item) => matches(item.scene, item.name, item.role));
  const results = templates
    .map((tpl) => ({ tpl, ...scenarioFor(tpl) }))
    .filter((item) =>
      matches(item.scene, item.name, item.tpl.name, item.description, ...item.needs),
    );
  return (
    <Modal
      open={open}
      onClose={() => {
        if (!busyId) onClose();
      }}
      title={t('ui.bots.template-gallery')}
    >
      <div className={styles.modalStack}>
        {errMsg && (
          <div className={styles.errorBanner} role="alert">
            <span>{errMsg}</span>
            <Button size="sm" variant="secondary" onClick={() => setErrMsg('')}>
              {t('ui.providers-schedule.close')}
            </Button>
          </div>
        )}
        <Input
          size="sm"
          type="search"
          aria-label={t('ui.bots.scene-search')}
          placeholder={t('ui.bots.scene-search')}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
        />
        <div className={styles.row}>
          {(Object.keys(scenes) as Scene[])
            .filter(
              (key) =>
                key !== 'other' || templates.some((tpl) => scenarioFor(tpl).scene === 'other'),
            )
            .map((key) => (
              <Button
                size="sm"
                key={key}
                variant={scene === key ? 'secondary' : 'ghost'}
                aria-pressed={scene === key}
                onClick={() => setScene(key)}
              >
                {t(scenes[key])}
              </Button>
            ))}
        </div>
        {!quick.length && !results.length && (
          <div className={styles.rowBetween} role="status">
            {t('ui.bots.scene-empty')}
            <Button
              size="sm"
              variant="ghost"
              onClick={() => {
                setScene('all');
                setQuery('');
              }}
            >
              {t('ui.bots.scene-reset')}
            </Button>
          </div>
        )}
        <div className={styles.sceneList}>
          {quick.map((item) => (
            <div key={item.scene} className={styles.sceneRow}>
              <div className={styles.rowBetween}>
                <strong>{item.name}</strong>
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={!!busyId}
                  onClick={() => onChoose(item)}
                >
                  {t('ui.bots.scene-use')}
                  <Icon icon={IconArrowRight} size={14} />
                </Button>
              </div>
              <div>{item.role}</div>
              <span className={styles.muted}>{t('ui.bots.scene-basic')}</span>
            </div>
          ))}
          {results.map(({ tpl, name, description, needs }) => (
            <div key={tpl.id} className={styles.sceneRow}>
              <div className={styles.rowBetween}>
                <strong>{name}</strong>
                <Badge tone="neutral">
                  {tpl.source === 'builtin'
                    ? t('ui.chat-settings.built-in')
                    : tpl.pluginId || t('ui.slash-commands.plugin')}
                </Badge>
              </div>
              <div>{description}</div>
              {needs.length > 0 && (
                <div className={styles.row}>
                  <span className={styles.muted}>{t('ui.bots.create-resources-title')}</span>
                  {needs.map((n) => (
                    <Badge key={n} tone="neutral">
                      {n}
                    </Badge>
                  ))}
                </div>
              )}
              <div className={styles.rowBetween}>
                <span className={styles.muted}>
                  {t('ui.bots.template-bots-count', tpl.bots.length)}
                </span>
                <Button
                  size="sm"
                  variant="primary"
                  disabled={!!busyId}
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
                  <Icon icon={IconSparkles} size={14} />
                  {t('ui.bots.template-instantiate')}
                </Button>
              </div>
            </div>
          ))}
        </div>
      </div>
    </Modal>
  );
};
