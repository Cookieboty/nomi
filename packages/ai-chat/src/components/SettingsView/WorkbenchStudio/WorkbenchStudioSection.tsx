import { Button, Icon, SettingsGroup, t } from '@nomi-ai/ui';
import { IconArrowsMaximize, IconLayoutSidebarRight } from '@tabler/icons-react';
import React, { useSyncExternalStore } from 'react';

import { getWorkbenchState, subscribeWorkbench } from '../../../services/workbench';
import { AppIconSettings } from '../AppIconSettings';
import { ConversationFontSizeSettings } from '../ConversationFontSizeSettings';
import { SectionPage } from '../SectionPage';
import { SECTION_TABS, type AppearanceTab } from '../sections';
import { useSettingsDock } from '../SettingsDockContext';
import { ThemeSettings } from '../ThemeSettings';
import { TranscriptViewSettings } from '../TranscriptViewSettings';

import { BackgroundTab } from './BackgroundTab';
import { LayoutTab } from './LayoutTab';
import styles from './WorkbenchStudioSection.module.css';

interface Props {
  tab: AppearanceTab;
  onTab: (tab: AppearanceTab) => void;
  onOpenThemeMarket?: () => void;
}

export const WorkbenchStudioSection: React.FC<Props> = ({ tab, onTab, onOpenThemeMarket }) => {
  const wb = useSyncExternalStore(subscribeWorkbench, getWorkbenchState);
  const dock = useSettingsDock();

  const dockAction = dock.canDock ? (
    <Button
      size="sm"
      variant={dock.docked ? 'primary' : 'secondary'}
      onClick={dock.toggleDocked}
      data-testid="workbench-dock-preview-btn"
    >
      <Icon icon={dock.docked ? IconArrowsMaximize : IconLayoutSidebarRight} size={14} />
      {dock.docked ? t('ui.workbench.exit-dock-preview') : t('ui.workbench.dock-preview')}
    </Button>
  ) : undefined;

  return (
    <SectionPage
      testId="settings-appearance-page"
      tabsLabel="ui.chat-settings.appearance"
      tabs={SECTION_TABS.appearance}
      value={tab}
      onChange={onTab}
      actions={dockAction}
    >
      {tab === 'layout' && (
        <div className={styles.cardList}>
          <SettingsGroup id="settings-appearance" data-testid="settings-appearance">
            <ThemeSettings
              onOpenBackgrounds={() => onTab('backgrounds')}
              onOpenThemeMarket={onOpenThemeMarket}
            />
            <ConversationFontSizeSettings />
            <TranscriptViewSettings />
            <AppIconSettings />
          </SettingsGroup>
          <LayoutTab wb={wb} onSwitchTab={onTab} />
        </div>
      )}
      {tab === 'backgrounds' && <BackgroundTab wb={wb} />}
    </SectionPage>
  );
};
