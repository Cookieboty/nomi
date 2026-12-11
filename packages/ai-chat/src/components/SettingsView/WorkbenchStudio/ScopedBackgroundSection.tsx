import { Button, Icon, IconButton, Input, Select, SettingRow, SettingsGroup, t } from '@nomi-ai/ui';
import { IconPlus, IconTrash } from '@tabler/icons-react';
import React from 'react';

import {
  setWorkbenchBackground,
  type WorkbenchScopedBackground,
  type WorkbenchState,
} from '../../../services/workbench';

import styles from './WorkbenchStudioSection.module.css';

interface ScopedBackgroundSectionProps {
  bg: WorkbenchState['background'];
  nextId: (prefix: string) => string;
}

export const ScopedBackgroundSection: React.FC<ScopedBackgroundSectionProps> = ({ bg, nextId }) => (
  <SettingsGroup
    title={t('ui.chat-settings.workbench-bg-scoped')}
    description={t('ui.chat-settings.workbench-bg-scoped-desc')}
    actions={
      <Button
        size="sm"
        variant="secondary"
        onClick={() => {
          const nextScoped: WorkbenchScopedBackground = {
            id: nextId('sc'),
            scope: 'agent',
            targetId: 'claude',
            layers: bg.layers.map((l) => ({ ...l })),
          };
          void setWorkbenchBackground({ ...bg, scoped: [...bg.scoped, nextScoped] });
        }}
      >
        <Icon icon={IconPlus} size={14} />
        {t('ui.chat-settings.workbench-bg-scoped-add')}
      </Button>
    }
  >
    {bg.scoped.map((sc) => (
      <SettingRow
        key={sc.id}
        title={`${sc.scope}: ${sc.targetId}`}
        description={t('ui.chat-settings.workbench-bg-scoped-layers', String(sc.layers.length))}
      >
        <div className={styles.rowGroup}>
          <Select
            size="sm"
            aria-label={t('ui.chat-settings.workbench-bg-scope-type')}
            value={sc.scope}
            options={[
              { value: 'agent', label: t('ui.chat-settings.workbench-scope-agent') },
              { value: 'project', label: t('ui.chat-settings.workbench-scope-project') },
              { value: 'character', label: t('ui.chat-settings.workbench-scope-character') },
            ]}
            onChange={(e) =>
              void setWorkbenchBackground({
                ...bg,
                scoped: bg.scoped.map((item) =>
                  item.id === sc.id
                    ? { ...item, scope: e.target.value as 'project' | 'agent' | 'character' }
                    : item,
                ),
              })
            }
          />
          <Input
            size="sm"
            value={sc.targetId}
            aria-label={t('ui.chat-settings.workbench-bg-scope-target')}
            onChange={(e) =>
              void setWorkbenchBackground({
                ...bg,
                scoped: bg.scoped.map((item) =>
                  item.id === sc.id ? { ...item, targetId: e.target.value } : item,
                ),
              })
            }
          />
          <IconButton
            icon={<Icon icon={IconTrash} size={14} />}
            label={t('ui.foundation.delete')}
            size="sm"
            onClick={() =>
              void setWorkbenchBackground({
                ...bg,
                scoped: bg.scoped.filter((item) => item.id !== sc.id),
              })
            }
          />
        </div>
      </SettingRow>
    ))}
  </SettingsGroup>
);
