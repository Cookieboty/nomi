import { t } from '@nomi-ai/ui';
import React, { useCallback, useMemo, useState } from 'react';

import { hasTransport } from '../../services/api';
import { lazyComponent } from '../lazyPanels';
import { SIDEBAR_ICONS } from '../Sidebar/icons';
import { SideNavItem } from '../Sidebar/SideNavItem';

import styles from './Bots.module.css';
import { useBotsData } from './useBotsData';

const BotsPage = lazyComponent(() => import('./BotsPage').then((m) => m.BotsPage));

export const BotsNav: React.FC<{
  collapsed: boolean;
  active: boolean;
  inboxCount: number;
  onOpen: () => void;
}> = ({ collapsed, active, inboxCount, onOpen }) => (
  <SideNavItem
    icon={SIDEBAR_ICONS.bots}
    label={t('ui.bots.nav-title')}
    collapsed={collapsed}
    active={active}
    badge={inboxCount}
    onOpen={onOpen}
    plain
    testId="bots-open"
  />
);

export function useBotsHost(collapsed: boolean) {
  const available = hasTransport();
  const [open, setOpen] = useState(false);
  const [mounted, setMounted] = useState(false);
  const data = useBotsData(available);
  const inboxCount = data.inbox.length;

  const show = useCallback(() => {
    setOpen(true);
    setMounted(true);
  }, []);
  const close = useCallback(() => setOpen(false), []);

  const nav = useMemo(
    () =>
      available ? (
        <BotsNav collapsed={collapsed} active={open} inboxCount={inboxCount} onOpen={show} />
      ) : null,
    [available, collapsed, open, inboxCount, show],
  );

  if (!available) {
    return {
      nav: null,
      page: null,
      chatHidden: false,
      close,
      inboxCount: 0,
      show,
    };
  }

  const page = mounted ? (
    <div className={styles.hostMain} hidden={!open} data-testid="bots-main">
      <BotsPage active={open} onBack={close} />
    </div>
  ) : null;

  return {
    nav,
    page,
    chatHidden: open,
    close,
    inboxCount,
    show,
  };
}
