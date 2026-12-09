import { Tabs, t } from '@nomi-ai/ui';
import React, { useSyncExternalStore } from 'react';

import { getWorkbenchState, subscribeWorkbench } from '../../../services/workbench';
import type { StudioTab } from '../sections';

import { AgentsTab } from './AgentsTab';
import { BackgroundTab } from './BackgroundTab';
import { CssSnippetsTab } from './CssSnippetsTab';
import { HooksTab } from './HooksTab';
import { LayoutTab } from './LayoutTab';
import { PluginsTab } from './PluginsTab';
import styles from './WorkbenchStudioSection.module.css';

interface Props {
  tab: StudioTab;
  onTab: (tab: StudioTab) => void;
}

export const WorkbenchStudioSection: React.FC<Props> = ({ tab, onTab }) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);

  return (
    <div className={styles.root} data-testid="workbench-studio-section">
      <div className={styles.tabBar}>
        <Tabs
          aria-label={t('ui.chat-settings.workbench-studio')}
          value={tab}
          onChange={(next) => onTab(next as StudioTab)}
          items={[
            { value: 'layout', label: t('ui.chat-settings.workbench-tab-layout') },
            { value: 'backgrounds', label: t('ui.chat-settings.workbench-tab-backgrounds') },
            { value: 'css', label: t('ui.chat-settings.workbench-tab-css') },
            { value: 'agents', label: t('ui.chat-settings.workbench-tab-agents') },
            { value: 'hooks', label: t('ui.chat-settings.workbench-tab-hooks') },
            { value: 'plugins', label: t('ui.chat-settings.workbench-tab-plugins') },
          ]}
        />
      </div>
      {tab === 'layout' && <LayoutTab wb={wb} />}
      {tab === 'backgrounds' && <BackgroundTab wb={wb} />}
      {tab === 'css' && <CssSnippetsTab wb={wb} />}
      {tab === 'agents' && <AgentsTab />}
      {tab === 'hooks' && <HooksTab />}
      {tab === 'plugins' && <PluginsTab wb={wb} />}
    </div>
  );
};
