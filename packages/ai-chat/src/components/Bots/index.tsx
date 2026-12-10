import { createLogger, t } from '@nomi-ai/ui';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';

import { selectFirstMessageId, useAiChatSelector } from '../../contexts/aiChatStore';
import { useHarnessTabs } from '../../contexts/HarnessTabsContext';
import { api, hasTransport } from '../../services/api';
import { lazyComponent } from '../lazyPanels';
import { SIDEBAR_ICONS } from '../Sidebar/icons';
import { SideNavItem } from '../Sidebar/SideNavItem';

import styles from './Bots.module.css';

const log = createLogger('bots-host');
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

function usePendingInboxCount(enabled: boolean): number {
  const [count, setCount] = useState(0);

  useEffect(() => {
    if (!enabled || !hasTransport()) return;
    let alive = true;
    const refresh = () => {
      void api.bots
        .listInbox({ status: 'pending' })
        .then((items) => {
          if (alive) setCount(items.length);
        })
        .catch((err: unknown) => {
          log.warn('listInbox badge refresh failed', err);
        });
    };
    const timer = setTimeout(refresh, 0);
    const unsub = api.on('bots.inboxChanged', refresh);
    return () => {
      alive = false;
      clearTimeout(timer);
      unsub();
    };
  }, [enabled]);

  return count;
}

export function useBotsHost(collapsed: boolean) {
  const available = hasTransport();
  const [open, setOpen] = useState(false);
  const [mounted, setMounted] = useState(false);
  const inboxCount = usePendingInboxCount(available);

  const show = useCallback(() => {
    setOpen(true);
    setMounted(true);
  }, []);
  const close = useCallback(() => setOpen(false), []);

  const first = useAiChatSelector(selectFirstMessageId);
  const tabId = useHarnessTabs().state?.activeTabId;
  const last = useRef({ first, tabId });
  useEffect(() => {
    if (last.current.first !== first || last.current.tabId !== tabId) setOpen(false);
    last.current = { first, tabId };
  }, [first, tabId]);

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
