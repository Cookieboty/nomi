import React, { useSyncExternalStore } from 'react';

import { getWorkbenchState, subscribeWorkbench } from '../../../services/workbench';
import { SectionPage } from '../SectionPage';
import { SECTION_TABS, type StudioTab } from '../sections';

import { AgentsTab } from './AgentsTab';
import { BackgroundTab } from './BackgroundTab';
import { CssSnippetsTab } from './CssSnippetsTab';
import { HooksTab } from './HooksTab';
import { LayoutTab } from './LayoutTab';
import { PluginsTab } from './PluginsTab';

interface Props {
  tab: StudioTab;
  onTab: (tab: StudioTab) => void;
}

export const WorkbenchStudioSection: React.FC<Props> = ({ tab, onTab }) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);

  return (
    <SectionPage
      testId="workbench-studio-section"
      tabsLabel="ui.chat-settings.workbench-studio"
      tabs={SECTION_TABS.studio}
      value={tab}
      onChange={onTab}
    >
      {tab === 'layout' && <LayoutTab wb={wb} />}
      {tab === 'backgrounds' && <BackgroundTab wb={wb} />}
      {tab === 'css' && <CssSnippetsTab wb={wb} />}
      {tab === 'agents' && <AgentsTab />}
      {tab === 'hooks' && <HooksTab />}
      {tab === 'plugins' && <PluginsTab wb={wb} />}
    </SectionPage>
  );
};
