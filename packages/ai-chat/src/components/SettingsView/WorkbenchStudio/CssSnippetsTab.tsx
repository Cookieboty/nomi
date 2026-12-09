import { Button, Icon, IconButton, Input, Select, Switch, t } from '@nomi-ai/ui';
import { IconPlus, IconTrash } from '@tabler/icons-react';
import React, { useState } from 'react';

import {
  deleteCssSnippet,
  saveCssSnippet,
  type WorkbenchCssScope,
  type WorkbenchCssSnippet,
  type WorkbenchState,
} from '../../../services/workbench';

import styles from './WorkbenchStudioSection.module.css';

interface Props {
  wb: WorkbenchState;
}

const SEMANTIC_SELECTORS = [
  '[data-nomi-part="workbench"]',
  '[data-nomi-part="sidebar"]',
  '[data-nomi-part="titlebar"]',
  '[data-nomi-part="workspace-card"]',
  '[data-nomi-part="panes"]',
  '[data-nomi-part="composer"]',
  '[data-nomi-part="side-workspace"]',
];

export const CssSnippetsTab: React.FC<Props> = ({ wb }) => {
  const [drafts, setDrafts] = useState<Record<string, WorkbenchCssSnippet>>({});

  const getSnippet = (s: WorkbenchCssSnippet) => drafts[s.id] ?? s;

  const updateDraft = (s: WorkbenchCssSnippet, patch: Partial<WorkbenchCssSnippet>) => {
    const next = { ...getSnippet(s), ...patch };
    setDrafts((prev) => ({ ...prev, [s.id]: next }));
  };

  const commitSnippet = async (s: WorkbenchCssSnippet) => {
    const next = getSnippet(s);
    await saveCssSnippet(next);
    setDrafts((prev) => {
      const copy = { ...prev };
      delete copy[s.id];
      return copy;
    });
  };

  const handleAdd = () => {
    void saveCssSnippet({
      id: `css-${Date.now().toString(36)}`,
      name: `Custom Snippet ${wb.cssSnippets.length + 1}`,
      enabled: true,
      scope: 'chat',
      priority: (wb.cssSnippets.length + 1) * 10,
      code: `[data-nomi-part="workspace-card"] {\n  /* Your unrestricted CSS */\n}`,
    });
  };

  return (
    <div className={styles.cardList}>
      <div className={styles.toolbar}>
        <span className={styles.cardSub}>{t('ui.chat-settings.workbench-css-hint')}</span>
        <Button size="sm" variant="primary" onClick={handleAdd}>
          <Icon icon={IconPlus} size={14} />
          {t('ui.chat-settings.workbench-css-add')}
        </Button>
      </div>

      {wb.cssSnippets.map((item) => {
        const cur = getSnippet(item);
        const dirty = Boolean(drafts[item.id]);
        return (
          <div key={item.id} className={styles.card} data-testid={`workbench-css-${item.id}`}>
            <div className={styles.cardHeader}>
              <div className={styles.rowGroup}>
                <Input
                  size="sm"
                  value={cur.name}
                  aria-label={t('ui.chat-settings.workbench-css-name')}
                  onChange={(e) => updateDraft(item, { name: e.target.value })}
                />
                <Select
                  size="sm"
                  aria-label={t('ui.chat-settings.workbench-css-scope')}
                  value={cur.scope}
                  options={[
                    { value: 'chat', label: 'chat' },
                    { value: 'global', label: 'global' },
                    { value: 'mascot', label: 'mascot' },
                  ]}
                  onChange={(e) =>
                    void saveCssSnippet({ ...cur, scope: e.target.value as WorkbenchCssScope })
                  }
                />
              </div>
              <div className={styles.rowGroup}>
                <Switch
                  checked={cur.enabled}
                  onChange={(enabled) => void saveCssSnippet({ ...cur, enabled })}
                  aria-label={t('ui.chat-settings.workbench-css-enable')}
                />
                {dirty ? (
                  <Button size="sm" variant="primary" onClick={() => void commitSnippet(item)}>
                    {t('ui.foundation.save')}
                  </Button>
                ) : null}
                <IconButton
                  icon={<Icon icon={IconTrash} size={14} />}
                  label={t('ui.foundation.delete')}
                  size="sm"
                  onClick={() => void deleteCssSnippet(item.id)}
                />
              </div>
            </div>

            <div className={styles.chipRow}>
              {SEMANTIC_SELECTORS.map((sel) => (
                <button
                  key={sel}
                  type="button"
                  className={styles.chip}
                  onClick={() =>
                    updateDraft(item, {
                      code: `${cur.code}\n${sel} {\n  \n}`,
                    })
                  }
                >
                  {sel}
                </button>
              ))}
            </div>

            <textarea
              className={styles.codeArea}
              value={cur.code}
              aria-label={t('ui.chat-settings.workbench-css-code')}
              onChange={(e) => updateDraft(item, { code: e.target.value })}
            />
          </div>
        );
      })}
    </div>
  );
};
